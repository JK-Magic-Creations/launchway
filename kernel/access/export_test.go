package access

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/roledb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/stationdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
)

// BranchHoldersBy is BranchHolders with pages of the size given.
func BranchHoldersBy(ctx context.Context, tx tenancy.Tx, org uuid.UUID, now time.Time, page int32) ([]BranchHolder, error) {
	return branchHolders(ctx, tx, org, now, page)
}

// HoldReads takes every place to read sessions from the database, as a flood of requests would, and returns their release.
func (s *Service) HoldReads() func() { return holdPlaces(s.fallback) }

// AddOperatorUnrecorded tries to add an operator in a transaction that records nothing, as a change that bypassed the trail would.
func (s *Service) AddOperatorUnrecorded(ctx context.Context) error {
	return s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		id := uuid.New()
		handle, err := s.seal(ctx, tx, s.cols.handle, id, make([]byte, handleBytes))
		if err != nil {
			return err
		}
		return accessdb.New(tx).InsertOperator(ctx, accessdb.InsertOperatorParams{ID: id, Origin: purposeFirst, HandleSealed: handle})
	})
}

// HoldWrite runs fn in a transaction of the directory's door and then waits, not committed, until the returned commit is
// called: a writer whose commit becomes visible long after it began, or one that holds its locks while another waits. It returns
// once fn has run.
func (s *Service) HoldWrite(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error)) (commit func() error) {
	ran, hold, result := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() {
		var once sync.Once
		done := func() { once.Do(func() { close(ran) }) }
		defer done()
		result <- s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
			entries, err := fn(ctx, tx)
			done()
			if err != nil {
				return nil, err
			}
			<-hold
			return entries, nil
		})
	}()
	<-ran
	var once sync.Once
	var err error
	return func() error {
		once.Do(func() {
			close(hold)
			err = <-result
		})
		return err
	}
}

// EndSessionHeld ends a session in a transaction held open by HoldWrite.
func (s *Service) EndSessionHeld(ctx context.Context, operator, session uuid.UUID) (commit func() error) {
	return s.HoldWrite(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		if err := s.endOne(ctx, tx, operator, session, endRevoked); err != nil {
			return nil, err
		}
		return []directory.Entry{{Kind: KindSessionRevoked, Operator: operator, Facts: map[string]any{"session": session.String()}}}, nil
	})
}

// LockSessionForTest takes a person's session as what ends it does, and ends it when asked.
func (s *Service) LockSessionForTest(ctx context.Context, tx tenancy.Tx, person, session uuid.UUID) error {
	return s.endPersonSession(ctx, tx, person, session, endRevoked)
}

// EndAllForTest ends every session of a person, as a recovery does.
func (s *Service) EndAllForTest(ctx context.Context, tx tenancy.Tx, person uuid.UUID) error {
	if _, err := accessdb.New(tx).LockPerson(ctx, person); err != nil {
		return err
	}
	_, err := s.endPersonSessions(ctx, tx, person, endRecovery)
	return err
}

// LockConnectionForTest takes a connection as turning it off does first.
func LockConnectionForTest(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID) error {
	_, err := memberdb.New(tx).LockIdentityConnection(ctx, memberdb.LockIdentityConnectionParams{OrgID: org, ID: id})
	return err
}

// LockPersonForTest takes a person as a recovery does first.
func LockPersonForTest(ctx context.Context, tx tenancy.Tx, person uuid.UUID) error {
	_, err := accessdb.New(tx).LockPerson(ctx, person)
	return err
}

// UntieForTest takes the membership of a member as a removal does once it has ended their links.
func UntieForTest(ctx context.Context, tx tenancy.Tx, org, member uuid.UUID) error {
	_, err := accessdb.New(tx).DeleteMembership(ctx, accessdb.DeleteMembershipParams{OrganizationID: org, MemberID: member})
	return err
}

// SweepForTest removes the old rows, as the server's loop does.
func (s *Service) SweepForTest(ctx context.Context) error { return s.sweepRows(ctx) }

// OperatorHeld holds an operator's row in a transaction held open by HoldWrite, and changes nothing of theirs.
func (s *Service) OperatorHeld(ctx context.Context, operator uuid.UUID) (commit func() error) {
	return s.HoldWrite(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		_, err := accessdb.New(tx).LockOperator(ctx, operator)
		return []directory.Entry{{Kind: KindSessionRevoked, Operator: operator, Facts: map[string]any{"session": operator.String()}}}, err
	})
}

// ChangeByOperatorHeld makes a change as the operator of the context, in a transaction held open.
func (s *Service) ChangeByOperatorHeld(ctx context.Context, operator uuid.UUID) (commit func() error) {
	return s.HoldWrite(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		return []directory.Entry{{Kind: KindSessionRevoked, Operator: operator, Facts: map[string]any{"session": operator.String()}}}, s.holdOperator(ctx, tx)
	})
}

// RemovePasskeyHeld removes a passkey in a transaction held open by HoldWrite.
func (s *Service) RemovePasskeyHeld(ctx context.Context, operator, passkey uuid.UUID) (commit func() error) {
	return s.HoldWrite(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		return removePasskey(ctx, tx, operator, passkey)
	})
}

