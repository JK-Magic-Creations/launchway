package access

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/idprovider"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The kinds of the entries that providers and the accounts at them write in the Organization's ledger. They name the connection, the
// link and the member by their ids, never the account.
const (
	KindConnectionMade     entry.Kind = "access.identity_connection.created"
	KindConnectionReplaced entry.Kind = "access.identity_connection.credentials_replaced"
	KindConnectionOn       entry.Kind = "access.identity_connection.turned_on"
	KindConnectionOff      entry.Kind = "access.identity_connection.turned_off"
	KindConnectionGone     entry.Kind = "access.identity_connection.removed"
	KindIdentityLinked     entry.Kind = "access.member.identity_linked"
	KindIdentityUnlinked   entry.Kind = "access.member.identity_unlinked"
	KindTripsSwept         entry.Kind = "access.identity_trips.swept"
	KindIdentitySignedIn   entry.Kind = "access.member.identity_signed_in"
)

// The bounds on the providers of an Organization.
const (
	// MaxIdentityConnections is how many providers one Organization may connect.
	MaxIdentityConnections = 10
	maxConnectionName      = 60
	maxClientID            = 255
	maxClientSecret        = 1024
)

// The states of a connection.
const (
	connectionOff = "off"
	connectionOn  = "on"
)

// Errors of the providers.
var (
	// ErrLastWayIn: the change would leave a member, or the Organization's Owners, with no way to sign in.
	ErrLastWayIn = errors.New("access: the change would remove the last way to sign in")
	// ErrIdentityTaken: the account is linked to another member, or the member has another account at the provider.
	ErrIdentityTaken = errors.New("access: the account or the member is linked already")
	// ErrConnectionName: a connection of the Organization has the name.
	ErrConnectionName = errors.New("access: a connection has this name")
)

// ConnectionError is a connection that cannot be made or turned on, with the reason in words a person can act on.
type ConnectionError struct{ Reason string }

func (e *ConnectionError) Error() string { return "access: a provider cannot be used: " + e.Reason }

func badConnection(format string, args ...any) error {
	return &ConnectionError{Reason: fmt.Sprintf(format, args...)}
}

// IdentityConnection is a provider an Organization connected: never its client secret.
type IdentityConnection struct {
	ID        uuid.UUID
	Name      string
	Issuer    string
	ClientID  string
	Return    string
	On        bool
	CreatedAt time.Time
	CheckedAt *time.Time
}

// NewIdentityConnection is a provider to connect.
type NewIdentityConnection struct{ Name, Issuer, ClientID, ClientSecret string }

// returnAddress is the address the provider of a connection sends browsers back to, which it must be told exactly. It names the
// Organization and the connection: a provider can then never be made to answer in the place of another, of another Organization or of
// the same one.
func (s *Service) returnAddress(org, connection uuid.UUID) string {
	return s.rp.Origin + "/sign-in/return/" + org.String() + "/" + connection.String()
}

// ListIdentityConnections lists the providers of the Organization, oldest first.
func (s *Service) ListIdentityConnections(ctx context.Context, tx tenancy.Tx, org uuid.UUID) ([]IdentityConnection, error) {
	rows, err := memberdb.New(tx).ListIdentityConnections(ctx, org)
	if err != nil {
		return nil, err
	}
	out := make([]IdentityConnection, 0, len(rows))
	for _, r := range rows {
		out = append(out, IdentityConnection{ID: r.ID, Name: r.Name, Issuer: r.Issuer, ClientID: r.ClientName, Return: s.returnAddress(org, r.ID), On: r.State == connectionOn, CreatedAt: r.CreatedAt, CheckedAt: r.CheckedAt})
	}
	return out, nil
}

// plain says a text is 1 to limit characters, none of them a control character or a space at an end.
func plain(text string, limit int) bool {
	n := utf8.RuneCountInString(text)
	return utf8.ValidString(text) && n > 0 && n <= limit && strings.TrimSpace(text) == text && !strings.ContainsFunc(text, unicode.IsControl)
}

func checkCredentials(id, secret string) error {
	if !plain(id, maxClientID) {
		return badConnection("The client id is 1 to %d characters, as the provider shows it.", maxClientID)
	}
	if !plain(secret, maxClientSecret) || len(secret) > maxClientSecret {
		return badConnection("The client secret is 1 to %d characters, as the provider shows it.", maxClientSecret)
	}
	return nil
}

