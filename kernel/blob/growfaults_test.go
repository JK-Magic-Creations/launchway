package blob_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// logLines keeps what the part logs at the error level, for a test to read.
type logLines struct {
	mu   sync.Mutex
	errs []map[string]string
}

func (*logLines) Enabled(context.Context, slog.Level) bool { return true }

func (l *logLines) Handle(_ context.Context, r slog.Record) error {
	if r.Level < slog.LevelError {
		return nil
	}
	line := map[string]string{"msg": r.Message}
	r.Attrs(func(a slog.Attr) bool {
		line[a.Key] = a.Value.String()
		return true
	})
	l.mu.Lock()
	defer l.mu.Unlock()
	l.errs = append(l.errs, line)
	return nil
}

func (l *logLines) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *logLines) WithGroup(string) slog.Handler      { return l }

// naming says how many error lines named the object, and forgets them all.
func (l *logLines) naming(id uuid.UUID) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, line := range l.errs {
		if line["object"] == id.String() {
			n++
		}
	}
	l.errs = nil
	return n
}

// A committed object that can never be made an object (a part changed at the store, or its kind is now sealed by the uploader) is
// quarantined: kept with its parts, unreadable, recorded once, and named at the error level by each sweep until an operator acts. The
// sweep goes on with every other object: the parts of one made long ago are removed in the same pass.
func TestAnObjectThatCannotBeMadeIsQuarantinedAndTheSweepGoesOnWithTheOthers(t *testing.T) {
	for _, c := range []struct {
		name  string
		spoil func(t *testing.T, w *testWorld, gr *grower)
	}{
		{"a part changed at the store", func(t *testing.T, w *testWorld, gr *grower) {
			k := segmentKeys(t, w, gr)[1]
			junk := content(100)
			if err := w.FS.Delete(w.Ctx(), k); err != nil {
				t.Fatal(err)
			}
			if err := w.FS.Put(w.Ctx(), k, bytesReader(junk), int64(len(junk)), store.SHA256Hex(junk)); err != nil {
				t.Fatal(err)
			}
		}},
		{"its kind now sealed by the uploader", func(t *testing.T, w *testWorld, _ *grower) { placeClient(t, w, blob.KindLog, FSStore) }},
	} {
		t.Run(c.name, func(t *testing.T) {
			logs := &logLines{}
			w := composeWorld(t, func(cfg *blob.Config) { cfg.Logger = slog.New(logs) })
			made := grown(w)
			w.Run(w.A, blob.JobCompose, made.g.ID)
			madeKeys := segmentKeys(t, w, made)
			bad := grown(w)
			badKeys := segmentKeys(t, w, bad)
			c.spoil(t, w, bad)
			before := w.Ledger.Count(t, blob.KindObjectQuarantined, w.A)
			w.Clock.Advance(blob.DefaultComposeGrace + blob.DefaultSweepInterval + time.Minute)
			if err := w.RunErr(w.A, blob.JobSweep, uuid.Nil); err != nil {
				t.Fatalf("the sweep failed for one object it cannot make: %v", err)
			}
			if left := atStore(t, w, madeKeys); left != 0 {
				t.Errorf("%d parts of an object made long ago are still at the store", left)
			}
			if left := atStore(t, w, badKeys); left != len(badKeys) {
				t.Errorf("the quarantined object kept %d of its %d parts", left, len(badKeys))
			}
			if _, err := w.Svc.GrowingState(w.Ctx(), w.A, bad.g.ID); !errors.Is(err, blob.ErrQuarantined) {
				t.Errorf("the state of the object: %v, want ErrQuarantined", err)
			}
			if _, _, err := w.Svc.OpenGrowing(w.Ctx(), w.A, bad.g.ID, 0, -1); !errors.Is(err, blob.ErrQuarantined) {
				t.Errorf("a read of the object: %v, want ErrQuarantined", err)
			}
			if logs.naming(bad.g.ID) == 0 {
				t.Error("the sweep that quarantined the object did not say so at the error level")
			}
			w.Clock.Advance(blob.DefaultSweepInterval + time.Minute)
			if err := w.RunErr(w.A, blob.JobSweep, uuid.Nil); err != nil {
				t.Fatal(err)
			}
			if logs.naming(bad.g.ID) != 1 {
				t.Error("the next sweep did not name the quarantined object once")
			}
			if n := w.Ledger.Count(t, blob.KindObjectQuarantined, w.A) - before; n != 1 {
				t.Errorf("%d entries of the quarantine, want 1", n)
			}
		})
	}
}

