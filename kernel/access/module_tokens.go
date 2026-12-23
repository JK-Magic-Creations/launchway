package access

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
)

// NewPersonalToken is the body of the making of a personal token.
type NewPersonalToken struct {
	Name          string `json:"name"`
	Role          string `json:"role"`
	ExpiresInDays int    `json:"expires_in_days,omitempty"`
}

// NewServiceAccountToken is the body of the making of a token of a service account.
type NewServiceAccountToken struct {
	Name          string `json:"name"`
	Role          string `json:"role,omitempty"`
	ExpiresInDays int    `json:"expires_in_days,omitempty"`
}

// NewServiceAccount is the body of the making of a service account.
type NewServiceAccount struct {
	Name string `json:"name"`
	Kind string `json:"kind"`
	Role string `json:"role"`
}

// CreatedToken is the answer of the making of a token. The token is in the first answer only: a retry under the same Idempotency-Key
// is answered from the retry record, which never holds it, with what is not secret and a note.
type CreatedToken struct {
	ID        uuid.UUID `json:"id"`
	Token     string    `json:"token,omitempty"`
	Name      string    `json:"name"`
	Role      string    `json:"role"`
	ExpiresAt time.Time `json:"expires_at"`
	Note      string    `json:"note,omitempty"`
}

// onceNote is what a retry of the making of a token is told in place of the token.
const onceNote = "The token is shown once, in the first answer to this request, and is not kept anywhere it could be shown again. Make another if it was lost."

// TokenInfoJSON is a token in a list.
type TokenInfoJSON struct {
	ID           uuid.UUID  `json:"id"`
	Name         string     `json:"name"`
	Role         string     `json:"role"`
	State        string     `json:"state"`
	CreatedAt    time.Time  `json:"created_at"`
	ExpiresAt    time.Time  `json:"expires_at"`
	LastUsedAt   *time.Time `json:"last_used_at,omitempty"`
	RevokedAt    *time.Time `json:"revoked_at,omitempty"`
	Connection   *uuid.UUID `json:"connection,omitempty"`
	RevokeReason string     `json:"revoke_reason,omitempty"`
}

// TokenPage is a page of tokens.
type TokenPage struct {
	Items      []TokenInfoJSON `json:"items"`
	NextCursor *string         `json:"next_cursor,omitempty"`
}

// ServiceAccountJSON is a service account in an answer.
type ServiceAccountJSON struct {
	ID         uuid.UUID  `json:"id"`
	Name       string     `json:"name"`
	Kind       string     `json:"kind"`
	Role       string     `json:"role"`
	State      string     `json:"state"`
	CreatedAt  time.Time  `json:"created_at"`
	DisabledAt *time.Time `json:"disabled_at,omitempty"`
	CreatedBy  *uuid.UUID `json:"created_by,omitempty"`
}

// ServiceAccountPage is a page of service accounts.
type ServiceAccountPage struct {
	Items      []ServiceAccountJSON `json:"items"`
	NextCursor *string              `json:"next_cursor,omitempty"`
}

// registerTokens binds the handlers of API tokens and service accounts.
func (s *Service) registerTokens(r *api.Registry) error {
	return errors.Join(
		api.HandlePart(r, "createPersonalToken", s.createPersonalToken),
		api.HandlePart(r, "listMyTokens", s.listMyTokens),
		api.HandlePart(r, "revokeMyToken", s.revokeMyToken),
		api.HandlePart(r, "createServiceAccount", s.createServiceAccount),
		api.HandlePart(r, "listServiceAccounts", s.listServiceAccounts),
		api.HandlePart(r, "disableServiceAccount", s.disableServiceAccount),
		api.HandlePart(r, "createServiceAccountToken", s.createServiceAccountToken),
		api.HandlePart(r, "listServiceAccountTokens", s.listServiceAccountTokens),
		api.HandlePart(r, "revokeServiceAccountToken", s.revokeServiceAccountToken),
		s.registerDelegations(r),
	)
}

// tokenAnswer turns an error of tokens and service accounts into the API's.
func tokenAnswer(err error) error {
	switch {
	case errors.Is(err, ErrLife), errors.Is(err, ErrTokenRole), errors.Is(err, ErrTokenRequest), errors.Is(err, ErrAccountRequest):
		return api.NewError("unprocessable", "The request cannot be applied.")
	case errors.Is(err, ErrTokenLimit):
		return api.NewError("unprocessable", "The holder has the most live tokens it may have (100). Revoke one first.")
	case errors.Is(err, ErrAccountLimit):
		return api.NewError("unprocessable", "The Organization has the most active service accounts it may have (1,000). Disable one first.")
	case errors.Is(err, ErrAccountExists):
		return api.NewError("already_exists", "A service account of that name exists.")
	case errors.Is(err, ErrHolder):
		return api.NewError("not_found", "There is no such object.")
	}
	return answer(err)
}

// onlyBySession refuses a call that did not come in with a person's session: a token never makes a token, whatever the contract says
// of the route.
func onlyBySession(p api.Principal) error {
	if p.Via != entry.ViaSession || p.Kind != entry.ActorPerson {
		return api.ErrDenied
	}
	return nil
}