// AddIdentityConnection connects a provider to the Organization, made by the member who, turned off: nothing is asked of the provider
// before it is turned on.
func (s *Service) AddIdentityConnection(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, who uuid.UUID, in NewIdentityConnection) (IdentityConnection, error) {
	if !plain(in.Name, maxConnectionName) {
		return IdentityConnection{}, badConnection("Give the provider a name of 1 to %d characters: members see it on the sign-in page.", maxConnectionName)
	}
	if err := checkCredentials(in.ClientID, in.ClientSecret); err != nil {
		return IdentityConnection{}, err
	}
	if err := idprovider.CheckIssuer(in.Issuer); err != nil {
		return IdentityConnection{}, connectionProblem(err)
	}
	id, err := uuid.NewV7()
	if err != nil {
		return IdentityConnection{}, err
	}
	org, q := scope.Organization().ID(), memberdb.New(tx)
	// The Owners' lock puts two additions one after the other, so the count holds.
	if _, err = q.LockOwners(ctx, org); err != nil {
		return IdentityConnection{}, err
	}
	have, err := s.ListIdentityConnections(ctx, tx, org)
	if err != nil {
		return IdentityConnection{}, err
	}
	if len(have) >= MaxIdentityConnections {
		return IdentityConnection{}, badConnection("An Organization may connect at most %d providers: remove one first.", MaxIdentityConnections)
	}
	if slices.ContainsFunc(have, func(c IdentityConnection) bool { return c.Name == in.Name }) {
		return IdentityConnection{}, ErrConnectionName
	}
	sealed, err := s.keys.Seal(ctx, tx, scope, s.cols.clientSecret, id, []byte(in.ClientSecret))
	if err != nil {
		return IdentityConnection{}, err
	}
	out := IdentityConnection{ID: id, Name: in.Name, Issuer: in.Issuer, ClientID: in.ClientID, Return: s.returnAddress(org, id), CreatedAt: s.clock.Now().UTC()}
	if err = q.InsertIdentityConnection(ctx, memberdb.InsertIdentityConnectionParams{OrgID: org, ID: id, Name: in.Name, Issuer: in.Issuer, ClientName: in.ClientID, ClientSecretSealed: sealed, CreatedBy: who, CreatedAt: out.CreatedAt}); err != nil {
		return IdentityConnection{}, err
	}
	if s.jobs != nil {
		if err = s.jobs.Subscribe(ctx, tx, scope, SweepTripsKind); err != nil {
			return IdentityConnection{}, err
		}
	}
	return out, s.rec.Record(ctx, tx, scope, connectionEntry(KindConnectionMade, id, map[string]any{"issuer": in.Issuer}))
}

func connectionEntry(kind entry.Kind, id uuid.UUID, facts map[string]any) entry.Entry {
	facts["connection"] = id
	return entry.Entry{Kind: kind, Target: entry.Ref{Kind: "identity_connection", ID: id}, Facts: facts}
}

// ReplaceIdentityCredentials gives a connection another client id and secret: the way to change a secret that ends or was seen.
func (s *Service) ReplaceIdentityCredentials(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, clientID, secret string) error {
	if err := checkCredentials(clientID, secret); err != nil {
		return err
	}
	sealed, err := s.keys.Seal(ctx, tx, scope, s.cols.clientSecret, id, []byte(secret))
	if err != nil {
		return err
	}
	n, err := memberdb.New(tx).SetIdentityConnectionClient(ctx, memberdb.SetIdentityConnectionClientParams{OrgID: scope.Organization().ID(), ID: id, ClientName: clientID, ClientSecretSealed: sealed})
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	return s.rec.Record(ctx, tx, scope, connectionEntry(KindConnectionReplaced, id, map[string]any{}))
}

// connectionProblem gives a provider's problem as one a person can act on; any other error is returned as it is.
func connectionProblem(err error) error {
	var p *idprovider.Problem
	if errors.As(err, &p) {
		return &ConnectionError{Reason: p.Text}
	}
	return err
}

