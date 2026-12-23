package access

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

const (
	// MaxInvitations is how many invitations of members an Organization holds at once, those that ran out not long ago with them.
	MaxInvitations = 100
	// MemberNameLength is the most characters a member's name has.
	MemberNameLength = 80
	// invitationKept is how long an invitation that ran out is still listed, so that whoever made it sees why nobody came.
	invitationKept = 7 * 24 * time.Hour
	// originInvited is how a member came who accepted another member's invitation.
	originInvited = "invited"
)

// The kinds of the entries about invitations and names. None holds a name: the ledger outlives the member.
const (
	KindInvitationWithdrawn entry.Kind = "access.invitation.withdrawn"
	KindMemberRenamed       entry.Kind = "access.member.renamed"
)

// The ways an invitation ends without being used.
const (
	invitationWithdrawn   = "withdrawn"
	invitationRoleChanged = "inviter_role_changed"
)

// Errors of the invitations and names.
var (
	// ErrMemberName: a name is 1 to MemberNameLength characters on one line, with no space at an end.
	ErrMemberName = errors.New("access: not a name a member can have")
	// ErrInvitationLimit: the Organization holds MaxInvitations invitations.
	ErrInvitationLimit = errors.New("access: the Organization holds as many invitations as it may")
	// ErrAlreadyMember: the person who accepts an invitation is a member of the Organization.
	ErrAlreadyMember = errors.New("access: the person is a member of the Organization already")
	// ErrBeyondOwnRole: a member gives, takes or changes a role that holds a right their own does not.
	ErrBeyondOwnRole = errors.New("access: the role holds a right the caller's own role does not")
)

// memberName is the name a person typed, without the spaces around it. A character that does not print is refused: it could make one
// name look like another's.
func memberName(typed string) (string, error) {
	name := strings.TrimSpace(typed)
	if n := utf8.RuneCountInString(name); !utf8.ValidString(name) || n == 0 || n > MemberNameLength || strings.ContainsFunc(name, func(r rune) bool { return !unicode.IsPrint(r) }) {
		return "", ErrMemberName
	}
	return name, nil
}

// setName keeps the name of a member, sealed under the Organization's key.
func (s *Service) setName(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, member uuid.UUID, name string) error {
	sealed, err := s.keys.Seal(ctx, tx, scope, s.cols.memberName, member, []byte(name))
	if err != nil {
		return err
	}
	return memberdb.New(tx).SetMemberName(ctx, memberdb.SetMemberNameParams{OrgID: scope.Organization().ID(), ID: member, NameSealed: sealed})
}

// openName opens a sealed name; no name is the empty one.
func (s *Service) openName(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, col crypt.Column, row uuid.UUID, sealed crypt.Sealed) (string, error) {
	if sealed.IsZero() {
		return "", nil
	}
	plain, err := s.keys.Open(ctx, tx, scope, col, row, sealed)
	return string(plain), err
}

// MemberInvitation is an invitation a member made, as the Organization sees it: never its link.
type MemberInvitation struct {
	ID        uuid.UUID
	Name      string
	Role      string
	InvitedBy uuid.UUID
	CreatedAt time.Time
	ExpiresAt time.Time
}

