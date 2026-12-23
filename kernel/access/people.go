package access

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/actor"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/webauthn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
)

// People sign in to an Organization they are members of. A person is global (kernel.people): the same person, with the same
// passkeys, can be a member of several Organizations. An Organization knows a member only by the member's own random id and role
// (kernel.members); the global table of memberships is the one link from a person to each of their members. A person's session is
// bound to one Organization and one member, and its cookie is PersonCookie, which no operator's route reads, as no person's route
// reads an operator's.
const (
	// PersonCookie carries the session of a person.
	PersonCookie = "__Host-lw_session"
	// InvitationLife is how long an invitation can be accepted.
	InvitationLife = 72 * time.Hour
)

// The built-in roles a member can hold today (MemberRoles). The contract names the others (BuiltInRoles), which no member can be given yet:
// a service account may hold some of them (ServiceRoles).
const (
	RoleOwner      = "owner"
	RoleMaintainer = "maintainer"
	RoleDeveloper  = "developer"
	RoleViewer     = "viewer"
)

// MemberRoles are the roles a member can be given and invited to, the one that may do most first. The tables hold the same list in a CHECK.
func MemberRoles() []string { return []string{RoleOwner, RoleMaintainer, RoleDeveloper, RoleViewer} }

// The kinds of a person's ceremony.
const (
	personAccept     = "accept"
	personSignIn     = "sign_in"
	personRecover    = "recover"
	personStepUp     = "step_up"
	personAddPasskey = "add_passkey"
)

// The kinds of row of the people's feed.
const (
	feedPersonSession = "session_ended"
	feedPerson        = "person_sessions_ended"
	feedOrganization  = "organization_changed"
	feedMember        = "member_changed"
)

// The other purposes a verifier is made for, and the reason a person's session ends when its Organization goes.
const (
	purposeInvitation   = "invitation"
	purposePersonCode   = "person code"
	purposeFirstOwner   = "first_owner"
	purposePersonRecall = "person_recovery"
	endOrganizationGone = "organization_gone"
)

// The kinds of the entries the identity part writes in an Organization's ledger, about its members. Each names the member as a
// person actor (or the operator who issued an invitation) and holds operational facts only: never a secret, a credential id, a
// passkey's id or a person's id, which would tie the member to the person's other memberships.
const (
	KindInvitationIssued   entry.Kind = "access.invitation.issued"
	KindInvitationAccepted entry.Kind = "access.invitation.accepted"
	KindMemberCreated      entry.Kind = "access.member.created"
	KindMemberRoleChanged  entry.Kind = "access.member.role_changed"
	KindMemberSignedIn     entry.Kind = "access.member.signed_in"
	KindMemberRecovered    entry.Kind = "access.member.recovered"
	KindMemberPasskeyAdded entry.Kind = "access.member.passkey_added"
	KindMemberPasskeyGone  entry.Kind = "access.member.passkey_removed"
	KindMemberSession      entry.Kind = "access.member.session_started"
	KindMemberSessionEnded entry.Kind = "access.member.session_ended"
	KindMemberSteppedUp    entry.Kind = "access.member.stepped_up"
	KindOwnersListed       entry.Kind = "access.owners.listed"
)

// LedgerKinds are the kinds the identity part writes in an Organization's ledger.
func LedgerKinds() []entry.Spec {
	id := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldUUID} }
	text := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldString, Max: 40} }
	return []entry.Spec{
		{Kind: KindInvitationIssued, Explain: "An invitation to become a member with a role was issued; any earlier one still live was voided.", Fields: []entry.Field{id("invitation"), text("role"), text("purpose"), {Name: "voided_previous", Type: entry.FieldBool}, {Name: "expires_at", Type: entry.FieldTime}}},
		{Kind: KindInvitationAccepted, Explain: "An invitation was accepted and used: the member it made is the actor; operator, when present, is an operator signed in in the same browser, who accepted it themselves.", Fields: []entry.Field{id("invitation"), id("operator")}},
		{Kind: KindMemberCreated, Explain: "A member was made, with a role.", Fields: []entry.Field{text("role"), text("origin")}},
		{Kind: KindMemberRoleChanged, Explain: "A member was given another role.", Fields: []entry.Field{text("from"), text("to")}},
		{Kind: KindMemberSignedIn, Explain: "A member signed in with a passkey.", Fields: []entry.Field{id("session")}},
		{Kind: KindMemberRecovered, Explain: "A member's person registered a new passkey with a code the host issued; every earlier passkey, SSH key and session of the person ended. The count of sessions is of this Organization's.", Fields: []entry.Field{{Name: "passkeys_removed", Type: entry.FieldInt}, {Name: "ssh_keys_removed", Type: entry.FieldInt}, {Name: "sessions_ended", Type: entry.FieldInt}, changedAt()}},
		{Kind: KindMemberPasskeyAdded, Explain: "A member's person registered a passkey.", Fields: []entry.Field{{Name: "algorithm", Type: entry.FieldInt}, {Name: "backup_eligible", Type: entry.FieldBool}}},
		{Kind: KindMemberPasskeyGone, Explain: "A member's person removed one of their passkeys.", Fields: []entry.Field{{Name: "remaining", Type: entry.FieldInt}}},
		{Kind: KindMemberSSHKeyAdded, Explain: "A member's person added an SSH key, by which they reach Git over SSH.", Fields: []entry.Field{id("key"), {Name: "key_type", Type: entry.FieldString, Max: 40}, {Name: "fingerprint", Type: entry.FieldString, Max: 64}}},
		{Kind: KindMemberSSHKeyGone, Explain: "A member's person removed one of their SSH keys.", Fields: []entry.Field{id("key"), {Name: "fingerprint", Type: entry.FieldString, Max: 64}, {Name: "remaining", Type: entry.FieldInt}}},
		{Kind: KindMemberSession, Explain: "A session of a member started.", Fields: []entry.Field{id("session")}},
		{Kind: KindMemberSessionEnded, Explain: "A session of a member ended: signed out, revoked or replaced.", Fields: []entry.Field{id("session"), text("reason"), changedAt()}},
		{Kind: KindOwnersListed, Explain: "An operator was shown the member ids of the Organization's Owners, and nothing else about its members, to help an Owner who lost every passkey.", Fields: []entry.Field{{Name: "owners", Type: entry.FieldInt}, changedAt()}},
		{Kind: KindMemberSteppedUp, Explain: "A member used a passkey again in a session, which started a new session in its place.", Fields: []entry.Field{id("session"), id("previous_session")}},
	}
}