// atStore is how many of the keys the store still holds.
func atStore(t *testing.T, w *testWorld, keys []string) int {
	t.Helper()
	n := 0
	for _, k := range keys {
		if _, err := w.FS.Stat(w.Ctx(), k); err == nil {
			n++
		}
	}
	return n
}

// Runs of the making of the same object at once end in one object, and none of them fails with what another run did: each is done
// (the object is made), or ErrBusy (it met another run, and its job comes again to find the object made).
func TestRunsOfTheMakingOfOneObjectAtOnceEachEndCleanly(t *testing.T) {
	w := composeWorld(t, nil)
	for range 4 {
		gr := grown(w)
		errs := make([]error, 4)
		var wg sync.WaitGroup
		for i := range errs {
			wg.Go(func() { errs[i] = w.RunErr(w.A, blob.JobCompose, gr.g.ID) })
		}
		wg.Wait()
		for _, err := range errs {
			if err != nil && !errors.Is(err, blob.ErrBusy) {
				t.Errorf("a run of the making of the object beside others: %v, want done or ErrBusy", err)
			}
		}
		if err := w.RunErr(w.A, blob.JobCompose, gr.g.ID); err != nil {
			t.Errorf("the run after them: %v, want done", err)
		}
		sameContent(t, gr, "after runs at once")
	}
}

// stagedMaking is a store that holds two calls of the making of one object at the points the test names: the first part sent (a run
// that read what the store holds before another sent it), and the completion of the upload once it has happened at the store (a run
// that completed the upload and has not yet committed the object).
type stagedMaking struct {
	store.Store
	armed      atomic.Bool
	sent       atomic.Bool
	once       sync.Once
	sending    chan struct{}
	send       chan struct{}
	completed  chan struct{}
	commitGate chan struct{}
}

func (m *stagedMaking) UploadPart(ctx context.Context, key, id string, n int, body io.Reader, size int64, sum string) (string, error) {
	if m.armed.Load() && !m.sent.Swap(true) {
		close(m.sending)
		<-m.send
	}
	return m.Store.UploadPart(ctx, key, id, n, body, size, sum)
}

func (m *stagedMaking) CompleteUpload(ctx context.Context, key, id string, parts []store.Part) error {
	err := m.Store.CompleteUpload(ctx, key, id, parts)
	if m.armed.Load() && err == nil {
		m.once.Do(func() { close(m.completed) })
		<-m.commitGate
	}
	return err
}