// AddPasskeyHeld registers a passkey for the operator, from a registration of the challenge, in a transaction held open by
// HoldWrite.
func (s *Service) AddPasskeyHeld(ctx context.Context, operator uuid.UUID, challenge []byte, reg RegistrationJSON) (commit func() error) {
	return s.HoldWrite(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		cred, err := s.verifyRegistration(challenge, reg)
		if err != nil {
			return nil, err
		}
		_, added, err := addPasskey(ctx, tx, operator, cred)
		if err != nil {
			return nil, err
		}
		return []directory.Entry{added}, nil
	})
}

// EndSessionUnfed ends a session and writes no row of the feed, as a writer that bypassed the identity part would.
func (s *Service) EndSessionUnfed(ctx context.Context, operator, session uuid.UUID) error {
	return s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := accessdb.New(tx).EndSession(ctx, accessdb.EndSessionParams{ID: session, OperatorID: operator, Now: s.clock.Now(), Reason: endRevoked})
		return err
	})
}

// ErrRefused is the refusal of a ceremony's step.
var ErrRefused = errRefused

// AssertFor verifies an assertion of the challenge as a step-up of the operator of would, and records the use.
func (s *Service) AssertFor(ctx context.Context, challenge []byte, a AssertionJSON, of uuid.UUID) error {
	return s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		_, used, err := s.assert(ctx, tx, challenge, a, of)
		if err != nil {
			return nil, err
		}
		return []directory.Entry{used}, nil
	})
}

// ParseCode reads a typed code as a person typed it: the id and the secret together.
func ParseCode(text string) ([]byte, bool) {
	id, secret, ok := parseTypedCode(text)
	return append(id[:], secret...), ok
}

// NewTokenText is the text of a session cookie that names no session.
func NewTokenText(t *testing.T) string {
	t.Helper()
	_, _, text, err := newToken()
	if err != nil {
		t.Fatal(err)
	}
	return text
}

// SignInHeld signs in with an assertion of the challenge, as FinishSignIn does after its ceremony, in a transaction held open by
// HoldWrite: a sign-in in flight. token is the session's cookie once commit has returned.
func (s *Service) SignInHeld(ctx context.Context, challenge []byte, a AssertionJSON) (commit func() error, token func() string) {
	var out string
	commit = s.HoldWrite(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		operator, used, err := s.assert(ctx, tx, challenge, a, uuid.Nil)
		if err != nil {
			return nil, err
		}
		st, err := s.startSession(ctx, tx, operator, s.clock.Now(), "")
		if err != nil {
			return nil, err
		}
		out = st.token
		return append([]directory.Entry{used}, st.entries...), nil
	})
	return commit, func() string { return out }
}

// AddMemberForTest makes a person with no passkey, a member of the Organization with the role and a session of it, recorded, and
// returns the session's token: the second member a test needs while only a first Owner can be invited.
func (s *Service) AddMemberForTest(ctx context.Context, org uuid.UUID, role string) (string, error) {
	person, member := uuid.New(), uuid.New()
	var token string
	err := s.inOrg(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		handle, err := s.seal(ctx, tx, s.cols.personHandle, person, make([]byte, handleBytes))
		if err != nil {
			return ctx, nil, err
		}
		q, mq := accessdb.New(tx), memberdb.New(tx)
		if err = q.InsertPerson(ctx, accessdb.InsertPersonParams{ID: person, HandleSealed: handle}); err != nil {
			return ctx, nil, err
		}
		if err = mq.InsertMember(ctx, memberdb.InsertMemberParams{OrgID: org, ID: member, Role: role, Origin: purposeFirstOwner}); err != nil {
			return ctx, nil, err
		}
		if err = q.InsertMembership(ctx, accessdb.InsertMembershipParams{PersonID: person, OrganizationID: org, MemberID: member}); err != nil {
			return ctx, nil, err
		}
		st, err := s.startPersonSession(ctx, tx, person, org, member, s.clock.Now(), "")
		if err != nil {
			return ctx, nil, err
		}
		token = st.token
		return asMember(ctx, member, st.session), append([]entry.Entry{{Kind: KindMemberCreated, Target: memberRef(member), Facts: map[string]any{"role": role, "origin": purposeFirstOwner}}}, st.entries...), nil
	})
	return token, err
}

// LiveSessionsOf counts the sessions bound to the Organization that have not ended.
func (s *Service) LiveSessionsOf(ctx context.Context, org uuid.UUID) int64 {
	var n int64
	if err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) (err error) {
		n, err = accessdb.New(tx).CountOrganizationSessions(ctx, org)
		return err
	}); err != nil {
		return -1
	}
	return n
}

// MembershipsOf counts the memberships of the Organization.
func (s *Service) MembershipsOf(ctx context.Context, org uuid.UUID) int64 {
	var n int64
	if err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) (err error) {
		n, err = accessdb.New(tx).CountOrganizationMemberships(ctx, org)
		return err
	}); err != nil {
		return -1
	}
	return n
}

// PersonOf is the person the member of the Organization is.
func (s *Service) PersonOf(ctx context.Context, org, member uuid.UUID) (uuid.UUID, error) {
	var person uuid.UUID
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) (err error) {
		person, err = accessdb.New(tx).GetMember(ctx, accessdb.GetMemberParams{OrganizationID: org, MemberID: member})
		return err
	})
	return person, err
}

