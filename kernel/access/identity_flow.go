package access

import (
	"context"
	"encoding/base64"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/idprovider"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ProviderCookie binds a trip to a provider to the browser that started it.
const ProviderCookie = "__Host-lw_provider"

const (
	// ProviderSessionLife is how long a session that came through a provider lives, whatever happens: a person the provider has turned
	// away since may go on until then, because no provider is asked again while a session lives.
	ProviderSessionLife = 8 * time.Hour
	// unproven is how long ago a sign-in is taken to have been when the provider did not say: longer than any operation that asks for
	// a recent proof accepts.
	unproven = 24 * time.Hour
	// maxReturnPath is the longest page a trip may come back to.
	maxReturnPath = 512
	purposeTrip   = "identity ceremony"
)

// The kinds of a trip to a provider.
const (
	tripSignIn = "sign_in"
	tripLink   = "link"
	tripAccept = "accept"
	tripStepUp = "step_up"
)

// trip is what a trip to a provider is started with.
type trip struct {
	kind                                 string
	org, connection, session, invitation uuid.UUID
	returnTo                             string
}

// takenTrip is a trip that was used: once, by the browser that started it, with the connection it goes through.
type takenTrip struct {
	trip
	party           idprovider.Party
	nonce, verifier string
	startedAt       time.Time
}

// ProviderTrip is a trip that started: the cookie that binds it to the browser and the provider's address the browser goes to.
type ProviderTrip struct{ Cookie, Address string }

// ProviderReturn is what a browser brings back from a provider: the Organization and the connection the page it came back to names, the
// state, and the code or the provider's error.
type ProviderReturn struct {
	Organization, Connection   uuid.UUID
	State, Code, Issuer, Error string
}

// ProviderDone is the end of a trip: what it was, the page to go on to, and the token of the session it started, empty for a link.
type ProviderDone struct{ Kind, ReturnTo, Token string }

// localPath says a text is a page of this installation: a path from its root, with no host, no empty, "." or ".." part and no
// character a browser reads as something else.
func localPath(text string) bool {
	if len(text) > maxReturnPath || !regexp.MustCompile(`^/[A-Za-z0-9._~%/-]*(\?[A-Za-z0-9._~%/=&,:+-]*)?(#[A-Za-z0-9._~%/=&,:+-]*)?$`).MatchString(text) {
		return false
	}
	path := text
	if end := strings.IndexAny(text, "?#"); end >= 0 {
		path = text[:end]
	}
	lower := strings.ToLower(path)
	return !strings.Contains(path, "//") && !strings.Contains(path, "/.") && !strings.Contains(lower, "%2f") && !strings.Contains(lower, "%5c") && !strings.Contains(lower, "%2e")
}

// The state names the Organization and the trip, whose id is 122 random bits: who holds it can end nothing without the cookie.
func stateText(org, id uuid.UUID) string {
	return base64.RawURLEncoding.EncodeToString(append(append([]byte{}, org[:]...), id[:]...))
}

func parseState(text string) (org, id uuid.UUID, ok bool) {
	raw, err := base64.RawURLEncoding.Strict().DecodeString(text)
	if err != nil || len(raw) != 32 {
		return uuid.Nil, uuid.Nil, false
	}
	copy(org[:], raw[:16])
	copy(id[:], raw[16:])
	return org, id, true
}

// startTrip keeps a trip through a connection that is on and returns where the browser goes.
func (s *Service) startTrip(ctx context.Context, t trip) (ProviderTrip, error) {
	if t.returnTo == "" {
		t.returnTo = "/"
	}
	if !localPath(t.returnTo) || t.org == uuid.Nil {
		return ProviderTrip{}, errRefused
	}
	id, secret, cookie, err := newToken()
	if err != nil {
		return ProviderTrip{}, err
	}
	defer clear(secret)
	nonce, pkce, err := exchangeSecrets()
	if err != nil {
		return ProviderTrip{}, err
	}
	var party idprovider.Party
	err = s.door.Org(ctx, t.org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		var on bool
		var perr error
		if party, on, perr = s.partyIn(ctx, tx, scope, t.connection, false); perr != nil {
			return perr
		}
		if !on {
			return errRefused
		}
		return s.keepTrip(ctx, tx, scope, t, id, secret, nonce+pkce)
	})
	if err != nil {
		return ProviderTrip{}, gone(err)
	}
	address, err := s.providers.Address(ctx, party, idprovider.Ask{State: stateText(t.org, id), Nonce: nonce, Verifier: pkce, Fresh: t.fresh()})
	return ProviderTrip{Cookie: cookie, Address: address}, err
}