// A run that sends a part to an upload which another run has completed at the store, and not yet committed, is ErrBusy: it met the
// other run on its way, and its job comes again to find the object made. It is not the store's not-found of the part, which would
// say the upload was lost.
func TestARunThatSendsAPartToAnUploadAnotherRunCompletedIsBusyAndNotLost(t *testing.T) {
	staged := &stagedMaking{sending: make(chan struct{}), send: make(chan struct{}), completed: make(chan struct{}), commitGate: make(chan struct{})}
	w := buildWorld(t, worldOptions{WrapFS: func(s store.Store) store.Store { staged.Store = s; return staged }})
	w.PlaceAll(w.A, FSStore)
	gr := grown(w)
	staged.armed.Store(true)
	var lateErr, firstErr error
	var runs sync.WaitGroup
	lateEnded := make(chan struct{})
	runs.Go(func() {
		defer close(lateEnded)
		lateErr = w.RunErr(w.A, blob.JobCompose, gr.g.ID)
	})
	<-staged.sending
	runs.Go(func() { firstErr = w.RunErr(w.A, blob.JobCompose, gr.g.ID) })
	<-staged.completed
	close(staged.send)
	// The late run ends while the other holds the commit back: it does not wait for it.
	<-lateEnded
	close(staged.commitGate)
	runs.Wait()
	if lateErr != nil && !errors.Is(lateErr, blob.ErrBusy) {
		t.Errorf("a run that sent a part after the upload was completed: %v, want done or ErrBusy", lateErr)
	}
	if firstErr != nil {
		t.Errorf("the run that completed the upload: %v, want done", firstErr)
	}
	if err := w.RunErr(w.A, blob.JobCompose, gr.g.ID); err != nil {
		t.Errorf("the run after them: %v, want done", err)
	}
	sameContent(t, gr, "after the runs")
}

// A part sent to an upload the store lost, with no object made at the store, is the store's not-found: no other run is making the
// object, so ErrBusy would send the job round again for ever.
func TestAnUploadTheStoreLostIsNotSaidToBeAnotherRunsWork(t *testing.T) {
	w := composeWorld(t, nil)
	gr := grown(w)
	w.Faulty.Err = store.ErrNotFound
	w.Faulty.FailAt("UploadPart", 2)
	err := w.RunErr(w.A, blob.JobCompose, gr.g.ID)
	if !errors.Is(err, store.ErrNotFound) || errors.Is(err, blob.ErrBusy) {
		t.Errorf("the making of an object whose upload the store lost: %v, want the store's not-found and not ErrBusy", err)
	}
}

// A writer that only renews its lease and never appends a part is idle like any other, and the sweep removes its object.
func TestAWriterThatOnlyRenewsItsLeaseGoesIdle(t *testing.T) {
	const lease, idle = time.Minute, 3 * time.Minute
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) { c.Grow.LeaseTTL, c.Grow.IdleAfter = lease, idle }})
	w.PlaceAll(w.A, FSStore)
	gr := w.startGrowing(w.A)
	gr.add(content(10))
	for range 8 {
		w.Clock.Advance(lease / 2)
		if _, err := gr.appendAt(gr.lease.Token, 10, nil); err != nil {
			t.Fatalf("renewing the lease: %v", err)
		}
	}
	// The lease runs still (it was renewed a moment ago); no part came for longer than the idle limit.
	if err := w.RunErr(w.A, blob.JobSweep, uuid.Nil); err != nil {
		t.Fatal(err)
	}
	if _, err := w.Svc.GrowingState(w.Ctx(), w.A, gr.g.ID); !errors.Is(err, blob.ErrNotFound) {
		t.Errorf("an object that only had its lease renewed for %v: %v, want removed (ErrNotFound)", 4*lease, err)
	}
}

