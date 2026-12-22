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
	On        bool
	CreatedAt time.Time
	CheckedAt *time.Time
}

// NewIdentityConnection is a provider to connect.
type NewIdentityConnection struct{ Name, Issuer, ClientID, ClientSecret string }

// ReturnAddress is the address the providers of the Organization send browsers back to, which each must be told exactly. It names the
// Organization: a provider that one Organization connected can then never be made to answer in the place of another's.
func (s *Service) ReturnAddress(org uuid.UUID) string {
	return s.rp.Origin + "/sign-in/return/" + org.String()
}

// ListIdentityConnections lists the providers of the Organization, oldest first.
func ListIdentityConnections(ctx context.Context, tx tenancy.Tx, org uuid.UUID) ([]IdentityConnection, error) {
	rows, err := memberdb.New(tx).ListIdentityConnections(ctx, org)
	if err != nil {
		return nil, err
	}
	out := make([]IdentityConnection, 0, len(rows))
	for _, r := range rows {
		out = append(out, IdentityConnection{ID: r.ID, Name: r.Name, Issuer: r.Issuer, ClientID: r.ClientName, On: r.State == connectionOn, CreatedAt: r.CreatedAt, CheckedAt: r.CheckedAt})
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
	have, err := ListIdentityConnections(ctx, tx, org)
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
	out := IdentityConnection{ID: id, Name: in.Name, Issuer: in.Issuer, ClientID: in.ClientID, CreatedAt: s.clock.Now().UTC()}
	if err = q.InsertIdentityConnection(ctx, memberdb.InsertIdentityConnectionParams{OrgID: org, ID: id, Name: in.Name, Issuer: in.Issuer, ClientName: in.ClientID, ClientSecretSealed: sealed, CreatedBy: who, CreatedAt: out.CreatedAt}); err != nil {
		return IdentityConnection{}, err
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
	n, err := memberdb.New(tx).SetIdentityConnectionCredentials(ctx, memberdb.SetIdentityConnectionCredentialsParams{OrgID: scope.Organization().ID(), ID: id, ClientName: clientID, ClientSecretSealed: sealed})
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
func lockConnection(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID) ([]uuid.UUID, IdentityConnection, error) {
	q := memberdb.New(tx)
	owners, err := q.LockOwners(ctx, org)
	if err != nil {
		return nil, IdentityConnection{}, err
	}
	row, err := q.LockIdentityConnection(ctx, memberdb.LockIdentityConnectionParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return nil, IdentityConnection{}, ErrNotFound
	}
	return owners, IdentityConnection{ID: row.ID, Name: row.Name, Issuer: row.Issuer, ClientID: row.ClientName, On: row.State == connectionOn, CreatedAt: row.CreatedAt, CheckedAt: row.CheckedAt}, err
}

// TurnOnIdentityConnection asks the provider for its document and keys, in no transaction, and turns the connection on if they are as
// they must be; otherwise it is a *ConnectionError that says what is wrong.
func (s *Service) TurnOnIdentityConnection(ctx context.Context, org uuid.UUID, c IdentityConnection) (IdentityConnection, error) {
	if err := s.providers.Check(ctx, c.Issuer); err != nil {
		return IdentityConnection{}, connectionProblem(err)
	}
	var out IdentityConnection
	err := s.inOrg(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		var err error
		if _, out, err = lockConnection(ctx, tx, org, c.ID); err != nil {
			return ctx, nil, err
		}
		now := s.clock.Now().UTC()
		out.On, out.CheckedAt = true, &now
		err = memberdb.New(tx).SetIdentityConnectionState(ctx, memberdb.SetIdentityConnectionStateParams{OrgID: org, ID: c.ID, State: connectionOn, CheckedAt: &now})
		return ctx, []entry.Entry{connectionEntry(KindConnectionOn, c.ID, map[string]any{"issuer": out.Issuer})}, err
	})
	return out, err
}

// TurnOffIdentityConnection turns a connection off: nobody signs in through it, and every session that came through it ends, on every
// server within two seconds. It is refused (ErrLastWayIn) when no Owner would have another way in. The links stay, for when it is
// turned on again.
func (s *Service) TurnOffIdentityConnection(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) error {
	org := scope.Organization().ID()
	owners, c, err := lockConnection(ctx, tx, org, id)
	if err != nil || !c.On {
		return err
	}
	ended, err := s.closeConnection(ctx, tx, org, id, owners)
	if err != nil {
		return err
	}
	return s.rec.Record(ctx, tx, scope, connectionEntry(KindConnectionOff, id, map[string]any{"sessions_ended": ended}))
}

// closeConnection turns a connection off and ends its sessions, unless the Owners would have no way in without it.
func (s *Service) closeConnection(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID, owners []uuid.UUID) (int64, error) {
	if err := memberdb.New(tx).SetIdentityConnectionState(ctx, memberdb.SetIdentityConnectionStateParams{OrgID: org, ID: id, State: connectionOff}); err != nil {
		return 0, err
	}
	if err := haveWayIn(ctx, tx, org, owners); err != nil {
		return 0, err
	}
	ended, err := accessdb.New(tx).EndConnectionSessions(ctx, accessdb.EndConnectionSessionsParams{OrganizationID: org, ConnectionID: id, Now: s.clock.Now()})
	if err != nil {
		return 0, err
	}
	// The row of the Organization drops every session bound to it from the memory of each server; those that live on are read again.
	return ended, writeFeed(ctx, tx, accessdb.InsertPersonFeedRowParams{Kind: feedOrganization, OrganizationID: &org})
}

// RemoveIdentityConnection turns a connection off and removes it with every link made through it.
func (s *Service) RemoveIdentityConnection(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) error {
	org := scope.Organization().ID()
	owners, _, err := lockConnection(ctx, tx, org, id)
	if err != nil {
		return err
	}
	ended, err := s.closeConnection(ctx, tx, org, id, owners)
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
	return s.rec.Record(ctx, tx, scope, connectionEntry(KindConnectionGone, id, map[string]any{"sessions_ended": ended, "links_removed": links}))
}

// haveWayIn refuses (ErrLastWayIn) when none of the members can sign in as the transaction stands: with a passkey, or through a
// connection that is on. An account linked before a recovery does not count, and need not be looked for: a recovery leaves a passkey,
// and the last passkey is never removed.
func haveWayIn(ctx context.Context, tx tenancy.Tx, org uuid.UUID, members []uuid.UUID) error {
	if len(members) == 0 {
		return nil
	}
	ok, err := accessdb.New(tx).AnyMemberHasPasskey(ctx, accessdb.AnyMemberHasPasskeyParams{OrganizationID: org, MemberIds: members})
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
// call came with. It is refused (ErrLastWayIn) when the caller would have no other way in.
func (s *Service) UnlinkIdentity(ctx context.Context, m Member, id uuid.UUID) error {
	return s.inOrg(ctx, m.Org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		q := memberdb.New(tx)
		if _, err := q.LockOwners(ctx, m.Org); err != nil {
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
		return ctx, entries, nil
	})
}

// recoverIdentities is a recovery's share: every account linked to the person before now signs in no more, in any Organization, and
// those of this one are removed.
func (s *Service) recoverIdentities(ctx context.Context, tx tenancy.Tx, org, person, member uuid.UUID) ([]entry.Entry, error) {
	if err := accessdb.New(tx).MarkPersonRecovered(ctx, accessdb.MarkPersonRecoveredParams{ID: person, Now: s.clock.Now()}); err != nil {
		return nil, err
	}
	rows, err := memberdb.New(tx).DeleteMemberIdentities(ctx, memberdb.DeleteMemberIdentitiesParams{OrgID: org, MemberID: member})
	var out []entry.Entry
	for _, r := range rows {
		out = append(out, entry.Entry{Kind: KindIdentityUnlinked, Target: memberRef(member), Facts: map[string]any{"connection": r.ConnectionID, "link": r.ID}})
	}
	return out, err
}

// basisOfStepUp is what the session after a step-up with a passkey stands on. One that came through a provider keeps its connection and
// its end: it goes when the connection is turned off, and never outlives what the provider's word was good for.
func (s *Service) basisOfStepUp(ctx context.Context, tx tenancy.Tx, session uuid.UUID) (sessionBasis, error) {
	now := s.clock.Now()
	row, err := accessdb.New(tx).GetPersonSession(ctx, session)
	if tenancy.IsNoRows(err) {
		return sessionBasis{}, errRefused
	}
	b := sessionBasis{provedAt: now, expiresAt: now.Add(SessionLife)}
	if err == nil && row.ConnectionID != nil {
		b.expiresAt, b.connection = row.ExpiresAt, row.ConnectionID
	}
	return b, err
}

// identitySpecs are the kinds of the providers in an Organization's ledger.
func identitySpecs() []entry.Spec {
	connection := entry.Field{Name: "connection", Type: entry.FieldUUID}
	issuer := entry.Field{Name: "issuer", Type: entry.FieldString, Max: idprovider.MaxIssuer}
	ended := entry.Field{Name: "sessions_ended", Type: entry.FieldInt}
	id := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldUUID} }
	return []entry.Spec{
		{Kind: KindConnectionMade, Explain: "An OpenID Connect provider was connected to the Organization, turned off; never its client secret.", Fields: []entry.Field{connection, issuer}},
		{Kind: KindConnectionReplaced, Explain: "The client id and secret of a connected provider were replaced; never what they are.", Fields: []entry.Field{connection}},
		{Kind: KindConnectionOn, Explain: "A connected provider answered as it must and was turned on: members may sign in through it.", Fields: []entry.Field{connection, issuer}},
		{Kind: KindConnectionOff, Explain: "A connected provider was turned off, and the sessions that came through it ended.", Fields: []entry.Field{connection, ended}},
		{Kind: KindConnectionGone, Explain: "A connected provider was removed, with every link of a member's account made through it.", Fields: []entry.Field{connection, ended, {Name: "links_removed", Type: entry.FieldInt}}},
		{Kind: KindIdentityLinked, Explain: "A member linked their account at a connected provider, which signs them in from then on; never which account.", Fields: []entry.Field{connection, id("link")}},
		{Kind: KindIdentityUnlinked, Explain: "A member removed the link to their account at a connected provider.", Fields: []entry.Field{connection, id("link")}},
		{Kind: KindIdentitySignedIn, Explain: "A member signed in, or proved who they are again, through a connected provider.", Fields: []entry.Field{connection, id("session")}},
	}
}