// fresh says the person must prove who they are at the provider during the trip: a session someone left open there is no proof for a step-up,
// and would link the account of whoever used the browser last.
func (t trip) fresh() bool { return t.kind == tripStepUp || t.kind == tripLink }

// exchangeSecrets makes the nonce and the PKCE verifier of a trip: 256 random bits each, as 43 characters.
func exchangeSecrets() (nonce, pkce string, err error) {
	var out [2]string
	for i := range out {
		b, rerr := newSecret(secretBytes)
		if rerr != nil {
			return "", "", rerr
		}
		out[i] = base64.RawURLEncoding.EncodeToString(b)
	}
	return out[0], out[1], nil
}

func (s *Service) keepTrip(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, t trip, id uuid.UUID, secret []byte, exchange string) error {
	q, now := memberdb.New(tx), s.clock.Now()
	binding, err := s.keys.Seal(ctx, tx, scope, s.cols.tripBinding, id, verifier(purposeTrip, secret))
	if err != nil {
		return err
	}
	sealed, err := s.keys.Seal(ctx, tx, scope, s.cols.tripExchange, id, []byte(exchange))
	if err != nil {
		return err
	}
	p := memberdb.InsertIdentityCeremonyParams{OrgID: t.org, ID: id, Kind: t.kind, ConnectionID: t.connection, BindingSealed: binding, ExchangeSealed: sealed,
		ReturnPath: t.returnTo, CreatedAt: now, ExpiresAt: now.Add(CeremonyLife)}
	if t.session != uuid.Nil {
		p.SessionID = &t.session
	}
	if t.invitation != uuid.Nil {
		p.InvitationID = &t.invitation
	}
	return q.InsertIdentityCeremony(ctx, p)
}

// partyIn reads a connection of the Organization and, when asked, opens its client secret. One that is not there is refused.
func (s *Service) partyIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, withSecret bool) (idprovider.Party, bool, error) {
	org := scope.Organization().ID()
	row, err := memberdb.New(tx).GetIdentityConnection(ctx, memberdb.GetIdentityConnectionParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return idprovider.Party{}, false, errRefused
	}
	if err != nil {
		return idprovider.Party{}, false, err
	}
	out := idprovider.Party{Organization: org, Connection: id, Issuer: row.Issuer, ClientID: row.ClientName, Return: s.returnAddress(org, id)}
	if withSecret {
		plain, oerr := s.keys.Open(ctx, tx, scope, s.cols.clientSecret, row.ID, row.ClientSecretSealed)
		if oerr != nil {
			return idprovider.Party{}, false, oerr
		}
		out.Secret = string(plain)
	}
	return out, row.State == connectionOn, nil
}

// takeTrip finds the trip the state and the browser's cookie both name and uses it, in a transaction of its own that commits before
// the provider is asked anything: whatever happens after, it is never used again.
func (s *Service) takeTrip(ctx context.Context, cookie string, back ProviderReturn) (takenTrip, error) {
	org, id, ok := parseState(back.State)
	held, secret, cookieOK := parseToken(cookie)
	if !ok || !cookieOK || held != id || org != back.Organization {
		return takenTrip{}, errRefused
	}
	var out takenTrip
	err := s.door.Org(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		var terr error
		out, terr = s.takeTripIn(ctx, tx, scope, id, back.Connection, secret)
		return terr
	})
	if err == nil && out.kind == "" {
		err = errRefused
	}
	return out, gone(err)
}

