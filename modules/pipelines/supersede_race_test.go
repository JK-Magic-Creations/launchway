package pipelines_test

import (
	"context"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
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
	go func() {
		ended <- w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			if _, err := pipelinesdb.New(u.Tx()).LockFlight(ctx, pipelinesdb.LockFlightParams{OrgID: u.Organization(), ID: id}); err != nil {
				return err
			}
			close(has)
			<-free
			return errUndone
		})
	}()
	select {
	case <-has:
	case err := <-ended:
		t.Fatalf("locking the Flight: %v", err)
	case <-time.After(20 * time.Second):
		t.Fatal("the row of the Flight is held by somebody else")
	}
	return func() {
		close(free)
		if err := <-ended; !errors.Is(err, errUndone) {
			t.Errorf("the unit that held the Flight: %v", err)
		}
	}
}

// waitForLocks waits until a number of sessions is held up by a lock.
func waitForLocks(t *testing.T, watch *testlib.Watcher, want int) {
	t.Helper()
	for end := time.Now().Add(20 * time.Second); watch.LockWaiters(t.Context()) < want; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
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
		ended <- w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			rows, err := pipelinesdb.New(u.Tx()).LockOlderPushes(ctx, pipelinesdb.LockOlderPushesParams{OrgID: u.Organization(), ID: newest.ID, Most: 10})
			for _, r := range rows {
				got = append(got, r.ID)
			}
			return errors.Join(err, errUndone)
		})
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
	ended := w.atOnce(t, due, w.flights.Replace)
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
	ended = w.atOnce(t, starts, w.flights.StartWaiting)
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
func (w *flightWorld) atOnce(t *testing.T, due []queuedJob, run func(context.Context, *work.Unit, []byte) error) <-chan error {
	t.Helper()
	ended := make(chan error, len(due))
	for _, j := range due {
		go func() {
			ended <- w.units.Do(actortest.Job(t.Context(), j.kind, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error { return run(ctx, u, j.payload) })
		}()
	}
	return ended
}