// PersonExists says whether the person is still kept.
func (s *Service) PersonExists(ctx context.Context, person uuid.UUID) (bool, error) {
	found := true
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := accessdb.New(tx).LockPerson(ctx, person)
		if tenancy.IsNoRows(err) {
			found = false
			return nil
		}
		return err
	})
	return found, err
}

// JoinForTest makes the person also a member of the Organization to, with the role, recorded, and returns the member it is
// there: a person in two Organizations, while only first Owners can be invited.
func (s *Service) JoinForTest(ctx context.Context, person, to uuid.UUID, role string) (uuid.UUID, error) {
	member := uuid.New()
	err := s.inOrg(ctx, to, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		if err := memberdb.New(tx).InsertMember(ctx, memberdb.InsertMemberParams{OrgID: to, ID: member, Role: role, Origin: purposeFirstOwner}); err != nil {
			return ctx, nil, err
		}
		if err := accessdb.New(tx).InsertMembership(ctx, accessdb.InsertMembershipParams{PersonID: person, OrganizationID: to, MemberID: member}); err != nil {
			return ctx, nil, err
		}
		return asMember(ctx, member, uuid.Nil), []entry.Entry{{Kind: KindMemberCreated, Target: memberRef(member), Facts: map[string]any{"role": role, "origin": purposeFirstOwner}}}, nil
	})
	return member, err
}

// QueueOnlyForTest commits a notice for the Organization's ledger and delivers nothing, as a server that stopped right after the
// commit of a change would.
func (s *Service) QueueOnlyForTest(ctx context.Context, n Notice) error {
	return s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error { return s.Notify(ctx, tx, n) })
}

// WrongSecretFor is the text of a person's recovery code with the id of code and another secret: a wrong try of that code.
func WrongSecretFor(code string) string {
	id, _, ok := parseTypedCode(code)
	if !ok {
		return ""
	}
	return typedCodeText(id, make([]byte, codeBytes))
}

// SessionIDForTest is the id of the session a cookie carries.
func SessionIDForTest(cookie string) uuid.UUID {
	id, _, _ := parseToken(cookie)
	return id
}

// WrongInvitationSecret is the text of the same invitation with another secret: a wrong try of it.
func WrongInvitationSecret(text string) string {
	org, id, _, ok := parseInvitation(text)
	if !ok {
		return ""
	}
	return invitationText(org, id, make([]byte, secretBytes))
}

// AuthenticateStation is the Authenticator's judgement of a Station's signed request, for the tests of the Stations' identity
// before a route of the contract accepts a Station's credential.
func (s *Service) AuthenticateStation(ctx context.Context, r *http.Request) (api.Principal, error) {
	p, err := s.authenticateStation(ctx, r)
	if err != nil {
		return api.Principal{}, err
	}
	if err = s.CheckStationBody(ctx, r, p, nil); err != nil {
		return api.Principal{}, err
	}
	return p, nil
}

// AuthorizeStation is the Authorizer's rule for a Station.
func AuthorizeStation(p api.Principal, req api.AuthzRequest) error { return authorizeStation(p, req) }

// PurgeClaimsForTest removes, as the sweep does, the claims of Stations the database remembers that ended before now, up to a batch,
// and returns how many it removed.
func (s *Service) PurgeClaimsForTest(ctx context.Context, org uuid.UUID, now time.Time, batch int32) (int64, error) {
	var n int64
	err := s.door.Org(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) error {
		var perr error
		n, perr = stationdb.New(tx).PurgeClaimAssertions(ctx, stationdb.PurgeClaimAssertionsParams{OrgID: org, Now: now, Batch: batch})
		return perr
	})
	return n, err
}

// ClaimInForTest, RenewInForTest and HoldStationForTest run what the operations of a Station do in a transaction the test holds
// open, for the tests of how a revocation and those operations serialize.
func (s *Service) ClaimInForTest(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, p api.Principal, want int) ([]stations.Claim, error) {
	return s.claimIn(ctx, tx, scope, p, uuid.Nil, want)
}

func (s *Service) RenewInForTest(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, p api.Principal, item uuid.UUID, fence int64) (stations.Renewal, error) {
	return s.renewIn(ctx, tx, scope, p, item, fence)
}

func (s *Service) HoldStationForTest(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, p api.Principal) error {
	return s.holdStation(ctx, tx, scope, p)
}

// BeforeAdmissionForTest makes the service call fn, with the stage, in the gaps between the verification of an assertion and its
// admission, in which time passes: "verified", and "recording" just before the record is made in the database.
func (s *Service) BeforeAdmissionForTest(fn func(stage string)) { s.beforeAdmission = fn }

// HandOnLost is the handler of the hand-off of lost station items; LostPayload is the payload it queues, and LostPayloadVersion its version.
var HandOnLost = stations.HandOnLost

type LostPayload = stations.LostPayload

const LostPayloadVersion = stations.LostPayloadVersion

// ErrTokenRefused is the refusal of a token's text, secret, expiry or state.
var ErrTokenRefused = errTokenRefused

// TokenFacts is what a server knows of a token it accepted.
type TokenFacts struct {
	Org, ID   uuid.UUID
	Holder    TokenHolder
	Role      string
	Prefix    string
	ExpiresAt time.Time
}