// inviter locks the caller's member, so that a removal or a change of role beside the invitation waits for it and then ends it, and
// refuses (ErrBeyondOwnRole) a role that holds a right the member's own, as it is now, does not.
func (s *Service) inviter(ctx context.Context, tx tenancy.Tx, org, by uuid.UUID, role string) error {
	row, err := memberdb.New(tx).LockMember(ctx, memberdb.LockMemberParams{OrgID: org, ID: by})
	if tenancy.IsNoRows(err) || err == nil && row.State != "active" {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	if !s.roleWithin(role, row.Role) {
		return ErrBeyondOwnRole
	}
	return nil
}

// InviteMember makes an invitation for one person, in the transaction given: the role, the name they start with and a link that works
// once, for InvitationLife. The link is in the answer and nowhere else.
func (s *Service) InviteMember(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, by uuid.UUID, typed, role string) (MemberInvitation, Invitation, error) {
	name, err := memberName(typed)
	if err != nil {
		return MemberInvitation{}, Invitation{}, err
	}
	if !slices.Contains(MemberRoles(), role) {
		return MemberInvitation{}, Invitation{}, ErrRole
	}
	org := scope.Organization().ID()
	if err = s.inviter(ctx, tx, org, by, role); err != nil {
		return MemberInvitation{}, Invitation{}, err
	}
	q := memberdb.New(tx)
	if err = q.LockMemberInvitationCount(ctx, org); err != nil {
		return MemberInvitation{}, Invitation{}, err
	}
	n, err := q.CountMemberInvitations(ctx, org)
	if err != nil {
		return MemberInvitation{}, Invitation{}, err
	}
	if n >= MaxInvitations {
		return MemberInvitation{}, Invitation{}, ErrInvitationLimit
	}
	return s.issueMember(ctx, tx, scope, by, name, role, false)
}

// issueMember stores an invitation with a new id and a new secret, and records it.
func (s *Service) issueMember(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, by uuid.UUID, name, role string, replaces bool) (MemberInvitation, Invitation, error) {
	org := scope.Organization().ID()
	id, secret, _, err := newToken()
	if err != nil {
		return MemberInvitation{}, Invitation{}, err
	}
	defer clear(secret)
	sealedName, err := s.keys.Seal(ctx, tx, scope, s.cols.memberInvitationName, id, []byte(name))
	if err != nil {
		return MemberInvitation{}, Invitation{}, err
	}
	sealed, err := s.keys.Seal(ctx, tx, scope, s.cols.memberInvitation, id, verifier(purposeInvitation, secret))
	if err != nil {
		return MemberInvitation{}, Invitation{}, err
	}
	now := s.clock.Now().UTC()
	inv := MemberInvitation{ID: id, Role: role, Name: name, InvitedBy: by, CreatedAt: now, ExpiresAt: now.Add(InvitationLife)}
	if err = memberdb.New(tx).InsertMemberInvitation(ctx, memberdb.InsertMemberInvitationParams{
		OrgID: org, ID: id, Role: role, NameSealed: sealedName, VerifierSealed: sealed, InvitedBy: by, CreatedAt: now, ExpiresAt: inv.ExpiresAt,
	}); err != nil {
		return MemberInvitation{}, Invitation{}, err
	}
	if s.jobs != nil {
		if err = s.jobs.Subscribe(ctx, tx, scope, SweepMembersKind); err != nil {
			return MemberInvitation{}, Invitation{}, err
		}
	}
	err = s.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindInvitationIssued, Target: invitationRef(id), Facts: map[string]any{
		"invitation": id, "role": role, "purpose": originInvited, "voided_previous": replaces, "expires_at": inv.ExpiresAt,
	}})
	return inv, Invitation{Link: invitationText(org, id, secret), ExpiresAt: inv.ExpiresAt}, err
}

func invitationRef(id uuid.UUID) entry.Ref { return entry.Ref{Kind: "invitation", ID: id} }

// MemberInvitations lists the invitations of the Organization that are open, and those that ran out in the last week, oldest first.
func (s *Service) MemberInvitations(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) ([]MemberInvitation, error) {
	rows, err := memberdb.New(tx).ListMemberInvitations(ctx, scope.Organization().ID())
	if err != nil {
		return nil, err
	}
	out := make([]MemberInvitation, 0, len(rows))
	for _, r := range rows {
		if s.clock.Now().Sub(r.ExpiresAt) > invitationKept {
			continue
		}
		name, oerr := s.openName(ctx, tx, scope, s.cols.memberInvitationName, r.ID, r.NameSealed)
		if oerr != nil {
			return nil, oerr
		}
		out = append(out, MemberInvitation{ID: r.ID, Role: r.Role, Name: name, InvitedBy: r.InvitedBy, CreatedAt: r.CreatedAt.UTC(), ExpiresAt: r.ExpiresAt.UTC()})
	}
	return out, nil
}

