package pipelines_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// errUndone ends a unit that only held locks, so that nothing of it stays.
var errUndone = errors.New("undone on purpose")

// lockRow holds the lock of a Flight's row, as a change of the Flight does, until let go of. It returns once it has the lock.
func (w *flightWorld) lockRow(t *testing.T, id uuid.UUID) (letGo func()) {
	t.Helper()
	has, free, ended := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() { ended <- w.keepRow(t, id, has, free) }()
	waited, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	select {
	case <-has:
	case err := <-ended:
		t.Fatalf("locking the Flight: %v", err)
	case <-waited.Done():
		t.Fatal("the row of the Flight is held by somebody else")
	}
	return func() {
		close(free)
		if err := <-ended; !errors.Is(err, errUndone) {
			t.Errorf("the unit that held the Flight: %v", err)
		}
	}
}

// keepRow locks a Flight's row, says that it has it, and keeps it until free is closed.
func (w *flightWorld) keepRow(t *testing.T, id uuid.UUID, has chan<- struct{}, free <-chan struct{}) error {
	return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		if _, err := pipelinesdb.New(u.Tx()).LockFlight(ctx, pipelinesdb.LockFlightParams{OrgID: u.Organization(), ID: id}); err != nil {
			return err
		}
		close(has)
		<-free
		return errUndone
	})
}

// lockOlder locks the Flights that a Flight would replace, and gives them in the order in which they came.
func (w *flightWorld) lockOlder(t *testing.T, id uuid.UUID) (got []uuid.UUID, err error) {
	err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		rows, lerr := pipelinesdb.New(u.Tx()).LockOlderPushes(ctx, pipelinesdb.LockOlderPushesParams{OrgID: u.Organization(), ID: id, Most: 10})
		for _, r := range rows {
			got = append(got, r.ID)
		}
		return errors.Join(lerr, errUndone)
	})
	return got, err
}

// waitForLocks waits until a number of sessions is held up by a lock.
func waitForLocks(t *testing.T, watch *testlib.Watcher, want int) {
	t.Helper()
	waited, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	for watch.LockWaiters(t.Context()) < want {
		if waited.Err() != nil {
			t.Fatalf("%d sessions wait for a lock, want %d", watch.LockWaiters(t.Context()), want)
		}
	}
}

// Whoever replaces the older Flights of a branch locks their rows oldest first, so that two of them at once wait for each other and never each
// for the other: one that waits for the oldest holds none of the later ones.
func TestTheOlderFlightsOfABranchAreLockedOldestFirst(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	var older []uuid.UUID
	for order := range int64(3) {
		f, _ := w.pushRunning(t, repo, "refs/heads/topic", replacing, order+1)
		older = append(older, f.ID)
	}
	newest := w.pushPlanned(t, repo, "refs/heads/topic", "supersede: true\n"+replacing, 4)
	letGo := w.lockRow(t, older[0])
	var got []uuid.UUID
	ended := make(chan error, 1)
	go func() {
		locked, err := w.lockOlder(t, newest.ID)
		got = locked
		ended <- err
	}()
	waitForLocks(t, testlib.Watch(t, w.appURL), 1)
	for _, id := range older[1:] {
		w.lockRow(t, id)()
	}
	letGo()
	if err := <-ended; !errors.Is(err, errUndone) || !slices.Equal(got, older) {
		t.Errorf("locked %v, want %v: %v", got, older, err)
	}
}

// Two newer pushes whose jobs run at the same moment, each twice, cancel every older Flight once and for the newest push, and the newest starts
// once.
func TestTwoPushesThatReplaceAtOnceCancelAndStartEachFlightOnce(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	source := "supersede: true\n" + replacing
	var older []uuid.UUID
	var running []held
	for order := range int64(3) {
		f, h := w.pushRunning(t, repo, "refs/heads/topic", replacing, order+1)
		older, running = append(older, f.ID), append(running, h)
	}
	between, newest := w.pushPlanned(t, repo, "refs/heads/topic", source, 4), w.pushPlanned(t, repo, "refs/heads/topic", source, 5)
	letGo := w.lockRow(t, older[0])
	due := slices.Concat(w.queued.replaces, w.queued.replaces)
	w.queued.replaces = nil
	if len(due) != 4 {
		t.Fatalf("%d jobs, want one of each of the two pushes, twice", len(due))
	}
	ended := w.atOnce(t, due)
	waitForLocks(t, testlib.Watch(t, w.appURL), 2)
	letGo()
	for range due {
		if err := <-ended; err != nil {
			t.Errorf("a job that replaces: %v", err)
		}
	}
	w.replacedBy(t, newest, append(older, between.ID)...)
	if n := len(w.entriesOf(pipelines.KindCancelRequested)); n != 4 {
		t.Errorf("%d cancels are recorded, want 4", n)
	}
	for _, h := range running {
		w.mustEnd(t, h, stoppedResult(h))
	}
	starts := slices.Concat(w.queued.starts, w.queued.starts)
	ended = w.atOnce(t, starts)
	for range starts {
		if err := <-ended; err != nil {
			t.Errorf("a job that starts: %v", err)
		}
	}
	if s := w.stepsOf(t, newest.ID); s["build"].Status != flight.StepQueued || s["build"].Attempt != 1 {
		t.Errorf("the newest Flight: %+v", s)
	}
	w.take(t)
	w.fix.NothingQueued(t, w.station)
}

