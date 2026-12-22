package access

// Service accounts are the principals of programs: a service (a build, a deploy) or an agent (an AI that works on its own). One is no
// member and no person, it has no passkey and no session, and it holds API tokens only. Its role is the most any of its tokens can
// hold, and it is never Owner or the role that manages people: a program does not give rights to people.
//
// Bounds: an Organization may have as many service accounts as it likes, and each may hold as many tokens. Nothing here reads them
// all: a list is a page of at most MaxPage rows read by the primary key (accounts) or by the index on the holder (tokens), and
// every other call reads one row by its key.

import (
	"context"
	"errors"
	"regexp"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The kinds of service accounts.
const (
	AccountService = "service"
	AccountAgent   = "agent"
)

// The kinds of the entries about service accounts, in an Organization's ledger.
const (
	KindServiceAccountCreated  entry.Kind = "access.service_account.created"
	KindServiceAccountDisabled entry.Kind = "access.service_account.disabled"
)

// The states of a service account.
const (
	AccountActive   = "active"
	AccountDisabled = "disabled"
)

// MaxActiveServiceAccounts is the most active service accounts (agents too) one Organization may have.
const MaxActiveServiceAccounts = 1000

// serviceAccountName is the form of a service account's name: the database refuses any other.
var serviceAccountName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,39}$`)

// Errors of service accounts.
var (
	// ErrAccountRequest: the name or kind of a service account is not valid.
	ErrAccountRequest = errors.New("access: the request for a service account is not valid")
	// ErrAccountLimit: the Organization has the most active service accounts it may have.
	ErrAccountLimit = errors.New("access: the Organization has the most service accounts")
	// ErrAccountExists: the Organization has a service account of that name.
	ErrAccountExists = errors.New("access: a service account of that name exists")
)

// serviceAccountSpecs are the kinds of the entries about service accounts.
func serviceAccountSpecs() []entry.Spec {
	id := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldUUID} }
	text := func(n string) entry.Field { return entry.Field{Name: n, Type: entry.FieldString, Max: 40} }
	return []entry.Spec{
		{Kind: KindServiceAccountCreated, Explain: "A service account or an agent was made, with the role its tokens can hold at most.", Fields: []entry.Field{
			id("account"), text("name"), text("account_kind"), text("role"),
		}},
		{Kind: KindServiceAccountDisabled, Explain: "A service account was disabled, and every token it held ended with it.", Fields: []entry.Field{
			id("account"), text("name"), {Name: "tokens_ended", Type: entry.FieldInt},
		}},
	}
}

// ServiceAccount is a service account of an Organization.
type ServiceAccount struct {
	ID         uuid.UUID
	Kind       string
	Name       string
	Role       string
	State      string
	CreatedAt  time.Time
	DisabledAt *time.Time
	// CreatedBy is the member who made it, nil when that was not recorded.
	CreatedBy *uuid.UUID
}

// roleWithin says whether every right the role holds is held by the ceiling too, among the rights held in an Organization. A role
// that is not built in is within nothing.
func (s *Service) roleWithin(role, ceiling string) bool {
	if !slices.Contains(contract.BuiltInRoles(), role) || !slices.Contains(contract.BuiltInRoles(), ceiling) {
		return false
	}
	for perm := range s.holds[role] {
		if !s.holds[ceiling][perm] {
			return false
		}
	}
	return true
}

// CreateServiceAccount makes a service account of the Organization in the transaction given and records it in the Organization's
// ledger. The role must be one of ServiceRoles (ErrTokenRole otherwise); that it is no more than its maker's is for the caller to
// check, since the maker's rights are kept elsewhere. A name of an account the Organization has is ErrAccountExists.
func (s *Service) CreateServiceAccount(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, kind, name, role string) (ServiceAccount, error) {
	if s.rec == nil {
		return ServiceAccount{}, ErrConfig
	}
	if kind != AccountService && kind != AccountAgent || !serviceAccountName.MatchString(name) {
		return ServiceAccount{}, ErrAccountRequest
	}
	if !slices.Contains(ServiceRoles(), role) {
		return ServiceAccount{}, ErrTokenRole
	}
	id, err := uuid.NewV7()
	if err != nil {
		return ServiceAccount{}, err
	}
	org := scope.Organization().ID()
	now := s.clock.Now()
	q := tokendb.New(tx)
	// The count is read without a lock of its own (a query may not take an advisory lock), so makers whose transactions overlap may
	// each see room for one more: the cap is exact for a maker that starts after another committed, and overshoots by at most the
	// makers in flight at once.
	active, err := q.CountActiveServiceAccounts(ctx, tokendb.CountActiveServiceAccountsParams{OrgID: org, RowLimit: MaxActiveServiceAccounts})
	if err != nil {
		return ServiceAccount{}, err
	}
	if active >= MaxActiveServiceAccounts {
		return ServiceAccount{}, ErrAccountLimit
	}
	maker := makerFrom(ctx)
	made, err := q.InsertServiceAccountOnce(ctx, tokendb.InsertServiceAccountOnceParams{OrgID: org, ID: id, Kind: kind, Name: name, Role: role, Now: now, CreatedBy: maker})
	if err != nil {
		return ServiceAccount{}, err
	}
	if made == 0 {
		return ServiceAccount{}, ErrAccountExists
	}
	err = s.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindServiceAccountCreated, Target: entry.Ref{Kind: "service_account", ID: id}, Facts: map[string]any{
		"account": id, "name": name, "account_kind": kind, "role": role,
	}})
	return ServiceAccount{ID: id, Kind: kind, Name: name, Role: role, State: AccountActive, CreatedAt: now, CreatedBy: maker}, err
}

// ListServiceAccounts lists the Organization's service accounts, disabled ones too, after an account id, in id order, at most limit.
func ListServiceAccounts(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, after uuid.UUID, limit int32) ([]ServiceAccount, error) {
	rows, err := tokendb.New(tx).ListServiceAccounts(ctx, tokendb.ListServiceAccountsParams{OrgID: scope.Organization().ID(), After: after, RowLimit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]ServiceAccount, 0, len(rows))
	for _, r := range rows {
		out = append(out, ServiceAccount{ID: r.ID, Kind: r.Kind, Name: r.Name, Role: r.Role, State: r.State, CreatedAt: r.CreatedAt, DisabledAt: r.DisabledAt, CreatedBy: r.CreatedBy})
	}
	return out, nil
}

// GetServiceAccount reads one service account of the Organization, active or not; ErrNotFound for one that is not there.
func GetServiceAccount(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) (ServiceAccount, error) {
	r, err := tokendb.New(tx).GetServiceAccount(ctx, tokendb.GetServiceAccountParams{OrgID: scope.Organization().ID(), ID: id})
	if tenancy.IsNoRows(err) {
		return ServiceAccount{}, ErrNotFound
	}
	return ServiceAccount{ID: r.ID, Kind: r.Kind, Name: r.Name, Role: r.Role, State: r.State, CreatedAt: r.CreatedAt, DisabledAt: r.DisabledAt, CreatedBy: r.CreatedBy}, err
}

// DisableServiceAccount disables a service account of the Organization and ends every token it holds, in the transaction given: from
// the commit on every server refuses them within two seconds. It is recorded in the Organization's ledger. An account that is
// disabled already is left as it is and nothing is recorded; one the Organization does not have is ErrNotFound. It says how many
// tokens it ended.
func (s *Service) DisableServiceAccount(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) (int64, error) {
	if s.rec == nil {
		return 0, ErrConfig
	}
	org := scope.Organization().ID()
	q := tokendb.New(tx)
	_, err := q.DisableServiceAccount(ctx, tokendb.DisableServiceAccountParams{OrgID: org, ID: id, Now: s.clock.Now()})
	if tenancy.IsNoRows(err) {
		if _, gerr := q.GetServiceAccount(ctx, tokendb.GetServiceAccountParams{OrgID: org, ID: id}); tenancy.IsNoRows(gerr) {
			return 0, ErrNotFound
		} else if gerr != nil {
			return 0, gerr
		}
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	account, err := q.GetServiceAccount(ctx, tokendb.GetServiceAccountParams{OrgID: org, ID: id})
	if err != nil {
		return 0, err
	}
	ended, err := s.EndHolderTokens(ctx, tx, scope, TokenHolder{Kind: HolderService, ID: id}, RevokedHolderGone)
	if err != nil {
		return 0, err
	}
	return ended, s.rec.Record(ctx, tx, scope, entry.Entry{Kind: KindServiceAccountDisabled, Target: entry.Ref{Kind: "service_account", ID: id}, Facts: map[string]any{
		"account": id, "name": account.Name, "tokens_ended": ended,
	}})
}

// TokenInfo is a token of a holder as it is listed: never its text, secret or verifier.
type TokenInfo struct {
	ID           uuid.UUID
	Prefix       string
	Name         string
	Role         string
	CreatedAt    time.Time
	ExpiresAt    time.Time
	RevokedAt    *time.Time
	RevokeReason string
	LastUsedAt   *time.Time
	// Connection is the provider connection the token ends with, nil for one made after a passkey.
	Connection *uuid.UUID
}

// ListHolderTokens lists the tokens a holder has in the Organization, live or ended, after a token id, in id order, at most limit.
func ListHolderTokens(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, h TokenHolder, after uuid.UUID, limit int32) ([]TokenInfo, error) {
	rows, err := tokendb.New(tx).ListHolderAuths(ctx, tokendb.ListHolderAuthsParams{OrgID: scope.Organization().ID(), HolderKind: h.Kind, HolderID: h.ID, After: after, RowLimit: limit})
	if err != nil {
		return nil, err
	}
	out := make([]TokenInfo, 0, len(rows))
	for _, r := range rows {
		out = append(out, TokenInfo{ID: r.ID, Prefix: r.Scheme, Name: r.Name, Role: r.Role, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt, RevokedAt: r.RevokedAt, RevokeReason: r.RevokeReason.String, LastUsedAt: r.LastUsedAt, Connection: r.ConnectionID})
	}
	return out, nil
}

// RevokeHolderToken revokes a token the holder has, by its maker's hand (RevokedByMaker). A token of another holder, of another
// Organization or that is not there is ErrNotFound, the same for each; one revoked already is left as it is.
func (s *Service) RevokeHolderToken(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, h TokenHolder, id uuid.UUID) error {
	_, err := tokendb.New(tx).GetHolderAuth(ctx, tokendb.GetHolderAuthParams{OrgID: scope.Organization().ID(), ID: id, HolderKind: h.Kind, HolderID: h.ID})
	if tenancy.IsNoRows(err) {
		return ErrNotFound
	}
	if err != nil {
		return err
	}
	return s.RevokeToken(ctx, tx, scope, id, RevokedByMaker)
}