// takeTripIn uses the trip in the transaction of its Organization. One that is too late, or whose connection is off, is used and comes
// back empty, so that its use commits.
func (s *Service) takeTripIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id, connection uuid.UUID, secret []byte) (takenTrip, error) {
	org, q, now := scope.Organization().ID(), memberdb.New(tx), s.clock.Now()
	row, err := q.GetIdentityCeremony(ctx, memberdb.GetIdentityCeremonyParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return takenTrip{}, errRefused
	}
	if err != nil {
		return takenTrip{}, err
	}
	binding, err := s.keys.Open(ctx, tx, scope, s.cols.tripBinding, id, row.BindingSealed)
	if err != nil {
		return takenTrip{}, err
	}
	if !sameVerifier(verifier(purposeTrip, secret), binding) || row.ConnectionID != connection {
		return takenTrip{}, errRefused
	}
	used, err := q.UseIdentityCeremony(ctx, memberdb.UseIdentityCeremonyParams{OrgID: org, ID: id, Now: now})
	if err != nil {
		return takenTrip{}, err
	}
	if used != 1 {
		return takenTrip{}, errRefused
	}
	exchange, err := s.keys.Open(ctx, tx, scope, s.cols.tripExchange, id, row.ExchangeSealed)
	if err != nil {
		return takenTrip{}, err
	}
	party, on, err := s.partyIn(ctx, tx, scope, row.ConnectionID, true)
	if isRefusal(err) {
		on, err = false, nil // the connection was removed since
	}
	if err != nil {
		return takenTrip{}, err
	}
	if !on || !now.Before(row.ExpiresAt) || len(exchange)%2 != 0 {
		return takenTrip{}, nil
	}
	half := len(exchange) / 2
	return takenTrip{
		trip:  trip{kind: row.Kind, org: org, connection: row.ConnectionID, session: valueOf(row.SessionID), invitation: valueOf(row.InvitationID), returnTo: row.ReturnPath},
		party: party, nonce: string(exchange[:half]), verifier: string(exchange[half:]), startedAt: row.CreatedAt,
	}, nil
}

// SignInProvider is a provider an Organization's members may sign in through, as its sign-in page shows it to anyone.
type SignInProvider struct {
	Connection uuid.UUID
	Name       string
}

// SignInProviders lists the providers that are on of the Organization with the slug. One that does not exist has none, like one that
// connected none.
func (s *Service) SignInProviders(ctx context.Context, slug string) ([]SignInProvider, error) {
	out := []SignInProvider{}
	org, err := s.orgOrNone(ctx, slug)
	if err != nil {
		return nil, err
	}
	err = s.door.Org(ctx, org, true, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) error {
		rows, lerr := s.ListIdentityConnections(ctx, tx, org)
		for _, r := range rows {
			if r.On {
				out = append(out, SignInProvider{Connection: r.ID, Name: r.Name})
			}
		}
		return lerr
	})
	if err = gone(err); isRefusal(err) {
		return []SignInProvider{}, nil
	}
	return out, err
}

// orgOf is the id of the Organization with the slug, or the zero id.
func (s *Service) orgOf(ctx context.Context, slug string) uuid.UUID {
	if s.orgs == nil {
		return uuid.Nil
	}
	o, err := s.orgs.Organization(ctx, slug)
	if err != nil {
		return uuid.Nil
	}
	return o.ID()
}

// orgOrNone is orgOf with an id no Organization has in place of none, so that what is done for a slug nobody has is what is done for one
// that somebody has: the database is asked either way.
func (s *Service) orgOrNone(ctx context.Context, slug string) (uuid.UUID, error) {
	if org := s.orgOf(ctx, slug); org != uuid.Nil {
		return org, nil
	}
	return uuid.NewV7()
}

// StartProviderSignIn starts a sign-in to the Organization with the slug through one of its connections.
func (s *Service) StartProviderSignIn(ctx context.Context, slug string, connection uuid.UUID, returnTo string) (ProviderTrip, error) {
	org, err := s.orgOrNone(ctx, slug)
	if err != nil {
		return ProviderTrip{}, err
	}
	return s.startAudited(ctx, "provider_sign_in_start", trip{kind: tripSignIn, org: org, connection: connection, returnTo: returnTo})
}

// startAudited starts a trip and counts a refusal in the installation's trail.
func (s *Service) startAudited(ctx context.Context, step string, t trip) (ProviderTrip, error) {
	out, err := s.startTrip(ctx, t)
	if isRefusal(err) {
		s.refuse(ctx, step)
	}
	return out, err
}