// VerifyTokenForTest judges the text of a token as the door will.
func (s *Service) VerifyTokenForTest(ctx context.Context, text string) (TokenFacts, error) {
	e, err := s.verifyToken(ctx, text)
	if err != nil {
		return TokenFacts{}, err
	}
	return TokenFacts{Org: e.org, ID: e.id, Holder: e.holder, Role: e.role, Prefix: e.prefix, ExpiresAt: e.expiresAt}, nil
}

// CountTokenCryptForTest makes the service call fn, with "seal" or "open", at each use of an Organization's key for a token's verifier.
func (s *Service) CountTokenCryptForTest(fn func(use string)) {
	s.tokenCrypt = func(use string) error { fn(use); return nil }
}

// FailTokenCryptForTest makes every use of an Organization's key for a token's verifier fail with err (nil restores them).
func (s *Service) FailTokenCryptForTest(err error) {
	if err == nil {
		s.tokenCrypt = nil
		return
	}
	s.tokenCrypt = func(string) error { return err }
}

// HoldTokenReads takes every place to read API tokens from the database, as a spray of tokens would, and returns their release.
func (s *Service) HoldTokenReads() func() { return holdPlaces(s.tokenFallback) }

// TokenCachedForTest says whether the memory holds the token.
func (s *Service) TokenCachedForTest(id uuid.UUID) bool {
	s.cache.mu.Lock()
	defer s.cache.mu.Unlock()
	_, ok := s.cache.tokens[id]
	return ok
}

// ForgetTokensForTest empties the memory of tokens, so the next use of each is read from the database.
func (s *Service) ForgetTokensForTest() {
	s.cache.mu.Lock()
	defer s.cache.mu.Unlock()
	s.cache.tokens = map[uuid.UUID]*tokenEntry{}
}

// ParsedToken is what the text of a token says.
type ParsedToken struct {
	Prefix string
	Org    uuid.UUID
	ID     uuid.UUID
	Secret []byte
}

// ParseAPIToken reads the text of a token.
func ParseAPIToken(text string) (ParsedToken, bool) {
	p, ok := parseAPIToken(text)
	return ParsedToken{Prefix: p.prefix, Org: p.org, ID: p.id, Secret: p.secret}, ok
}

// APITokenText writes the text of a token.
func APITokenText(p ParsedToken) (string, bool) { return apiTokenText(p.Prefix, p.Org, p.ID, p.Secret) }

// TokenRow is a row of the tokens as the database holds it.
type TokenRow struct {
	Holder    TokenHolder
	Scheme    string
	Role      string
	Sealed    []byte
	ExpiresAt time.Time
	RevokedAt *time.Time
	// Name and MadeBy are the name the token carries and who made it, member or host.
	Name, MadeBy string
}

// TokenRowForTest reads the row of a token from a transaction of the Organization.
func TokenRowForTest(ctx context.Context, tx tenancy.Tx, org, id uuid.UUID) (TokenRow, error) {
	r, err := tokendb.New(tx).GetAuth(ctx, tokendb.GetAuthParams{OrgID: org, ID: id})
	if err != nil {
		return TokenRow{}, err
	}
	return TokenRow{Holder: TokenHolder{Kind: r.HolderKind, ID: r.HolderID}, Scheme: r.Scheme, Role: r.Role, Sealed: r.VerifierSealed.Bytes(), ExpiresAt: r.ExpiresAt, RevokedAt: r.RevokedAt, Name: r.Name, MadeBy: r.CreatedByKind}, nil
}

// RevokeTokenUnfedForTest revokes a token and writes no row of the feed, as a writer that bypassed the identity part would.
func (s *Service) RevokeTokenUnfedForTest(ctx context.Context, org, id uuid.UUID) error {
	return s.door.Org(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) error {
		_, err := tokendb.New(tx).RevokeAuth(ctx, tokendb.RevokeAuthParams{OrgID: org, ID: id, Now: s.clock.Now(), Reason: RevokedByMaker})
		return err
	})
}

// AddBareMemberForTest makes a member of the Organization with the role and nobody behind it, recorded: the holder of a token.
func (s *Service) AddBareMemberForTest(ctx context.Context, org uuid.UUID, role string) (uuid.UUID, error) {
	member := uuid.New()
	err := s.inOrg(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		if err := memberdb.New(tx).InsertMember(ctx, memberdb.InsertMemberParams{OrgID: org, ID: member, Role: role, Origin: purposeFirstOwner}); err != nil {
			return ctx, nil, err
		}
		return asMember(ctx, member, uuid.Nil), []entry.Entry{{Kind: KindMemberCreated, Target: memberRef(member), Facts: map[string]any{"role": role, "origin": purposeFirstOwner}}}, nil
	})
	return member, err
}

// AddServiceAccountForTest makes a service account of the Organization in the transaction given, recording nothing: the operation
// that makes one is not built yet.
func (s *Service) AddServiceAccountForTest(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind, name, role string) (uuid.UUID, error) {
	id := uuid.New()
	err := tokendb.New(tx).InsertServiceAccount(ctx, tokendb.InsertServiceAccountParams{OrgID: scope.Organization().ID(), ID: id, Kind: kind, Name: name, Role: role, Now: s.clock.Now()})
	return id, err
}