// ReissueInvitation puts a new invitation in the place of one: the same role and name, a new id and a new link. An acceptance that began
// with the old link ends with it. The caller answers for it from then on, so it may be no more than their own role.
func (s *Service) ReissueInvitation(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, by, id uuid.UUID) (MemberInvitation, Invitation, error) {
	row, err := s.takeInvitation(ctx, tx, scope, by, id)
	if err != nil {
		return MemberInvitation{}, Invitation{}, err
	}
	name, err := s.openName(ctx, tx, scope, s.cols.memberInvitationName, id, row.NameSealed)
	if err != nil {
		return MemberInvitation{}, Invitation{}, err
	}
	return s.issueMember(ctx, tx, scope, by, name, row.Role, true)
}

// WithdrawInvitation ends an invitation: its link stops, and so does an acceptance that began with it.
func (s *Service) WithdrawInvitation(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, by, id uuid.UUID) error {
	if _, err := s.takeInvitation(ctx, tx, scope, by, id); err != nil {
		return err
	}
	return s.rec.Record(ctx, tx, scope, withdrawnEntry(id, invitationWithdrawn))
}

func withdrawnEntry(id uuid.UUID, reason string) entry.Entry {
	return entry.Entry{Kind: KindInvitationWithdrawn, Target: invitationRef(id), Facts: map[string]any{"invitation": id, "reason": reason}}
}

// takeInvitation locks an invitation the caller could have made themselves and removes it. One that is not there, or was used, is
// ErrNotFound.
func (s *Service) takeInvitation(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, by, id uuid.UUID) (memberdb.LockMemberInvitationRow, error) {
	org, q := scope.Organization().ID(), memberdb.New(tx)
	// The member first, then the invitation: the order in which a removal takes the two.
	if err := s.inviter(ctx, tx, org, by, RoleViewer); err != nil {
		return memberdb.LockMemberInvitationRow{}, err
	}
	row, err := q.LockMemberInvitation(ctx, memberdb.LockMemberInvitationParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return row, ErrNotFound
	}
	if err != nil {
		return row, err
	}
	if err = s.inviter(ctx, tx, org, by, row.Role); err != nil {
		return row, err
	}
	n, err := q.DeleteMemberInvitation(ctx, memberdb.DeleteMemberInvitationParams{OrgID: org, ID: id})
	if err == nil && n != 1 {
		err = ErrNotFound
	}
	return row, err
}

// withdrawInvitationsBy ends and records the invitations a member made, who may not make them any more, and says how many.
func (s *Service) withdrawInvitationsBy(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, member uuid.UUID, reason string) (int64, error) {
	ids, err := memberdb.New(tx).DeleteMemberInvitationsBy(ctx, memberdb.DeleteMemberInvitationsByParams{OrgID: scope.Organization().ID(), InvitedBy: member})
	if err != nil {
		return 0, err
	}
	for _, id := range ids {
		if err = s.rec.Record(ctx, tx, scope, withdrawnEntry(id, reason)); err != nil {
			return 0, err
		}
	}
	return int64(len(ids)), nil
}

// admission is what a used invitation makes of the person who accepted it.
type admission struct{ role, origin, name string }

// useInvitation uses the invitation, once, for the member: a first Owner's only while the Organization has no member, a member's only
// while whoever made it is a member who could make it now.
func (s *Service) useInvitation(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id, member uuid.UUID) (admission, error) {
	org, q := scope.Organization().ID(), memberdb.New(tx)
	row, err := q.UseMemberInvitation(ctx, memberdb.UseMemberInvitationParams{OrgID: org, ID: id, Now: s.clock.Now()})
	if tenancy.IsNoRows(err) {
		return s.useFirstInvitation(ctx, q, org, id, member)
	}
	if err != nil {
		return admission{}, err
	}
	by, err := q.GetMember(ctx, memberdb.GetMemberParams{OrgID: org, ID: row.InvitedBy})
	if tenancy.IsNoRows(err) || err == nil && (by.State != "active" || !s.roleWithin(row.Role, by.Role)) {
		return admission{}, errRefused
	}
	if err != nil {
		return admission{}, err
	}
	name, err := s.openName(ctx, tx, scope, s.cols.memberInvitationName, id, row.NameSealed)
	return admission{role: row.Role, origin: originInvited, name: name}, err
}

