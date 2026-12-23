package access

import (
	"context"
	"encoding/json"
	"errors"
	"net/netip"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/contract"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// This file is the one place that says whether a delegation lets a token make a decision. It is asked twice: early, to know whether the
// request may go on, and again in the transaction of the change, where the delegation, the token and the maker's role are read and held.
// What it lends is the maker's rights as they are then; the token's own role is not raised.

// delegation is a live delegation as a row says it.
type delegation struct {
	id, maker  uuid.UUID
	everything bool
	areas      []string
	secrets    []api.SecretName
	mcp        bool
	// irreversible says it also covers what cannot be undone.
	irreversible bool
	networks     []netip.Prefix
}

func delegationOf(row tokendb.GetLiveDelegationRow) (delegation, error) {
	d := delegation{id: row.ID, maker: row.MakerID, everything: row.IsEverything, areas: row.Areas, mcp: row.AllowMcp, irreversible: row.AllowIrreversible}
	if err := json.Unmarshal(row.Secrets, &d.secrets); err != nil {
		return delegation{}, err
	}
	return d, json.Unmarshal(row.Networks, &d.networks)
}

// covers says whether the delegation is about this request at all: whether it cannot be undone, its area, the address it came from and the door it came through.
func (d delegation) covers(req api.AuthzRequest) bool {
	if ((req.Irreversible || req.Safety == contract.SafetyDestructive) && !d.irreversible) || req.Area == "" || (req.MCP && !d.mcp) || (!d.everything && !slices.Contains(d.areas, req.Area)) {
		return false
	}
	if len(d.networks) == 0 {
		return true
	}
	from, err := netip.ParseAddr(req.Address)
	return err == nil && slices.ContainsFunc(d.networks, func(n netip.Prefix) bool { return n.Contains(from.Unmap()) })
}

// delegable says whether the request is of a kind a delegation is asked about: an API token, on a route of its own Organization.
func delegable(req api.AuthzRequest) bool {
	p := req.Principal
	return req.Area != "" && req.Permission != "" && p.Via == entry.ViaToken && p.TokenRef != uuid.Nil &&
		!req.Organization.IsZero() && p.Organization == req.Organization.ID().String()
}

// recoveredSince is when the maker was recovered after the delegation was made, which ended it in every Organization of the person;
// nil when not. The recovery ends those of its own Organization at once; this answers for the others.
func recoveredSince(ctx context.Context, tx tenancy.Tx, org, maker uuid.UUID, made time.Time) (*time.Time, error) {
	at, err := accessdb.New(tx).MemberRecoveredAt(ctx, accessdb.MemberRecoveredAtParams{OrganizationID: org, MemberID: maker})
	if tenancy.IsNoRows(err) {
		return nil, nil
	}
	if err != nil || at == nil || at.Before(made) {
		return nil, err
	}
	return at, nil
}

// liveDelegation is the token's delegation that has not ended, by time, by word or by a recovery of its maker.
func liveDelegation(ctx context.Context, tx tenancy.Tx, org, token uuid.UUID, now time.Time) (row tokendb.GetLiveDelegationRow, live bool, err error) {
	row, err = tokendb.New(tx).GetLiveDelegation(ctx, tokendb.GetLiveDelegationParams{OrgID: org, TokenID: token, Now: now})
	if tenancy.IsNoRows(err) {
		return row, false, nil
	}
	if err != nil {
		return row, false, err
	}
	recovered, err := recoveredSince(ctx, tx, org, row.MakerID, row.CreatedAt)
	return row, err == nil && recovered == nil, err
}

// codeStands says whether a join code still stands on the delegation it was made by (none for a code a person made): the delegation
// is live, its token is, and its maker has not been recovered since. It is asked when a Station joins, so a code ends with its token
// and with a recovery in another Organization, which nothing here hears of when it happens.
func codeStands(ctx context.Context, tx tenancy.Tx, org uuid.UUID, delegation *uuid.UUID, now time.Time) (bool, error) {
	if delegation == nil {
		return true, nil
	}
	q := tokendb.New(tx)
	row, err := q.GetDelegation(ctx, tokendb.GetDelegationParams{OrgID: org, ID: *delegation})
	if tenancy.IsNoRows(err) {
		return false, nil
	}
	if err != nil || row.EndedAt != nil || !now.Before(row.ExpiresAt) {
		return false, err
	}
	if live, lerr := tokenLives(ctx, q, org, row.TokenID, now); lerr != nil || !live {
		return false, lerr
	}
	recovered, err := recoveredSince(ctx, tx, org, row.MakerID, row.CreatedAt)
	return err == nil && recovered == nil, err
}

// Delegation is the API's Delegator.
func (s *Service) Delegation(ctx context.Context, req api.AuthzRequest) (*api.Delegation, error) {
	if !delegable(req) || s.cache.tokenEnded(req.Principal.TokenRef) {
		return nil, nil
	}
	org := req.Organization.ID()
	var found *api.Delegation
	err := s.door.Org(ctx, org, true, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) error {
		row, live, err := liveDelegation(ctx, tx, org, req.Principal.TokenRef, s.clock.Now())
		if err != nil || !live {
			return err
		}
		d, err := delegationOf(row)
		if err == nil && d.covers(req) {
			found = &api.Delegation{ID: d.id, Maker: d.maker, Secrets: d.secrets}
		}
		return err
	})
	if err != nil {
		return nil, err
	}
	return found, nil
}