// StartIdentityLink starts the link of an account at a provider to the caller. An account is a way in like a passkey, and is added on the
// same proof.
func (s *Service) StartIdentityLink(ctx context.Context, m Member, connection uuid.UUID, returnTo string) (ProviderTrip, error) {
	if err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error { return m.mayAddWayIn(ctx, tx) }); err != nil {
		return ProviderTrip{}, err
	}
	return s.startAudited(ctx, "provider_link_start", trip{kind: tripLink, org: m.Org, connection: connection, session: m.Session, returnTo: returnTo})
}

// StartProviderStepUp starts a proof of who the caller is again, at a provider they have a linked account at.
func (s *Service) StartProviderStepUp(ctx context.Context, m Member, connection uuid.UUID, returnTo string) (ProviderTrip, error) {
	return s.startAudited(ctx, "provider_step_up_start", trip{kind: tripStepUp, org: m.Org, connection: connection, session: m.Session, returnTo: returnTo})
}

// StartProviderAcceptance checks an invitation's text, as StartAcceptance does, and starts its acceptance with an account at a
// provider in place of a passkey. No operation of the API calls it yet: an Organization has a connection only once it has a member, and
// the only invitation there is today is for one that has none.
func (s *Service) StartProviderAcceptance(ctx context.Context, address, invitation string, connection uuid.UUID, returnTo string) (ProviderTrip, error) {
	if !s.inviteTries.take(address, s.clock.Now()) {
		s.refuse(ctx, "provider_invitation_start")
		return ProviderTrip{}, errRefused
	}
	inv, err := s.checkInvitation(ctx, invitation)
	if err != nil {
		if isRefusal(err) {
			s.refuse(ctx, "provider_invitation_start")
		}
		return ProviderTrip{}, err
	}
	return s.startAudited(ctx, "provider_invitation_start", trip{kind: tripAccept, org: inv.org, connection: connection, invitation: inv.id, returnTo: returnTo})
}

// FinishProviderTrip ends the trip the browser's cookie and the state name, for a request from address: it uses the trip, trades the
// code for the provider's proof with no transaction open, and does what the trip was for. A refused end spends a try of its address,
// as a refused sign-in with a passkey does. old is the token of a person's session the browser already holds.
func (s *Service) FinishProviderTrip(ctx context.Context, address, cookie string, back ProviderReturn, old string) (ProviderDone, error) {
	if !s.signInTries.take(address, s.clock.Now()) {
		s.refuse(ctx, "provider_finish")
		return ProviderDone{}, errRefused
	}
	done, err := s.finishTrip(ctx, cookie, back, old)
	var down *idprovider.Problem
	switch {
	case err == nil:
		s.signInTries.give(address, s.clock.Now())
	case errors.As(err, &down):
		// A provider that is down is not the address's doing, and its tries are those of the passkeys too.
		s.signInTries.give(address, s.clock.Now())
	case isRefusal(err), errors.Is(err, ErrNotFresh):
		s.refuse(ctx, "provider_finish")
	}
	return done, err
}

func (s *Service) finishTrip(ctx context.Context, cookie string, back ProviderReturn, old string) (ProviderDone, error) {
	t, err := s.takeTrip(ctx, cookie, back)
	if err != nil {
		return ProviderDone{}, err
	}
	if back.Error != "" || back.Code == "" {
		return ProviderDone{}, errRefused
	}
	proof, err := s.providers.Exchange(ctx, t.party, idprovider.Answer{Code: back.Code, Issuer: back.Issuer, Nonce: t.nonce, Verifier: t.verifier})
	if errors.Is(err, idprovider.ErrRefused) {
		return ProviderDone{}, errors.Join(errRefused, err)
	}
	if err != nil {
		return ProviderDone{}, err
	}
	done := ProviderDone{Kind: t.kind, ReturnTo: t.returnTo}
	end := map[string]func(context.Context, tenancy.Tx, tenancy.Scope, tripEnd) (tripResult, error){
		tripSignIn: s.signInByProvider, tripLink: s.linkByProvider, tripAccept: s.acceptByProvider, tripStepUp: s.stepUpByProvider,
	}[t.kind]
	if end == nil {
		return ProviderDone{}, errRefused
	}
	err = gone(s.inOrg(ctx, t.org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (context.Context, []entry.Entry, error) {
		if cerr := sameConnection(ctx, tx, t); cerr != nil {
			return ctx, nil, cerr
		}
		r, eerr := end(ctx, tx, scope, tripEnd{takenTrip: t, proof: proof, old: old})
		done.Token = r.token
		return asMember(ctx, r.member, r.session), r.entries, eerr
	}))
	if err != nil {
		return ProviderDone{}, err
	}
	return done, nil
}