// admit makes the member an invitation gives and the person's membership, and returns the entries of both.
func (s *Service) admit(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, a admission, person, member, invitation, operator uuid.UUID) ([]entry.Entry, error) {
	org := scope.Organization().ID()
	if err := memberdb.New(tx).InsertMember(ctx, memberdb.InsertMemberParams{OrgID: org, ID: member, Role: a.role, Origin: a.origin}); err != nil {
		return nil, err
	}
	if a.name != "" {
		if err := s.setName(ctx, tx, scope, member, a.name); err != nil {
			return nil, err
		}
	}
	err := accessdb.New(tx).InsertMembership(ctx, accessdb.InsertMembershipParams{PersonID: person, OrganizationID: org, MemberID: member})
	if tenancy.IsDuplicate(err) {
		return nil, ErrAlreadyMember
	}
	if err != nil {
		return nil, err
	}
	accepted := map[string]any{"invitation": invitation}
	if operator != uuid.Nil {
		accepted["operator"] = operator
	}
	return []entry.Entry{
		{Kind: KindInvitationAccepted, Target: invitationRef(invitation), Facts: accepted},
		{Kind: KindMemberCreated, Target: memberRef(member), Facts: map[string]any{"role": a.role, "origin": a.origin}},
	}, nil
}

// OpenInvitation is what an invitation's link shows whoever holds it before they accept: where it leads, as what, and the providers of
// the Organization that are on.
type OpenInvitation struct {
	Organization string
	Role         string
	Name         string
	ExpiresAt    time.Time
	Providers    []SignInProvider
}

// ReadInvitation checks an invitation's text as StartAcceptance does, and says what it is.
func (s *Service) ReadInvitation(ctx context.Context, address, text string) (OpenInvitation, error) {
	inv, err := s.triedInvitation(ctx, address, text, "invitation_read")
	if err != nil {
		return OpenInvitation{}, err
	}
	if s.orgByID == nil {
		return OpenInvitation{}, ErrConfig
	}
	org, err := s.orgByID(ctx, inv.org)
	if err != nil {
		return OpenInvitation{}, gone(err)
	}
	out := OpenInvitation{Organization: org.Slug(), Role: inv.role, Name: inv.name, ExpiresAt: inv.expiresAt.UTC()}
	out.Providers, err = s.providersOn(ctx, inv.org)
	return out, err
}

// triedInvitation spends a try of the address and checks the invitation; a refusal is counted in the installation's trail. Only a wrong
// try stays spent, and only against the address: it says nothing against the link, whose secret of 256 bits nobody guesses, so nobody who
// knows a link's id can spoil it for the person it was made for.
func (s *Service) triedInvitation(ctx context.Context, address, text, step string) (checkedInvitation, error) {
	of := ""
	if _, id, _, ok := parseInvitation(text); ok {
		of = id.String()
	}
	if !s.inviteTries.take(address, of, s.clock.Now()) {
		s.refuse(ctx, step)
		return checkedInvitation{}, errRefused
	}
	inv, err := s.checkInvitation(ctx, text)
	if isRefusal(err) {
		s.refuse(ctx, step)
	}
	if err == nil {
		s.inviteTries.give(address, of, s.clock.Now())
	}
	return inv, err
}

// StartHeldAcceptance checks an invitation's text and asks for a passkey the person has already: someone in another Organization of the
// installation stays one person. The answer is the same whoever they are.
func (s *Service) StartHeldAcceptance(ctx context.Context, address, text string) (Started, error) {
	inv, err := s.triedInvitation(ctx, address, text, "invitation_start")
	if err != nil {
		return Started{}, err
	}
	// An acceptance keeps the handle of the passkey it may register. This one registers none, and its handle is nobody's.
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
		o := s.requestOptions(challenge, nil)
		out = Started{Ceremony: id, Cookie: cookie, Request: &o}
		return nil
	})
	return out, err
}

