package access

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
)

//go:embed contract.yaml
var contractYAML []byte

// Name is the identity part's name.
func (*Service) Name() string { return "access" }

// Contract is the identity part's fragment of the contract: the server marks it as the identity part's, the only fragment that
// may declare a ceremony or a cookie.
func (*Service) Contract() contract.Fragment { return Fragment() }

// Fragment is the identity part's fragment of the contract, marked as the identity part's, for a program that prints the
// contract without serving it.
func Fragment() contract.Fragment {
	return contract.Fragment{Name: "access", Data: contractYAML, Identity: true}
}

// Empty is a body with no fields.
type Empty struct{}

// SetupCode is the body of the start of a setup.
type SetupCode struct {
	Code string `json:"code"`
}

// RegistrationRequest is the body of the end of a setup.
type RegistrationRequest struct {
	Credential RegistrationJSON `json:"credential"`
}

// AssertionRequest is the body of the end of a sign-in.
type AssertionRequest struct {
	Credential AssertionJSON `json:"credential"`
}

// CeremonyAssertion is the body of the end of a step-up.
type CeremonyAssertion struct {
	Ceremony   uuid.UUID     `json:"ceremony"`
	Credential AssertionJSON `json:"credential"`
}

// CeremonyRegistration is the body of the end of the registration of another passkey.
type CeremonyRegistration struct {
	Ceremony   uuid.UUID        `json:"ceremony"`
	Credential RegistrationJSON `json:"credential"`
}

// StartedRequest is the answer of the start of a step-up.
type StartedRequest struct {
	Ceremony uuid.UUID      `json:"ceremony"`
	Options  RequestOptions `json:"options"`
}

// StartedCreation is the answer of the start of the registration of another passkey.
type StartedCreation struct {
	Ceremony uuid.UUID       `json:"ceremony"`
	Options  CreationOptions `json:"options"`
}

// Me is the answer of who-am-I.
type Me struct {
	Operator        uuid.UUID `json:"operator"`
	Session         uuid.UUID `json:"session"`
	AuthenticatedAt time.Time `json:"authenticated_at"`
}

// InstallationState is the answer of the state of the installation.
type InstallationState struct {
	Cell      string         `json:"cell"`
	Operators int64          `json:"operators"`
	Request   RequestReading `json:"request"`
}

// RequestReading is how the caller's own request was read.
type RequestReading struct {
	Client       string   `json:"client"`
	Peer         string   `json:"peer"`
	ForwardedFor []string `json:"forwarded_for"`
	Rule         string   `json:"rule"`
	Proxies      int      `json:"proxies"`
}

// SessionJSON is a session in an answer.
type SessionJSON struct {
	ID              uuid.UUID `json:"id"`
	Current         bool      `json:"current"`
	AuthenticatedAt time.Time `json:"authenticated_at"`
	CreatedAt       time.Time `json:"created_at"`
	ExpiresAt       time.Time `json:"expires_at"`
	LastSeenAt      time.Time `json:"last_seen_at"`
}

// SessionList is the answer of the list of sessions.
type SessionList struct {
	Sessions []SessionJSON `json:"sessions"`
}

// PasskeyJSON is a passkey in an answer.
type PasskeyJSON struct {
	ID             uuid.UUID  `json:"id"`
	Algorithm      int64      `json:"algorithm"`
	AAGUID         uuid.UUID  `json:"aaguid"`
	BackupEligible bool       `json:"backup_eligible"`
	BackedUp       bool       `json:"backed_up"`
	CreatedAt      time.Time  `json:"created_at"`
	LastUsedAt     *time.Time `json:"last_used_at,omitempty"`
}

// PasskeyList is the answer of the list of passkeys.
type PasskeyList struct {
	Passkeys []PasskeyJSON `json:"passkeys"`
}

