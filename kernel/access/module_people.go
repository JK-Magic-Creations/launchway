package access

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// InvitationText is the body of the start of an acceptance: the invitation, as its link carries it after #.
type InvitationText struct {
	Invitation string `json:"invitation"`
}

// MemberSignIn is the body of the start of a member's sign-in.
type MemberSignIn struct {
	Organization string `json:"organization"`
}

// MemberOrganization names the Organization a member's session is for.
type MemberOrganization struct {
	ID   uuid.UUID `json:"id"`
	Slug string    `json:"slug"`
}

// MemberMe is the answer of who-am-I for a member.
type MemberMe struct {
	Member uuid.UUID `json:"member"`
	Name   string    `json:"name,omitempty"`
	// Organization is the one the session is for, so a client never asks the person to type its slug.
	Organization    MemberOrganization `json:"organization"`
	Role            string             `json:"role"`
	Session         uuid.UUID          `json:"session"`
	AuthenticatedAt time.Time          `json:"authenticated_at"`
	ProvedBy        string             `json:"proved_by"`
	// Passkeys is how many passkeys the person holds. With one, its loss locks the person out: a client asks for a second.
	Passkeys int `json:"passkeys"`
}

// MemberJSON is a member in an answer.
type MemberJSON struct {
	ID uuid.UUID `json:"id"`
	// Name is the one the member goes by in this Organization, left out for one who has none yet.
	Name     string    `json:"name,omitempty"`
	Role     string    `json:"role"`
	State    string    `json:"state"`
	Origin   string    `json:"origin"`
	JoinedAt time.Time `json:"joined_at"`
}

// MemberPage is a page of members.
type MemberPage struct {
	Items      []MemberJSON `json:"items"`
	NextCursor *string      `json:"next_cursor,omitempty"`
}

// RoleChange is the body of a change of role.
type RoleChange struct {
	Role string `json:"role"`
}

// registerPeople binds the handlers of people and members.
func (s *Service) registerPeople(r *api.Registry) error {
	return errors.Join(
		api.Handle(r, "startInvitation", s.startInvitation),
		api.Handle(r, "finishInvitation", s.finishInvitation),
		api.Handle(r, "startMemberSignIn", s.startMemberSignIn),
		api.Handle(r, "finishMemberSignIn", s.finishMemberSignIn),
		api.Handle(r, "startMemberRecovery", s.startMemberRecovery),
		api.Handle(r, "finishMemberRecovery", s.finishMemberRecovery),
		api.Handle(r, "signOutMember", s.signOutMember),
		api.Handle(r, "getMemberMe", s.memberMe),
		api.Handle(r, "listMemberSessions", s.listMemberSessions),
		api.Handle(r, "revokeMemberSession", s.revokeMemberSession),
		api.Handle(r, "startMemberStepUp", s.startMemberStepUp),
		api.Handle(r, "finishMemberStepUp", s.finishMemberStepUp),
		api.Handle(r, "listMemberPasskeys", s.listMemberPasskeys),
		api.Handle(r, "startMemberPasskey", s.startMemberPasskey),
		api.Handle(r, "finishMemberPasskey", s.finishMemberPasskey),
		api.Handle(r, "removeMemberPasskey", s.removeMemberPasskey),
		api.Handle(r, "listMemberSSHKeys", s.listMemberSSHKeys),
		api.Handle(r, "addMemberSSHKey", s.addMemberSSHKey),
		api.Handle(r, "removeMemberSSHKey", s.removeMemberSSHKey),
		api.HandlePart(r, "listMembers", s.listMembers),
		api.HandlePart(r, "changeMemberRole", s.changeMemberRole),
		api.Handle(r, "renameMember", s.renameMember),
		api.HandlePart(r, "listInvitations", s.listInvitations),
		api.HandlePart(r, "inviteMember", s.inviteMember),
		api.HandlePart(r, "reissueInvitation", s.reissueInvitation),
		api.HandlePart(r, "withdrawInvitation", s.withdrawInvitation),
	)
}

// ceremonyStarted sets the ceremony's cookie of a ceremony bound to the browser.
func ceremonyStarted[T any](call *api.Call, st Started, err error, pick func(Started) *T) (T, error) {
	var zero T
	if err != nil {
		return zero, answer(err)
	}
	if err = call.SetCookie(PersonCeremonyCookie, st.Cookie, CeremonyLife); err != nil {
		return zero, err
	}
	return *pick(st), nil
}

func creation(st Started) *CreationOptions { return st.Create }
func request(st Started) *RequestOptions   { return st.Request }

// memberSignedIn sets the member's session cookie and clears the ceremony's.
func memberSignedIn(call *api.Call, token string, err error) (api.None, error) {
	if err != nil {
		return api.None{}, answer(err)
	}
	call.SetStatus(204)
	return api.None{}, errors.Join(call.SetCookie(PersonCookie, token, SessionLife), call.SetCookie(PersonCeremonyCookie, "", 0))
}

func (s *Service) startInvitation(ctx context.Context, call *api.Call, in InvitationText) (CreationOptions, error) {
	st, err := s.StartAcceptance(ctx, call.ClientAddress(), in.Invitation)
	return ceremonyStarted(call, st, err, creation)
}