// InsertTokenRawForTest writes a token row with the values given and nothing checked in code, as a writer that bypassed the identity
// part would: the database's own checks are all that stands.
func InsertTokenRawForTest(ctx context.Context, tx tenancy.Tx, org uuid.UUID, scheme, holderKind string, holder uuid.UUID, role string, life time.Duration, now time.Time) error {
	return tokendb.New(tx).InsertAuth(ctx, tokendb.InsertAuthParams{
		OrgID: org, ID: uuid.New(), HolderKind: holderKind, HolderID: holder, Scheme: scheme, Name: "raw", Role: role,
		VerifierSealed: crypttest.Envelope(), Now: now, ExpiresAt: now.Add(life), CreatedByKind: MadeByMember, CreatedBy: &holder,
	})
}

// AddOwnerWithPasskeyForTest makes an Owner of the Organization whose person has one passkey, recorded: an Owner who can sign in.
func (s *Service) AddOwnerWithPasskeyForTest(ctx context.Context, org uuid.UUID) (uuid.UUID, error) {
	person, member := uuid.New(), uuid.New()
	err := s.inOrg(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		handle, err := s.seal(ctx, tx, s.cols.personHandle, person, make([]byte, handleBytes))
		if err != nil {
			return ctx, nil, err
		}
		q := accessdb.New(tx)
		if err = q.InsertPerson(ctx, accessdb.InsertPersonParams{ID: person, HandleSealed: handle}); err != nil {
			return ctx, nil, err
		}
		if err = memberdb.New(tx).InsertMember(ctx, memberdb.InsertMemberParams{OrgID: org, ID: member, Role: RoleOwner, Origin: purposeFirstOwner}); err != nil {
			return ctx, nil, err
		}
		if err = q.InsertMembership(ctx, accessdb.InsertMembershipParams{PersonID: person, OrganizationID: org, MemberID: member}); err != nil {
			return ctx, nil, err
		}
		err = q.InsertPersonKey(ctx, accessdb.InsertPersonKeyParams{
			ID: uuid.New(), PersonID: person, Credential: bytes.Repeat([]byte{7}, 32), PublicKey: bytes.Repeat([]byte{8}, 65), Algorithm: -7, Aaguid: uuid.New(),
		})
		return asMember(ctx, member, uuid.Nil), []entry.Entry{{Kind: KindMemberCreated, Target: memberRef(member), Facts: map[string]any{"role": RoleOwner, "origin": purposeFirstOwner}}}, err
	})
	return member, err
}

// MarkRoleServerReady makes a pending role server ready, the move the self-check of its first replica will make, for the tests of what a
// ready server allows: nothing the service offers makes it.
func (s *Service) MarkRoleServerReady(ctx context.Context, server uuid.UUID) error {
	return s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		n, err := roledb.New(tx).MarkRoleServerReady(ctx, roledb.MarkRoleServerReadyParams{ID: server, Now: s.clock.Now()})
		if err != nil || n != 1 {
			return nil, errors.Join(ErrRoleState, err)
		}
		return []directory.Entry{{Kind: "access.test.role_server_ready", Facts: map[string]any{"server": server.String()}}}, nil
	})
}

// RoleCodeVerifier is the sealed verifier a role join code is stored as, and RoleCodeSecret the secret the text of a code carries.
func (s *Service) RoleCodeVerifier(ctx context.Context, code uuid.UUID) ([]byte, error) {
	var out []byte
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		q := roledb.New(tx)
		target, err := q.GetRoleJoinTarget(ctx, code)
		if err != nil {
			return err
		}
		row, err := q.ReadRoleJoinCode(ctx, roledb.ReadRoleJoinCodeParams{ID: code, ServerID: target.ServerID})
		out = row.VerifierSealed.Bytes()
		return err
	})
	return out, err
}

// RoleCodeSecret reads the secret out of the text of a role join code.
func RoleCodeSecret(text string) ([]byte, bool) {
	p, ok := parseRoleJoinCode(text)
	return p.secret, ok
}

// RoleCodesOf counts the join codes a server has that the sweep has not removed, and RoleCodesLiveOf those that can still join.
func (s *Service) RoleCodesOf(ctx context.Context, server uuid.UUID) (int64, error) {
	var n int64
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) (err error) {
		held, err := roledb.New(tx).CountRoleJoinCodes(ctx, roledb.CountRoleJoinCodesParams{OfServer: server, Now: s.clock.Now(), LiveLimit: 1, HeldLimit: MaxRoleCodesHeld})
		n = held.Held
		return err
	})
	return n, err
}

// RoleCodeOpens opens a sealed verifier as the row of a code, in the transaction of the owner's key: nil when it opens, an error when
// the verifier is another row's (the id of the row it was sealed for is part of what it opens against).
func (s *Service) RoleCodeOpens(ctx context.Context, owner uuid.UUID, sealed []byte, code uuid.UUID) error {
	parsed, err := crypt.ParseSealed(sealed)
	if err != nil {
		return err
	}
	if owner == uuid.Nil {
		return s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
			_, oerr := s.open(ctx, tx, s.cols.roleCode, code, parsed)
			return oerr
		})
	}
	return s.door.Org(ctx, owner, true, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		_, oerr := s.keys.Open(ctx, tx, scope, s.cols.roleCode, code, parsed)
		return oerr
	})
}