// SSHKeyJSON is an SSH key in an answer: its fingerprint, never the key.
type SSHKeyJSON struct {
	ID          uuid.UUID  `json:"id"`
	Name        string     `json:"name"`
	Type        string     `json:"type"`
	Fingerprint string     `json:"fingerprint"`
	CreatedAt   time.Time  `json:"created_at"`
	LastUsedAt  *time.Time `json:"last_used_at,omitempty"`
}

// SSHKeyList is the answer of the list of SSH keys.
type SSHKeyList struct {
	Keys []SSHKeyJSON `json:"keys"`
}

// SSHKeyAdd is the body of the addition of an SSH key: the line of a .pub file, and a name (the key's comment when it is left out).
type SSHKeyAdd struct {
	Name      string `json:"name,omitempty"`
	PublicKey string `json:"public_key"`
}

// PasskeyRef is the answer of a passkey registered.
type PasskeyRef struct {
	ID uuid.UUID `json:"id"`
}

// Register binds the handlers of the identity part.
func (s *Service) Register(r *api.Registry) error {
	return errors.Join(
		api.Handle(r, "startOperatorSetup", s.startSetup),
		api.Handle(r, "finishOperatorSetup", s.finishSetupCall),
		api.Handle(r, "startOperatorSignIn", s.startSignIn),
		api.Handle(r, "finishOperatorSignIn", s.finishSignIn),
		api.Handle(r, "signOutOperator", s.signOut),
		api.Handle(r, "getOperatorMe", s.me),
		api.Handle(r, "getInstallation", s.installation),
		api.Handle(r, "listOperatorSessions", s.listSessions),
		api.Handle(r, "revokeOperatorSession", s.revoke),
		api.Handle(r, "startOperatorStepUp", s.startStepUp),
		api.Handle(r, "finishOperatorStepUp", s.finishStepUp),
		api.Handle(r, "listOperatorPasskeys", s.listPasskeys),
		api.Handle(r, "startOperatorPasskey", s.startPasskey),
		api.Handle(r, "finishOperatorPasskey", s.finishPasskey),
		api.Handle(r, "removeOperatorPasskey", s.removePasskey),
		s.registerPeople(r),
		s.registerInvitations(r),
		s.registerStations(r),
		s.registerRoles(r),

		s.registerTokens(r),
		s.registerDeployKeys(r),
		s.registerIdentity(r),
	)
}

// answer turns an error of the part into the API's: a refused ceremony is unauthenticated (and the API counts it against the
// address); a key service that cannot be reached is unavailable, and says so; nothing else of the cause is told.
func answer(err error) error {
	switch {
	case err == nil:
		return nil
	case isRefusal(err):
		return api.ErrUnauthenticated
	case errors.Is(err, ErrNotFound):
		return api.NewError("not_found", "There is no such object.")
	case errors.Is(err, ErrCredentialRegistered):
		return api.NewError("conflict", "This passkey is registered already.")
	case errors.Is(err, ErrPasskeyProof):
		return api.NewError("step_up_required", "Use your passkey, then repeat the request: a sign-in through an identity provider is not enough to change passkeys or keys, to link an account, to choose an identity provider, or to let a Station or a server join. If you have no passkey yet, add one first, under Your account.")
	case errors.Is(err, ErrLastPasskey):
		return api.NewError("conflict", "The last passkey cannot be removed: register another one first.")
	case errors.Is(err, ErrSSHKeyInvalid):
		var refusal *SSHKeyError
		if errors.As(err, &refusal) {
			return api.NewError("unprocessable", refusal.Reason)
		}
		return api.NewError("unprocessable", "This SSH key is not accepted.")
	case errors.Is(err, ErrSSHKeyRegistered):
		return api.NewError("already_exists", "This SSH key is registered already.")
	case errors.Is(err, ErrSSHKeyLimit):
		return api.NewError("unprocessable", fmt.Sprintf("A person may hold at most %d SSH keys: remove one first.", MaxSSHKeys))
	case errors.Is(err, ErrLastWayIn):
		return api.NewError("conflict", "This would leave the Organization's Owners with no way to sign in: an Owner who keeps the role adds a passkey first.")
	case errors.Is(err, ErrLastOwner):
		return api.NewError("conflict", "The last Owner cannot be given another role: make another member an Owner first.")
	case errors.Is(err, ErrNotFound), errors.Is(err, ErrRole):
		return api.NewError("not_found", "There is no such object.")
	case errors.Is(err, crypt.ErrKeyUnavailable), errors.Is(err, crypt.ErrNotConfigured):
		return api.NewError("unavailable", "The key service is unavailable, so no operator can sign in now. Try again.").WithRetryAfter(1).WithCause(err)
	}
	return err
}