// replacedBy checks that each of the Flights is canceled, and for the newest.
func (w *flightWorld) replacedBy(t *testing.T, newest pipelines.Flight, ids ...uuid.UUID) {
	t.Helper()
	for _, id := range ids {
		if c := w.flightOf(t, id).Cancel; c == nil || c.Cause != pipelines.CauseReplaced || c.ReplacedBy == nil || c.ReplacedBy.ID != newest.ID {
			t.Errorf("the Flight %v: canceled %+v, want for Flight %d", id, c, newest.Number)
		}
	}
}

// atOnce runs jobs at the same moment, each in a unit of its own, and gives how each ended.
func (w *flightWorld) atOnce(t *testing.T, due []queuedJob) <-chan error {
	t.Helper()
	ended := make(chan error, len(due))
	for _, j := range due {
		go func() { ended <- w.runJob(t, j) }()
	}
	return ended
}

// runJob runs one job that replaces older Flights, or starts one that waited for them.
func (w *flightWorld) runJob(t *testing.T, j queuedJob) error {
	run := w.flights.StartWaiting
	if j.kind == pipelines.JobReplace {
		run = w.flights.Replace
	}
	return w.units.Do(actortest.Job(t.Context(), j.kind, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error { return run(ctx, u, j.payload) })
}

// keepPlanned plans a Flight as the Station's report does, says that it has, and commits once free is closed.
func (w *flightWorld) keepPlanned(t *testing.T, item uuid.UUID, read pipelines.PlanResult, has chan<- struct{}, free <-chan struct{}) error {
	return w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.FinishPlan(ctx, u, item, read)
		close(has)
		<-free
		return err
	})
}

// startPush runs the job that starts the Flight of a push, in a unit of its own.
func (w *flightWorld) startPush(t *testing.T, j queuedJob) error {
	return w.units.Do(actortest.Job(t.Context(), j.kind, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		return w.flights.StartPush(ctx, u, j.payload)
	})
}

// A newer push is planned while the start of an older one that was held looks: the start waits for that unit, and then finds that the newer push
// has started, so that the old commit does not run after the new one.
func TestAHeldPushSeesANewerOneThatIsPlannedWhileItLooks(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	w.limitOpen(t, "1")
	holder := w.mustStart(t, w.a, "p", "")
	again := w.pushHeld(t, repo, "refs/heads/main", 1)
	w.mustCancel(t, holder.ID, "")
	if err := w.onPush(t, pushNumbered(t, uuid.New(), repo, "refs/heads/main", 2)); err != nil {
		t.Fatal(err)
	}
	w.limitOpen(t, "2") // there is room for both
	before := len(w.flightsOf(t, "p"))
	item, fence := w.fix.ClaimQueued(t, w.station)
	read := readResult(fence, replacing)
	read.Commit, read.RefKind = pushB, pipelines.RefCommit
	has, free, planned := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	go func() { planned <- w.keepPlanned(t, item, read, has, free) }()
	waited, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	select {
	case <-has:
	case err := <-planned:
		t.Fatalf("planning the newer Flight: %v", err)
	case <-waited.Done():
		t.Fatal("the newer Flight is held by somebody else")
	}
	started := make(chan error, 1)
	go func() { started <- w.startPush(t, again[0]) }()
	waitForLocks(t, testlib.Watch(t, w.appURL), 1)
	close(free)
	if err := errors.Join(<-planned, <-started); err != nil {
		t.Fatal(err)
	}
	if made := len(w.flightsOf(t, "p")) - before; made != 0 {
		t.Errorf("the held push made %d Flights after a newer one started", made)
	}
	if !slices.ContainsFunc(w.entriesOf(pipelines.KindTriggerDecided), func(r entry.Row) bool {
		return strings.Contains(string(r.Facts), "superseded: a newer push to the ref started first")
	}) {
		t.Error("no entry says that a newer push started first")
	}
}
