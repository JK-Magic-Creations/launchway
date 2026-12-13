package blob_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/internal/blobdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Folds that run at the same moment (the sweep, the job, another server) after a change of the limit must credit the change once: the
// sum of what is free, held and used never passes the limit.
func TestFoldsRunningTogetherAfterALimitChangeCreditItOnce(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	limit := int64(100_000)
	setLimit(t, w, w.A, limit)
	w.Upload(w.A, blob.KindSource, content(500), 0)
	w.Settle(w.A)
	for range 12 {
		limit += 1000
		setLimit(t, w, w.A, limit)
		var tasks []*spawn.Task
		for range 4 {
			tasks = append(tasks, spawn.Go(ctx, "fold", func(ctx context.Context) error { return w.Svc.RunJob(ctx, w.A, blob.JobFold, nil) }))
		}
		for _, task := range tasks {
			if err := task.Wait(ctx); err != nil {
				t.Fatal(err)
			}
		}
		w.Settle(w.A)
		conserved(t, w, w.A, limit, blob.DefaultMaxObjects)
	}
}

// A sync of the limit waits for another that is under way: each first writes the Organization's totals row, so the second cannot
// read the room the first is about to credit and credit it again. The first is held open here, and the second is seen waiting for
// its lock before the first ends; a second that did not wait would finish while the first is open.
func TestASyncOfTheLimitWaitsForAnotherUnderWay(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	setLimit(t, w, w.A, 100_000)
	w.Upload(w.A, blob.KindSource, content(500), 0)
	w.Settle(w.A)
	setLimit(t, w, w.A, 150_000)
	watch := testlib.Watch(t, w.AppURL)
	ready, release, held := heldTx(ctx, w.A, func(txCtx context.Context, tx tenancy.Tx) error {
		_, err := blobdb.New(tx).TouchTotalsForSync(txCtx, blobdb.TouchTotalsForSyncParams{OrgID: w.A.Organization().ID(), Now: w.Clock.Now()})
		return err
	})
	<-ready
	finished := make(chan struct{})
	second := spawn.Go(ctx, "second sync", func(ctx context.Context) error {
		defer close(finished)
		return w.Svc.RunJob(ctx, w.A, blob.JobFold, nil)
	})
	for !watch.LockWaiting(ctx) {
		select {
		case <-finished:
			close(release)
			t.Fatalf("a sync finished while another held the totals: %v", second.Wait(ctx))
		default:
		}
	}
	close(release)
	if err := held.Wait(ctx); !errors.Is(err, errBackOut) {
		t.Fatal(err)
	}
	if err := second.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	w.Settle(w.A)
	conserved(t, w, w.A, 150_000, blob.DefaultMaxObjects)
}

// A reservation takes one slice, so a request that holds one does not stop another from taking a different one.
func TestAReservationInFlightLeavesTheOtherSlicesToOtherRequests(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	if _, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 1, Holder: newHolder()}); err != nil {
		t.Fatal(err)
	}
	ready, release, task := heldTx(ctx, w.A, func(txCtx context.Context, tx tenancy.Tx) error {
		rows, err := blobdb.New(tx).ReserveOneSlice(txCtx, blobdb.ReserveOneSliceParams{OrgID: w.A.Organization().ID(), Bytes: 1, Objects: 1, Start: 0})
		if err == nil && len(rows) != 1 {
			err = errors.New("the holding request took no slice")
		}
		return err
	})
	<-ready
	var during error
	for range 8 { // however many slices the other requests start at, one is held and the rest are free
		_, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 1, Holder: newHolder()})
		during = errors.Join(during, err)
	}
	close(release)
	if err := task.Wait(ctx); !errors.Is(err, errBackOut) {
		t.Fatal(err)
	}
	if during != nil {
		t.Errorf("requests that started while one slice was held: %v", during)
	}
}

