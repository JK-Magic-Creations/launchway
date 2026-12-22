package access

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

// MemberInvite is the body of an invitation: the role it gives and the name the new member starts with.
type MemberInvite struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

// MemberInvitationJSON is an invitation in an answer: never its link.
type MemberInvitationJSON struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name,omitempty"`
	Role      string    `json:"role"`
	InvitedBy uuid.UUID `json:"invited_by"`
	CreatedAt time.Time `json:"created_at"`
	ExpiresAt time.Time `json:"expires_at"`
}

// MemberInvitationList is the answer of the list of invitations.
type MemberInvitationList struct {
	Invitations []MemberInvitationJSON `json:"invitations"`
}

// IssuedMemberInvitation is an invitation that was just made. The link is in the first answer only: a retry under the same
// Idempotency-Key is answered from the retry record, which never holds it, with what is not secret and a note.
type IssuedMemberInvitation struct {
	Invitation MemberInvitationJSON `json:"invitation"`
	Link       string               `json:"link,omitempty"`
	Note       string               `json:"note,omitempty"`
}

// invitationRetryNote is what a retry is told in place of the link.
const invitationRetryNote = "The link is shown once, in the first answer to this request, and is not kept anywhere it could be shown again. Give the invitation a new link if it was lost."

// OpenInvitationJSON is what the page of a link shows before the person accepts.
type OpenInvitationJSON struct {
	Organization string               `json:"organization"`
	Role         string               `json:"role"`
	Name         string               `json:"name,omitempty"`
	ExpiresAt    time.Time            `json:"expires_at"`
	Providers    []SignInProviderJSON `json:"providers"`
}

// ProviderInvitation is the body of the start of an acceptance with an account at a provider.
type ProviderInvitation struct {
	Invitation string    `json:"invitation"`
	Connection uuid.UUID `json:"connection"`
	ReturnTo   string    `json:"return_to,omitempty"`
}

// MemberNameChange is the body of a change of the caller's name.
type MemberNameChange struct {
	Name string `json:"name"`
}

// registerInvitations binds the handlers whoever holds an invitation's link calls.
func (s *Service) registerInvitations(r *api.Registry) error {
	return errors.Join(
		api.Handle(r, "readInvitation", s.readInvitation),
		api.Handle(r, "startInvitationWithPasskey", s.startInvitationWithPasskey),
		api.Handle(r, "finishInvitationWithPasskey", s.finishInvitationWithPasskey),
		api.Handle(r, "startInvitationWithProvider", s.startInvitationWithProvider),
	)
}

// invitationAnswer turns an error of the invitations into the API's.
func invitationAnswer(err error) error {
	switch {
	case errors.Is(err, ErrMemberName):
		return api.NewError("unprocessable", fmt.Sprintf("Give a name of 1 to %d characters, on one line.", MemberNameLength))
	case errors.Is(err, ErrInvitationLimit):
		return api.NewError("unprocessable", fmt.Sprintf("An Organization may hold at most %d invitations: withdraw one first.", MaxInvitations))
	case errors.Is(err, ErrAlreadyMember):
		return api.NewError("conflict", "You are a member of this Organization already: sign in to it. The invitation is still open.")
	case errors.Is(err, ErrBeyondOwnRole):
		return api.NewError("unprocessable", "This role holds a right your own role does not: ask an Owner.")
	}
	return answer(err)
}

func invitationJSON(i MemberInvitation) MemberInvitationJSON { return MemberInvitationJSON(i) }

func (s *Service) readInvitation(ctx context.Context, call *api.Call, in InvitationText) (OpenInvitationJSON, error) {
	inv, err := s.ReadInvitation(ctx, call.ClientAddress(), in.Invitation)
	if err != nil {
		return OpenInvitationJSON{}, invitationAnswer(err)
	}
	out := OpenInvitationJSON{Organization: inv.Organization, Role: inv.Role, Name: inv.Name, ExpiresAt: inv.ExpiresAt, Providers: make([]SignInProviderJSON, 0, len(inv.Providers))}
	for _, p := range inv.Providers {
		out.Providers = append(out.Providers, SignInProviderJSON(p))
	}
	return out, nil
}

func (s *Service) startInvitationWithPasskey(ctx context.Context, call *api.Call, in InvitationText) (RequestOptions, error) {
	st, err := s.StartHeldAcceptance(ctx, call.ClientAddress(), in.Invitation)
	return ceremonyStarted(call, st, err, request)
}