// lockConnection locks a connection for a change, after the Owners: every change that may take a way in away takes the Owners' lock
// first, so two at once see each other.
func (s *Service) lockConnection(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID) ([]uuid.UUID, IdentityConnection, error) {
	q := memberdb.New(tx)
	owners, err := q.LockOwners(ctx, org)
	if err != nil {
		return nil, IdentityConnection{}, err
	}
	row, err := q.LockIdentityConnection(ctx, memberdb.LockIdentityConnectionParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return nil, IdentityConnection{}, ErrNotFound
	}
	return owners, IdentityConnection{ID: row.ID, Name: row.Name, Issuer: row.Issuer, ClientID: row.ClientName, Return: s.returnAddress(org, row.ID), On: row.State == connectionOn, CreatedAt: row.CreatedAt, CheckedAt: row.CheckedAt}, err
}

// TurnOnIdentityConnection asks the provider for its document and keys, in no transaction, and turns the connection on if they are as
// they must be; otherwise it is a *ConnectionError that says what is wrong. Before the upgrade is finished it is refused (olderBuildsGone).
func (s *Service) TurnOnIdentityConnection(ctx context.Context, org uuid.UUID, c IdentityConnection, hold func(ctx context.Context, tx tenancy.Tx) error) (IdentityConnection, error) {
	if err := s.olderBuildsGone(ctx); err != nil {
		return IdentityConnection{}, err
	}
	if err := s.providers.Check(ctx, idprovider.Party{Organization: org, Connection: c.ID, Issuer: c.Issuer}); err != nil {
		return IdentityConnection{}, connectionProblem(err)
	}
	var out IdentityConnection
	err := s.inOrg(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		// The provider may have taken its time, so the caller is held here again.
		err := hold(ctx, tx)
		if err != nil {
			return ctx, nil, err
		}
		if _, out, err = s.lockConnection(ctx, tx, org, c.ID); err != nil {
			return ctx, nil, err
		}
		now := s.clock.Now().UTC()
		out.On, out.CheckedAt = true, &now
		err = memberdb.New(tx).SetIdentityConnectionState(ctx, memberdb.SetIdentityConnectionStateParams{OrgID: org, ID: c.ID, State: connectionOn, CheckedAt: &now})
		return ctx, []entry.Entry{connectionEntry(KindConnectionOn, c.ID, map[string]any{"issuer": out.Issuer})}, err
	})
	return out, err
}

// providersReady is the last removing migration of signing in through a provider.
const providersReady = "contract_validate_session_proof"

// olderBuildsGone refuses (*ConnectionError) until the removing migrations of signing in through a provider are recorded, which run once
// the servers of the older build have stopped. Such a server takes a provider's word for a passkey: a token made at it names no
// connection, and would outlive turning the connection off. A migration that is recorded stays so, so it is asked in no transaction.
func (s *Service) olderBuildsGone(ctx context.Context) error {
	gone, err := false, error(nil)
	if s.migrated != nil {
		gone, err = s.migrated(ctx, providersReady)
	}
	if err == nil && !gone {
		return badConnection("the upgrade of this installation is not finished: wait until every server of the older release has stopped and the operator has run the removing migrations, then turn it on again")
	}
	return err
}

// TurnOffIdentityConnection turns a connection off: nobody signs in through it, and every session that came through it and every token
// made on its word ends, on every server within two seconds. It is refused (ErrLastWayIn) when no Owner would have another way in. The links stay, for when it is
// turned on again.
func (s *Service) TurnOffIdentityConnection(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) error {
	org := scope.Organization().ID()
	owners, c, err := s.lockConnection(ctx, tx, org, id)
	if err != nil || !c.On {
		return err
	}
	facts, err := s.closeConnection(ctx, tx, org, id, owners)
	if err != nil {
		return err
	}
	return s.rec.Record(ctx, tx, scope, connectionEntry(KindConnectionOff, id, facts))
}