// noticeSpecs are the kinds of the identity part that reach an Organization's ledger through a notice: a recovery and a session
// that ended, done through another Organization, and the operator's look at the Owners.
func noticeSpecs() []entry.Spec {
	var out []entry.Spec
	for _, k := range LedgerKinds() {
		if k.Kind == KindMemberRecovered || k.Kind == KindMemberSessionEnded || k.Kind == KindOwnersListed {
			out = append(out, k)
		}
	}
	return out
}

// DeclareKinds declares the kinds the identity part writes in an Organization's ledger.
func DeclareKinds(reg *entry.Registry) error {
	return reg.Declare("access", append(append(append(append(append(append(append(append(append(LedgerKinds(), invitationSpecs()...), removalSpecs()...), stationSpecs()...), append(tokenSpecs(), delegationSpecs()...)...), roleSpecs()...), serviceAccountSpecs()...), deployKeySpecs()...), identitySpecs()...), stations.LedgerKinds()...)...)
}

// Errors of the people's part.
var (
	// ErrHasMembers: a first Owner's invitation is issued only while the Organization has no member.
	ErrHasMembers = errors.New("access: the Organization has members")
	// ErrLastOwner: the last Owner of an Organization cannot be given another role.
	ErrLastOwner = errors.New("access: the last Owner cannot be given another role")
	// ErrRole: the role is not one a member can hold.
	ErrRole = errors.New("access: no such role")
	// ErrNotSoleOwner: a recovery code for the Owner of an Organization is issued only when it has exactly one Owner.
	ErrNotSoleOwner = errors.New("access: the Organization does not have exactly one Owner; name the member with -member")
	// ErrNoMember: a recovery code names a member that does not exist.
	ErrNoMember = errors.New("access: there is no such member")
)

// asMember is the context of work done by a member: the ledger names them, by the member id only.
func asMember(ctx context.Context, member, session uuid.UUID) context.Context {
	return actor.Member(ctx, member, session)
}

// inOrg runs fn in a transaction of the directory's door bound to the Organization, and records in its ledger the entries fn
// returns, in the same transaction. A write that would record nothing is refused: every change to an Organization's members,
// invitations and member sessions is recorded.
func (s *Service) inOrg(ctx context.Context, org uuid.UUID, readOnly bool, fn func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (context.Context, []entry.Entry, error), how ...directory.OrgOption) error {
	if s.rec == nil {
		return ErrConfig
	}
	return s.door.Org(ctx, org, readOnly, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		actx, entries, err := fn(ctx, tx, scope)
		switch {
		case err != nil:
			return err
		case readOnly:
			return nil
		case len(entries) == 0:
			return errUnrecorded
		}
		for _, e := range entries {
			if err = s.rec.Record(actx, tx, scope, e); err != nil {
				return err
			}
		}
		return nil
	}, how...)
}

// sessionStart is how a transaction that starts a session runs. A sign-in in a browser that holds another person's session takes its own
// person and then that session, and a change of members made with that session takes them the other way round: no one order fits both, as
// the sign-in learns whose session it is from the browser. The database ends one of the two for the deadlock, and the start is run again:
// it reads everything again, and what it sets outside the transaction (the token it returns, a session dropped from memory) each run sets anew.
func sessionStart() directory.OrgOption { return directory.RunAgain(5) }

// errUnrecorded is a write to an Organization that would record nothing.
var errUnrecorded = errors.New("access: a change to an Organization records an entry")

// gone turns the refusals of an Organization that is not there (or is being deleted) into a refused ceremony.
func gone(err error) error {
	if errors.Is(err, tenancy.ErrNotFound) || errors.Is(err, tenancy.ErrGone) || errors.Is(err, tenancy.ErrNoScope) {
		return errors.Join(errRefused, err)
	}
	return err
}