// provedByPasskeyCaller is Member.provedByPasskey for the caller of an operation. An operator's proof is always a passkey.
func provedByPasskeyCaller(p api.Principal) error {
	if !p.ProvedByPasskey() {
		return ErrPasskeyProof
	}
	return nil
}

// session is the caller's session: the API's authenticator put it in TokenRef.
func session(call *api.Call) uuid.UUID { return call.Principal.TokenRef }

func (s *Service) startSetup(ctx context.Context, call *api.Call, in SetupCode) (CreationOptions, error) {
	st, err := s.StartSetup(ctx, call.ClientAddress(), in.Code)
	if err != nil {
		return CreationOptions{}, answer(err)
	}
	if err = call.SetCookie(CeremonyCookie, st.Cookie, CeremonyLife); err != nil {
		return CreationOptions{}, err
	}
	return *st.Create, nil
}

func (s *Service) finishSetupCall(ctx context.Context, call *api.Call, in RegistrationRequest) (api.None, error) {
	cookie, _ := call.Cookie(CeremonyCookie)
	old, _ := call.Cookie(SessionCookie)
	token, err := s.FinishSetup(ctx, cookie, in.Credential, old)
	return signedIn(call, token, err)
}

func (s *Service) startSignIn(ctx context.Context, call *api.Call, _ Empty) (RequestOptions, error) {
	st, err := s.StartSignIn(ctx)
	if err != nil {
		return RequestOptions{}, answer(err)
	}
	if err = call.SetCookie(CeremonyCookie, st.Cookie, CeremonyLife); err != nil {
		return RequestOptions{}, err
	}
	return *st.Request, nil
}

func (s *Service) finishSignIn(ctx context.Context, call *api.Call, in AssertionRequest) (api.None, error) {
	cookie, _ := call.Cookie(CeremonyCookie)
	old, _ := call.Cookie(SessionCookie)
	token, err := s.FinishSignIn(ctx, cookie, in.Credential, old)
	return signedIn(call, token, err)
}

// signedIn sets the new session's cookie and clears the ceremony's.
func signedIn(call *api.Call, token string, err error) (api.None, error) {
	if err != nil {
		return api.None{}, answer(err)
	}
	call.SetStatus(204)
	return api.None{}, errors.Join(call.SetCookie(SessionCookie, token, SessionLife), call.SetCookie(CeremonyCookie, "", 0))
}

func (s *Service) signOut(ctx context.Context, call *api.Call, _ Empty) (api.None, error) {
	if err := s.SignOut(ctx, call.Principal.ID, session(call)); err != nil && !errors.Is(err, ErrNotFound) {
		return api.None{}, answer(err)
	}
	call.SetStatus(204)
	return api.None{}, call.SetCookie(SessionCookie, "", 0)
}

func (*Service) me(_ context.Context, call *api.Call, _ api.None) (Me, error) {
	return Me{Operator: call.Principal.ID, Session: session(call), AuthenticatedAt: call.Principal.AuthTime.UTC()}, nil
}

func (s *Service) installation(ctx context.Context, call *api.Call, _ api.None) (InstallationState, error) {
	st, err := s.State(ctx)
	from := api.ReadingOf(call)
	read := RequestReading{Client: from.Client, Peer: from.Peer, ForwardedFor: from.ForwardedFor, Rule: api.ProxyRuleOf(call), Proxies: from.Proxies}
	return InstallationState{Cell: st.Cell, Operators: st.Operators, Request: read}, answer(err)
}