func (s *Service) finishInvitationWithPasskey(ctx context.Context, call *api.Call, in AssertionRequest) (api.None, error) {
	cookie, _ := call.Cookie(PersonCeremonyCookie)
	old, _ := call.Cookie(PersonCookie)
	operator, _ := call.Cookie(SessionCookie)
	token, err := s.FinishHeldAcceptance(ctx, cookie, in.Credential, old, s.operatorOf(ctx, operator))
	if err != nil {
		return api.None{}, invitationAnswer(err)
	}
	return memberSignedIn(call, token, nil)
}

func (s *Service) startInvitationWithProvider(ctx context.Context, call *api.Call, in ProviderInvitation) (ProviderTripJSON, error) {
	t, err := s.StartProviderAcceptance(ctx, call.ClientAddress(), in.Invitation, in.Connection, in.ReturnTo)
	return tripStarted(call, t, err)
}

func (s *Service) renameMember(ctx context.Context, call *api.Call, in MemberNameChange) (api.None, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return api.None{}, err
	}
	if err = s.RenameMember(ctx, m, in.Name); err != nil {
		return api.None{}, invitationAnswer(gone(err))
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (s *Service) listInvitations(ctx context.Context, call *api.PartCall, _ api.None) (MemberInvitationList, error) {
	rows, err := s.MemberInvitations(ctx, call.Tx, call.Scope)
	if err != nil {
		return MemberInvitationList{}, invitationAnswer(err)
	}
	out := MemberInvitationList{Invitations: make([]MemberInvitationJSON, 0, len(rows))}
	for _, r := range rows {
		out.Invitations = append(out.Invitations, invitationJSON(r))
	}
	return out, nil
}

// managesMembers refuses a change of who belongs to the Organization that does not come from a person who has just used a passkey. What
// is made here outlives the session and the connection to a provider, so a provider's word is not enough (IAM-68).
func managesMembers(call *api.PartCall) error {
	if err := onlyBySession(call.Principal); err != nil {
		return err
	}
	if err := provedByPasskeyCaller(call.Principal); err != nil {
		return invitationAnswer(err)
	}
	return nil
}

func (s *Service) inviteMember(ctx context.Context, call *api.PartCall, in MemberInvite) (IssuedMemberInvitation, error) {
	if err := managesMembers(call); err != nil {
		return IssuedMemberInvitation{}, err
	}
	inv, link, err := s.InviteMember(ctx, call.Tx, call.Scope, call.Principal.ID, in.Name, in.Role)
	return s.issued(call, inv, link, err)
}

func (s *Service) reissueInvitation(ctx context.Context, call *api.PartCall, _ Empty) (IssuedMemberInvitation, error) {
	if err := managesMembers(call); err != nil {
		return IssuedMemberInvitation{}, err
	}
	id, err := uuid.Parse(call.Path("invitation"))
	if err != nil {
		return IssuedMemberInvitation{}, answer(ErrNotFound)
	}
	inv, link, err := s.ReissueInvitation(ctx, call.Tx, call.Scope, call.Principal.ID, id)
	return s.issued(call, inv, link, err)
}

func (s *Service) issued(call *api.PartCall, inv MemberInvitation, link Invitation, err error) (IssuedMemberInvitation, error) {
	if err != nil {
		return IssuedMemberInvitation{}, invitationAnswer(err)
	}
	// The retry record outlives the invitation, and the name must not outlive a wish that it is forgotten.
	kept := invitationJSON(inv)
	kept.Name = ""
	if err = api.KeepAnswerAs(call.Call, IssuedMemberInvitation{Invitation: kept, Note: invitationRetryNote}); err != nil {
		return IssuedMemberInvitation{}, err
	}
	call.SetStatus(201)
	return IssuedMemberInvitation{Invitation: invitationJSON(inv), Link: s.rp.Origin + "/join#" + link.Link}, nil
}

func (s *Service) withdrawInvitation(ctx context.Context, call *api.PartCall, _ api.None) (api.None, error) {
	if err := managesMembers(call); err != nil {
		return api.None{}, err
	}
	id, err := uuid.Parse(call.Path("invitation"))
	if err != nil {
		return api.None{}, answer(ErrNotFound)
	}
	if err = s.WithdrawInvitation(ctx, call.Tx, call.Scope, call.Principal.ID, id); err != nil {
		return api.None{}, invitationAnswer(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}