// An invitation's link carries "lwi_" and, as URL-safe base64, the Organization's id, the invitation's id and a random secret.
// The page that opens the link reads it from the fragment of its address (which no request sends) and exchanges it once, in the
// body of the start of the acceptance, for a ceremony bound to the browser: after that, only the ceremony's cookie travels.
const (
	invitationPrefix = "lwi_"
	invitationBytes  = 16 + 16 + secretBytes
)

func invitationText(org, id uuid.UUID, secret []byte) string {
	return secretText(invitationPrefix, org, id, secret)
}

func parseInvitation(text string) (org, id uuid.UUID, secret []byte, ok bool) {
	return parseSecretText(text, invitationPrefix, invitationBytes)
}

// secretText is the text of a secret handed out once (an invitation, a join code): its prefix, then the Organization, the id and
// the secret, in URL-safe base64.
func secretText(prefix string, org, id uuid.UUID, secret []byte) string {
	raw := append(append(append([]byte{}, org[:]...), id[:]...), secret...)
	return prefix + base64.RawURLEncoding.EncodeToString(raw)
}

// parseSecretText reads a secretText of size bytes; ok is false for any text not of that shape.
func parseSecretText(text, prefix string, size int) (org, id uuid.UUID, secret []byte, ok bool) {
	body, found := strings.CutPrefix(text, prefix)
	if !found || len(body) != base64.RawURLEncoding.EncodedLen(size) {
		return uuid.Nil, uuid.Nil, nil, false
	}
	raw, err := base64.RawURLEncoding.Strict().DecodeString(body)
	if err != nil || len(raw) != size {
		return uuid.Nil, uuid.Nil, nil, false
	}
	org, err1 := uuid.FromBytes(raw[:16])
	id, err2 := uuid.FromBytes(raw[16:32])
	if err1 != nil || err2 != nil || org == uuid.Nil || id == uuid.Nil {
		return uuid.Nil, uuid.Nil, nil, false
	}
	return org, id, raw[32:], true
}

// Invitation is an invitation that was issued: the text of its link, shown once, and when it expires.
type Invitation struct {
	Link      string
	ExpiresAt time.Time
}

// IssueFirstOwnerInvitation issues the invitation that makes the Organization's first Owner, voiding the one that was live: the
// operator's call that creates the Organization, and the operator's call that issues it again while the Organization has no
// member (ErrHasMembers once it has one). The issue is recorded in the Organization's ledger in the name the context carries.
func (s *Service) IssueFirstOwnerInvitation(ctx context.Context, org uuid.UUID) (Invitation, error) {
	id, secret, _, err := newToken()
	if err != nil {
		return Invitation{}, err
	}
	defer clear(secret)
	expires := s.clock.Now().Add(InvitationLife)
	err = s.inOrg(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (context.Context, []entry.Entry, error) {
		if herr := s.holdOperator(ctx, tx); herr != nil {
			return ctx, nil, herr
		}
		entries, ierr := s.issueIn(ctx, tx, scope, id, secret, expires)
		return ctx, entries, ierr
	})
	if err != nil {
		return Invitation{}, err
	}
	return Invitation{Link: invitationText(org, id, secret), ExpiresAt: expires}, nil
}

// issueIn issues a first Owner's invitation in the transaction of the Organization, voiding the live one.
func (s *Service) issueIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, secret []byte, expires time.Time) ([]entry.Entry, error) {
	org := scope.Organization().ID()
	q := memberdb.New(tx)
	n, err := q.CountMembers(ctx, org)
	if err != nil {
		return nil, err
	}
	if n > 0 {
		return nil, ErrHasMembers
	}
	sealed, err := s.keys.Seal(ctx, tx, scope, s.cols.invitation, id, verifier(purposeInvitation, secret))
	if err != nil {
		return nil, err
	}
	voided, err := q.VoidLiveInvitations(ctx, memberdb.VoidLiveInvitationsParams{OrgID: org, Now: s.clock.Now()})
	if err != nil {
		return nil, err
	}
	if err = q.InsertInvitation(ctx, memberdb.InsertInvitationParams{OrgID: org, ID: id, Purpose: purposeFirstOwner, Role: RoleOwner, VerifierSealed: sealed, ExpiresAt: expires}); err != nil {
		return nil, err
	}
	return []entry.Entry{{Kind: KindInvitationIssued, Target: entry.Ref{Kind: "invitation", ID: id}, Facts: map[string]any{
		"invitation": id, "role": RoleOwner, "purpose": purposeFirstOwner, "voided_previous": len(voided) > 0, "expires_at": expires,
	}}}, nil
}

// checkedInvitation is an invitation whose secret matched: its id, its Organization, the role and the name it gives, and its end.
type checkedInvitation struct {
	org, id    uuid.UUID
	role, name string
	expiresAt  time.Time
}