// RoleCodesLiveOf counts the join codes a server has that can still join.
func (s *Service) RoleCodesLiveOf(ctx context.Context, server uuid.UUID) (int64, error) {
	var n int64
	err := s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		held, err := roledb.New(tx).CountRoleJoinCodes(ctx, roledb.CountRoleJoinCodesParams{OfServer: server, Now: s.clock.Now(), LiveLimit: MaxRoleCodesHeld, HeldLimit: 1})
		n = held.Live
		return err
	})
	return n, err
}

const RoleReplicaKept = roleReplicaKept

// DisableServiceAccountForTest disables a service account of the Organization and ends its tokens, in the transaction given, as the
// operation that disables one does.
func (s *Service) DisableServiceAccountForTest(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) error {
	if err := s.DisableServiceAccountWithoutItsTokensForTest(ctx, tx, scope, id); err != nil {
		return err
	}
	_, err := s.EndHolderTokens(ctx, tx, scope, TokenHolder{Kind: HolderService, ID: id}, RevokedHolderGone)
	return err
}

// DisableServiceAccountWithoutItsTokensForTest disables a service account and leaves its tokens and the feed as they are, as a writer
// that bypassed the identity part would.
func (s *Service) DisableServiceAccountWithoutItsTokensForTest(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) error {
	_, err := tokendb.New(tx).DisableServiceAccount(ctx, tokendb.DisableServiceAccountParams{OrgID: scope.Organization().ID(), ID: id, Now: s.clock.Now()})
	return err
}

// TokenUse is a row of the use of a token as the database holds it.
type TokenUse struct {
	UsedAt   time.Time
	UsesHour int64
	HourAt   time.Time
	// Address is the address the token was last used from, opened.
	Address string
}

// TokenUseForTest reads what the database holds of the use of a token, from a transaction of the Organization.
func (s *Service) TokenUseForTest(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) (TokenUse, error) {
	r, err := tokendb.New(tx).GetAuthUse(ctx, tokendb.GetAuthUseParams{OrgID: scope.Organization().ID(), ID: id})
	if err != nil {
		return TokenUse{}, err
	}
	plain, err := s.keys.Open(ctx, tx, scope, s.cols.tokenUse, id, r.LastAddrSealed)
	return TokenUse{UsedAt: r.UsedAt, UsesHour: r.UsesHour, HourAt: r.HourAt, Address: string(plain)}, err
}

// UsedTokensForTest is how many tokens this server holds the use of in memory.
func (s *Service) UsedTokensForTest() int {
	s.uses.mu.Lock()
	defer s.uses.mu.Unlock()
	return len(s.uses.byID)
}

// SetUseBatchForTest makes one transaction of the write of the use of tokens hold at most n tokens.
func (s *Service) SetUseBatchForTest(n int) { s.uses.batch = n }

// The operations on the role servers of an owner, each in a transaction of its own, as the tests of the records call them. The
// routes call the same operations in the transaction of their request (roleOpsIn).

// RegisterRoleServer registers a role server of the owner.
func (s *Service) RegisterRoleServer(ctx context.Context, role, name, runBy string, owner uuid.UUID) (RoleServer, error) {
	return s.ownRoleOps(owner).register(ctx, role, name, runBy)
}

// GetRoleServer reads a server of the owner.
func (s *Service) GetRoleServer(ctx context.Context, owner, id uuid.UUID) (RoleServer, error) {
	return s.ownRoleOps(owner).get(ctx, id)
}

// ListRoleServers lists the owner's servers.
func (s *Service) ListRoleServers(ctx context.Context, owner, after uuid.UUID, limit int32) ([]RoleServer, error) {
	return s.ownRoleOps(owner).list(ctx, after, limit)
}

// GetRoleReplica reads a replica of a server of the owner.
func (s *Service) GetRoleReplica(ctx context.Context, owner, id uuid.UUID) (RoleReplica, error) {
	return s.ownRoleOps(owner).getReplica(ctx, id)
}

// ListRoleReplicas lists the replicas of a server of the owner.
func (s *Service) ListRoleReplicas(ctx context.Context, owner, server, after uuid.UUID, limit int32) ([]RoleReplica, error) {
	return s.ownRoleOps(owner).listReplicas(ctx, server, after, limit)
}

// IssueRoleJoinCode issues a code for a server of the owner.
func (s *Service) IssueRoleJoinCode(ctx context.Context, owner, server uuid.UUID, uses int32, life time.Duration) (RoleJoinCode, error) {
	return s.ownRoleOps(owner).issue(ctx, server, uses, life)
}

// VoidRoleJoinCode voids a code of a server of the owner.
func (s *Service) VoidRoleJoinCode(ctx context.Context, owner, code uuid.UUID) error {
	return s.ownRoleOps(owner).void(ctx, code)
}

// ConfirmRoleReplica confirms a replica with the fingerprint of the key it has: a test that is not about the comparison.
func (s *Service) ConfirmRoleReplica(ctx context.Context, owner, replica uuid.UUID) (RoleReplica, error) {
	got, err := s.ownRoleOps(owner).getReplica(ctx, replica)
	if err != nil {
		return RoleReplica{}, err
	}
	return s.ownRoleOps(owner).confirm(ctx, replica, got.Fingerprint)
}