// ErrNotFresh says that the provider did not show that the person proved who they are during the trip, which a link and a step-up ask for.
var ErrNotFresh = errors.New("access: the provider did not say that the person has just signed in")

// proveFresh refuses (ErrNotFresh) a proof that is older than the trip, or that says nothing of its age.
func (e tripEnd) proveFresh() error {
	if e.proof.At == nil || e.proof.At.Before(e.startedAt.Add(-idprovider.Leeway)) {
		return ErrNotFresh
	}
	return nil
}

// tripEnd is a trip with the provider's proof, tripResult what came of it: who acted, in which session, and the entries to record.
type tripEnd struct {
	takenTrip
	proof idprovider.Proof
	old   string
}

type tripResult struct {
	member, session uuid.UUID
	token           string
	entries         []entry.Entry
}

// sameConnection refuses a trip whose connection was turned off, removed or given another client while the provider was asked, and holds
// the connection until the transaction ends.
func sameConnection(ctx context.Context, tx tenancy.Tx, t takenTrip) error {
	row, err := memberdb.New(tx).ShareIdentityConnection(ctx, memberdb.ShareIdentityConnectionParams{OrgID: t.org, ID: t.connection})
	if err != nil && !tenancy.IsNoRows(err) {
		return err
	}
	if err != nil || row.State != connectionOn || row.Issuer != t.party.Issuer || row.ClientName != t.party.ClientID {
		return errRefused
	}
	return nil
}

// accountValue is what an account is found by: the connection, the issuer and the subject together, each apart from the next, so no
// account of one provider can stand for one of another.
func accountValue(t takenTrip, subject string) []byte {
	return []byte(t.connection.String() + "\x00" + t.party.Issuer + "\x00" + subject)
}

// accountOf finds the link of the account the provider proved. ok is false when there is none.
func (s *Service) accountOf(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e tripEnd) (memberdb.FindExternalIdentityRow, bool, error) {
	candidates, err := s.keys.BlindCandidates(ctx, tx, scope, s.cols.subjectIndex, accountValue(e.takenTrip, e.proof.Subject))
	if err != nil {
		return memberdb.FindExternalIdentityRow{}, false, err
	}
	row, err := memberdb.New(tx).FindExternalIdentity(ctx, memberdb.FindExternalIdentityParams{OrgID: e.org, ConnectionID: e.connection, SubjectBidx: candidates})
	if tenancy.IsNoRows(err) {
		return row, false, nil
	}
	return row, err == nil, err
}

// personOfLink is the person of a link, who may sign in: active, a member, and not recovered since the link was made.
func (*Service) personOfLink(ctx context.Context, tx tenancy.Tx, org uuid.UUID, link memberdb.FindExternalIdentityRow) (uuid.UUID, error) {
	q := accessdb.New(tx)
	person, err := q.GetMember(ctx, accessdb.GetMemberParams{OrganizationID: org, MemberID: link.MemberID})
	if tenancy.IsNoRows(err) {
		return uuid.Nil, errRefused
	}
	if err != nil {
		return uuid.Nil, err
	}
	// The person's lock puts this beside no recovery: a recovery that came first is seen here, and one that comes after ends the session
	// that starts here.
	if _, err = q.LockPerson(ctx, person); err != nil {
		return uuid.Nil, err
	}
	standing, err := q.GetPersonStanding(ctx, person)
	if err != nil {
		return uuid.Nil, err
	}
	if standing.State != "active" || standing.RecoveredAt != nil && !link.LinkedAt.After(*standing.RecoveredAt) {
		return uuid.Nil, errRefused
	}
	_, err = memberOf(ctx, tx, person, org)
	return person, err
}

// basis is what the session of a sign-in through a provider stands on: proved when the provider said, or long ago when it did not say,
// so nothing that needs a recent proof takes it for one.
func (s *Service) basis(e tripEnd) sessionBasis {
	now := s.clock.Now()
	b := sessionBasis{provedAt: now.Add(-unproven), provedBy: provedByProvider, expiresAt: now.Add(ProviderSessionLife), connection: &e.connection}
	if e.proof.At != nil {
		b.provedAt = *e.proof.At
	}
	return b
}