// checkInvitation reads the invitation the text names and compares its secret in constant time. Whatever is wrong (the text, the
// Organization, the invitation, the secret, its use, its time, a first Owner's once there is a member) it is refused the same
// way, after the same comparison.
func (s *Service) checkInvitation(ctx context.Context, text string) (checkedInvitation, error) {
	org, id, secret, ok := parseInvitation(text)
	if !ok {
		org, id, secret = uuid.Nil, uuid.Nil, make([]byte, secretBytes)
	}
	var out checkedInvitation
	var refused error
	ran := false
	err := s.door.Org(ctx, org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
		ran = true
		var cerr error
		out, refused, cerr = s.checkIn(ctx, tx, scope, id, secret)
		return cerr
	})
	if !ran {
		// No Organization (or none being served): the same comparison as for one that exists.
		sameVerifier(verifier(purposeInvitation, secret), s.dummyVerifier)
	}
	if !ok {
		return checkedInvitation{}, errRefused
	}
	if err == nil && refused != nil {
		return checkedInvitation{}, refused
	}
	return out, gone(err)
}

// checkIn checks an invitation in the transaction of its Organization. A wrong secret is counted against the invitation and
// refused: the refusal comes back apart from the error, so the count commits.
func (s *Service) checkIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, secret []byte) (out checkedInvitation, refused, err error) {
	org := scope.Organization().ID()
	q := memberdb.New(tx)
	row, err := q.ReadInvitation(ctx, memberdb.ReadInvitationParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return s.checkMemberIn(ctx, tx, scope, id, secret)
	}
	if err != nil {
		return checkedInvitation{}, nil, err
	}
	plain, err := s.keys.Open(ctx, tx, scope, s.cols.invitation, row.ID, row.VerifierSealed)
	if err != nil {
		return checkedInvitation{}, nil, err
	}
	right := sameVerifier(verifier(purposeInvitation, secret), plain)
	if !right || !row.Live.Valid || !s.clock.Now().Before(row.ExpiresAt) {
		return checkedInvitation{}, errRefused, nil
	}
	if row.Purpose == purposeFirstOwner {
		if n, cerr := q.CountMembers(ctx, org); cerr != nil || n > 0 {
			return checkedInvitation{}, errors.Join(errRefused, cerr), nil
		}
	}
	return checkedInvitation{org: org, id: row.ID, role: row.Role, expiresAt: row.ExpiresAt}, nil, nil
}

// checkMemberIn is checkIn for an invitation a member made.
func (s *Service) checkMemberIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, secret []byte) (out checkedInvitation, refused, err error) {
	org := scope.Organization().ID()
	q := memberdb.New(tx)
	row, err := q.ReadMemberInvitation(ctx, memberdb.ReadMemberInvitationParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		sameVerifier(verifier(purposeInvitation, secret), s.dummyVerifier)
		return checkedInvitation{}, errRefused, nil
	}
	if err != nil {
		return checkedInvitation{}, nil, err
	}
	plain, err := s.keys.Open(ctx, tx, scope, s.cols.memberInvitation, row.ID, row.VerifierSealed)
	if err != nil {
		return checkedInvitation{}, nil, err
	}
	right := sameVerifier(verifier(purposeInvitation, secret), plain)
	if !right || !s.clock.Now().Before(row.ExpiresAt) {
		return checkedInvitation{}, errRefused, nil
	}
	name, err := s.openName(ctx, tx, scope, s.cols.memberInvitationName, row.ID, row.NameSealed)
	return checkedInvitation{org: org, id: row.ID, role: row.Role, name: name, expiresAt: row.ExpiresAt}, nil, err
}

// StartAcceptance checks an invitation's text, sent once by the page that opened its link, and starts the registration of the
// passkey of the person who accepts it, bound to the browser. A try counts against its address; a wrong invitation never voids it.
func (s *Service) StartAcceptance(ctx context.Context, address, text string) (Started, error) {
	inv, err := s.triedInvitation(ctx, address, text, "invitation_start")
	if err != nil {
		return Started{}, err
	}
	handle, err := newSecret(handleBytes)
	if err != nil {
		return Started{}, err
	}
	var out Started
	err = s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		id, challenge, cookie, cerr := s.newPersonCeremony(ctx, tx, personCeremony{kind: personAccept, org: inv.org, invitation: inv.id, handle: handle})
		if cerr != nil {
			return cerr
		}
		o := s.creationOptions(challenge, handle, nil)
		o.User.Name, o.User.DisplayName = "member", "Launchway member"
		out = Started{Ceremony: id, Cookie: cookie, Create: &o}
		return nil
	})
	return out, err
}

// FinishAcceptance verifies the registration of an acceptance the browser's cookie names and, in one transaction of the
// Organization, uses the invitation, makes the person with the passkey, makes the member with the invitation's role and starts
// the person's session in the Organization. It returns the session cookie's token. old is the token of a person's session the
// browser already holds, which ends. operator, when not the zero id, is the operator whose valid session the same browser
// holds: the ledger's entry of the acceptance names them, as an operator who accepted an invitation themselves. An operator
// who accepts from a browser where they are not signed in is not seen.
func (s *Service) FinishAcceptance(ctx context.Context, cookie string, reg RegistrationJSON, old string, operator uuid.UUID) (string, error) {
	c, err := s.takePersonCeremony(ctx, personAccept, cookie, uuid.Nil)
	var token string
	if err == nil {
		token, err = s.accept(ctx, c, reg, old, operator)
	}
	if isRefusal(err) {
		s.refuse(ctx, "invitation_finish")
	}
	return token, err
}

