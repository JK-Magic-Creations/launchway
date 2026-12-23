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
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/directory"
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

// The order of the locks a change takes, everywhere in this part: the turn at the Owners, the Owners, the member, the person, the connection the session came
// through, the session. A change that locks the Owners takes its caller's member alone from the start (FOR UPDATE), as it may be the member it
// removes: whoever shares a row and then wants it alone waits for all who share it, and one of them may be waiting for the session. A
// sign-in that replaces the browser's session, which may be another person's, takes that person before its own (lockCookiePerson).

// lockOwners locks the Owners of the Organization for the rest of the transaction and answers their ids. Every place that does so goes
// through here, so that all take the turn before the rows (LockOwnersTurn).
func lockOwners(ctx context.Context, q *memberdb.Queries, org uuid.UUID) ([]uuid.UUID, error) {
	if err := q.LockOwnersTurn(ctx, org); err != nil {
		return nil, err
	}
	return q.LockOwners(ctx, org)
}

// HoldCaller is the API's CallerHolder: it reads what a person or a service account may do in the transaction of the change, not from
// memory, and holds it until the transaction ends, with the session the call came with. A removal, a demotion, a disabling or the end of
// the session beside the change waits for it; one that came first refuses it, as does the end of the token. The machines' own credentials
// are no member's and are judged by their own checks.
func (s *Service) HoldCaller(ctx context.Context, tx tenancy.Tx, req api.AuthzRequest) error {
	p, org := req.Principal, req.Organization.ID()
	service := p.Kind == entry.ActorService || p.Kind == entry.ActorAgent
	if !service && p.Kind != entry.ActorPerson {
		return nil
	}
	if p.Organization != org.String() || req.Permission == "" {
		return api.ErrDenied
	}
	if done, derr := s.holdByDelegation(ctx, tx, req); done || derr != nil {
		return derr
	}
	return s.holdOwnRights(ctx, tx, req, service)
}

// holdOwnRights is HoldCaller for the caller's own role, session or token.
func (s *Service) holdOwnRights(ctx context.Context, tx tenancy.Tx, req api.AuthzRequest, service bool) error {
	p, org := req.Principal, req.Organization.ID()
	role, err := heldRole(ctx, tx, memberKey{org: org, member: p.ID, service: service}, ownersFirst(req.Permission))
	if err != nil && !errors.Is(err, errNotMember) {
		return err
	}
	if err == nil && !s.holds[role][req.Permission] {
		err = errNotMember
	}
	if p.Via != entry.ViaToken {
		// Asked of one who may not either: a session that has ended is no session, whatever its member may do.
		if serr := s.holdPersonAndSession(ctx, tx, org, p, ownersFirst(req.Permission)); serr != nil {
			return serr
		}
	} else if err == nil {
		err = s.liveGrant(ctx, tx, org, p.TokenRef, req.Permission)
	}
	if errors.Is(err, errNotMember) {
		return api.ErrDenied
	}
	return err
}

// heldRole locks the active member or service account and returns its role, with the Owners locked before it when asked, and then the
// member alone; errNotMember when it is not there or not active.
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
			if _, err := lockOwners(ctx, q, k.org); err != nil {
				return "", err
			}
			row, err := q.LockMemberExclusive(ctx, memberdb.LockMemberExclusiveParams{OrgID: k.org, ID: k.member})
			if err != nil {
				return "", noMember(err)
			}
			role, state = row.Role, row.State
		} else {
			row, err := q.HoldMember(ctx, memberdb.HoldMemberParams{OrgID: k.org, ID: k.member})
			if err != nil {
				return "", noMember(err)
			}
			role, state = row.Role, row.State
		}
	}
	if state != "active" {
		return "", errNotMember
	}
	return role, nil
}

// holdPersonAndSession holds the session a call came with. With person, the caller's own person is locked before it: a caller who removes
// themselves changes their person after this, and everything that ends a session takes the person first.
func (s *Service) holdPersonAndSession(ctx context.Context, tx tenancy.Tx, org uuid.UUID, p api.Principal, person bool) error {
	if person {
		if err := lockPersonOf(ctx, tx, org, p.ID); err != nil {
			return err
		}
	}
	return s.holdSession(ctx, tx, org, p.TokenRef)
}