func (s *Service) finishInvitation(ctx context.Context, call *api.Call, in RegistrationRequest) (api.None, error) {
	cookie, _ := call.Cookie(PersonCeremonyCookie)
	old, _ := call.Cookie(PersonCookie)
	operator, _ := call.Cookie(SessionCookie)
	token, err := s.FinishAcceptance(ctx, cookie, in.Credential, old, s.operatorOf(ctx, operator))
	return memberSignedIn(call, token, err)
}

func (s *Service) startMemberSignIn(ctx context.Context, call *api.Call, in MemberSignIn) (RequestOptions, error) {
	st, err := s.StartMemberSignIn(ctx, in.Organization)
	return ceremonyStarted(call, st, err, request)
}

func (s *Service) finishMemberSignIn(ctx context.Context, call *api.Call, in AssertionRequest) (api.None, error) {
	cookie, _ := call.Cookie(PersonCeremonyCookie)
	old, _ := call.Cookie(PersonCookie)
	token, err := s.FinishMemberSignIn(ctx, call.ClientAddress(), cookie, in.Credential, old)
	return memberSignedIn(call, token, err)
}

func (s *Service) startMemberRecovery(ctx context.Context, call *api.Call, in SetupCode) (CreationOptions, error) {
	st, err := s.StartMemberRecovery(ctx, call.ClientAddress(), in.Code)
	return ceremonyStarted(call, st, err, creation)
}

func (s *Service) finishMemberRecovery(ctx context.Context, call *api.Call, in RegistrationRequest) (api.None, error) {
	cookie, _ := call.Cookie(PersonCeremonyCookie)
	old, _ := call.Cookie(PersonCookie)
	token, err := s.FinishMemberRecovery(ctx, cookie, in.Credential, old)
	return memberSignedIn(call, token, err)
}

// caller is the caller's member, from its session; a session that ended since it was checked is unauthenticated.
func (s *Service) caller(ctx context.Context, call *api.Call) (Member, error) {
	m, err := s.memberOfCall(ctx, session(call))
	if errors.Is(err, errSessionGone) || err == nil && m.Member != call.Principal.ID {
		return Member{}, api.ErrUnauthenticated
	}
	if err != nil {
		return Member{}, err
	}
	// A member that is no longer one, or of an Organization being deleted, has no account to look after.
	if _, err = s.roleOf(ctx, m.Org, m.Member); errors.Is(err, errNotMember) {
		return Member{}, api.ErrUnauthenticated
	}
	return m, err
}

func (s *Service) signOutMember(ctx context.Context, call *api.Call, _ Empty) (api.None, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return api.None{}, err
	}
	if err = s.SignOutMember(ctx, m); err != nil && !errors.Is(err, ErrNotFound) {
		return api.None{}, answer(gone(err))
	}
	call.SetStatus(204)
	return api.None{}, call.SetCookie(PersonCookie, "", 0)
}

func (s *Service) memberMe(ctx context.Context, call *api.Call, _ api.None) (MemberMe, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return MemberMe{}, err
	}
	info, err := s.Me(ctx, m)
	if errors.Is(err, errNotMember) {
		return MemberMe{}, api.ErrUnauthenticated
	}
	if err != nil {
		return MemberMe{}, answer(err)
	}
	keys, err := s.MemberPasskeys(ctx, m)
	if err != nil {
		return MemberMe{}, answer(err)
	}
	if s.orgByID == nil {
		return MemberMe{}, answer(ErrConfig)
	}
	org, err := s.orgByID(ctx, m.Org)
	if err != nil {
		return MemberMe{}, answer(gone(err))
	}
	return MemberMe{Member: m.Member, Name: info.Name, Organization: MemberOrganization{ID: m.Org, Slug: org.Slug()}, Role: info.Role, Session: m.Session, AuthenticatedAt: m.AuthTime.UTC(), ProvedBy: provedBy(m), Passkeys: len(keys)}, nil
}

// provedBy is how the caller last proved who they are.
func provedBy(m Member) string {
	if m.Provider != uuid.Nil {
		return provedByProvider
	}
	return provedByPasskey
}

func (s *Service) listMemberSessions(ctx context.Context, call *api.Call, _ api.None) (SessionList, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return SessionList{}, err
	}
	rows, err := s.MemberSessions(ctx, m)
	out := SessionList{Sessions: make([]SessionJSON, 0, len(rows))}
	for _, r := range rows {
		out.Sessions = append(out.Sessions, SessionJSON{ID: r.ID, Current: r.Current, AuthenticatedAt: r.AuthenticatedAt.UTC(), CreatedAt: r.CreatedAt.UTC(), ExpiresAt: r.ExpiresAt.UTC(), LastSeenAt: r.LastSeenAt.UTC()})
	}
	return out, answer(err)
}