// onlyAPerson refuses a call that is not a member's, by session or by token: a service account has no tokens of its own to list.
func onlyAPerson(p api.Principal) error {
	if p.Kind != entry.ActorPerson {
		return api.ErrDenied
	}
	return nil
}

// callerRole is the role of the member who makes the call, read in the call's own transaction.
func (*Service) callerRole(ctx context.Context, call *api.PartCall) (string, error) {
	role, err := readMemberRole(ctx, call.Tx, call.Scope.Organization().ID(), call.Principal.ID)
	if errors.Is(err, errNotMember) {
		return "", api.ErrUnauthenticated
	}
	return role, err
}

// tokenLife is the life asked for in days, or the default when none is asked.
func tokenLife(days int, def time.Duration) time.Duration {
	if days == 0 {
		return def
	}
	return time.Duration(days) * 24 * time.Hour
}

// madeToken answers with a token that was made and keeps for a retry what is not secret of the answer.
func madeToken(call *api.PartCall, m Minted, name, role string) (CreatedToken, error) {
	expires := m.ExpiresAt.UTC()
	if err := api.KeepAnswerAs(call.Call, CreatedToken{ID: m.ID, Name: name, Role: role, ExpiresAt: expires, Note: onceNote}); err != nil {
		return CreatedToken{}, err
	}
	call.SetStatus(201)
	return CreatedToken{ID: m.ID, Token: m.Text, Name: name, Role: role, ExpiresAt: expires}, nil
}

func (s *Service) createPersonalToken(ctx context.Context, call *api.PartCall, in NewPersonalToken) (CreatedToken, error) {
	if err := onlyBySession(call.Principal); err != nil {
		return CreatedToken{}, err
	}
	caller, err := s.callerRole(ctx, call)
	if err != nil {
		return CreatedToken{}, err
	}
	if !s.roleWithin(in.Role, caller) {
		return CreatedToken{}, tokenAnswer(ErrTokenRole)
	}
	m, err := s.MintToken(ctx, call.Tx, call.Scope, NewToken{
		Holder: TokenHolder{Kind: HolderMember, ID: call.Principal.ID}, Name: in.Name, Role: in.Role, Life: tokenLife(in.ExpiresInDays, PersonalLife),
		CreatedByKind: MadeByMember, CreatedBy: call.Principal.ID, Provider: call.Principal.Provider,
	})
	if err != nil {
		return CreatedToken{}, tokenAnswer(err)
	}
	return madeToken(call, m, in.Name, in.Role)
}

// tokenPage is the answer of a list of the tokens of a holder.
func (s *Service) tokenPage(ctx context.Context, call *api.PartCall, h TokenHolder) (TokenPage, error) {
	page, err := call.Page()
	if err != nil {
		return TokenPage{}, err
	}
	after, err := afterOf(page)
	if err != nil {
		return TokenPage{}, err
	}
	rows, err := ListHolderTokens(ctx, call.Tx, call.Scope, h, after, page.Fetch())
	if err != nil {
		return TokenPage{}, err
	}
	items, next, err := api.Paginate(page, rows, func(t TokenInfo) []string { return []string{t.ID.String()} })
	if err != nil {
		return TokenPage{}, err
	}
	now := s.clock.Now()
	out := TokenPage{Items: make([]TokenInfoJSON, 0, len(items)), NextCursor: next}
	for _, t := range items {
		state := "live"
		switch {
		case t.RevokedAt != nil:
			state = "revoked"
		case !t.ExpiresAt.After(now):
			state = "expired"
		}
		j := TokenInfoJSON{ID: t.ID, Name: t.Name, Role: t.Role, State: state, CreatedAt: t.CreatedAt.UTC(), ExpiresAt: t.ExpiresAt.UTC(), RevokeReason: t.RevokeReason}
		j.LastUsedAt, j.RevokedAt, j.Connection = utcOf(t.LastUsedAt), utcOf(t.RevokedAt), t.Connection
		out.Items = append(out.Items, j)
	}
	return out, nil
}

func (s *Service) listMyTokens(ctx context.Context, call *api.PartCall, _ api.None) (TokenPage, error) {
	if err := onlyAPerson(call.Principal); err != nil {
		return TokenPage{}, err
	}
	return s.tokenPage(ctx, call, TokenHolder{Kind: HolderMember, ID: call.Principal.ID})
}