// lockPersonOf locks the person a member is. A member who is gone has none: their session is refused after this.
func lockPersonOf(ctx context.Context, tx tenancy.Tx, org, member uuid.UUID) error {
	q := accessdb.New(tx)
	person, err := q.GetMember(ctx, accessdb.GetMemberParams{OrganizationID: org, MemberID: member})
	if err == nil {
		_, err = q.LockPerson(ctx, person)
	}
	if tenancy.IsNoRows(err) {
		return nil
	}
	return err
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

// holdSession holds the session of a person until the transaction ends, and the connection it came through before it, and refuses
// (api.ErrUnauthenticated) one that ended, or a proof that has become too old for the operation (api.StillProved). org is the zero id in a
// transaction of no Organization, which then holds nothing but the session. The member and the person are locked before.
func (s *Service) holdSession(ctx context.Context, tx tenancy.Tx, org, session uuid.UUID) error {
	q := accessdb.New(tx)
	if org != uuid.Nil {
		row, err := q.GetPersonSession(ctx, session)
		if err != nil {
			return noSession(err)
		}
		// Turning a connection off takes it, and then ends its sessions.
		if row.ConnectionID != nil {
			if err = holdConnection(ctx, tx, org, *row.ConnectionID); err != nil {
				return noSession(err)
			}
		}
	}
	if _, err := q.HoldPersonSession(ctx, accessdb.HoldPersonSessionParams{ID: session, Now: s.clock.Now()}); err != nil {
		return noSession(err)
	}
	return api.StillProved(ctx)
}

// noSession is the answer for a session that is not there, or whose connection is off.
func noSession(err error) error {
	if tenancy.IsNoRows(err) || errors.Is(err, errRefused) {
		return api.ErrUnauthenticated
	}
	return err
}

// holdOperator holds the operator the context acts for, and the session they act with, in the transaction of a change they make to the
// installation, and refuses (api.ErrUnauthenticated) one whose session has ended. An operator's changes run one after the other. Any other
// actor (the host's own command, the system, a machine) has no session and is judged elsewhere.
func (s *Service) holdOperator(ctx context.Context, tx tenancy.Tx) error {
	who, ok := entry.ActorFrom(ctx)
	if !ok || who.Kind != entry.ActorOperator || who.Via != entry.ViaSession {
		return nil
	}
	q := accessdb.New(tx)
	if _, err := q.LockOperator(ctx, who.Ref); err != nil {
		return noSession(err)
	}
	if _, err := q.HoldSession(ctx, accessdb.HoldSessionParams{ID: who.TokenRef, OperatorID: who.Ref, Now: s.clock.Now()}); err != nil {
		return noSession(err)
	}
	return api.StillProved(ctx)
}

// HoldOperator is holdOperator for the part that changes Organizations on an operator's word, in its own transactions.
func (s *Service) HoldOperator(ctx context.Context, tx tenancy.Tx) error {
	return s.holdOperator(ctx, tx)
}

// byOperator is the door's Write for a change an operator makes: they are held first (holdOperator).
func (s *Service) byOperator(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error)) error {
	return s.door.Write(ctx, func(ctx context.Context, tx tenancy.Tx) ([]directory.Entry, error) {
		if err := s.holdOperator(ctx, tx); err != nil {
			return nil, err
		}
		return fn(ctx, tx)
	})
}

// holdSelf is HoldCaller for the changes a person makes to their own account, which are no permission's: it holds the member, locks the
// person, so that such changes of one person run one after the other, holds the session, and refuses (api.ErrUnauthenticated) one who was
// removed, or whose session ended, after the call was let in.
func (s *Service) holdSelf(ctx context.Context, tx tenancy.Tx, m Member, owners bool) error {
	_, err := heldRole(ctx, tx, memberKey{org: m.Org, member: m.Member}, owners)
	if err == nil {
		_, err = accessdb.New(tx).LockPerson(ctx, m.Person)
	}
	if errors.Is(err, errNotMember) || tenancy.IsNoRows(err) {
		return api.ErrUnauthenticated
	}
	if err != nil {
		return err
	}
	return s.holdSession(ctx, tx, m.Org, m.Session)
}

// byMember is inOrg for a change a person makes to their own account: they are held first (holdSelf).
func (s *Service) byMember(ctx context.Context, m Member, fn func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (context.Context, []entry.Entry, error)) error {
	return s.inOrg(ctx, m.Org, false, func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) (context.Context, []entry.Entry, error) {
		if err := s.holdSelf(ctx, tx, m, false); err != nil {
			return ctx, nil, err
		}
		return fn(ctx, tx, scope)
	})
}
