package access

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// roleFn is what one change of the records of role servers does in its transaction: it returns what it records.
type roleFn func(ctx context.Context, rt roleTx) ([]roleEntry, error)

// roleOps are the operations on the role servers of one owner (the zero id: the installation's own, run by the platform). They run
// in a transaction of their own (ownRoleOps), or in the transaction of a request the API made for an Organization (roleOpsIn):
// the same code does both, so a route and a test change the records the same way.
type roleOps struct {
	s     *Service
	owner uuid.UUID
	// run runs a change, recorded where it belongs, and read runs a read.
	run  func(ctx context.Context, fn roleFn) error
	read func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error
}

// ownRoleOps are the operations of the owner, each in a transaction of its own: the directory's for the platform's servers
// (recorded in the installation's trail), the Organization's for its own (recorded in its ledger).
func (s *Service) ownRoleOps(owner uuid.UUID) roleOps {
	return roleOps{
		s: s, owner: owner,
		run:  func(ctx context.Context, fn roleFn) error { return s.inRole(ctx, owner, fn) },
		read: s.door.Read,
	}
}

// roleOpsIn are the operations of the Organization of a request, in the transaction the API opened for it: the changes are
// recorded in the Organization's ledger in that transaction, and commit or roll back with the request.
func (s *Service) roleOpsIn(tx tenancy.Tx, scope tenancy.Scope) roleOps {
	return roleOps{
		s: s, owner: scope.Organization().ID(),
		run: func(ctx context.Context, fn roleFn) error {
			if s.rec == nil {
				return ErrConfig
			}
			entries, err := fn(ctx, roleTx{tx: tx, svc: s, scope: &scope})
			if errors.Is(err, errRoleNoChange) {
				// Nothing was changed before a change that is not needed is found, so the request has nothing to undo.
				return nil
			}
			if err != nil {
				return err
			}
			if len(entries) == 0 {
				return errUnrecorded
			}
			for _, e := range entries {
				if rerr := s.rec.Record(ctx, tx, scope, entry.Entry{Kind: e.kind, Target: e.target, Facts: e.facts}); rerr != nil {
					return rerr
				}
			}
			return nil
		},
		read: func(ctx context.Context, fn func(ctx context.Context, tx tenancy.Tx) error) error { return fn(ctx, tx) },
	}
}