func (s *Service) accept(ctx context.Context, c personCeremonyRow, reg RegistrationJSON, old string, operator uuid.UUID) (string, error) {
	cred, err := s.verifyRegistration(c.challenge, reg)
	if err != nil {
		return "", err
	}
	person, err := uuid.NewRandom()
	if err != nil {
		return "", err
	}
	member, err := uuid.NewRandom()
	if err != nil {
		return "", err
	}
	var token string
	err = s.inOrg(ctx, c.org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (context.Context, []entry.Entry, error) {
		if serr := c.spend(ctx, tx); serr != nil {
			return ctx, nil, serr
		}
		var st personStarted
		entries, aerr := s.acceptIn(ctx, tx, scope, c, cred, person, member, old, operator, &st)
		token = st.token
		return asMember(ctx, member, st.session), entries, aerr
	}, sessionStart())
	return token, gone(err)
}

// acceptIn uses the invitation and makes the person, the passkey, the member, the membership and the session, in the transaction
// of the Organization.
func (s *Service) acceptIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, c personCeremonyRow, cred webauthn.Credential, person, member uuid.UUID, old string, operator uuid.UUID, st *personStarted) ([]entry.Entry, error) {
	adm, err := s.useInvitation(ctx, tx, scope, c.invitation, member)
	if err != nil {
		return nil, err
	}
	handle, err := s.seal(ctx, tx, s.cols.personHandle, person, c.handle)
	if err != nil {
		return nil, err
	}
	if err = accessdb.New(tx).InsertPerson(ctx, accessdb.InsertPersonParams{ID: person, HandleSealed: handle}); err != nil {
		return nil, err
	}
	// The Organization is not told that the passkey is new: an acceptance with one the person had, who is somebody in another Organization
	// then, leaves the same entries.
	if _, err = addPersonPasskey(ctx, tx, person, cred); err != nil {
		return nil, err
	}
	entries, err := s.admit(ctx, tx, scope, adm, person, member, c.invitation, operator)
	if err != nil {
		return nil, err
	}
	if *st, err = s.startPersonSession(ctx, tx, person, c.org, member, s.clock.Now(), old); err != nil {
		return nil, err
	}
	return append(entries, st.entries...), nil
}

// useFirstInvitation uses a first Owner's invitation, once, for the member, while the Organization has no member.
func (s *Service) useFirstInvitation(ctx context.Context, mq *memberdb.Queries, org, id, member uuid.UUID) (admission, error) {
	row, err := mq.GetInvitation(ctx, memberdb.GetInvitationParams{OrgID: org, ID: id})
	if err != nil {
		return admission{}, errors.Join(errRefused, err)
	}
	if n, uerr := mq.UseInvitation(ctx, memberdb.UseInvitationParams{OrgID: org, ID: id, MemberID: &member, Now: s.clock.Now()}); uerr != nil || n != 1 {
		return admission{}, errors.Join(errRefused, uerr)
	}
	if n, cerr := mq.CountMembers(ctx, org); cerr != nil || n != 0 {
		return admission{}, errors.Join(errRefused, cerr)
	}
	return admission{role: row.Role, origin: row.Purpose}, nil
}

func memberRef(member uuid.UUID) entry.Ref { return entry.Ref{Kind: "member", ID: member} }

// StartMemberSignIn starts a sign-in to the Organization with the slug, with a passkey the browser picks. The answer is the same
// whether the Organization exists or not, and no name is asked.
func (s *Service) StartMemberSignIn(ctx context.Context, slug string) (Started, error) {
	// An Organization that does not exist gets a ceremony like any other, for an id no Organization has: its end is refused as a wrong
	// passkey is.
	org, err := s.orgOrNone(ctx, slug)
	if err != nil {
		return Started{}, err
	}
	var out Started
	err = s.door.Touch(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		id, challenge, cookie, cerr := s.newPersonCeremony(ctx, tx, personCeremony{kind: personSignIn, org: org})
		if cerr != nil {
			return cerr
		}
		o := s.requestOptions(challenge, nil)
		out = Started{Ceremony: id, Cookie: cookie, Request: &o}
		return nil
	})
	return out, err
}

// FinishMemberSignIn verifies the assertion of a sign-in the browser's cookie names and starts a session of the member the
// passkey's person is in the ceremony's Organization. A passkey that does not
// exist, a person who is not a member and an Organization that does not exist or is being deleted are refused the same way, after
// the same work: the passkey is looked up and verified (against a key no passkey has when it does not exist), and the membership
// looked up, before anything tells the Organizations apart. Finishes are not slowed by address (see addressTries): the
// ceremony is single-use, so there is nothing to guess, and a colleague's failures shut nobody out.
func (s *Service) FinishMemberSignIn(ctx context.Context, cookie string, a AssertionJSON, old string) (string, error) {
	token, err := s.memberSignInFinish(ctx, cookie, a, old)
	if isRefusal(err) {
		s.refuse(ctx, "member_sign_in_finish")
	}
	return token, err
}