// ConfirmRoleReplicaAs confirms a replica with the fingerprint given.
func (s *Service) ConfirmRoleReplicaAs(ctx context.Context, owner, replica uuid.UUID, fingerprint string) (RoleReplica, error) {
	return s.ownRoleOps(owner).confirm(ctx, replica, fingerprint)
}

// RejectRoleReplica refuses a pending replica of a server of the owner.
func (s *Service) RejectRoleReplica(ctx context.Context, owner, replica uuid.UUID) (RoleReplica, error) {
	return s.ownRoleOps(owner).reject(ctx, replica)
}

// RevokeRoleReplica revokes a replica of a server of the owner.
func (s *Service) RevokeRoleReplica(ctx context.Context, owner, replica uuid.UUID) (RoleReplica, error) {
	return s.ownRoleOps(owner).revoke(ctx, replica)
}

// RevokeRoleServer revokes a server of the owner.
func (s *Service) RevokeRoleServer(ctx context.Context, owner, server uuid.UUID) (RoleServer, error) {
	return s.ownRoleOps(owner).revokeServer(ctx, server)
}

// IsTenancyState is isTenancyState for the tests.
func IsTenancyState(err error) bool { return isTenancyState(err) }

// RejectPendingRoleReplicas refuses every pending replica of a server of the owner.
func (s *Service) RejectPendingRoleReplicas(ctx context.Context, owner, server uuid.UUID) (int64, error) {
	return s.ownRoleOps(owner).rejectPending(ctx, server)
}

// OnlyBySessionForTest is the check every handler that makes a token begins with.
func OnlyBySessionForTest(p api.Principal) error { return onlyBySession(p) }

// GrantAnyRoleForTest makes MintToken skip the check of the grant against the holder's role: the Authorizer's clamp of a grant to the
// holder's role is tested with tokens the check would refuse.
func (s *Service) GrantAnyRoleForTest() { s.grantAnyRole = true }

// LockOwnerForTest takes the exclusive lock the host's owner-token command takes on a member's row, in the transaction given, and
// holds it until the transaction ends.
func LockOwnerForTest(ctx context.Context, tx tenancy.Tx, org, member uuid.UUID) error {
	_, err := memberdb.New(tx).LockMemberExclusive(ctx, memberdb.LockMemberExclusiveParams{OrgID: org, ID: member})
	return err
}

// LiveOwnerTokensForTest counts the live tokens of the Owner's grant that the member holds, from a transaction of the Organization.
func LiveOwnerTokensForTest(ctx context.Context, tx tenancy.Tx, org, member uuid.UUID, now time.Time) (int, error) {
	n, err := tokendb.New(tx).CountLiveHolderAuthsOfRole(ctx, tokendb.CountLiveHolderAuthsOfRoleParams{
		OrgID: org, HolderKind: HolderMember, HolderID: member, Role: RoleOwner, Now: now, RowLimit: 100,
	})
	return int(n), err
}

// RoleKeyRef is the reference of a replica's key version, as the principal of its signed call carries it.
func RoleKeyRef(replica uuid.UUID, version int32) uuid.UUID { return roleKeyRef(replica, version) }

// RoleSeenMemory is the memory of the replicas whose seen time this server stored, and Due the question it is asked before every call.
type RoleSeenMemory struct{ m roleSeen }

func (r *RoleSeenMemory) Due(id uuid.UUID, now time.Time) bool { return r.m.due(id, now) }

// Holds is how many replicas the memory remembers.
func (r *RoleSeenMemory) Holds() int { return len(r.m.at) }

// RoleSeenLimit is the most replicas the memory holds before it forgets the one used least recently.
const RoleSeenLimit = roleSeenMemory

// ReplayMemory is a memory of assertion ids, for the tests of its bounds.
type ReplayMemory struct{ m *replays }

// NewReplayMemory makes a memory of at most limit ids and share for each principal.
func NewReplayMemory(limit, share int) *ReplayMemory {
	return &ReplayMemory{m: newReplays(limit, share)}
}

// Take is the one question the memory answers: whether the id is new for the principal.
func (r *ReplayMemory) Take(owner, id string, until, now time.Time) bool {
	return r.m.admit(owner, id, until, now) == nil
}

// Held is how many ids the memory keeps.
func (r *ReplayMemory) Held() int {
	r.m.mu.Lock()
	defer r.m.mu.Unlock()
	return len(r.m.seen)
}

// ReplayMemories are the memories of the Stations' assertions and of the replicas' of a server.
func (s *Service) ReplayMemories() (station, role *ReplayMemory) {
	return &ReplayMemory{m: s.replays}, &ReplayMemory{m: s.roleReplays}
}

// StationKeyRefForTest is the token reference of a Station's key version, the text a unit run as that Station carries.
func StationKeyRefForTest(station uuid.UUID, version int32) uuid.UUID {
	return stationKeyRef(station, version)
}

// LocalPath is the check of the page a trip to a provider comes back to.
func LocalPath(text string) bool { return localPath(text) }

