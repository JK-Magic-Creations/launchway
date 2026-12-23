package module_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// kernelParts stands for the parts of the kernel a module's way to blobs is made of, and keeps what it was asked.
type kernelParts struct {
	read        uuid.UUID
	unlinkedID  uuid.UUID
	endedID     uuid.UUID
	holder      blob.Holder
	written     uuid.UUID
	fence       int64
	kept        int64
	module      string
	startedKind string
	// readErr and unlinkErr are what the stand-in answers instead of success.
	readErr, unlinkErr error
}

func (k *kernelParts) ReadIn(_ context.Context, u *work.Unit, id uuid.UUID) (blob.Read, error) {
	k.read, k.module = id, u.Module()
	if k.readErr != nil {
		return blob.Read{}, k.readErr
	}
	return blob.Read{State: blob.Growing{Size: 7}}, nil
}

func (k *kernelParts) UnlinkIn(_ context.Context, _ *work.Unit, id uuid.UUID, h blob.Holder) error {
	k.unlinkedID, k.holder = id, h
	return k.unlinkErr
}

func (k *kernelParts) StartUploadIn(_ context.Context, u *work.Unit, kind string, h blob.Holder) (blob.UploadStart, error) {
	k.module, k.holder, k.startedKind = u.Module(), h, kind
	return blob.UploadStart{}, k.readErr
}

func (k *kernelParts) UploadIn(_ context.Context, _ *work.Unit, id uuid.UUID) (blob.Upload, error) {
	k.read = id
	return blob.Upload{State: blob.Growing{Size: 9}}, k.readErr
}

func (k *kernelParts) EndIn(_ context.Context, _ *work.Unit, id uuid.UUID, h blob.Holder) (blob.Growing, error) {
	k.endedID, k.holder = id, h
	return blob.Growing{Size: 7, Final: true}, k.unlinkErr
}

func (k *kernelParts) WrittenIn(_ context.Context, _ *work.Unit, item uuid.UUID, fence int64) ([]stations.WrittenObject, error) {
	k.written, k.fence = item, fence
	return []stations.WrittenObject{{Name: "log"}}, nil
}

func (k *kernelParts) DiscardOthersIn(_ context.Context, _ *work.Unit, _ uuid.UUID, keep int64) (int, error) {
	k.kept = keep
	return 3, nil
}

// A module's way to blobs asks the kernel in the module's own unit for what Stations wrote, and for what it may read.
func TestAModulesWayToBlobsAsksTheKernelInItsOwnUnit(t *testing.T) {
	parts, run := blobsRun(t)
	item, object := uuid.New(), uuid.New()
	run(func(ctx context.Context, u *work.Unit, blobs *module.Blobs) error {
		got, err := blobs.Written(ctx, u, item, 4)
		if err != nil || len(got) != 1 || got[0].Name != "log" || parts.written != item || parts.fence != 4 {
			t.Errorf("what Stations wrote: %+v %v", got, err)
		}
		if n, derr := blobs.Discard(ctx, u, item, 4); derr != nil || n != 3 || parts.kept != 4 {
			t.Errorf("what was let go of: %d %v", n, derr)
		}
		if read, rerr := blobs.Read(ctx, u, object); rerr != nil || read.State.Size != 7 || parts.read != object || parts.module != "notes" {
			t.Errorf("the read: %+v %v", read, rerr)
		}
		return nil
	})
}

// A module lets go of an object as its own record: the holder is the unit's module and the record the module gave.
func TestAModuleLetsGoOfAnObjectAsItsOwnRecord(t *testing.T) {
	parts, run := blobsRun(t)
	object, record := uuid.New(), uuid.New()
	run(func(ctx context.Context, u *work.Unit, blobs *module.Blobs) error {
		return blobs.Release(ctx, u, object, record)
	})
	if parts.unlinkedID != object || parts.holder != (blob.Holder{Name: "notes", ID: record}) {
		t.Errorf("the object let go of: %v by %+v, want it let go of by the module's own record", parts.unlinkedID, parts.holder)
	}
}

