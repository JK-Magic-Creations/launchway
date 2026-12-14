package blob_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store/filesystem"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// lateCompletion is the filesystem store with a completion that, once armed, waits at a gate and only then writes the object: a
// store write that began before the deletion of the Organization and lands after the erasure first found its prefix empty, as the
// completion of a multipart upload still under way at a store does after the upload was aborted.
type lateCompletion struct {
	*filesystem.Store
	armed   atomic.Bool
	entered chan struct{}
	gate    chan struct{}
	once    sync.Once
}

func (l *lateCompletion) CompleteUpload(ctx context.Context, key, id string, parts []store.Part) error {
	if !l.armed.Load() {
		return l.Store.CompleteUpload(ctx, key, id, parts)
	}
	l.once.Do(func() { close(l.entered) })
	<-l.gate
	landed := []byte("bytes that landed late")
	return l.Put(ctx, key, bytes.NewReader(landed), int64(len(landed)), store.SHA256Hex(landed))
}

func TestAStoreWriteInFlightWhenTheDeletionBeginsIsErasedAfterTheFence(t *testing.T) {
	late := &lateCompletion{entered: make(chan struct{}), gate: make(chan struct{})}
	w := buildWorld(t, worldOptions{WrapFS: func(fs store.Store) store.Store {
		fsys, ok := fs.(*filesystem.Store)
		if !ok {
			t.Fatalf("the filesystem store is a %T", fs)
		}
		late.Store = fsys
		return late
	}})
	// With the default limits the fence is the completion of a 1 TiB object (30 seconds and 30 seconds for each of 1025 GiB) and
	// seven minutes for the clocks (the six a store's may be off by, and one for a server's): what the documentation states.
	if got, want := w.Svc.ErasureFence(), 8*time.Hour+40*time.Minute; got != want {
		t.Errorf("the erasure fence with the defaults is %v, want %v", got, want)
	}
	ctx := w.Ctx()
	scope := w.NewOrg("inflight")
	w.PlaceAll(scope, FSStore)
	data := content(3000)
	sess, err := w.Svc.CreateSession(ctx, scope, blob.SessionParams{Kind: blob.KindArtifact, PlainSize: int64(len(data)), Holder: newHolder()})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.SendParts(ctx, scope, sess, data); err != nil {
		t.Fatal(err)
	}
	late.armed.Store(true)
	commit := spawn.Go(ctx, "commit", func(ctx context.Context) error {
		_, cerr := w.Svc.Commit(ctx, scope, sess.ID)
		return cerr
	})
	<-late.entered
	id := scope.Organization().ID()
	if _, err = w.Cell.BeginDeletion(w.Op(), id); err != nil {
		close(late.gate)
		t.Fatal(err)
	}
	first, err := w.Cell.Sweep(w.Op(), id, admin.SweepOptions{})
	if err != nil {
		close(late.gate)
		t.Fatal(err)
	}
	close(late.gate)
	if err = commit.Wait(ctx); err == nil {
		t.Error("a commit to an Organization being deleted succeeded")
	}
	if first.Done {
		t.Error("the erasure was done while a store write that began before it could still land")
	}
	// Short of the fence the erasure is not done, however often it is called.
	w.Clock.Advance(w.Svc.ErasureFence() - time.Second)
	if res, err := w.Cell.Sweep(w.Op(), id, admin.SweepOptions{}); err != nil || res.Done {
		t.Errorf("a sweep before the fence: %+v, %v", res, err)
	}
	w.Clock.Advance(time.Second)
	var res admin.SweepResult
	for range 20 {
		if res = sweepStep(t, w, id); res.Done {
			break
		}
	}
	if !res.Done {
		t.Fatalf("the erasure did not end after the fence: %+v", res)
	}
	if left := storedFiles(t, w.FSDir); len(left) != 0 {
		t.Errorf("the Organization is deleted and its store keeps %v", left)
	}
}

// A temporary file a crash left under the Organization's prefix holds a whole sealed object, and is erased with the rest.
func TestATemporaryFileACrashLeftUnderThePrefixIsErased(t *testing.T) {
	w := buildWorld(t, worldOptions{})
	scope := w.NewOrg("crashed")
	fillOrg(t, w, scope)
	dir := filepath.Join(w.FSDir, "objects", scope.Organization().ID().String(), "artifact", "00")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".tmp~0123456789abcdef"), content(100), 0o600); err != nil {
		t.Fatal(err)
	}
	sweepAll(t, w, scope)
}