func (s *Service) revokeMyToken(ctx context.Context, call *api.PartCall, _ Empty) (api.None, error) {
	if err := onlyAPerson(call.Principal); err != nil {
		return api.None{}, err
	}
	id, err := uuid.Parse(call.Path("token"))
	if err != nil {
		return api.None{}, answer(ErrNotFound)
	}
	if err = s.RevokeHolderToken(ctx, call.Tx, call.Scope, TokenHolder{Kind: HolderMember, ID: call.Principal.ID}, id); err != nil {
		return api.None{}, tokenAnswer(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

// utcOf is the time in UTC, or none.
func utcOf(t *time.Time) *time.Time {
	if t == nil {
		return nil
	}
	u := t.UTC()
	return &u
}

func accountJSON(a ServiceAccount) ServiceAccountJSON {
	j := ServiceAccountJSON{ID: a.ID, Name: a.Name, Kind: a.Kind, Role: a.Role, State: a.State, CreatedAt: a.CreatedAt.UTC(), CreatedBy: a.CreatedBy}
	j.DisabledAt = utcOf(a.DisabledAt)
	return j
}

func (s *Service) createServiceAccount(ctx context.Context, call *api.PartCall, in NewServiceAccount) (ServiceAccountJSON, error) {
	if err := onlyAPerson(call.Principal); err != nil {
		return ServiceAccountJSON{}, err
	}
	caller, err := s.callerRole(ctx, call)
	if err != nil {
		return ServiceAccountJSON{}, err
	}
	if !s.roleWithin(in.Role, caller) {
		return ServiceAccountJSON{}, tokenAnswer(ErrTokenRole)
	}
	a, err := s.CreateServiceAccount(ctx, call.Tx, call.Scope, in.Kind, in.Name, in.Role)
	if err != nil {
		return ServiceAccountJSON{}, tokenAnswer(err)
	}
	call.SetStatus(201)
	return accountJSON(a), nil
}

func (*Service) listServiceAccounts(ctx context.Context, call *api.PartCall, _ api.None) (ServiceAccountPage, error) {
	page, err := call.Page()
	if err != nil {
		return ServiceAccountPage{}, err
	}
	after, err := afterOf(page)
	if err != nil {
		return ServiceAccountPage{}, err
	}
	rows, err := ListServiceAccounts(ctx, call.Tx, call.Scope, after, page.Fetch())
	if err != nil {
		return ServiceAccountPage{}, err
	}
	items, next, err := api.Paginate(page, rows, func(a ServiceAccount) []string { return []string{a.ID.String()} })
	if err != nil {
		return ServiceAccountPage{}, err
	}
	out := ServiceAccountPage{Items: make([]ServiceAccountJSON, 0, len(items)), NextCursor: next}
	for _, a := range items {
		out.Items = append(out.Items, accountJSON(a))
	}
	return out, nil
}

// accountOf reads the service account of the path.
func accountOf(ctx context.Context, call *api.PartCall) (ServiceAccount, error) {
	id, err := uuid.Parse(call.Path("account"))
	if err != nil {
		return ServiceAccount{}, answer(ErrNotFound)
	}
	a, err := GetServiceAccount(ctx, call.Tx, call.Scope, id)
	if err != nil {
		return ServiceAccount{}, tokenAnswer(err)
	}
	return a, nil
}

func (s *Service) disableServiceAccount(ctx context.Context, call *api.PartCall, _ Empty) (api.None, error) {
	id, err := uuid.Parse(call.Path("account"))
	if err != nil {
		return api.None{}, answer(ErrNotFound)
	}
	if _, err = s.DisableServiceAccount(ctx, call.Tx, call.Scope, id); err != nil {
		return api.None{}, tokenAnswer(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}

func (s *Service) createServiceAccountToken(ctx context.Context, call *api.PartCall, in NewServiceAccountToken) (CreatedToken, error) {
	if err := onlyBySession(call.Principal); err != nil {
		return CreatedToken{}, err
	}
	account, err := accountOf(ctx, call)
	if err != nil {
		return CreatedToken{}, err
	}
	role := in.Role
	if role == "" {
		role = account.Role
	}
	if !s.roleWithin(role, account.Role) {
		return CreatedToken{}, tokenAnswer(ErrTokenRole)
	}
	life := ServiceLife
	if account.Kind == AccountAgent {
		life = AgentLife
	}
	m, err := s.MintToken(ctx, call.Tx, call.Scope, NewToken{
		Holder: TokenHolder{Kind: HolderService, ID: account.ID}, Name: in.Name, Role: role, Life: tokenLife(in.ExpiresInDays, life),
		CreatedByKind: MadeByMember, CreatedBy: call.Principal.ID, Provider: call.Principal.Provider,
	})
	if err != nil {
		return CreatedToken{}, tokenAnswer(err)
	}
	return madeToken(call, m, in.Name, role)
}

func (s *Service) listServiceAccountTokens(ctx context.Context, call *api.PartCall, _ api.None) (TokenPage, error) {
	account, err := accountOf(ctx, call)
	if err != nil {
		return TokenPage{}, err
	}
	return s.tokenPage(ctx, call, TokenHolder{Kind: HolderService, ID: account.ID})
}

func (s *Service) revokeServiceAccountToken(ctx context.Context, call *api.PartCall, _ Empty) (api.None, error) {
	account, err := accountOf(ctx, call)
	if err != nil {
		return api.None{}, err
	}
	id, err := uuid.Parse(call.Path("token"))
	if err != nil {
		return api.None{}, answer(ErrNotFound)
	}
	if err = s.RevokeHolderToken(ctx, call.Tx, call.Scope, TokenHolder{Kind: HolderService, ID: account.ID}, id); err != nil {
		return api.None{}, tokenAnswer(err)
	}
	call.SetStatus(204)
	return api.None{}, nil
}