func (s *Service) memberSignInFinish(ctx context.Context, cookie string, a AssertionJSON, old string) (string, error) {
	c, err := s.takePersonCeremony(ctx, personSignIn, cookie, uuid.Nil)
	if err != nil {
		return "", err
	}
	var key personKey
	if err = s.door.Read(ctx, func(ctx context.Context, tx tenancy.Tx) error {
		var verr error
		if key, verr = s.verifyPerson(ctx, tx, c.challenge, a, uuid.Nil); verr != nil {
			return verr
		}
		_, verr = membershipOf(ctx, tx, key.person, c.org)
		return verr
	}); err != nil {
		return "", err
	}
	var token string
	err = gone(s.inOrg(ctx, c.org, false, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) (context.Context, []entry.Entry, error) {
		member, st, serr := s.signInIn(ctx, tx, c, key, old)
		if serr != nil {
			return ctx, nil, serr
		}
		token = st.token
		signed := entry.Entry{Kind: KindMemberSignedIn, Target: memberRef(member), Facts: map[string]any{"session": st.session}}
		return asMember(ctx, member, st.session), append([]entry.Entry{signed}, st.entries...), nil
	}, sessionStart()))
	return token, err
}

// signInIn uses the verified passkey and starts the session of the person's member, in the transaction of the Organization.
func (s *Service) signInIn(ctx context.Context, tx tenancy.Tx, c personCeremonyRow, key personKey, old string) (uuid.UUID, personStarted, error) {
	if err := c.spend(ctx, tx); err != nil {
		return uuid.Nil, personStarted{}, err
	}
	if err := lockCookiePerson(ctx, tx, old); err != nil {
		return uuid.Nil, personStarted{}, err
	}
	if err := s.usePersonKey(ctx, tx, key); err != nil {
		return uuid.Nil, personStarted{}, err
	}
	member, err := memberOf(ctx, tx, key.person, c.org)
	if err != nil {
		return uuid.Nil, personStarted{}, err
	}
	st, err := s.startPersonSession(ctx, tx, key.person, c.org, member, s.clock.Now(), old)
	return member, st, err
}

// membershipOf is the member id of the person in the Organization, from the memberships of the installation: no Organization's
// transaction is needed, so it is looked up the same way whether the Organization exists or not.
func membershipOf(ctx context.Context, tx tenancy.Tx, person, org uuid.UUID) (uuid.UUID, error) {
	member, err := accessdb.New(tx).GetMembership(ctx, accessdb.GetMembershipParams{PersonID: person, OrganizationID: org})
	if tenancy.IsNoRows(err) {
		return uuid.Nil, errRefused
	}
	return member, err
}

// memberOf is the active member the person is in the Organization, in its transaction.
func memberOf(ctx context.Context, tx tenancy.Tx, person, org uuid.UUID) (uuid.UUID, error) {
	member, err := membershipOf(ctx, tx, person, org)
	if err != nil {
		return uuid.Nil, err
	}
	row, err := memberdb.New(tx).GetMember(ctx, memberdb.GetMemberParams{OrgID: org, ID: member})
	if tenancy.IsNoRows(err) || err == nil && row.State != "active" {
		return uuid.Nil, errRefused
	}
	return member, err
}

// assertPerson verifies an assertion of a person's passkey in the caller's transaction, as assert does an operator's: the passkey
// is looked up by its id, verified (against a key no passkey has when it does not exist), must be the person's (of, unless it is
// the zero id) and carry the person's user handle, and its counter is moved on.
func (s *Service) assertPerson(ctx context.Context, tx tenancy.Tx, challenge []byte, a AssertionJSON, of uuid.UUID) (uuid.UUID, error) {
	key, err := s.verifyPerson(ctx, tx, challenge, a, of)
	if err != nil {
		return uuid.Nil, err
	}
	return key.person, s.usePersonKey(ctx, tx, key)
}

// personKey is a person's passkey an assertion was verified with, and what the verification moves its counter to.
type personKey struct {
	person, id          uuid.UUID
	readCount, newCount int64
	backedUp            bool
}

// verifyPerson verifies an assertion of a person's passkey and changes nothing: the passkey is looked up by its id and verified
// against its key, or against a key no passkey has when it does not exist, so either costs the same; it must be the person's (of,
// unless it is the zero id) and carry the person's user handle.
func (s *Service) verifyPerson(ctx context.Context, tx tenancy.Tx, challenge []byte, a AssertionJSON, of uuid.UUID) (personKey, error) {
	in := decodeAssertion(a)
	pk, err := accessdb.New(tx).GetPersonKeyByID(ctx, in.raw)
	known := err == nil
	if err != nil && !tenancy.IsNoRows(err) {
		return personKey{}, err
	}
	count, countOK := uint32Of(pk.SignCount)
	stored := webauthn.Stored{PublicKeyCOSE: s.dummy}
	if known {
		stored = webauthn.Stored{PublicKeyCOSE: pk.PublicKey, SignCount: count, BackupEligible: pk.IsBackupEligible}
	}
	got, verr := s.rp.VerifyAssertion(challenge, in.assertion, stored)
	if !known || !countOK || verr != nil || !in.ok || (of != uuid.Nil && pk.PersonID != of) {
		return personKey{}, errors.Join(errRefused, verr)
	}
	handle, err := s.personHandle(ctx, tx, pk.PersonID)
	if err != nil {
		return personKey{}, err
	}
	if !sameHandle(handle, in.handle) {
		return personKey{}, errRefused
	}
	return personKey{person: pk.PersonID, id: pk.ID, readCount: pk.SignCount, newCount: int64(got.SignCount), backedUp: got.BackedUp}, nil
}

