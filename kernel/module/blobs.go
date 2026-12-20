package module

import (
	"context"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Blobs is a module's way to the bytes of its work: the objects the Stations that hold its items wrote (Item.Writes), and the reading of
// them and of any object of its own kinds. Every form takes the module's unit of work and works only on the module's own items and kinds;
// none of them moves a byte while the unit is open: a read is decided in the unit and opened after it (Read).
type Blobs struct {
	units   BlobUnits
	written WrittenUnits
}

// BlobUnits is the part of the blob store a module's Blobs uses: *blob.Units is one.
type BlobUnits interface {
	ReadIn(ctx context.Context, u *work.Unit, id uuid.UUID) (blob.Read, error)
	UnlinkIn(ctx context.Context, u *work.Unit, id uuid.UUID, h blob.Holder) error
}

// WrittenUnits is the part of the objects Stations write that a module's Blobs uses: *stations.ObjectUnits is one.
type WrittenUnits interface {
	WrittenIn(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64) ([]stations.WrittenObject, error)
	DiscardOthersIn(ctx context.Context, u *work.Unit, item uuid.UUID, keep int64) (int, error)
}

// NewBlobs makes the module's way to blobs from the two parts of the kernel it stands on. The server makes it once; a module is given it
// by Kit.Blobs.
func NewBlobs(units BlobUnits, written WrittenUnits) *Blobs {
	return &Blobs{units: units, written: written}
}

// Written lists the objects the Stations wrote for an item of the module under one fence (zero: the fence the item is held or was
// finished under), by name. What a Station wrote under any other fence is never in it.
func (b *Blobs) Written(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64) ([]stations.WrittenObject, error) {
	return b.written.WrittenIn(ctx, u, item, fence)
}

// Discard lets go of the objects written for an item under every fence but keep, so the blob part collects them. A module calls it when
// it accepts the result of one fence: what a Station that had lost its hold wrote is then kept by nothing.
func (b *Blobs) Discard(ctx context.Context, u *work.Unit, item uuid.UUID, keep int64) (int, error) {
	return b.written.DiscardOthersIn(ctx, u, item, keep)
}

// Read decides, in the unit, a read of an object of the module's own kinds: it is there, and how far it has come. The bytes are read by
// the Read's Open after the unit has ended (api.File's opener), and a reader that waits for a log to grow waits there too.
func (b *Blobs) Read(ctx context.Context, u *work.Unit, id uuid.UUID) (blob.Read, error) {
	return b.units.ReadIn(ctx, u, id)
}

// Release lets go of an object the module held for a record of its own (holder is that record's id), in the unit.
func (b *Blobs) Release(ctx context.Context, u *work.Unit, id, holder uuid.UUID) error {
	return b.units.UnlinkIn(ctx, u, id, blob.Holder{Name: u.Module(), ID: holder})
}