// A module ends an object a lost Station was writing for its own record, and meets a platform hold as the hold of the Organization.
func TestAModuleEndsAnObjectOfItsOwnRecordAsItIs(t *testing.T) {
	parts, run := blobsRun(t)
	object, record := uuid.New(), uuid.New()
	run(func(ctx context.Context, u *work.Unit, blobs *module.Blobs) error {
		g, err := blobs.EndAsIs(ctx, u, object, record)
		if err != nil || g.Size != 7 || parts.endedID != object || parts.holder != (blob.Holder{Name: "notes", ID: record}) {
			t.Errorf("ended %v of %+v: %+v, %v", parts.endedID, parts.holder, g, err)
		}
		parts.unlinkErr = blob.ErrSuspended
		if _, err = blobs.EndAsIs(ctx, u, object, record); !errors.Is(err, tenancy.ErrSuspended) {
			t.Errorf("under a hold: %v", err)
		}
		return nil
	})
}

// An Organization with a platform hold refuses the release of an object with the blob part's error, which a job meets as the hold of its
// Organization too (it is held, not failed); any other fault comes through as it is, and an object set apart is the module's own name.
func TestAReleaseThatMeetsAPlatformHoldIsAlsoTheHoldOfTheOrganization(t *testing.T) {
	parts, run := blobsRun(t)
	parts.unlinkErr = blob.ErrSuspended
	run(func(ctx context.Context, u *work.Unit, blobs *module.Blobs) error {
		err := blobs.Release(ctx, u, uuid.New(), uuid.New())
		if !errors.Is(err, tenancy.ErrSuspended) || !errors.Is(err, blob.ErrSuspended) {
			t.Errorf("a release under a hold: %v, want both the hold of the Organization and the blob part's own", err)
		}
		parts.unlinkErr = blob.ErrNotFound
		if err = blobs.Release(ctx, u, uuid.New(), uuid.New()); !errors.Is(err, blob.ErrNotFound) || errors.Is(err, tenancy.ErrSuspended) {
			t.Errorf("another fault: %v", err)
		}
		if module.IsQuarantined(blob.ErrNotFound) || module.IsQuarantined(errors.New("statement timeout")) {
			t.Error("a fault is taken for an object set apart")
		}
		parts.readErr = blob.ErrQuarantined
		if _, err = blobs.Read(ctx, u, uuid.New()); !module.IsQuarantined(err) {
			t.Errorf("a read of an object set apart: %v", err)
		}
		return nil
	})
}

// blobsRun is a module's way to blobs over a stand-in for the kernel, and a way to run code of the module "notes" in a unit with it.
func blobsRun(t *testing.T) (*kernelParts, func(fn func(ctx context.Context, u *work.Unit, blobs *module.Blobs) error)) {
	t.Helper()
	cell, _ := wall.NewCellWith(t, wall.Pool{})
	acme := wall.NewOrganization(t, cell, "acme")
	parts := &kernelParts{}
	blobs := module.NewBlobs(parts, parts, parts)
	units := worktest.Units{Module: "notes", Recorder: recordtest.Memory(), Checker: wall.Checker(t, cell)}
	return parts, func(fn func(ctx context.Context, u *work.Unit, blobs *module.Blobs) error) {
		t.Helper()
		if err := units.Do(t.Context(), acme, false, func(ctx context.Context, u *work.Unit) error { return fn(ctx, u, blobs) }); err != nil {
			t.Fatal(err)
		}
	}
}

// A module starts and goes on with an upload as its own record: the holder is the unit's module and the record the module gave.
func TestAModuleStartsAndContinuesAnUploadAsItsOwnRecord(t *testing.T) {
	parts, run := blobsRun(t)
	object, record := uuid.New(), uuid.New()
	run(func(ctx context.Context, u *work.Unit, blobs *module.Blobs) error {
		if _, err := blobs.StartUpload(ctx, u, "notes-layer", record); err != nil || parts.holder != (blob.Holder{Name: "notes", ID: record}) || parts.startedKind != "notes-layer" {
			t.Errorf("start: %v, holder %+v kind %q", err, parts.holder, parts.startedKind)
		}
		if up, err := blobs.Upload(ctx, u, object); err != nil || up.State.Size != 9 || parts.read != object {
			t.Errorf("continue: %+v %v", up, err)
		}
		return nil
	})
}