// HoldsDelegation is api.Delegator's first question: whether the token has a live delegation in its Organization.
func (s *Service) HoldsDelegation(ctx context.Context, caller api.Principal) (bool, error) {
	// A caller bound to no Organization reads as the nil one, and holds none.
	org := boundTo(caller)
	if org == uuid.Nil || s.cache.tokenEnded(caller.TokenRef) {
		return false, nil
	}
	held := false
	err := s.door.Org(ctx, org, true, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) error {
		_, live, rerr := liveDelegation(ctx, tx, org, caller.TokenRef, s.clock.Now())
		held = live
		return rerr
	})
	return held, err
}

// boundTo is the Organization a caller is bound to, or the nil id.
func boundTo(caller api.Principal) uuid.UUID {
	if id, err := uuid.Parse(caller.Organization); err == nil {
		return id
	}
	return uuid.Nil
}

// authorizeDelegated answers for the maker of the delegation: whether their role holds the route's permission now.
func (s *Service) authorizeDelegated(ctx context.Context, req api.AuthzRequest) error {
	if !delegable(req) || s.cache.tokenEnded(req.Principal.TokenRef) {
		return api.ErrDenied
	}
	org := req.Organization.ID()
	var maker uuid.UUID
	var live bool
	err := s.door.Org(ctx, org, true, func(ctx context.Context, tx tenancy.Tx, _ tenancy.Scope) error {
		row, stands, err := liveDelegation(ctx, tx, org, req.Principal.TokenRef, s.clock.Now())
		maker, live = row.MakerID, stands
		return err
	})
	if err != nil {
		return err
	}
	if !live {
		return api.ErrDenied
	}
	role, err := s.roleOf(ctx, org, maker)
	if err != nil {
		return deniedNotMember(err)
	}
	if !s.holds[role][req.Permission] {
		return api.ErrDenied
	}
	return nil
}

// holdDelegation reads and holds, in the transaction of a change, everything a delegation stands on: the maker's membership and role,
// the delegation and the token. It records the use in the same transaction and says whether the delegation stands.
func (s *Service) holdDelegation(ctx context.Context, tx tenancy.Tx, req api.AuthzRequest) (bool, error) {
	if !delegable(req) {
		return false, nil
	}
	org, q, now := req.Organization.ID(), tokendb.New(tx), s.clock.Now()
	which := tokendb.GetLiveDelegationParams{OrgID: org, TokenID: req.Principal.TokenRef, Now: now}
	seen, live, err := liveDelegation(ctx, tx, org, req.Principal.TokenRef, now)
	if err != nil || !live || seen.ID != req.Delegation.ID {
		return false, err
	}
	// The maker before the delegation, the order in which a change of a member takes them.
	if stands, serr := s.makerHolds(ctx, tx, org, seen.MakerID, req.Permission); serr != nil || !stands {
		return false, serr
	}
	row, err := q.HoldLiveDelegation(ctx, tokendb.HoldLiveDelegationParams(which))
	if tenancy.IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	d, err := delegationOf(tokendb.GetLiveDelegationRow(row))
	if err != nil || !d.covers(req) {
		return false, err
	}
	if live, lerr := tokenLives(ctx, q, org, req.Principal.TokenRef, now); lerr != nil || !live {
		return false, lerr
	}
	req.Delegation.Secrets = d.secrets
	use, err := uuid.NewV7()
	if err != nil {
		return false, err
	}
	err = q.InsertDelegationUse(ctx, tokendb.InsertDelegationUseParams{OrgID: org, ID: use, DelegationID: d.id, Operation: req.OperationID, RequestRef: req.Request, Now: now})
	return err == nil, err
}

// makerHolds says whether the maker is a member whose role holds the permission now, and holds that until the transaction ends.
func (s *Service) makerHolds(ctx context.Context, tx tenancy.Tx, org, maker uuid.UUID, permission string) (bool, error) {
	role, err := heldRole(ctx, tx, memberKey{org: org, member: maker}, ownersFirst(permission))
	if errors.Is(err, errNotMember) {
		return false, nil
	}
	return err == nil && s.holds[role][permission], err
}

func tokenLives(ctx context.Context, q *tokendb.Queries, org, id uuid.UUID, now time.Time) (bool, error) {
	token, err := q.GetAuth(ctx, tokendb.GetAuthParams{OrgID: org, ID: id})
	if tenancy.IsNoRows(err) {
		return false, nil
	}
	return err == nil && token.RevokedAt == nil && now.Before(token.ExpiresAt), err
}

// holdByDelegation settles the question by the request's delegation when it can: done says the caller's own rights need not be asked. A
// request that stands on the delegation alone is refused when it no longer holds.
func (s *Service) holdByDelegation(ctx context.Context, tx tenancy.Tx, req api.AuthzRequest) (done bool, err error) {
	d := req.Delegation
	if d == nil {
		return false, nil
	}
	held, err := s.holdDelegation(ctx, tx, req)
	switch {
	case err != nil:
		return false, err
	case held:
		d.Bound = true
		return true, nil
	case d.Relied:
		return false, api.ErrDenied
	}
	return false, nil
}
