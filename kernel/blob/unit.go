package blob

import (
	"context"
	"io"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Units is the store of objects as a module uses it: the forms that take the module's unit of work, and nothing else. A module is
// handed Units, never the Service, whose other forms take a Scope and are the kernel's: every exported method of a type a module can
// reach is on its surface (rule module-surface, and the test that walks what a module reaches).
type Units struct{ s *Service }

// Units is the store as a module uses it.
func (s *Service) Units() *Units { return &Units{s: s} }

// UploadUnits is the forms that decide an upload in a module's unit of work. They are the kernel's: a module is given them only through
// its Kit.Blobs (StartUpload and Upload, which fix the holder to the module's own), never by name, so they are not on the module surface.
type UploadUnits struct{ s *Service }

// UploadUnits is the forms that decide an upload, for the part of the kernel that makes a module's Blobs.
func (s *Service) UploadUnits() *UploadUnits { return &UploadUnits{s: s} }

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

// Read is an object a module decided, in a unit of work, to give to a reader. The decision is made in the unit (the object is the
// module's, it is there, and how far it has come); the bytes are read afterwards, by Open, and Wait may be used after the unit has ended
// as well: no transaction of the unit is open while bytes flow or while a reader waits for more. It holds the Organization it was made
// for, which the module cannot name.
type Read struct {
	s     *Service
	scope tenancy.Scope
	id    uuid.UUID
	// State is how far the object had come when the unit decided: its size and whether it is final (committed).
	State Growing
}

// ReadIn decides a read of an object of the unit's module, in the unit's transaction: the kind of the object must be one the module
// declared (its name starts with the module's), and the object, a growing one or an ordinary one, must be there. It answers what the
// object was at that moment. Another Organization's object, or none, is ErrNotFound: nothing tells them apart.
func (b *Units) ReadIn(ctx context.Context, u *work.Unit, id uuid.UUID) (Read, error) {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return Read{}, err
	}
	g, err := b.s.stateIn(ctx, blobdb.New(k.Tx), k.Scope.Organization().ID(), id)
	if err != nil {
		return Read{}, err
	}
	if !strings.HasPrefix(g.Kind, u.Module()+"-") {
		return Read{}, ErrNotFound
	}
	return Read{s: b.s, scope: k.Scope, id: id, State: g}, nil
}

// Open reads length bytes of the object from offset (a negative length reads to the end of what is durable). It runs after the unit.
func (r Read) Open(ctx context.Context, offset, length int64) (io.ReadCloser, Growing, error) {
	return r.s.OpenGrowing(ctx, r.scope, r.id, offset, length)
}

// Wait waits until the object holds more than after bytes, or no more will come, or ctx ends, and says where it is. It runs after the unit.
func (r Read) Wait(ctx context.Context, after int64) (Growing, error) {
	return r.s.Wait(ctx, r.scope, r.id, after)
}

// EndIn ends the growth of an object of the unit's module whose writer is gone, in the unit's transaction: its size is what is durable, a part
// that was still on its way is not in it, and the writer can neither add to it nor end it any more. Only the record h that holds the object ends
// it, and only while its kind is one the module declared; any other object is ErrNotFound. One that was ended already is left as it is, so the
// job that ends it may run again. Followers of the object see the end within GrowConfig.FollowRecheck.
func (b *Units) EndIn(ctx context.Context, u *work.Unit, id uuid.UUID, h Holder) (Growing, error) {
	ctx, k, err := work.KernelOf(ctx, u)
	if err != nil {
		return Growing{}, err
	}
	return b.s.endGrowing(ctx, k.Tx, k.Scope, u.Module(), id, h)
}