// The job that cleans after an ended upload acts for its own Organization and never on the bytes of an object.
func TestTheRecheckOfAnUploadDeletesNothingOfAnotherOrganizationOrOfAnObject(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	w.PlaceAll(w.A, FSStore)
	w.PlaceAll(w.B, FSStore)
	mine := w.Upload(w.A, blob.KindSource, content(300), 0)
	theirs := w.Upload(w.B, blob.KindSource, content(300), 0)
	payload := func(org uuid.UUID, o blob.Object) []byte {
		raw, err := json.Marshal(map[string]string{"store": FSStore, "key": blob.StoreKey(org, blob.KindSource, o.ID), "token": "t"})
		if err != nil {
			t.Fatal(err)
		}
		return raw
	}
	// A payload that names another Organization's key, run for Organization A.
	if err := w.Svc.RunJob(ctx, w.A, blob.JobRecheck, payload(w.B.Organization().ID(), theirs)); !errors.Is(err, blob.ErrInvalid) {
		t.Errorf("a recheck of another Organization's key: %v", err)
	}
	// A payload that names the key of a committed object of the Organization itself.
	if err := w.Svc.RunJob(ctx, w.A, blob.JobRecheck, payload(w.A.Organization().ID(), mine)); err != nil {
		t.Errorf("a recheck of the key of an object: %v", err)
	}
	for _, c := range []struct {
		scope tenancy.Scope
		o     blob.Object
	}{{w.A, mine}, {w.B, theirs}} {
		if got, err := w.Read(c.scope, c.o.ID, 0, -1); err != nil || len(got) != 300 {
			t.Errorf("an object after the rechecks: %d bytes, %v", len(got), err)
		}
	}
}

// What an S3 store holds under the prefix of an Organization and no row names, an object or an upload in progress, is found and
// removed by the reconciliation; what is young, what a row names and what belongs to another Organization are left alone.
func TestTheReconcilerFindsOrphanObjectsAndUploadsAtTheS3Store(t *testing.T) {
	w := newWorld(t)
	ctx := w.Ctx()
	w.PlaceAll(w.A, S3Store)
	w.PlaceAll(w.B, S3Store)
	kept := w.Upload(w.A, blob.KindSource, content(300), 0)
	mk := func(org uuid.UUID) string { return blob.StoreKey(org, blob.KindSource, uuid.New()) }
	orphanObject, orphanUpload := mk(w.A.Organization().ID()), mk(w.A.Organization().ID())
	otherObject, otherUpload := mk(w.B.Organization().ID()), mk(w.B.Organization().ID())
	for _, key := range []string{orphanObject, otherObject} {
		data := []byte("stray")
		if err := w.S3.Put(ctx, key, bytesReader(data), int64(len(data)), sha256Of(data)); err != nil {
			t.Fatal(err)
		}
	}
	for _, key := range []string{orphanUpload, otherUpload} {
		if _, err := w.S3.CreateUpload(ctx, key); err != nil {
			t.Fatal(err)
		}
	}
	run := func() {
		t.Helper()
		if err := w.Svc.RunJob(ctx, w.A, blob.JobReconcile, []byte(`{"store":"`+S3Store+`"}`)); err != nil {
			t.Fatal(err)
		}
	}
	before := len(w.Fake.Objects())
	run()
	if got := len(w.Fake.Objects()); got != before {
		t.Fatalf("a stray object that is not old enough was removed: %d objects, %d before", got, before)
	}
	if w.Fake.OpenUploads() != 2 {
		t.Fatalf("an upload that is not old enough was aborted: %d are open", w.Fake.OpenUploads())
	}
	w.Clock.Advance(3 * time.Hour)
	run()
	objects := w.Fake.Objects()
	if _, ok := objects[orphanObject]; ok {
		t.Error("the orphan object at the S3 store was not removed")
	}
	if _, ok := objects[otherObject]; !ok {
		t.Error("another Organization's stray object was removed by this Organization's reconciliation")
	}
	if w.Fake.OpenUploads() != 1 {
		t.Errorf("%d uploads are open, want only the other Organization's", w.Fake.OpenUploads())
	}
	if _, err := w.Read(w.A, kept.ID, 0, -1); err != nil {
		t.Errorf("the object a row names: %v", err)
	}
}

// heldTx runs fn inside a transaction of the Organization and keeps it open until release is closed, then rolls it back.
func heldTx(ctx context.Context, scope tenancy.Scope, fn func(ctx context.Context, tx tenancy.Tx) error) (ready chan struct{}, release chan struct{}, done *spawn.Task) {
	ready, release = make(chan struct{}), make(chan struct{})
	done = spawn.Go(ctx, "held", func(ctx context.Context) error {
		return tenancy.InOrg(ctx, scope, tenancy.Options{}, func(txCtx context.Context, tx tenancy.Tx) error {
			if err := fn(txCtx, tx); err != nil {
				close(ready)
				return err
			}
			close(ready)
			<-release
			return errBackOut
		})
	})
	return ready, release, done
}

func bytesReader(b []byte) *bytes.Reader { return bytes.NewReader(b) }

func sha256Of(b []byte) string { return store.SHA256Hex(b) }