var errCounted = errors.New("access: counted, nothing is kept of it")

// TripsForTest says how many trips to its providers the Organization has kept: as many as a sweep of all of them removes, which is undone.
func (s *Service) TripsForTest(ctx context.Context, org uuid.UUID) (n int64, err error) {
	err = s.door.Org(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) error {
		var serr error
		if n, serr = memberdb.New(tx).SweepIdentityCeremonies(ctx, memberdb.SweepIdentityCeremoniesParams{OrgID: org, Before: s.clock.Now().AddDate(1, 0, 0), RowLimit: 1000}); serr != nil {
			return serr
		}
		return errCounted
	})
	if errors.Is(err, errCounted) {
		err = nil
	}
	return n, err
}

// MarkRecoveredForTest marks the person of a member as recovered, as a recovery in another Organization does.
func (s *Service) MarkRecoveredForTest(ctx context.Context, org, member uuid.UUID) error {
	return s.door.Org(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) error {
		q := accessdb.New(tx)
		person, err := q.GetMember(ctx, accessdb.GetMemberParams{OrganizationID: org, MemberID: member})
		if err != nil {
			return err
		}
		return q.MarkPersonRecovered(ctx, accessdb.MarkPersonRecoveredParams{ID: person, Now: s.clock.Now()})
	})
}

// MayChangeForTest asks whether a member may give another one the role, as the operation does before it changes anything.
func (s *Service) MayChangeForTest(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, by, member uuid.UUID, role string) error {
	_, _, err := s.mayChange(ctx, tx, scope.Organization().ID(), by, member, role)
	return err
}

// StartSessionForTest makes a session of the person bound to the member, as a sign-in that ran beside a removal could have left one.
func (s *Service) StartSessionForTest(ctx context.Context, person, org, member uuid.UUID) (string, error) {
	var token string
	err := s.inOrg(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		st, err := s.startPersonSession(ctx, tx, person, org, member, s.clock.Now(), "")
		if err != nil {
			return ctx, nil, err
		}
		token = st.token
		return asMember(ctx, member, st.session), st.entries, nil
	})
	return token, err
}

func holdPlaces(f *fallback) func() {
	lanes := []chan struct{}{f.open, f.kept}
	for _, lane := range lanes {
		for range cap(lane) {
			lane <- struct{}{}
		}
	}
	return func() {
		for _, lane := range lanes {
			for range cap(lane) {
				<-lane
			}
		}
	}
}

// HoldOpenReads takes the places to read sessions that are open to any id, as a flood of junk would, and returns their release.
func (s *Service) HoldOpenReads() func() {
	for range cap(s.fallback.open) {
		s.fallback.open <- struct{}{}
	}
	return func() {
		for range cap(s.fallback.open) {
			<-s.fallback.open
		}
	}
}

// AsRowCeremony makes of a sealed ceremony the one a server of an earlier version would have started: a row with the same
// challenge, and the cookie that binds it.
func (s *Service) AsRowCeremony(ctx context.Context, cookie string) (string, error) {
	var out string
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		_, c, err := s.uncarry(cookie, func(id uuid.UUID, sealed crypt.Sealed) ([]byte, error) {
			return s.open(ctx, tx, s.cols.ceremony, id, sealed)
		})
		if err != nil {
			return err
		}
		id, secret, token, err := newToken()
		if err != nil {
			return err
		}
		p := accessdb.InsertCeremonyParams{ID: id, Kind: c.Kind, Challenge: c.Challenge, ExpiresAt: s.clock.Now().Add(CeremonyLife)}
		if p.BindingSealed, err = s.seal(ctx, tx, s.cols.ceremony, id, verifier(purposeCeremony, secret)); err != nil {
			return err
		}
		out = token
		return accessdb.New(tx).InsertCeremony(ctx, p)
	})
	return out, err
}

// CarriedOfOrigin is the ceremony of the cookie sealed again as a server of another origin would have sealed it.
func (s *Service) CarriedOfOrigin(ctx context.Context, cookie, origin string) (string, error) {
	var out string
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		id, c, err := s.uncarry(cookie, func(id uuid.UUID, sealed crypt.Sealed) ([]byte, error) {
			return s.open(ctx, tx, s.cols.ceremony, id, sealed)
		})
		if err != nil {
			return err
		}
		own := s.rp.Origin
		s.rp.Origin = origin
		defer func() { s.rp.Origin = own }()
		out, err = s.carry(id, c, func(plain []byte) (crypt.Sealed, error) { return s.seal(ctx, tx, s.cols.ceremony, id, plain) })
		return err
	})
	return out, err
}

// CountCeremonies is how many ceremonies are kept.
func (s *Service) CountCeremonies(ctx context.Context) (int, error) {
	var n int32
	err := s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		n, err = accessdb.New(tx).CountCeremonies(ctx)
		return err
	})
	return int(n), err
}

// NotACopyForTest is what a question inside a unit that only reads makes of the answer of the database it is on.
func NotACopyForTest(follows bool, err error) error { return notACopy(follows, err) }

// BoundReplays gives the server empty memories of assertion ids of at most limit ids and share for each principal.
func (s *Service) BoundReplays(limit, share int) {
	s.replays, s.roleReplays = newReplays(limit, share), newReplays(limit, share)
}
