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
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func faultyWorld(t *testing.T) *testWorld {
	t.Helper()
	w := buildWorld(t, worldOptions{Faulty: true})
	w.PlaceAll(w.A, FSStore)
	return w
}

// A crash between the write at the store and the commit of the metadata leaves bytes with no object: the session is still open, its
// quota still held, and the expiry job removes the bytes and gives the quota back. Nothing is ever visible as an object.
func TestACrashBetweenTheStoreWriteAndTheMetadataCommitLeavesNothingVisible(t *testing.T) {
	w := faultyWorld(t)
	ctx := t.Context()
	data := content(3 * blob.ChunkSize)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: int64(len(data)), PartSize: 2 * blob.ChunkSize, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, w.A, sess, data); err != nil {
		t.Fatal(err)
	}
	ready, err := w.Svc.Finalize(ctx, w.A, sess.ID) // the store is written; the process dies before CommitTx
	if err != nil || ready == nil {
		t.Fatalf("Finalize: %v", err)
	}
	if countFiles(t, w.FSDir) == 0 {
		t.Fatal("the store holds nothing after Finalize")
	}
	if list, _, lerr := w.Svc.List(ctx, w.A, blob.KindSource, uuid.Nil, 10); lerr != nil || len(list) != 0 {
		t.Fatalf("an object is visible before its commit: %v, %v", list, lerr)
	}
	w.Clock.Advance(48 * time.Hour)
	w.Run(w.A, blob.JobExpire, sess.ID)
	w.Settle(w.A)
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("%d files left by the crashed upload", n)
	}
	if u, uerr := w.Svc.Usage(ctx, w.A); uerr != nil || u.HeldBytes != 0 || u.HeldObjects != 0 || u.UsedBytes != 0 {
		t.Errorf("usage after the recovery: %+v, %v", u, uerr)
	}
}

// The reverse: the caller's transaction around CommitTx fails after the store write. The commit is rolled back as a whole, and the
// same Finalize and CommitTx can be done again.
func TestACallerTransactionThatFailsAfterCommitTxRollsTheCommitBack(t *testing.T) {
	w := faultyWorld(t)
	ctx := t.Context()
	data := content(500)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 500, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, w.A, sess, data); err != nil {
		t.Fatal(err)
	}
	ready, err := w.Svc.Finalize(ctx, w.A, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	boom := errors.New("the caller's own write failed")
	err = tenancy.InOrg(ctx, w.A, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if _, cerr := w.Svc.CommitTx(ctx, tx, w.A, ready); cerr != nil {
			return cerr
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("got %v", err)
	}
	if list, _, lerr := w.Svc.List(ctx, w.A, blob.KindSource, uuid.Nil, 10); lerr != nil || len(list) != 0 {
		t.Fatalf("a rolled-back commit left an object: %v, %v", list, lerr)
	}
	if got, gerr := w.Svc.GetSession(ctx, w.A, sess.ID); gerr != nil || got.State != blob.SessionOpen {
		t.Fatalf("the session after the rollback: %+v, %v", got, gerr)
	}
	o, err := w.Svc.Commit(ctx, w.A, sess.ID)
	if err != nil {
		t.Fatalf("the commit again: %v", err)
	}
	if got, rerr := w.Read(w.A, o.ID, 0, -1); rerr != nil || !bytes.Equal(got, data) {
		t.Errorf("read: %v", rerr)
	}
}

func TestATemporaryStoreFailureAtCompleteLeavesTheSessionOpenForARetry(t *testing.T) {
	w := faultyWorld(t)
	ctx := t.Context()
	data := content(3 * blob.ChunkSize)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: int64(len(data)), PartSize: 2 * blob.ChunkSize, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, w.A, sess, data); err != nil {
		t.Fatal(err)
	}
	w.Faulty.Fail("CompleteUpload", 1)
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); !errors.Is(err, store.ErrTemporary) {
		t.Fatalf("the first commit: %v", err)
	}
	if list, _, lerr := w.Svc.List(ctx, w.A, blob.KindSource, uuid.Nil, 10); lerr != nil || len(list) != 0 {
		t.Errorf("an object exists after a failed completion: %v, %v", list, lerr)
	}
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); err != nil {
		t.Errorf("the retry: %v", err)
	}
}

func TestAFailedPartWriteIsRetriedByTheCallerAndTheUnconfirmedPartBlocksTheCommit(t *testing.T) {
	w := faultyWorld(t)
	ctx := t.Context()
	data := content(1000)
	sess, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 1000, Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	w.Faulty.Fail("UploadPart", 1)
	if _, err = w.Svc.UploadPart(ctx, w.A, sess.ID, 1, bytes.NewReader(data), 1000, store.SHA256Hex(data)); !errors.Is(err, store.ErrTemporary) {
		t.Fatalf("the part: %v", err)
	}
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); !errors.Is(err, blob.ErrIncomplete) {
		t.Errorf("a commit after a failed part: %v", err)
	}
	if err = w.SendParts(ctx, w.A, sess, data); err != nil {
		t.Fatal(err)
	}
	if _, err = w.Svc.Commit(ctx, w.A, sess.ID); err != nil {
		t.Errorf("after the retry: %v", err)
	}
}