// closeConnection turns a connection off and ends its sessions and tokens, unless the Owners would have no way in without it, and says
// how many it ended as the facts of the entry.
func (s *Service) closeConnection(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID, owners []uuid.UUID) (map[string]any, error) {
	if err := memberdb.New(tx).SetIdentityConnectionState(ctx, memberdb.SetIdentityConnectionStateParams{OrgID: org, ID: id, State: connectionOff}); err != nil {
		return nil, err
	}
	if err := haveWayIn(ctx, tx, org, owners); err != nil {
		return nil, err
	}
	now := s.clock.Now()
	sessions, err := accessdb.New(tx).EndConnectionSessions(ctx, accessdb.EndConnectionSessionsParams{OrganizationID: org, ConnectionID: id, Now: now})
	if err != nil {
		return nil, err
	}
	tokens, err := tokendb.New(tx).EndConnectionAuths(ctx, tokendb.EndConnectionAuthsParams{OrgID: org, ConnectionID: id, Now: now})
	if err != nil {
		return nil, err
	}
	// The row of the Organization drops every session and token bound to it from the memory of each server; those that live on are read again.
	return map[string]any{"sessions_ended": sessions, "tokens_ended": tokens}, writeFeed(ctx, tx, accessdb.InsertPersonFeedRowParams{Kind: feedOrganization, OrganizationID: &org})
}

// RemoveIdentityConnection turns a connection off and removes it with every link made through it.
func (s *Service) RemoveIdentityConnection(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) error {
	org := scope.Organization().ID()
	owners, _, err := s.lockConnection(ctx, tx, org, id)
	if err != nil {
		return err
	}
	facts, err := s.closeConnection(ctx, tx, org, id, owners)
	if err != nil {
		return err
	}
	q := memberdb.New(tx)
	links, err := q.DeleteConnectionIdentities(ctx, memberdb.DeleteConnectionIdentitiesParams{OrgID: org, ConnectionID: id})
	if err != nil {
		return err
	}
	if _, err = q.DeleteIdentityConnection(ctx, memberdb.DeleteIdentityConnectionParams{OrgID: org, ID: id}); err != nil {
		return err
	}
	facts["links_removed"] = links
	return s.rec.Record(ctx, tx, scope, connectionEntry(KindConnectionGone, id, facts))
}

// holdLink holds the connection and the member's link to it until the end of the transaction, for a token made on its word: a removal of
// either that comes beside it waits and then ends the token. One that is off or gone is refused. The zero connection is a passkey's
// proof, which holds nothing.
func holdLink(ctx context.Context, tx tenancy.Tx, org, connection, member uuid.UUID) error {
	if connection == uuid.Nil {
		return nil
	}
	if err := holdConnection(ctx, tx, org, connection); err != nil {
		return err
	}
	_, err := memberdb.New(tx).ShareMemberIdentity(ctx, memberdb.ShareMemberIdentityParams{OrgID: org, ConnectionID: connection, MemberID: member})
	if tenancy.IsNoRows(err) {
		return errRefused
	}
	return err
}

// holdConnection holds a connection that is on until the end of the transaction, and refuses one that is not.
func holdConnection(ctx context.Context, tx tenancy.Tx, org, connection uuid.UUID) error {
	row, err := memberdb.New(tx).ShareIdentityConnection(ctx, memberdb.ShareIdentityConnectionParams{OrgID: org, ID: connection})
	if tenancy.IsNoRows(err) || err == nil && row.State != connectionOn {
		return errRefused
	}
	return err
}

// endLinkTokens ends every token the member made on the word of the connection, whoever holds it, and returns the entries to record.
func (s *Service) endLinkTokens(ctx context.Context, tx tenancy.Tx, org, connection, member uuid.UUID) ([]entry.Entry, error) {
	rows, err := tokendb.New(tx).EndMakerConnectionAuths(ctx, tokendb.EndMakerConnectionAuthsParams{OrgID: org, ConnectionID: connection, CreatedBy: member, Now: s.clock.Now()})
	if err != nil {
		return nil, err
	}
	out := make([]entry.Entry, 0, len(rows))
	for _, r := range rows {
		if err = writeTokenFeed(ctx, tx, accessdb.InsertAuthFeedRowParams{Kind: feedTokenEnded, OrganizationID: org, TokenID: &r.ID}); err != nil {
			return nil, err
		}
		s.cache.markTokenEnded(r.ID)
		out = append(out, revokedEntry(r.ID, TokenHolder{Kind: r.HolderKind, ID: r.HolderID}, RevokedConnection))
	}
	return out, nil
}

