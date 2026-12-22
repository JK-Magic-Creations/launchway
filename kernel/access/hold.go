package access

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/accessdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/memberdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/internal/tokendb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// ownersFirst says whether the changes of a permission lock the Owners. Their caller, who may be one, is held after the Owners are locked: two
// Owners who each held themselves first would wait for each other.
func ownersFirst(permission string) bool {
	return permission == permissionMembers || permission == permissionConnections
}

const (
	permissionMembers     = "member.manage"
	permissionConnections = "identity_connections.manage"
)

// HoldCaller is the API's CallerHolder: it reads what a person or a service account may do in the transaction of the change, not from
// memory, and holds it until the transaction ends. A removal, a demotion or a disabling beside the change waits for it and then ends
// what it made; one that came first refuses it, as does the end of the session or the token the call came with. The machines' own
// credentials are no member's and are judged by their own checks.
func (s *Service) HoldCaller(ctx context.Context, tx tenancy.Tx, req api.AuthzRequest) error {
	p, org := req.Principal, req.Organization.ID()
	service := p.Kind == entry.ActorService || p.Kind == entry.ActorAgent
	if !service && p.Kind != entry.ActorPerson {
		return nil
	}
	if p.Organization != org.String() || req.Permission == "" {
		return api.ErrDenied
	}
	role, err := heldRole(ctx, tx, memberKey{org: org, member: p.ID, service: service}, ownersFirst(req.Permission))
	if err == nil && !s.holds[role][req.Permission] {
		err = errNotMember
	}
	if err == nil && p.Via == entry.ViaToken {
		err = s.liveGrant(ctx, tx, org, p.TokenRef, req.Permission)
	} else if err == nil {
		err = sessionStands(ctx, tx, p.TokenRef)
	}
	if errors.Is(err, errNotMember) {
		return api.ErrDenied
	}
	return err
}

// heldRole locks the active member or service account and returns its role, with the Owners locked before it when asked; errNotMember
// when it is not there or not active.
func heldRole(ctx context.Context, tx tenancy.Tx, k memberKey, owners bool) (string, error) {
	var role, state string
	if k.service {
		row, err := tokendb.New(tx).HoldServiceAccount(ctx, tokendb.HoldServiceAccountParams{OrgID: k.org, ID: k.member})
		if err != nil {
			return "", noMember(err)
		}
		role, state = row.Role, row.State
	} else {
		q := memberdb.New(tx)
		if owners {
			if _, err := q.LockOwners(ctx, k.org); err != nil {
				return "", err
			}
		}
		row, err := q.HoldMember(ctx, memberdb.HoldMemberParams{OrgID: k.org, ID: k.member})
		if err != nil {
			return "", noMember(err)
		}
		role, state = row.Role, row.State
	}
	if state != "active" {
		return "", errNotMember
	}
	return role, nil
}

func noMember(err error) error {
	if tenancy.IsNoRows(err) {
		return errNotMember
	}
	return err
}

// liveGrant refuses (errNotMember) a token that ended, or that was made with a role without the permission.
func (s *Service) liveGrant(ctx context.Context, tx tenancy.Tx, org, token uuid.UUID, permission string) error {
	row, err := tokendb.New(tx).GetAuth(ctx, tokendb.GetAuthParams{OrgID: org, ID: token})
	if err != nil {
		return noMember(err)
	}
	if row.RevokedAt != nil || !s.clock.Now().Before(row.ExpiresAt) || !s.holds[row.Role][permission] {
		return errNotMember
	}
	return nil
}

// sessionStands refuses (errNotMember) a session that ended.
func sessionStands(ctx context.Context, tx tenancy.Tx, session uuid.UUID) error {
	row, err := accessdb.New(tx).GetPersonSession(ctx, session)
	if err != nil {
		return noMember(err)
	}
	if row.EndedAt != nil {
		return errNotMember
	}
	return nil
}

// holdSelf is HoldCaller for the changes a person makes to their own account, which are no permission's: it holds the member and refuses
// (api.ErrUnauthenticated) one who was removed, or whose session ended, after the call was let in.
func holdSelf(ctx context.Context, tx tenancy.Tx, m Member, owners bool) error {
	_, err := heldRole(ctx, tx, memberKey{org: m.Org, member: m.Member}, owners)
	if err == nil {
		err = sessionStands(ctx, tx, m.Session)
	}
	if errors.Is(err, errNotMember) {
		return api.ErrUnauthenticated
	}
	return err
}

// byMember is inOrg for a change a person makes to their own account: the member is held first (holdSelf).
func (s *Service) byMember(ctx context.Context, m Member, fn func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (context.Context, []entry.Entry, error)) error {
	return s.inOrg(ctx, m.Org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (context.Context, []entry.Entry, error) {
		if err := holdSelf(ctx, tx, m, false); err != nil {
			return ctx, nil, err
		}
		return fn(ctx, tx, scope)
	})
}