// signInByProvider starts a session of the member the account is linked to. An account linked to nobody is refused: it is never
// matched by an address or a name, and makes no member.
func (s *Service) signInByProvider(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e tripEnd) (tripResult, error) {
	link, ok, err := s.accountOf(ctx, tx, scope, e)
	if err != nil {
		return tripResult{}, err
	}
	if !ok {
		return tripResult{}, errRefused
	}
	person, err := s.personOfLink(ctx, tx, e.org, link)
	if err != nil {
		return tripResult{}, err
	}
	return s.startedByProvider(ctx, tx, e, person, link.MemberID, s.basis(e))
}

func (s *Service) startedByProvider(ctx context.Context, tx tenancy.Tx, e tripEnd, person, member uuid.UUID, b sessionBasis) (tripResult, error) {
	st, err := s.startPersonSessionOn(ctx, tx, person, e.org, member, b, e.old)
	if err != nil {
		return tripResult{}, err
	}
	signed := entry.Entry{Kind: KindIdentitySignedIn, Target: memberRef(member), Facts: map[string]any{"connection": e.connection, "session": st.session}}
	return tripResult{member: member, session: st.session, token: st.token, entries: append([]entry.Entry{signed}, st.entries...)}, nil
}

// liveMember is the member of the session a link or a step-up was started from, which must live still.
func (s *Service) liveMember(ctx context.Context, tx tenancy.Tx, e tripEnd) (accessdb.GetPersonSessionRow, error) {
	row, err := accessdb.New(tx).GetPersonSession(ctx, e.session)
	if tenancy.IsNoRows(err) {
		return row, errRefused
	}
	if err != nil {
		return row, err
	}
	now := s.clock.Now()
	if row.EndedAt != nil || row.PersonState != "active" || row.OrganizationID != e.org || !now.Before(row.ExpiresAt) || now.Sub(row.LastSeenAt) >= SessionIdle+seenEvery {
		return row, errRefused
	}
	_, err = memberOf(ctx, tx, row.PersonID, e.org)
	return row, err
}

// linkByProvider links the account to the member whose session started the trip, once the person has signed in at the provider for it.
func (s *Service) linkByProvider(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e tripEnd) (tripResult, error) {
	if err := e.proveFresh(); err != nil {
		return tripResult{}, err
	}
	row, err := s.liveMember(ctx, tx, e)
	if err != nil {
		return tripResult{}, err
	}
	// The session is read again under the person's lock: a recovery ends it and removes the links there are, so none may come after.
	if _, err = accessdb.New(tx).LockPerson(ctx, row.PersonID); err != nil {
		return tripResult{}, err
	}
	if row, err = s.liveMember(ctx, tx, e); err != nil {
		return tripResult{}, err
	}
	m := Member{Person: row.PersonID, Org: e.org}
	if row.ProvedBy != provedByPasskey {
		m.Provider = valueOf(row.ConnectionID)
	}
	if err = m.mayAddWayIn(ctx, tx); err != nil {
		return tripResult{}, err
	}
	linked, err := s.linkIn(ctx, tx, scope, e, row.MemberID)
	return tripResult{member: row.MemberID, session: row.ID, entries: []entry.Entry{linked}}, err
}

// linkIn stores the link of the account to the member, and returns the entry that records it. An account that is another member's, or a
// member with an account at the provider already, is ErrIdentityTaken.
func (s *Service) linkIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e tripEnd, member uuid.UUID) (entry.Entry, error) {
	if _, taken, err := s.accountOf(ctx, tx, scope, e); err != nil {
		return entry.Entry{}, err
	} else if taken {
		return entry.Entry{}, ErrIdentityTaken
	}
	id, err := uuid.NewV7()
	if err != nil {
		return entry.Entry{}, err
	}
	sealed, err := s.keys.Seal(ctx, tx, scope, s.cols.subject, id, []byte(e.proof.Subject))
	if err != nil {
		return entry.Entry{}, err
	}
	index, err := s.keys.Blind(ctx, tx, scope, s.cols.subjectIndex, accountValue(e.takenTrip, e.proof.Subject))
	if err != nil {
		return entry.Entry{}, err
	}
	err = memberdb.New(tx).InsertExternalIdentity(ctx, memberdb.InsertExternalIdentityParams{OrgID: e.org, ID: id, ConnectionID: e.connection, MemberID: member, SubjectSealed: sealed, SubjectBidx: index, LinkedAt: s.clock.Now()})
	if tenancy.IsDuplicate(err) {
		return entry.Entry{}, ErrIdentityTaken
	}
	return entry.Entry{Kind: KindIdentityLinked, Target: memberRef(member), Facts: map[string]any{"connection": e.connection, "link": id}}, err
}