// haveWayIn refuses (ErrLastWayIn) when none of the members can sign in as the transaction stands: with a passkey, or through a
// connection that is on. An account linked before a recovery does not count, and need not be looked for: a recovery leaves a passkey,
// and the last passkey is never removed.
func haveWayIn(ctx context.Context, tx tenancy.Tx, org uuid.UUID, members []uuid.UUID) error {
	if len(members) == 0 {
		return nil
	}
	ok, err := accessdb.New(tx).AnyMemberHasOwnKey(ctx, accessdb.AnyMemberHasOwnKeyParams{OrganizationID: org, MemberIds: members})
	if err != nil || ok {
		return err
	}
	linked, err := memberdb.New(tx).ListLinkedMembers(ctx, memberdb.ListLinkedMembersParams{OrgID: org, MemberIds: members})
	if err != nil {
		return err
	}
	if len(linked) == 0 {
		return ErrLastWayIn
	}
	return nil
}

// LinkedIdentity is an account of a member at a provider: which provider and since when, never the account.
type LinkedIdentity struct {
	ID, Connection uuid.UUID
	Name, Issuer   string
	On             bool
	LinkedAt       time.Time
}

// MemberIdentities lists the accounts the caller signs in with.
func (s *Service) MemberIdentities(ctx context.Context, m Member) ([]LinkedIdentity, error) {
	var out []LinkedIdentity
	err := s.inOrg(ctx, m.Org, true, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		rows, err := memberdb.New(tx).ListMemberIdentities(ctx, memberdb.ListMemberIdentitiesParams{OrgID: m.Org, MemberID: m.Member})
		out = make([]LinkedIdentity, 0, len(rows))
		for _, r := range rows {
			out = append(out, LinkedIdentity{ID: r.ID, Connection: r.ConnectionID, Name: r.Name, Issuer: r.Issuer, On: r.State == connectionOn, LinkedAt: r.LinkedAt})
		}
		return ctx, nil, err
	})
	return out, err
}

// UnlinkIdentity removes an account of the caller and ends the caller's sessions that came through it, which may include the one the
// call came with, and the tokens the caller made on its word. It is refused (ErrLastWayIn) when the caller would have no other way in.
func (s *Service) UnlinkIdentity(ctx context.Context, m Member, id uuid.UUID) error {
	return s.inOrg(ctx, m.Org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		q := memberdb.New(tx)
		if err := holdSelf(ctx, tx, m, true); err != nil {
			return ctx, nil, err
		}
		if _, err := accessdb.New(tx).LockPerson(ctx, m.Person); err != nil {
			return ctx, nil, err
		}
		connection, err := q.DeleteMemberIdentity(ctx, memberdb.DeleteMemberIdentityParams{OrgID: m.Org, ID: id, MemberID: m.Member})
		if tenancy.IsNoRows(err) {
			return ctx, nil, ErrNotFound
		}
		if err != nil {
			return ctx, nil, err
		}
		if err = haveWayIn(ctx, tx, m.Org, []uuid.UUID{m.Member}); err != nil {
			return ctx, nil, err
		}
		ended, err := accessdb.New(tx).EndPersonConnectionSessions(ctx, accessdb.EndPersonConnectionSessionsParams{OrganizationID: m.Org, ConnectionID: connection, PersonID: m.Person, Now: s.clock.Now()})
		if err != nil {
			return ctx, nil, err
		}
		entries := []entry.Entry{{Kind: KindIdentityUnlinked, Target: memberRef(m.Member), Facts: map[string]any{"connection": connection, "link": id}}}
		for _, session := range ended {
			if err = writeFeed(ctx, tx, accessdb.InsertPersonFeedRowParams{Kind: feedPersonSession, SessionID: &session}); err != nil {
				return ctx, nil, err
			}
			s.cache.dropSession(session)
			entries = append(entries, entry.Entry{Kind: KindMemberSessionEnded, Target: memberRef(m.Member), Facts: map[string]any{"session": session, "reason": endRevoked}})
		}
		tokens, err := s.endLinkTokens(ctx, tx, m.Org, connection, m.Member)
		return ctx, append(entries, tokens...), err
	})
}

