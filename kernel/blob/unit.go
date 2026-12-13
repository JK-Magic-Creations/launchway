package blob

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Units is the store of objects as a module uses it: the forms that take the module's unit of work, and nothing else. A module is
// handed Units, never the Service, whose other forms take a Scope and are the kernel's: every exported method of a type a module can
// reach is on its surface (rule module-surface, and the test that walks what a module reaches).
type Units struct{ s *Service }

// Units is the store as a module uses it.
func (s *Service) Units() *Units { return &Units{s: s} }

// The forms below are what a module uses: each works in the transaction of the module's unit of work, and its entries count as
// the unit's, so the change to the module's own rows and the change to the object commit together and are recorded. The forms
// that take a Scope are the kernel's (a module cannot call them: it can hold no Scope, rule scope-type, and they are not on its surface, rule module-surface).

// CommitIn makes the object of a finalized upload in the unit's transaction (see CommitTx).
func (b *Units) CommitIn(ctx context.Context, u *work.Unit, r *Ready) (Object, error) {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return Object{}, err
	}
	return b.s.CommitTx(ctx, k.Tx, k.Scope, r)
}

// LinkIn makes a record of the module a holder of an object, in the unit's transaction (see Link).
func (b *Units) LinkIn(ctx context.Context, u *work.Unit, id uuid.UUID, h Holder) error {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	return b.s.Link(ctx, k.Tx, k.Scope, id, h)
}

// UnlinkIn ends a record's hold on an object, in the unit's transaction (see Unlink).
func (b *Units) UnlinkIn(ctx context.Context, u *work.Unit, id uuid.UUID, h Holder) error {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	return b.s.Unlink(ctx, k.Tx, k.Scope, id, h)
}

// PlaceHoldIn places a hold on an object, in the unit's transaction (see PlaceHold).
func (b *Units) PlaceHoldIn(ctx context.Context, u *work.Unit, id uuid.UUID, h Holder) error {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	return b.s.PlaceHold(ctx, k.Tx, k.Scope, id, h)
}

// ReleaseHoldIn releases a hold on an object, in the unit's transaction (see ReleaseHold).
func (b *Units) ReleaseHoldIn(ctx context.Context, u *work.Unit, id uuid.UUID, h Holder) error {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	return b.s.ReleaseHold(ctx, k.Tx, k.Scope, id, h)
}

// RestoreIn takes back a deleted object while its undo window is open, in the unit's transaction (see Restore).
func (b *Units) RestoreIn(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return err
	}
	return b.s.Restore(ctx, k.Tx, k.Scope, id)
}