func (s *Service) revokeMemberSession(ctx context.Context, call *api.Call, _ api.None) (api.None, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return api.None{}, err
	}
	id, err := uuid.Parse(call.Path("session"))
	if err != nil {
		return api.None{}, answer(ErrNotFound)
	}
	if err = s.RevokeMemberSession(ctx, m, id); err != nil {
		return api.None{}, answer(gone(err))
	}
	call.SetStatus(204)
	if id == m.Session {
		return api.None{}, call.SetCookie(PersonCookie, "", 0)
	}
	return api.None{}, nil
}

func (s *Service) startMemberStepUp(ctx context.Context, call *api.Call, _ Empty) (StartedRequest, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return StartedRequest{}, err
	}
	st, err := s.StartMemberStepUp(ctx, m)
	if err != nil {
		return StartedRequest{}, answer(err)
	}
	return StartedRequest{Ceremony: st.Ceremony, Options: *st.Request}, nil
}

func (s *Service) finishMemberStepUp(ctx context.Context, call *api.Call, in CeremonyAssertion) (api.None, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return api.None{}, err
	}
	token, err := s.FinishMemberStepUp(ctx, m, in.Ceremony, in.Credential)
	if err != nil {
		return api.None{}, answer(gone(err))
	}
	call.SetStatus(204)
	return api.None{}, call.SetCookie(PersonCookie, token, SessionLife)
}

func (s *Service) listMemberPasskeys(ctx context.Context, call *api.Call, _ api.None) (PasskeyList, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return PasskeyList{}, err
	}
	rows, err := s.MemberPasskeys(ctx, m)
	return passkeyList(rows), answer(err)
}

// passkeyList is the answer of a list of passkeys.
func passkeyList(rows []PasskeyInfo) PasskeyList {
	out := PasskeyList{Passkeys: make([]PasskeyJSON, 0, len(rows))}
	for _, r := range rows {
		p := PasskeyJSON{ID: r.ID, Algorithm: r.Algorithm, AAGUID: r.AAGUID, BackupEligible: r.BackupEligible, BackedUp: r.BackedUp, CreatedAt: r.CreatedAt.UTC()}
		if r.LastUsedAt != nil {
			t := r.LastUsedAt.UTC()
			p.LastUsedAt = &t
		}
		out.Passkeys = append(out.Passkeys, p)
	}
	return out
}

func (s *Service) startMemberPasskey(ctx context.Context, call *api.Call, _ Empty) (StartedCreation, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return StartedCreation{}, err
	}
	st, err := s.StartMemberPasskey(ctx, m)
	if err != nil {
		return StartedCreation{}, answer(err)
	}
	return StartedCreation{Ceremony: st.Ceremony, Options: *st.Create}, nil
}

func (s *Service) finishMemberPasskey(ctx context.Context, call *api.Call, in CeremonyRegistration) (api.None, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return api.None{}, err
	}
	if err = s.FinishMemberPasskey(ctx, m, in.Ceremony, in.Credential); err != nil {
		return api.None{}, answer(gone(err))
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (s *Service) removeMemberPasskey(ctx context.Context, call *api.Call, _ api.None) (api.None, error) {
	return s.removeOwned(ctx, call, "passkey", s.RemoveMemberPasskey)
}

// removeOwned removes the credential of the caller's person that the path names, with what removes one: a passkey, an SSH key. One that
// is another person's, or none, is not found.
func (s *Service) removeOwned(ctx context.Context, call *api.Call, name string, remove func(context.Context, Member, uuid.UUID) error) (api.None, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return api.None{}, err
	}
	id, err := uuid.Parse(call.Path(name))
	if err != nil {
		return api.None{}, answer(ErrNotFound)
	}
	if err = remove(ctx, m, id); err != nil {
		return api.None{}, answer(gone(err))
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (s *Service) listMembers(ctx context.Context, call *api.PartCall, _ api.None) (MemberPage, error) {
	page, err := call.Page()
	if err != nil {
		return MemberPage{}, err
	}
	after := uuid.Nil
	if len(page.After) == 1 {
		if after, err = uuid.Parse(page.After[0]); err != nil {
			return MemberPage{}, api.ErrCursor
		}
	}
	rows, err := s.ListMembers(ctx, call.Tx, call.Scope, after, page.Fetch())
	if err != nil {
		return MemberPage{}, err
	}
	items, next, err := api.Paginate(page, rows, func(m MemberInfo) []string { return []string{m.ID.String()} })
	if err != nil {
		return MemberPage{}, err
	}
	out := MemberPage{Items: make([]MemberJSON, 0, len(items)), NextCursor: next}
	for _, m := range items {
		out.Items = append(out.Items, MemberJSON{ID: m.ID, Name: m.Name, Role: m.Role, State: m.State, Origin: m.Origin, JoinedAt: m.JoinedAt.UTC()})
	}
	return out, nil
}

func (s *Service) changeMemberRole(ctx context.Context, call *api.PartCall, in RoleChange) (api.None, error) {
	id, err := uuid.Parse(call.Path("member"))
	if err != nil {
		return api.None{}, answer(ErrNotFound)
	}
	if _, err = s.ChangeRole(ctx, call.Tx, call.Scope, id, in.Role); err != nil {
		return api.None{}, answer(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}