// lockCookiePerson takes the person of the session the browser's cookie names, before the person who signs in is taken. A sign-in ends
// that session in its own transaction, and it may be another person's (a shared browser): whatever ends a session takes its person first,
// so a sign-in that held its own person and then wanted the other's session would wait for a removal that waits for it.
func lockCookiePerson(ctx context.Context, tx tenancy.Tx, old string) error {
	id, _, ok := parseToken(old)
	if !ok {
		return nil
	}
	q := accessdb.New(tx)
	row, err := q.GetPersonSession(ctx, id)
	if err == nil && row.EndedAt == nil {
		_, err = q.LockPerson(ctx, row.PersonID)
	}
	if tenancy.IsNoRows(err) {
		return nil
	}
	return err
}

// usePersonKey moves the counter of a verified passkey on, if no other use moved it since it was read: a passkey used twice at
// once, or removed meanwhile, is refused.
func (s *Service) usePersonKey(ctx context.Context, tx tenancy.Tx, key personKey) error {
	q := accessdb.New(tx)
	// The person before their passkey and their session, as whatever changes those takes them.
	if _, err := q.LockPerson(ctx, key.person); tenancy.IsNoRows(err) {
		return errRefused
	} else if err != nil {
		return err
	}
	n, err := q.UsePersonKey(ctx, accessdb.UsePersonKeyParams{ID: key.id, ReadCount: key.readCount, SignCount: key.newCount, IsBackedUp: key.backedUp, UsedAt: s.clock.Now()})
	if err != nil {
		return err
	}
	if n != 1 {
		return errRefused
	}
	return nil
}

// personHandle opens the user handle of a person.
func (s *Service) personHandle(ctx context.Context, tx tenancy.Tx, person uuid.UUID) ([]byte, error) {
	p, err := accessdb.New(tx).GetPerson(ctx, person)
	if tenancy.IsNoRows(err) {
		return nil, errRefused
	}
	if err != nil {
		return nil, err
	}
	return s.open(ctx, tx, s.cols.personHandle, p.ID, p.HandleSealed)
}

// addPersonPasskey stores a verified credential as a passkey of the person, and returns the entry that records it.
func addPersonPasskey(ctx context.Context, tx tenancy.Tx, person uuid.UUID, cred webauthn.Credential) (entry.Entry, error) {
	q := accessdb.New(tx)
	if _, err := q.GetPersonKeyByID(ctx, cred.ID); err == nil {
		return entry.Entry{}, ErrCredentialRegistered
	} else if !tenancy.IsNoRows(err) {
		return entry.Entry{}, err
	}
	id, err := uuid.NewV7()
	if err != nil {
		return entry.Entry{}, err
	}
	aaguid, err := uuid.FromBytes(cred.AAGUID[:])
	if err != nil {
		return entry.Entry{}, err
	}
	alg, ok := algorithmOf(cred.Alg)
	if !ok || len(cred.ID) < minCredentialID {
		return entry.Entry{}, errRefused
	}
	err = q.InsertPersonKey(ctx, accessdb.InsertPersonKeyParams{
		ID: id, PersonID: person, Credential: cred.ID, PublicKey: cred.PublicKeyCOSE, Algorithm: alg, SignCount: int64(cred.SignCount),
		Aaguid: aaguid, IsBackupEligible: cred.BackupEligible, IsBackedUp: cred.BackedUp,
	})
	if tenancy.IsDuplicate(err) {
		return entry.Entry{}, ErrCredentialRegistered
	}
	if err != nil {
		return entry.Entry{}, err
	}
	return entry.Entry{Kind: KindMemberPasskeyAdded, Facts: map[string]any{"algorithm": int64(alg), "backup_eligible": cred.BackupEligible}}, nil
}

// personStarted is a person's session that started in a transaction: its id, the cookie's token and the entries to record.
type personStarted struct {
	session uuid.UUID
	token   string
	entries []entry.Entry
}

// startPersonSession starts a session of the person as the member of the Organization, whose passkey was asserted now, in the
// caller's transaction. old is the token of a person's session the browser already held: when it is a live session it ends,
// whatever Organization it was bound to (one browser holds one person's session), and is recorded in that Organization's ledger
// only when it is this one.
func (s *Service) startPersonSession(ctx context.Context, tx tenancy.Tx, person, org, member uuid.UUID, now time.Time, old string) (personStarted, error) {
	return s.startPersonSessionOn(ctx, tx, person, org, member, sessionBasis{provedAt: now, provedBy: provedByPasskey, expiresAt: now.Add(SessionLife)}, old)
}

