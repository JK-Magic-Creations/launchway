package access

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/idprovider"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// IdentityConnectionJSON is a connected provider in an answer: never its client secret.
type IdentityConnectionJSON struct {
	ID        uuid.UUID  `json:"id"`
	Name      string     `json:"name"`
	Issuer    string     `json:"issuer"`
	ClientID  string     `json:"client_id"`
	Return    string     `json:"return_address"`
	State     string     `json:"state"`
	CreatedAt time.Time  `json:"created_at"`
	CheckedAt *time.Time `json:"checked_at,omitempty"`
}

// IdentityConnectionList is the answer of the list of connected providers.
type IdentityConnectionList struct {
	Connections []IdentityConnectionJSON `json:"connections"`
}

// IdentityConnectionAdd is the body of the connection of a provider.
type IdentityConnectionAdd struct {
	Name         string `json:"name"`
	Issuer       string `json:"issuer"`
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// IdentityCredentials is the body of the replacement of a connection's credentials.
type IdentityCredentials struct {
	ClientID     string `json:"client_id"`
	ClientSecret string `json:"client_secret"`
}

// SignInProviderJSON is a provider on a sign-in page.
type SignInProviderJSON struct {
	Connection uuid.UUID `json:"connection"`
	Name       string    `json:"name"`
}

// SignInProviderList is the answer of the list of providers of a sign-in page.
type SignInProviderList struct {
	Providers []SignInProviderJSON `json:"providers"`
}

// ProviderSignInRequest is the body of the start of a sign-in through a provider.
type ProviderSignInRequest struct {
	Organization string    `json:"organization"`
	Connection   uuid.UUID `json:"connection"`
	ReturnTo     string    `json:"return_to,omitempty"`
}

// ProviderTripStart is the body of the start of a link or a step-up.
type ProviderTripStart struct {
	Connection uuid.UUID `json:"connection"`
	ReturnTo   string    `json:"return_to,omitempty"`
}

// ProviderTripJSON is the answer of the start of a trip to a provider.
type ProviderTripJSON struct {
	Address string `json:"address"`
}

// ProviderReturnRequest is the body of the end of a trip to a provider.
type ProviderReturnRequest struct {
	Organization uuid.UUID `json:"organization"`
	Connection   uuid.UUID `json:"connection"`
	State        string    `json:"state"`
	Code         string    `json:"code,omitempty"`
	Issuer       string    `json:"issuer,omitempty"`
	Error        string    `json:"error,omitempty"`
}

// ProviderDoneJSON is the answer of the end of a trip to a provider.
type ProviderDoneJSON struct {
	Kind     string `json:"kind"`
	ReturnTo string `json:"return_to"`
}

// MemberIdentityJSON is an account of a member at a provider in an answer.
type MemberIdentityJSON struct {
	ID         uuid.UUID `json:"id"`
	Connection uuid.UUID `json:"connection"`
	Name       string    `json:"name"`
	Issuer     string    `json:"issuer"`
	State      string    `json:"state"`
	LinkedAt   time.Time `json:"linked_at"`
}

// MemberIdentityList is the answer of the list of a member's accounts.
type MemberIdentityList struct {
	Identities []MemberIdentityJSON `json:"identities"`
}

// registerIdentity binds the handlers of the providers and of the accounts at them.
func (s *Service) registerIdentity(r *api.Registry) error {
	return errors.Join(
		api.Handle(r, "listSignInProviders", s.listSignInProviders),
		api.Handle(r, "startProviderSignIn", s.startProviderSignIn),
		api.Handle(r, "finishProviderTrip", s.finishProviderTrip),
		api.Handle(r, "startProviderStepUp", s.startProviderStepUp),
		api.Handle(r, "listMemberIdentities", s.listMemberIdentities),
		api.Handle(r, "startIdentityLink", s.startIdentityLink),
		api.Handle(r, "removeMemberIdentity", s.removeMemberIdentity),
		api.HandlePart(r, "listIdentityConnections", s.listIdentityConnections),
		api.HandlePart(r, "addIdentityConnection", s.addIdentityConnection),
		api.HandlePart(r, "replaceIdentityConnectionCredentials", s.replaceIdentityConnectionCredentials),
		api.HandlePart(r, "turnOnIdentityConnection", s.turnOnIdentityConnection),
		api.HandlePart(r, "turnOffIdentityConnection", s.turnOffIdentityConnection),
		api.HandlePart(r, "removeIdentityConnection", s.removeIdentityConnection),
	)
}

// identityAnswer turns an error of the providers into the API's. A provider that cannot be used now is unavailable, never a refusal:
// the person is told that a passkey still works.
func identityAnswer(err error) error {
	var bad *ConnectionError
	var down *idprovider.Problem
	switch {
	case errors.As(err, &bad):
		return api.NewError("unprocessable", bad.Reason)
	case errors.As(err, &down):
		return api.NewError("unavailable", "The identity provider cannot be used now. Try again, or sign in with your passkey.").WithRetryAfter(5).WithCause(err)
	case errors.Is(err, ErrNotFresh):
		return api.NewError("unprocessable", "The provider did not say that you have just signed in there, so this proves nothing. Sign out at the provider and try again, or use your passkey. If it stays so, the provider does not send auth_time.")
	case errors.Is(err, ErrLastWayIn):
		return api.NewError("conflict", "This would remove the last way to sign in: add a passkey first.")
	case errors.Is(err, ErrIdentityTaken):
		return api.NewError("conflict", "This account is linked to a member already, or you have linked another account at this provider: remove that link first.")
	case errors.Is(err, ErrConnectionName):
		return api.NewError("already_exists", "The Organization has a connection with this name.")
	}
	return answer(err)
}

func stateOf(on bool) string {
	if on {
		return connectionOn
	}
	return connectionOff
}

func connectionJSON(c IdentityConnection) IdentityConnectionJSON {
	return IdentityConnectionJSON{ID: c.ID, Name: c.Name, Issuer: c.Issuer, ClientID: c.ClientID, Return: c.Return, State: stateOf(c.On), CreatedAt: c.CreatedAt.UTC(), CheckedAt: utcOf(c.CheckedAt)}
}

func (s *Service) listIdentityConnections(ctx context.Context, call *api.PartCall, _ api.None) (IdentityConnectionList, error) {
	org := call.Scope.Organization().ID()
	rows, err := s.ListIdentityConnections(ctx, call.Tx, org)
	if err != nil {
		return IdentityConnectionList{}, identityAnswer(err)
	}
	out := IdentityConnectionList{Connections: make([]IdentityConnectionJSON, 0, len(rows))}
	for _, c := range rows {
		out.Connections = append(out.Connections, connectionJSON(c))
	}
	return out, nil
}

// decidesWhoGetsIn is asked of whoever chooses a provider, or what the server believes one by: a person at a session who used a passkey. The
// word of a provider does not choose the next one.
func decidesWhoGetsIn(p api.Principal) error {
	if err := onlyBySession(p); err != nil {
		return err
	}
	if err := provedByPasskeyCaller(p); err != nil {
		return answer(err)
	}
	return nil
}

func (s *Service) addIdentityConnection(ctx context.Context, call *api.PartCall, in IdentityConnectionAdd) (IdentityConnectionJSON, error) {
	if err := decidesWhoGetsIn(call.Principal); err != nil {
		return IdentityConnectionJSON{}, err
	}
	c, err := s.AddIdentityConnection(ctx, call.Tx, call.Scope, call.Principal.ID, NewIdentityConnection(in))
	if err != nil {
		return IdentityConnectionJSON{}, identityAnswer(err)
	}
	call.SetStatus(201)
	return connectionJSON(c), nil
}

// onConnection runs a change of the connection the path names, for a person's session only.
func onConnection(call *api.PartCall, change func(id uuid.UUID) error) (api.None, error) {
	if err := onlyBySession(call.Principal); err != nil {
		return api.None{}, err
	}
	id, err := uuid.Parse(call.Path("connection"))
	if err != nil {
		return api.None{}, answer(ErrNotFound)
	}
	if err = change(id); err != nil {
		return api.None{}, identityAnswer(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (s *Service) replaceIdentityConnectionCredentials(ctx context.Context, call *api.PartCall, in IdentityCredentials) (api.None, error) {
	if err := decidesWhoGetsIn(call.Principal); err != nil {
		return api.None{}, err
	}
	return onConnection(call, func(id uuid.UUID) error {
		return s.ReplaceIdentityCredentials(ctx, call.Tx, call.Scope, id, in.ClientID, in.ClientSecret)
	})
}

func (s *Service) turnOffIdentityConnection(ctx context.Context, call *api.PartCall, _ Empty) (api.None, error) {
	return onConnection(call, func(id uuid.UUID) error { return s.TurnOffIdentityConnection(ctx, call.Tx, call.Scope, id) })
}

func (s *Service) removeIdentityConnection(ctx context.Context, call *api.PartCall, _ api.None) (api.None, error) {
	return onConnection(call, func(id uuid.UUID) error { return s.RemoveIdentityConnection(ctx, call.Tx, call.Scope, id) })
}

// turnOnIdentityConnection finds the connection in the call's transaction and asks the provider after it has ended: no transaction waits
// for an address someone typed.
func (s *Service) turnOnIdentityConnection(ctx context.Context, call *api.PartCall, _ Empty) (IdentityConnectionJSON, error) {
	if err := decidesWhoGetsIn(call.Principal); err != nil {
		return IdentityConnectionJSON{}, err
	}
	id, err := uuid.Parse(call.Path("connection"))
	if err != nil {
		return IdentityConnectionJSON{}, answer(ErrNotFound)
	}
	org := call.Scope.Organization().ID()
	rows, err := s.ListIdentityConnections(ctx, call.Tx, org)
	if err != nil {
		return IdentityConnectionJSON{}, err
	}
	for _, c := range rows {
		if c.ID != id {
			continue
		}
		api.Later(call.Call, func(ctx context.Context) (any, error) {
			on, oerr := s.TurnOnIdentityConnection(ctx, org, c, func(ctx context.Context, tx tenancy.Tx) error {
				return s.HoldCaller(ctx, tx, api.AuthzRequest{Principal: call.Principal, Permission: permissionConnections, Organization: call.Scope.Organization()})
			})
			if oerr != nil {
				return nil, identityAnswer(oerr)
			}
			return connectionJSON(on), nil
		})
		return connectionJSON(c), nil
	}
	return IdentityConnectionJSON{}, answer(ErrNotFound)
}

func (s *Service) listSignInProviders(ctx context.Context, call *api.Call, _ api.None) (SignInProviderList, error) {
	slug, _ := call.Query("organization")
	rows, err := s.SignInProviders(ctx, slug)
	out := SignInProviderList{Providers: make([]SignInProviderJSON, 0, len(rows))}
	for _, p := range rows {
		out.Providers = append(out.Providers, SignInProviderJSON(p))
	}
	return out, identityAnswer(err)
}

// tripStarted sets the cookie of a trip and answers with where the browser goes.
func tripStarted(call *api.Call, t ProviderTrip, err error) (ProviderTripJSON, error) {
	if err != nil {
		return ProviderTripJSON{}, identityAnswer(err)
	}
	return ProviderTripJSON{Address: t.Address}, call.SetCookie(ProviderCookie, t.Cookie, CeremonyLife)
}

func (s *Service) startProviderSignIn(ctx context.Context, call *api.Call, in ProviderSignInRequest) (ProviderTripJSON, error) {
	t, err := s.StartProviderSignIn(ctx, call.ClientAddress(), in.Organization, in.Connection, in.ReturnTo)
	return tripStarted(call, t, err)
}

func (s *Service) startProviderStepUp(ctx context.Context, call *api.Call, in ProviderTripStart) (ProviderTripJSON, error) {
	return s.startOwnTrip(ctx, call, in, s.StartProviderStepUp)
}

func (s *Service) startIdentityLink(ctx context.Context, call *api.Call, in ProviderTripStart) (ProviderTripJSON, error) {
	return s.startOwnTrip(ctx, call, in, s.StartIdentityLink)
}

func (s *Service) startOwnTrip(ctx context.Context, call *api.Call, in ProviderTripStart, start func(context.Context, string, Member, uuid.UUID, string) (ProviderTrip, error)) (ProviderTripJSON, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return ProviderTripJSON{}, err
	}
	t, err := start(ctx, call.ClientAddress(), m, in.Connection, in.ReturnTo)
	return tripStarted(call, t, err)
}

func (s *Service) finishProviderTrip(ctx context.Context, call *api.Call, in ProviderReturnRequest) (ProviderDoneJSON, error) {
	cookie, _ := call.Cookie(ProviderCookie)
	old, _ := call.Cookie(PersonCookie)
	done, err := s.FinishProviderTrip(ctx, call.ClientAddress(), cookie, ProviderReturn(in), old)
	if err != nil {
		return ProviderDoneJSON{}, identityAnswer(err)
	}
	if err = call.SetCookie(ProviderCookie, "", 0); err == nil && done.Token != "" {
		err = call.SetCookie(PersonCookie, done.Token, ProviderSessionLife)
	}
	return ProviderDoneJSON{Kind: done.Kind, ReturnTo: done.ReturnTo}, err
}

func (s *Service) listMemberIdentities(ctx context.Context, call *api.Call, _ api.None) (MemberIdentityList, error) {
	m, err := s.caller(ctx, call)
	if err != nil {
		return MemberIdentityList{}, err
	}
	rows, err := s.MemberIdentities(ctx, m)
	out := MemberIdentityList{Identities: make([]MemberIdentityJSON, 0, len(rows))}
	for _, r := range rows {
		out.Identities = append(out.Identities, MemberIdentityJSON{ID: r.ID, Connection: r.Connection, Name: r.Name, Issuer: r.Issuer, State: stateOf(r.On), LinkedAt: r.LinkedAt.UTC()})
	}
	return out, answer(gone(err))
}

func (s *Service) removeMemberIdentity(ctx context.Context, call *api.Call, _ api.None) (api.None, error) {
	out, err := s.removeOwned(ctx, call, "identity", s.UnlinkIdentity)
	return out, identityAnswer(err)
}