// A server takes one part of an object at a time: a second part sent while one is at the store is ErrBusy, so what the store holds
// that the quota does not count yet is at most one part per object. When the first is done, the next is taken.
func TestAServerTakesOnePartOfAnObjectAtATime(t *testing.T) {
	paused := &pausedStore{}
	w := buildWorld(t, worldOptions{WrapFS: func(s store.Store) store.Store { paused.Store = s; return paused }})
	w.PlaceAll(w.A, FSStore)
	gr := w.startGrowing(w.A)
	gr.add(content(10))
	entered, release := paused.pauseNextPut()
	ctx := w.Ctx()
	first := spawn.Go(ctx, "first part", func(ctx context.Context) error {
		_, err := gr.appendIn(ctx, gr.lease.Token, 10, content(10))
		return err
	})
	<-entered
	files := countFiles(t, w.FSDir)
	if _, err := gr.appendAt(gr.lease.Token, 10, content(10)); !errors.Is(err, blob.ErrBusy) {
		t.Errorf("a second part while one is under way: %v, want ErrBusy", err)
	}
	if n := countFiles(t, w.FSDir); n != files {
		t.Errorf("the refused part wrote %d files", n-files)
	}
	close(release)
	if err := first.Wait(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := gr.appendAt(gr.lease.Token, 20, content(10)); err != nil {
		t.Errorf("the part after: %v", err)
	}
}

// One Organization that starts many growing objects cannot push another's out of what the server keeps: past its share it makes room
// among its own, and the other's next append is still one transaction.
func TestOneOrganizationCannotChurnAnothersObjectsOutOfTheServersMemory(t *testing.T) {
	w := buildWorld(t, worldOptions{Config: func(c *blob.Config) { c.Grow.CacheEntries, c.Grow.CacheEntriesPerOrg = 4, 2 }})
	w.PlaceAll(w.A, FSStore)
	w.PlaceAll(w.B, FSStore)
	theirs := w.startGrowing(w.B)
	theirs.add(content(10))
	for range 40 {
		w.startGrowing(w.A).add(content(10))
	}
	before := w.Svc.Transactions()
	if _, err := theirs.appendAt(theirs.lease.Token, 10, content(10)); err != nil {
		t.Fatal(err)
	}
	if n := w.Svc.Transactions() - before; n != 1 {
		t.Errorf("the other Organization's append took %d transactions, want 1 (its object pushed out)", n)
	}
}

// The settings of growing objects that cannot work stop the part at start-up.
func TestSettingsOfGrowingObjectsThatCannotWorkAreRefused(t *testing.T) {
	w := buildWorld(t, worldOptions{NoCheck: true})
	for name, c := range map[string]struct {
		set func(*blob.GrowConfig)
		ok  bool
	}{
		"a share of the memory past the whole": {func(g *blob.GrowConfig) { g.CacheEntries, g.CacheEntriesPerOrg = 10, 11 }, false},
		"a share of the whole":                 {func(g *blob.GrowConfig) { g.CacheEntries, g.CacheEntriesPerOrg = 10, 10 }, true},
		"a negative read page":                 {func(g *blob.GrowConfig) { g.ReadPage = -1 }, false},
		"a read page of one":                   {func(g *blob.GrowConfig) { g.ReadPage = 1 }, true},
		"a making job of a second":             {func(g *blob.GrowConfig) { g.ComposeTimeout = time.Second }, false},
		"a making job of two hours":            {func(g *blob.GrowConfig) { g.ComposeTimeout = 2 * time.Hour }, false},
		"a making job of half an hour":         {func(g *blob.GrowConfig) { g.ComposeTimeout = 30 * time.Minute }, true},
		"a removing job of two hours":          {func(g *blob.GrowConfig) { g.RemoveTimeout = 2 * time.Hour }, false},
	} {
		cfg := w.validConfig()
		c.set(&cfg.Grow)
		if _, err := blob.New(&cfg); c.ok != (err == nil) || err != nil && !errors.Is(err, blob.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A reader of a growing object reads the index a page of ReadPage parts at a time, and sees the whole object across the pages.
func TestAReaderSeesTheWholeObjectAcrossPagesOfTheIndex(t *testing.T) {
	const page = 3
	w := composeWorld(t, func(c *blob.Config) { c.Grow.ReadPage = page })
	gr := grown(w)
	segments := w.state(w.A, gr.g.ID).Segments
	before := w.Svc.Transactions()
	sameContent(t, gr, "with pages of three parts")
	if n := w.Svc.Transactions() - before; n < int64(segments/page) {
		t.Errorf("a read of %d parts took %d transactions: not pages of %d", segments, n, page)
	}
	w.Run(w.A, blob.JobCompose, gr.g.ID)
	sameContent(t, gr, "made from pages of three parts")
}