// The two ways a person proves who they are, as a session's row says it: a passkey, or the word of the connection it came through.
const (
	provedByPasskey  = "passkey"
	provedByProvider = "provider"
)

// sessionBasis is what a session stands on: when the person last proved who they are and how, when it ends whatever happens, and the
// connection it came through, nil when it began with a passkey. A session that began at a provider and was stepped up with a passkey
// has a connection and a passkey's proof.
type sessionBasis struct {
	provedAt, expiresAt time.Time
	provedBy            string
	connection          *uuid.UUID
}

// startPersonSessionOn is startPersonSession for a session that stands on b.
func (s *Service) startPersonSessionOn(ctx context.Context, tx tenancy.Tx, person, org, member uuid.UUID, b sessionBasis, old string) (personStarted, error) {
	var out personStarted
	if id, secret, ok := parseToken(old); ok {
		row, err := accessdb.New(tx).GetPersonSession(ctx, id)
		switch {
		case tenancy.IsNoRows(err):
		case err != nil:
			return personStarted{}, err
		case row.EndedAt == nil:
			plain, oerr := s.open(ctx, tx, s.cols.personSession, row.ID, row.VerifierSealed)
			if oerr != nil {
				return personStarted{}, oerr
			}
			if sameVerifier(verifier(purposeSession, secret), plain) {
				if err = s.endPersonSession(ctx, tx, row.PersonID, row.ID, endRotated); errors.Is(err, ErrNotFound) {
					break // it ended since it was read, and whatever ended it recorded that
				} else if err != nil {
					return personStarted{}, err
				}
				ended := entry.Entry{Kind: KindMemberSessionEnded, Target: memberRef(row.MemberID), Facts: map[string]any{"session": row.ID, "reason": endRotated}}
				if row.OrganizationID == org {
					out.entries = append(out.entries, ended)
				} else if err = s.Notify(ctx, tx, Notice{Org: row.OrganizationID, Kind: ended.Kind, Target: ended.Target, Facts: ended.Facts}); err != nil {
					return personStarted{}, err
				}
			}
		}
	}
	id, secret, token, err := newToken()
	if err != nil {
		return personStarted{}, err
	}
	sealed, err := s.seal(ctx, tx, s.cols.personSession, id, verifier(purposeSession, secret))
	clear(secret)
	if err != nil {
		return personStarted{}, err
	}
	err = accessdb.New(tx).InsertPersonSession(ctx, accessdb.InsertPersonSessionParams{
		ID: id, PersonID: person, OrganizationID: org, MemberID: member, VerifierSealed: sealed, AuthenticatedAt: b.provedAt, CreatedAt: s.clock.Now(), ExpiresAt: b.expiresAt, ConnectionID: b.connection, ProvedBy: b.provedBy,
	})
	if err != nil {
		return personStarted{}, err
	}
	s.fallback.good(id) // a new session is read before a stranger's guess
	out.session, out.token = id, token
	out.entries = append(out.entries, entry.Entry{Kind: KindMemberSession, Target: memberRef(member), Facts: map[string]any{"session": id}})
	return out, nil
}

// endPersonSession ends a session of the person and writes the row of the feed, in the caller's transaction. A session that has
// ended, or is another person's, is ErrNotFound.
func (s *Service) endPersonSession(ctx context.Context, tx tenancy.Tx, person, session uuid.UUID, reason string) error {
	q := accessdb.New(tx)
	n, err := q.EndPersonSession(ctx, accessdb.EndPersonSessionParams{ID: session, PersonID: person, Now: s.clock.Now(), Reason: reason})
	if err != nil {
		return err
	}
	if n != 1 {
		return ErrNotFound
	}
	if err = writeFeed(ctx, tx, accessdb.InsertPersonFeedRowParams{Kind: feedPersonSession, SessionID: &session}); err != nil {
		return err
	}
	s.cache.dropSession(session)
	return nil
}

// endPersonSessions ends every session of the person and writes the row of the feed, in the caller's transaction.
func (s *Service) endPersonSessions(ctx context.Context, tx tenancy.Tx, person uuid.UUID, reason string) (map[uuid.UUID]int64, error) {
	orgs, err := accessdb.New(tx).EndPersonSessions(ctx, accessdb.EndPersonSessionsParams{PersonID: person, Keep: uuid.Nil, Now: s.clock.Now(), Reason: reason})
	if err != nil {
		return nil, err
	}
	if err = writeFeed(ctx, tx, accessdb.InsertPersonFeedRowParams{Kind: feedPerson, PersonID: &person}); err != nil {
		return nil, err
	}
	s.cache.dropOperator(person)
	ended := map[uuid.UUID]int64{}
	for _, org := range orgs {
		ended[org]++
	}
	return ended, nil
}

// writeFeed writes a row of the people's feed in the caller's transaction.
func writeFeed(ctx context.Context, tx tenancy.Tx, p accessdb.InsertPersonFeedRowParams) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	p.ID = id
	return accessdb.New(tx).InsertPersonFeedRow(ctx, p)
}

func withTarget(e entry.Entry, t entry.Ref) entry.Entry {
	e.Target = t
	return e
}