// stepUpByProvider replaces the caller's session with one proved now, if the account is the caller's own and the provider says that the
// person proved who they are after the trip started. A provider that does not say when is refused: the passkey is the other way.
func (s *Service) stepUpByProvider(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e tripEnd) (tripResult, error) {
	row, err := s.liveMember(ctx, tx, e)
	if err != nil {
		return tripResult{}, err
	}
	link, ok, err := s.accountOf(ctx, tx, scope, e)
	if err != nil {
		return tripResult{}, err
	}
	if !ok || link.MemberID != row.MemberID {
		return tripResult{}, errRefused
	}
	person, err := s.personOfLink(ctx, tx, e.org, link)
	if err != nil {
		return tripResult{}, err
	}
	if err = e.proveFresh(); err != nil {
		return tripResult{}, err
	}
	if err = s.endPersonSession(ctx, tx, person, row.ID, endRotated); err != nil {
		return tripResult{}, err
	}
	b := s.basis(e)
	if row.ExpiresAt.Before(b.expiresAt) {
		b.expiresAt = row.ExpiresAt
	}
	e.old = ""
	out, err := s.startedByProvider(ctx, tx, e, person, row.MemberID, b)
	if err != nil {
		return tripResult{}, err
	}
	up := entry.Entry{Kind: KindMemberSteppedUp, Target: memberRef(row.MemberID), Facts: map[string]any{"session": out.session, "previous_session": row.ID}}
	out.entries = append([]entry.Entry{up}, out.entries...)
	return out, nil
}

// acceptByProvider uses the invitation and makes the person, the member with the invitation's role, the link of their account and their
// session, in one transaction. The person has no passkey yet.
func (s *Service) acceptByProvider(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, e tripEnd) (tripResult, error) {
	person, err := uuid.NewRandom()
	if err != nil {
		return tripResult{}, err
	}
	member, err := uuid.NewRandom()
	if err != nil {
		return tripResult{}, err
	}
	mq, q := memberdb.New(tx), accessdb.New(tx)
	inv, err := s.useInvitation(ctx, mq, personCeremonyRow{org: e.org, invitation: e.invitation}, member)
	if err != nil {
		return tripResult{}, err
	}
	handle, err := newSecret(handleBytes)
	if err != nil {
		return tripResult{}, err
	}
	sealed, err := s.seal(ctx, tx, s.cols.personHandle, person, handle)
	if err != nil {
		return tripResult{}, err
	}
	if err = q.InsertPerson(ctx, accessdb.InsertPersonParams{ID: person, HandleSealed: sealed}); err != nil {
		return tripResult{}, err
	}
	if err = mq.InsertMember(ctx, memberdb.InsertMemberParams{OrgID: e.org, ID: member, Role: inv.Role, Origin: inv.Purpose}); err != nil {
		return tripResult{}, err
	}
	if err = q.InsertMembership(ctx, accessdb.InsertMembershipParams{PersonID: person, OrganizationID: e.org, MemberID: member}); err != nil {
		return tripResult{}, err
	}
	linked, err := s.linkIn(ctx, tx, scope, e, member)
	if err != nil {
		return tripResult{}, err
	}
	out, err := s.startedByProvider(ctx, tx, e, person, member, s.basis(e))
	if err != nil {
		return tripResult{}, err
	}
	out.entries = append([]entry.Entry{
		{Kind: KindInvitationAccepted, Target: entry.Ref{Kind: "invitation", ID: e.invitation}, Facts: map[string]any{"invitation": e.invitation}},
		{Kind: KindMemberCreated, Target: memberRef(member), Facts: map[string]any{"role": inv.Role, "origin": inv.Purpose}}, linked,
	}, out.entries...)
	return out, nil
}