// recoverIdentities is a recovery's share: every account linked to the person before now signs in no more, in any Organization, and
// those of this one are removed with the tokens made on their word.
func (s *Service) recoverIdentities(ctx context.Context, tx tenancy.Tx, org, person, member uuid.UUID) ([]entry.Entry, error) {
	if err := accessdb.New(tx).MarkPersonRecovered(ctx, accessdb.MarkPersonRecoveredParams{ID: person, Now: s.clock.Now()}); err != nil {
		return nil, err
	}
	rows, err := memberdb.New(tx).DeleteMemberIdentities(ctx, memberdb.DeleteMemberIdentitiesParams{OrgID: org, MemberID: member})
	if err != nil {
		return nil, err
	}
	var out []entry.Entry
	for _, r := range rows {
		tokens, terr := s.endLinkTokens(ctx, tx, org, r.ConnectionID, member)
		if terr != nil {
			return nil, terr
		}
		out = append(append(out, entry.Entry{Kind: KindIdentityUnlinked, Target: memberRef(member), Facts: map[string]any{"connection": r.ConnectionID, "link": r.ID}}), tokens...)
	}
	return out, nil
}

// basisOfStepUp is what the session after a step-up with a passkey stands on. One that came through a provider keeps its connection and
// its end: it goes when the connection is turned off, and never outlives what the provider's word was good for. The connection is held, so
// one that is turned off beside the step-up ends the new session too, and one that is off gives none.
func (s *Service) basisOfStepUp(ctx context.Context, tx tenancy.Tx, org, session uuid.UUID) (sessionBasis, error) {
	now := s.clock.Now()
	row, err := accessdb.New(tx).GetPersonSession(ctx, session)
	if tenancy.IsNoRows(err) {
		return sessionBasis{}, errRefused
	}
	if err != nil {
		return sessionBasis{}, err
	}
	b := sessionBasis{provedAt: now, provedBy: provedByPasskey, expiresAt: now.Add(SessionLife)}
	if row.ConnectionID == nil {
		return b, nil
	}
	b.expiresAt, b.connection = row.ExpiresAt, row.ConnectionID
	return b, holdConnection(ctx, tx, org, *row.ConnectionID)
}

// identitySpecs are the kinds of the providers in an Organization's ledger.
func identitySpecs() []entry.Spec {
	connection := entry.Field{Name: "connection", Type: entry.FieldUUID}
	issuer := entry.Field{Name: "issuer", Type: entry.FieldString, Max: idprovider.MaxIssuer}
	ended, tokens := entry.Field{Name: "sessions_ended", Type: entry.FieldInt}, entry.Field{Name: "tokens_ended", Type: entry.FieldInt}
	id := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldUUID} }
	return []entry.Spec{
		{Kind: KindConnectionMade, Explain: "An OpenID Connect provider was connected to the Organization, turned off; never its client secret.", Fields: []entry.Field{connection, issuer}},
		{Kind: KindConnectionReplaced, Explain: "The client id and secret of a connected provider were replaced; never what they are.", Fields: []entry.Field{connection}},
		{Kind: KindConnectionOn, Explain: "A connected provider answered as it must and was turned on: members may sign in through it.", Fields: []entry.Field{connection, issuer}},
		{Kind: KindConnectionOff, Explain: "A connected provider was turned off, and the sessions that came through it and the tokens made on its word ended.", Fields: []entry.Field{connection, ended, tokens}},
		{Kind: KindConnectionGone, Explain: "A connected provider was removed, with every link of a member's account made through it, its sessions and its tokens.", Fields: []entry.Field{connection, ended, tokens, {Name: "links_removed", Type: entry.FieldInt}}},
		{Kind: KindIdentityLinked, Explain: "A member linked their account at a connected provider, which signs them in from then on; never which account.", Fields: []entry.Field{connection, id("link")}},
		{Kind: KindTripsSwept, Explain: "Trips to identity providers that ended or expired long ago were removed.", Fields: []entry.Field{{Name: "trips", Type: entry.FieldInt}}},
		{Kind: KindIdentityUnlinked, Explain: "A member removed the link to their account at a connected provider.", Fields: []entry.Field{connection, id("link")}},
		{Kind: KindIdentitySignedIn, Explain: "A member signed in, or proved who they are again, through a connected provider.", Fields: []entry.Field{connection, id("session")}},
	}
}
