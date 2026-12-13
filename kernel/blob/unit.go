package blob

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The forms below are what a module uses: each works in the transaction of the module's unit of work, and its entries count as
// the unit's, so the change to the module's own rows and the change to the object commit together and are recorded. The forms
// that take a Scope are the kernel's (a module cannot call them: it can hold no Scope, rule scope-type, and they are not on its surface, rule module-surface).

// CommitIn makes the object of a finalized upload in the unit's transaction (see CommitTx).
func (s *Service) CommitIn(ctx context.Context, u *work.Unit, r *Ready) (Object, error) {
	ctx, k, err := u.Kernel(ctx)
	if err != nil {
		return Object{}, err
	}
	return s.CommitTx(ctx, k.Tx, k.Scope, r)
}

// LinkIn makes a record of the module a holder of an object, in the unit's transaction (see Link).
func (s *Service) LinkIn(ctx context.Context, u *work.Unit, id uuid.UUID, h Holder) error {
	ctx, k, err := u.Kernel(ctx)
	if err != nil {
		return err
	}
	return s.Link(ctx, k.Tx, k.Scope, id, h)
}

// UnlinkIn ends a record's hold on an object, in the unit's transaction (see Unlink).
func (s *Service) UnlinkIn(ctx context.Context, u *work.Unit, id uuid.UUID, h Holder) error {
	ctx, k, err := u.Kernel(ctx)
	if err != nil {
		return err
	}
	return s.Unlink(ctx, k.Tx, k.Scope, id, h)
}

// PlaceHoldIn places a hold on an object, in the unit's transaction (see PlaceHold).
func (s *Service) PlaceHoldIn(ctx context.Context, u *work.Unit, id uuid.UUID, h Holder) error {
	ctx, k, err := u.Kernel(ctx)
	if err != nil {
		return err
	}
	return s.PlaceHold(ctx, k.Tx, k.Scope, id, h)
}

// ReleaseHoldIn releases a hold on an object, in the unit's transaction (see ReleaseHold).
func (s *Service) ReleaseHoldIn(ctx context.Context, u *work.Unit, id uuid.UUID, h Holder) error {
	ctx, k, err := u.Kernel(ctx)
	if err != nil {
		return err
	}
	return s.ReleaseHold(ctx, k.Tx, k.Scope, id, h)
}

// RestoreIn takes back a deleted object while its undo window is open, in the unit's transaction (see Restore).
func (s *Service) RestoreIn(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	ctx, k, err := u.Kernel(ctx)
	if err != nil {
		return err
	}
	return s.Restore(ctx, k.Tx, k.Scope, id)
}
