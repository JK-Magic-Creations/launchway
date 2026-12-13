package blob_test

import (
	"bytes"
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// runIn runs fn in a transaction of the Organization.
func runIn(w *testWorld, scope tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) error {
	w.T.Helper()
	return tenancy.InOrg(w.Ctx(), scope, tenancy.Options{}, fn)
}

func TestAnObjectNothingRefersToAnyMoreIsCollectedTombstonedAndThenRemoved(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	h := newHolder()
	o, err := w.TryUpload(ctx, w.A, blob.KindArtifact, content(1000), 0, h)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.Get(ctx, w.A, o.ID); err != nil {
		t.Fatal(err)
	}
	// A second holder, then both let go: the object lives until the last has.
	second := newHolder()
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Link(ctx, tx, w.A, o.ID, second) }); err != nil {
		t.Fatal(err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Unlink(ctx, tx, w.A, o.ID, h) }); err != nil {
		t.Fatal(err)
	}
	w.Run(w.A, blob.JobCollect, uuid.Nil)
	if _, err = w.Svc.Get(ctx, w.A, o.ID); err != nil {
		t.Fatalf("the object went while a holder remained: %v", err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Unlink(ctx, tx, w.A, o.ID, second) }); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.Get(ctx, w.A, o.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Fatalf("an object with no reference can still be read: %v", err)
	}
	w.Run(w.A, blob.JobCollect, uuid.Nil)
	if _, err = w.Svc.Open(ctx, w.A, o.ID, 0, -1); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("a tombstoned object can be opened: %v", err)
	}
	if countFiles(t, w.FSDir) != 1 {
		t.Fatal("the bytes were removed with the tombstone: they must wait for the grace")
	}
	if err = w.RunErr(w.A, blob.JobRemove, o.ID); err == nil {
		t.Error("the removal ran before the grace was over and did not say so")
	}
	w.Clock.Advance(time.Hour)
	w.Run(w.A, blob.JobRemove, o.ID)
	w.Run(w.A, blob.JobRemove, o.ID)
	checkRemoved(t, w)
}

func TestALegalHoldBlocksDeletionAndCollection(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	h := newHolder()
	o, err := w.TryUpload(ctx, w.A, blob.KindSource, content(100), 0, h)
	if err != nil {
		t.Fatal(err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.PlaceHold(ctx, tx, w.A, o.ID, hold("case-42"))
	}); err != nil {
		t.Fatal(err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.PlaceHold(ctx, tx, w.A, o.ID, hold("case-42"))
	}); err != nil {
		t.Errorf("placing the same hold twice: %v", err)
	}
	if err = w.Svc.Delete(ctx, w.A, o.ID); !errors.Is(err, blob.ErrHeld) {
		t.Fatalf("Delete under a hold: %v", err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Unlink(ctx, tx, w.A, o.ID, h) }); err != nil {
		t.Fatal(err)
	}
	w.Run(w.A, blob.JobCollect, uuid.Nil)
	w.Clock.Advance(time.Hour)
	w.Run(w.A, blob.JobRemove, o.ID)
	if countFiles(t, w.FSDir) != 1 {
		t.Fatal("the bytes of an object on hold were removed")
	}
	// Releasing the hold lets the collection go on.
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.ReleaseHold(ctx, tx, w.A, o.ID, hold("case-42"))
	}); err != nil {
		t.Fatal(err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error {
		return w.Svc.ReleaseHold(ctx, tx, w.A, o.ID, hold("case-42"))
	}); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("releasing a hold twice: %v", err)
	}
	w.Run(w.A, blob.JobCollect, uuid.Nil)
	w.Clock.Advance(time.Hour)
	w.Run(w.A, blob.JobRemove, o.ID)
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("%d files left after the hold was released", n)
	}
}