// FinishHeldAcceptance verifies the assertion of an acceptance the browser's cookie names and, in one transaction of the Organization,
// uses the invitation, makes the passkey's person a member and starts their session. A person who is a member already is told so, and the
// invitation stays open.
func (s *Service) FinishHeldAcceptance(ctx context.Context, cookie string, a AssertionJSON, old string, operator uuid.UUID) (string, error) {
	c, err := s.takePersonCeremony(ctx, personAccept, cookie, uuid.Nil)
	var token string
	if err == nil {
		token, err = s.acceptHeld(ctx, c, a, old, operator)
	}
	if isRefusal(err) {
		s.refuse(ctx, "invitation_finish")
	}
	return token, err
}

func (s *Service) acceptHeld(ctx context.Context, c personCeremonyRow, a AssertionJSON, old string, operator uuid.UUID) (string, error) {
	member, err := uuid.NewRandom()
	if err != nil {
		return "", err
	}
	var token string
	err = s.inOrg(ctx, c.org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (context.Context, []entry.Entry, error) {
		adm, aerr := s.useInvitation(ctx, tx, scope, c.invitation, member)
		if aerr != nil {
			return ctx, nil, aerr
		}
		if aerr = lockCookiePerson(ctx, tx, old); aerr != nil {
			return ctx, nil, aerr
		}
		person, aerr := s.assertPerson(ctx, tx, c.challenge, a, uuid.Nil)
		if aerr != nil {
			return ctx, nil, aerr
		}
		if aerr = c.spend(ctx, tx); aerr != nil {
			return ctx, nil, aerr
		}
		// The person's lock: a first passkey made on a provider's word counts the person's Organizations under it.
		if _, aerr = accessdb.New(tx).LockPerson(ctx, person); aerr != nil {
			return ctx, nil, errors.Join(errRefused, aerr)
		}
		entries, aerr := s.admit(ctx, tx, scope, adm, person, member, c.invitation, operator)
		if aerr != nil {
			return ctx, nil, aerr
		}
		st, aerr := s.startPersonSession(ctx, tx, person, c.org, member, s.clock.Now(), old)
		token = st.token
		return asMember(ctx, member, st.session), append(entries, st.entries...), aerr
	}, sessionStart())
	return token, gone(err)
}

// RenameMember gives the caller the name the other members of the Organization know them by.
func (s *Service) RenameMember(ctx context.Context, m Member, typed string) error {
	name, err := memberName(typed)
	if err != nil {
		return err
	}
	return s.byMember(ctx, m, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (context.Context, []entry.Entry, error) {
		// The member is held, so a removal beside this waits, and a name is never given to someone who has left.
		if serr := s.setName(ctx, tx, scope, m.Member, name); serr != nil {
			return ctx, nil, serr
		}
		return ctx, []entry.Entry{{Kind: KindMemberRenamed, Target: memberRef(m.Member), Facts: map[string]any{}}}, nil
	})
}

// invitationSpecs are the kinds of the invitations and names in an Organization's ledger.
func invitationSpecs() []entry.Spec {
	return []entry.Spec{
		{Kind: KindInvitationWithdrawn, Explain: "An invitation was ended before anyone accepted it: withdrawn, or its maker may no longer make it.", Fields: []entry.Field{{Name: "invitation", Type: entry.FieldUUID}, {Name: "reason", Type: entry.FieldString, Max: 40}}},
		{Kind: KindMemberRenamed, Explain: "A member changed the name the other members know them by; never what it was or is.", Fields: []entry.Field{}},
		{Kind: KindMembersSwept, Explain: "Invitations that ran out long ago, and the names of members who left long ago, were removed.", Fields: []entry.Field{{Name: "invitations", Type: entry.FieldInt}, {Name: "names", Type: entry.FieldInt}}},
	}
}