// A signed URL given before the deletion, and used within its lifetime after the erasure began, is refused by the store: the
// erasure deleted the object and aborted the upload it was for, so it reads nothing and writes nothing.
func TestASignedUrlUsedAfterTheErasureBeganIsRefused(t *testing.T) {
	w := s3World(t)
	ctx := w.Ctx()
	data := content(2000)
	sess, cs, _ := clientSession(t, w, blob.KindArtifact, 2000, 0)
	sendPart(t, w, sess, cs, 1, data)
	o, err := w.Svc.Commit(ctx, w.A, sess.ID)
	if err != nil {
		t.Fatal(err)
	}
	down, err := w.Svc.IssueDownload(ctx, w.A, o.ID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	open, openCS, _ := clientSession(t, w, blob.KindArtifact, 2000, 0)
	sealed, err := openCS.SealPart(1, data)
	if err != nil {
		t.Fatal(err)
	}
	up, err := w.Svc.IssueUpload(ctx, w.A, open.ID, 1, store.SHA256Hex(sealed), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	id := w.A.Organization().ID()
	if _, err = w.Cell.BeginDeletion(w.Op(), id); err != nil {
		t.Fatal(err)
	}
	// One call of the sweep, with the clock where it was: both URLs are well within their lifetime.
	if _, err = w.Cell.Sweep(w.Op(), id, admin.SweepOptions{}); err != nil {
		t.Fatal(err)
	}
	if status, _ := w.Send(down, nil); status < 400 {
		t.Errorf("a download URL used after the erasure began: %d", status)
	}
	if status, _ := w.Send(up, sealed); status < 400 {
		t.Errorf("an upload URL used after the erasure began: %d", status)
	}
	for key := range w.Fake.Objects() {
		if strings.Contains(key, id.String()) {
			t.Errorf("the store keeps %s", key)
		}
	}
	if n := w.Fake.OpenUploads(); n != 0 {
		t.Errorf("%d uploads are open at the store", n)
	}
}

// The fence is judged by one clock, the database's, against the start of the erasure the database wrote: a server whose own clock
// is far ahead does not say the erasure is done before the fence, so a write still in flight cannot be left behind.
func TestAServerWhoseClockIsAheadDoesNotEndTheErasureBeforeTheFence(t *testing.T) {
	w := buildWorld(t, worldOptions{DatabaseClock: true})
	scope := w.NewOrg("skewed")
	fillOrg(t, w, scope)
	id := scope.Organization().ID()
	if _, err := w.Cell.BeginDeletion(w.Op(), id); err != nil {
		t.Fatal(err)
	}
	first, err := w.Cell.Sweep(w.Op(), id, admin.SweepOptions{})
	if err != nil || first.Done {
		t.Fatalf("the first sweep: %+v, %v", first, err)
	}
	// Another server, whose clock is a fence and an hour ahead of the one that began the erasure, sweeps next.
	ahead := clock.NewFake(w.Clock.Now().Add(w.Svc.ErasureFence() + time.Hour))
	cfg := w.validConfig()
	cfg.Clock, cfg.Kinds = ahead, shortUndoKinds()
	other, err := blob.New(&cfg)
	if err != nil {
		t.Fatal(err)
	}
	w.Svc = other
	for range 3 {
		res, err := w.Cell.Sweep(w.Op(), id, admin.SweepOptions{})
		if err != nil || res.Done {
			t.Fatalf("a server whose clock is ahead swept the Organization: %+v, %v", res, err)
		}
	}
}

// The erasure deadline must be past the fence: a part whose deadline would come before the last pass does not start.
func TestThePartDoesNotStartWithAnErasureDeadlineNotPastTheFence(t *testing.T) {
	w := buildWorld(t, worldOptions{NoCheck: true})
	fence := w.Svc.ErasureFence()
	for deadline, ok := range map[time.Duration]bool{fence: false, fence - time.Minute: false, fence + time.Millisecond: true} {
		cfg := w.validConfig()
		cfg.ErasureDeadline = deadline
		if _, err := blob.New(&cfg); ok != (err == nil) || err != nil && !errors.Is(err, blob.ErrInvalid) {
			t.Errorf("an erasure deadline of %v against a fence of %v: %v", deadline, fence, err)
		}
	}
}

// What a server keeps of a growing object includes a key derived from the Organization's keys, so it is kept no longer than the
// key service keeps those: a part configured to keep it longer does not start.
func TestThePartDoesNotStartKeepingAGrowingObjectLongerThanTheKeysAreKept(t *testing.T) {
	w := buildWorld(t, worldOptions{NoCheck: true})
	bound := w.Keys.ShredBound()
	for ttl, ok := range map[time.Duration]bool{bound: true, bound - time.Second: true, bound + time.Second: false} {
		cfg := w.validConfig()
		cfg.Grow.CacheTTL = ttl
		if _, err := blob.New(&cfg); ok != (err == nil) || err != nil && !errors.Is(err, blob.ErrInvalid) {
			t.Errorf("a growing object kept %v against keys kept %v: %v", ttl, bound, err)
		}
	}
}