func TestRetentionBlocksDeletionUntilItEnds(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	if _, err := w.Svc.SetPlacement(ctx, w.A, blob.Placement{Kind: blob.KindLog, Store: FSStore, RetentionDays: 30}); err != nil {
		t.Fatal(err)
	}
	h := newHolder()
	o, err := w.TryUpload(ctx, w.A, blob.KindLog, content(100), 0, h)
	if err != nil {
		t.Fatal(err)
	}
	if want := startTime().Add(30 * 24 * time.Hour); !o.RetainUntil.Equal(want) {
		t.Fatalf("retained until %v, want %v", o.RetainUntil, want)
	}
	if err = w.Svc.Delete(ctx, w.A, o.ID); !errors.Is(err, blob.ErrRetained) {
		t.Fatalf("Delete inside the retention: %v", err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Unlink(ctx, tx, w.A, o.ID, h) }); err != nil {
		t.Fatal(err)
	}
	w.Run(w.A, blob.JobCollect, uuid.Nil) // finds it retained and comes back when the retention ends
	w.Clock.Advance(29 * 24 * time.Hour)
	w.Run(w.A, blob.JobCollect, uuid.Nil)
	if _, err = w.Svc.Get(ctx, w.A, o.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Fatalf("an unreferenced object is readable: %v", err)
	}
	w.Clock.Advance(2 * 24 * time.Hour)
	w.Run(w.A, blob.JobCollect, uuid.Nil)
	w.Clock.Advance(time.Hour)
	w.Run(w.A, blob.JobRemove, o.ID)
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("%d files left after the retention ended", n)
	}
}

func TestDeleteTombstonesAtOnceAndIsRepeatable(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	o := w.Upload(w.A, blob.KindSource, content(100), 0)
	if err := w.Forget(w.A, o.ID); err != nil {
		t.Fatal(err)
	}
	if err := w.Svc.Delete(ctx, w.A, o.ID); err != nil {
		t.Errorf("a second Delete: %v", err)
	}
	if err := w.Svc.Delete(ctx, w.A, uuid.UUID{1}); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("Delete of nothing: %v", err)
	}
	if _, err := w.Read(w.A, o.ID, 0, -1); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("read after Delete: %v", err)
	}
	if err := runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Link(ctx, tx, w.A, o.ID, newHolder()) }); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("a tombstoned object can be linked: %v", err)
	}
	w.Clock.Advance(time.Hour)
	w.Run(w.A, blob.JobRemove, o.ID)
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("%d files left", n)
	}
}

func TestAnObjectCanHaveMoreReferencesThanOnceWasTheCap(t *testing.T) {
	w := newWorld(t)
	o := w.Upload(w.A, blob.KindSource, content(10), 0)
	var err error
	for i := 1; i < 1100 && err == nil; i++ {
		err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Link(ctx, tx, w.A, o.ID, newHolder()) })
	}
	if err != nil {
		t.Fatal(err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Link(ctx, tx, w.A, o.ID, newHolder()) }); err != nil {
		t.Errorf("one more than the old cap of a thousand: %v", err)
	}
	if err = runIn(w, w.A, func(ctx context.Context, tx tenancy.Tx) error { return w.Svc.Link(ctx, tx, w.A, o.ID, blob.Holder{}) }); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a holder with no name: %v", err)
	}
}

func TestObjectsAreImmutableOnceCommitted(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	data := content(500)
	o := w.Upload(w.A, blob.KindSource, data, 0)
	// A part sent to a committed session is refused, and the object reads as it was.
	if _, err := w.Svc.UploadPart(ctx, w.A, o.ID, 1, bytes.NewReader(data), 500, "0000000000000000000000000000000000000000000000000000000000000000"); err == nil {
		t.Error("a part was accepted for a committed object")
	}
	other := content(501)[1:]
	if _, err := w.Svc.UploadPart(ctx, w.A, o.ID, 1, bytes.NewReader(other), 500, store.SHA256Hex(other)); !errors.Is(err, blob.ErrSessionClosed) {
		t.Errorf("new bytes for a committed session: %v", err)
	}
	if got, err := w.Read(w.A, o.ID, 0, -1); err != nil || !bytes.Equal(got, data) {
		t.Errorf("the object changed: %v", err)
	}
}

// checkRemoved checks what the removal of the one object of A leaves: no bytes, no use of the quota, and the two entries.
func checkRemoved(t *testing.T, w *testWorld) {
	t.Helper()
	ctx := w.Ctx()
	w.Settle(w.A)
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("%d files left after the removal", n)
	}
	if u, uerr := w.Svc.Usage(ctx, w.A); uerr != nil || u.UsedBytes != 0 || u.UsedObjects != 0 {
		t.Errorf("usage after the removal: %+v, %v", u, uerr)
	}
	want := []entry.Kind{blob.KindObjectTombstoned, blob.KindObjectRemoved}
	got := w.Ledger.Kinds(t, w.A)
	if len(got) < 2 || got[len(got)-2] != want[0] || got[len(got)-1] != want[1] {
		t.Errorf("the last entries are %v, want %v", got[max(0, len(got)-2):], want)
	}
}
