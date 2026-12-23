package module

import (
	"context"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Blobs is a module's way to the bytes of its work: the objects the Stations that hold its items wrote (Item.Writes), and the reading of
// them and of any object of its own kinds. Every form takes the module's unit of work and works only on the module's own items and kinds;
// none of them moves a byte while the unit is open: a read is decided in the unit and opened after it (Read).
type Blobs struct {
	units   BlobUnits
	uploads UploadUnits
	written WrittenUnits
}

// BlobUnits is the part of the blob store a module's Blobs uses: *blob.Units is one.
type BlobUnits interface {
	ReadIn(ctx context.Context, u *work.Unit, id uuid.UUID) (blob.Read, error)
	UnlinkIn(ctx context.Context, u *work.Unit, id uuid.UUID, h blob.Holder) error
	EndIn(ctx context.Context, u *work.Unit, id uuid.UUID, h blob.Holder) (blob.Growing, error)
}

// UploadUnits is the part of the blob store that decides an upload in a unit: *blob.UploadUnits is one.
type UploadUnits interface {
	StartUploadIn(ctx context.Context, u *work.Unit, kind string, h blob.Holder) (blob.UploadStart, error)
	UploadIn(ctx context.Context, u *work.Unit, id uuid.UUID) (blob.Upload, error)
}

// WrittenUnits is the part of the objects Stations write that a module's Blobs uses: *stations.ObjectUnits is one.
type WrittenUnits interface {
	WrittenIn(ctx context.Context, u *work.Unit, item uuid.UUID, fence int64) ([]stations.WrittenObject, error)
	DiscardOthersIn(ctx context.Context, u *work.Unit, item uuid.UUID, keep int64) (int, error)
}

// NewBlobs makes the module's way to blobs from the three parts of the kernel it stands on. The server makes it once; a module is given it
// by Kit.Blobs.
func NewBlobs(units BlobUnits, uploads UploadUnits, written WrittenUnits) *Blobs {
	return &Blobs{units: units, uploads: uploads, written: written}
}

// Written lists the objects the Stations wrote for an item of the module under one fence (zero: the fence the item is held or was
// finished under, or for one that was lost or canceled the fence its last holder wrote under), by name. What a Station wrote under any other fence is never in it.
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

// IsQuarantined says whether err is what Read answers for an object that was set apart: its content was not what was declared for it, or it
// could not be made from the parts it was written in. The object is there and cannot be read. Any other error of a read is a fault, and is
// never to be taken for this.
func IsQuarantined(err error) bool { return errors.Is(err, blob.ErrQuarantined) }

// Release lets go of an object the module held for a record of its own (holder is that record's id), in the unit. An Organization that is
// suspended (a platform hold) refuses it with an error that is also tenancy.ErrSuspended, so a job that meets it is held, not failed.
func (b *Blobs) Release(ctx context.Context, u *work.Unit, id, holder uuid.UUID) error {
	return heldWith(b.units.UnlinkIn(ctx, u, id, blob.Holder{Name: u.Module(), ID: holder}))
}

// EndAsIs ends an object that a Station was still writing for a record of the module (holder is that record's id) and will not end itself, in the
// unit that ends the record: the object is what was received whole, and the Station can add nothing after. An object of another module, of
// another record or of another Organization is refused as one that is not there. Once ended it stays as it is, however often it is asked.
func (b *Blobs) EndAsIs(ctx context.Context, u *work.Unit, id, holder uuid.UUID) (blob.Growing, error) {
	g, err := b.units.EndIn(ctx, u, id, blob.Holder{Name: u.Module(), ID: holder})
	return g, heldWith(err)
}

// heldWith adds the hold of the Organization to the blob part's own error of a platform hold.
func heldWith(err error) error {
	if errors.Is(err, blob.ErrSuspended) && !errors.Is(err, tenancy.ErrSuspended) {
		return fmt.Errorf("%w: %w", tenancy.ErrSuspended, err)
	}
	return err
}

// StartUpload decides, in the unit, to start an upload of a kind of the module's own, held by a record of the module (holder is its id),
// that a client sends in parts over many requests (blob.Upload). The object is made by Create after the unit.
func (b *Blobs) StartUpload(ctx context.Context, u *work.Unit, kind string, holder uuid.UUID) (blob.UploadStart, error) {
	return b.uploads.StartUploadIn(ctx, u, kind, blob.Holder{Name: u.Module(), ID: holder})
}

// Upload decides, in the unit, to go on with an upload of the module's own: how far it has come, and the forms that stream into it after
// the unit has ended. Another Organization's object and another module's are blob.ErrNotFound.
func (b *Blobs) Upload(ctx context.Context, u *work.Unit, id uuid.UUID) (blob.Upload, error) {
	return b.uploads.UploadIn(ctx, u, id)
}