func (s *Service) listSessions(ctx context.Context, call *api.Call, _ api.None) (SessionList, error) {
	rows, err := s.Sessions(ctx, call.Principal.ID, session(call))
	out := SessionList{Sessions: make([]SessionJSON, 0, len(rows))}
	for _, r := range rows {
		out.Sessions = append(out.Sessions, SessionJSON{ID: r.ID, Current: r.Current, AuthenticatedAt: r.AuthenticatedAt.UTC(), CreatedAt: r.CreatedAt.UTC(), ExpiresAt: r.ExpiresAt.UTC(), LastSeenAt: r.LastSeenAt.UTC()})
	}
	return out, answer(err)
}

func (s *Service) revoke(ctx context.Context, call *api.Call, _ api.None) (api.None, error) {
	id, err := uuid.Parse(call.Path("session"))
	if err != nil {
		return api.None{}, answer(ErrNotFound)
	}
	if err = s.Revoke(ctx, call.Principal.ID, id); err != nil {
		return api.None{}, answer(err)
	}
	call.SetStatus(204)
	if id == session(call) {
		return api.None{}, call.SetCookie(SessionCookie, "", 0)
	}
	return api.None{}, nil
}

func (s *Service) startStepUp(ctx context.Context, call *api.Call, _ Empty) (StartedRequest, error) {
	st, err := s.StartStepUp(ctx, call.Principal.ID, session(call))
	if err != nil {
		return StartedRequest{}, answer(err)
	}
	return StartedRequest{Ceremony: st.Ceremony, Options: *st.Request}, nil
}

func (s *Service) finishStepUp(ctx context.Context, call *api.Call, in CeremonyAssertion) (api.None, error) {
	token, err := s.FinishStepUp(ctx, call.Principal.ID, session(call), in.Ceremony, in.Credential)
	if err != nil {
		return api.None{}, answer(err)
	}
	call.SetStatus(204)
	return api.None{}, call.SetCookie(SessionCookie, token, SessionLife)
}

func (s *Service) listPasskeys(ctx context.Context, call *api.Call, _ api.None) (PasskeyList, error) {
	rows, err := s.Passkeys(ctx, call.Principal.ID)
	out := PasskeyList{Passkeys: make([]PasskeyJSON, 0, len(rows))}
	for _, r := range rows {
		p := PasskeyJSON{ID: r.ID, Algorithm: r.Algorithm, AAGUID: r.AAGUID, BackupEligible: r.BackupEligible, BackedUp: r.BackedUp, CreatedAt: r.CreatedAt.UTC()}
		if r.LastUsedAt != nil {
			t := r.LastUsedAt.UTC()
			p.LastUsedAt = &t
		}
		out.Passkeys = append(out.Passkeys, p)
	}
	return out, answer(err)
}

func (s *Service) startPasskey(ctx context.Context, call *api.Call, _ Empty) (StartedCreation, error) {
	st, err := s.StartAddPasskey(ctx, call.Principal.ID, session(call))
	if err != nil {
		return StartedCreation{}, answer(err)
	}
	return StartedCreation{Ceremony: st.Ceremony, Options: *st.Create}, nil
}

func (s *Service) finishPasskey(ctx context.Context, call *api.Call, in CeremonyRegistration) (PasskeyRef, error) {
	id, err := s.FinishAddPasskey(ctx, call.Principal.ID, session(call), in.Ceremony, in.Credential)
	if err != nil {
		return PasskeyRef{}, answer(err)
	}
	call.SetStatus(201)
	return PasskeyRef{ID: id}, nil
}

func (s *Service) removePasskey(ctx context.Context, call *api.Call, _ api.None) (api.None, error) {
	id, err := uuid.Parse(call.Path("passkey"))
	if err != nil {
		return api.None{}, answer(ErrNotFound)
	}
	if err = s.RemovePasskey(ctx, call.Principal.ID, id); err != nil {
		return api.None{}, answer(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}