func TestACreateUploadThatFailsClosesTheSessionAndReleasesItsQuota(t *testing.T) {
	w := faultyWorld(t)
	ctx := t.Context()
	w.Faulty.Fail("CreateUpload", 1)
	_, err := w.Svc.CreateSession(ctx, w.A, blob.SessionParams{Kind: blob.KindSource, PlainSize: 3 * blob.ChunkSize, PartSize: 2 * blob.ChunkSize, Holder: newHolder()})
	if !errors.Is(err, store.ErrTemporary) {
		t.Fatalf("got %v", err)
	}
	w.Settle(w.A)
	if u, uerr := w.Svc.Usage(ctx, w.A); uerr != nil || u.HeldBytes != 0 || u.HeldObjects != 0 {
		t.Errorf("quota is still held: %+v, %v", u, uerr)
	}
}

func TestAStoreThatFailsToDeleteKeepsTheObjectRemovingUntilARetrySucceeds(t *testing.T) {
	w := faultyWorld(t)
	ctx := t.Context()
	o := w.Upload(w.A, blob.KindSource, content(100), 0)
	if err := w.Forget(w.A, o.ID); err != nil {
		t.Fatal(err)
	}
	w.Clock.Advance(time.Hour)
	w.Faulty.Fail("Delete", 1)
	if err := w.RunErr(w.A, blob.JobRemove, o.ID); !errors.Is(err, store.ErrTemporary) {
		t.Fatalf("the removal with a failing store: %v", err)
	}
	w.Settle(w.A)
	if u, err := w.Svc.Usage(ctx, w.A); err != nil || u.UsedObjects != 1 {
		t.Errorf("the quota was returned before the bytes were gone: %+v, %v", u, err)
	}
	w.Run(w.A, blob.JobRemove, o.ID)
	w.Settle(w.A)
	if n := countFiles(t, w.FSDir); n != 0 {
		t.Errorf("%d files left", n)
	}
	if u, err := w.Svc.Usage(ctx, w.A); err != nil || u.UsedObjects != 0 {
		t.Errorf("usage after the retry: %+v, %v", u, err)
	}
}

func TestAReadOfAnObjectWhoseBytesAreGoneIsAnErrorNotAnEmptyRead(t *testing.T) {
	w := faultyWorld(t)
	o := w.Upload(w.A, blob.KindSource, content(100), 0)
	removeStored(t, w.FSDir, theStoredObject(t, w.FSDir))
	if _, err := w.Read(w.A, o.ID, 0, -1); err == nil {
		t.Error("a read of bytes that are gone succeeded")
	}
}

func TestBytesChangedAtTheStoreAreCaughtOnEveryKindOfRead(t *testing.T) {
	for name, size := range map[string]int{"one chunk": 1000, "several chunks": 4*blob.ChunkSize + 3} {
		w := faultyWorld(t)
		o := w.Upload(w.A, blob.KindSource, content(size), 0)
		file := theStoredObject(t, w.FSDir)
		raw := readStored(t, w.FSDir, file)
		// A byte inside the chunk the range below reads: after the header, past the chunks before it.
		raw[blob.HeaderSize+(size/2/blob.ChunkSize)*(blob.ChunkSize+16)+5] ^= 0x40
		writeStored(t, w.FSDir, file, raw)
		if _, err := w.Read(w.A, o.ID, 0, -1); !errors.Is(err, blob.ErrIntegrity) {
			t.Errorf("%s: a whole read of changed bytes: %v", name, err)
		}
		// The range that holds the changed chunk is caught too, even though no whole-object digest is checked for a range.
		if _, err := w.Read(w.A, o.ID, int64(size/2), 10); !errors.Is(err, blob.ErrIntegrity) {
			t.Errorf("%s: a range of changed bytes: %v", name, err)
		}
	}
}

func TestAnObjectWhoseBytesAreCutShortFailsTheRead(t *testing.T) {
	w := faultyWorld(t)
	o := w.Upload(w.A, blob.KindSource, content(3*blob.ChunkSize), 0)
	file := theStoredObject(t, w.FSDir)
	writeStored(t, w.FSDir, file, readStored(t, w.FSDir, file)[:2*blob.ChunkSize])
	if _, err := w.Read(w.A, o.ID, 0, -1); err == nil {
		t.Error("a truncated object read whole without an error")
	}
}
