package jobs_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// plain is a module made of a manifest and a start a test gives it.
type plain struct {
	man   module.Manifest
	start func(ctx context.Context, kit *module.Kit) error
}

func (p plain) Manifest() module.Manifest { return p.man }

func (p plain) Start(ctx context.Context, kit *module.Kit) error {
	if p.start == nil {
		return nil
	}
	return p.start(ctx, kit)
}

var errRollBack = errors.New("the unit fails after it enqueued")

// jobsWorld is a server the way cmd/server wires it for jobs: modules start with a Late queue, then the queue is made.
type jobsWorld struct {
	kit   *module.Kit
	ran   chan string
	a, b  tenancy.Scope
	units worktest.Units
	queue *jobs.Queue
	op    *operate.Queue
	late  *jobs.Late
}

func newJobsWorld(t *testing.T, setQueue bool) *jobsWorld {
	t.Helper()
	keys := crypttest.New(t)
	cell, _ := wall.NewCellWith(t, wall.Pool{Participants: []tenancy.Participant{keys.Participant()}})
	w := &jobsWorld{ran: make(chan string, 4), late: &jobs.Late{}}
	w.a, w.b = wall.NewOrganization(t, cell, "jobs-a"), wall.NewOrganization(t, cell, "jobs-b")
	crypttest.Provision(t, keys, w.a)
	crypttest.Provision(t, keys, w.b)
	mine := plain{man: module.Manifest{Name: "mine", Explain: "A module that enqueues.", Jobs: []module.JobKind{{Kind: "mine.note", Explain: "Notes."}}}}
	mine.start = func(_ context.Context, kit *module.Kit) error {
		w.kit = kit
		return kit.Job("mine.note", func(_ context.Context, u *work.Unit, _ []byte) error {
			w.ran <- u.Organization().String()
			return nil
		}, jobs.KindOptions{})
	}
	other := plain{man: module.Manifest{Name: "other", Explain: "Another module.", Jobs: []module.JobKind{{Kind: "other.note", Explain: "Notes."}}}}
	other.start = func(_ context.Context, kit *module.Kit) error {
		return kit.Job("other.note", func(context.Context, *work.Unit, []byte) error { return nil }, jobs.KindOptions{})
	}
	set, err := module.Load(mine, other)
	if err != nil {
		t.Fatal(err)
	}
	reg := operate.NewRegistry()
	d := moduletest.Deps()
	d.Jobs, d.Queue = jobs.RegistryOf(reg), w.late.Units()
	if _, err = set.Start(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	op, err := operate.NewQueue(operate.Config{Cell: cell, Registry: reg, Crypt: keys, Recorder: recordtest.Memory(), Units: wall.Checker(t, cell),
		Clock: clock.NewFake(time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)), Poll: 5 * time.Millisecond, Tick: 5 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	w.op, w.queue = op, jobs.QueueOf(op)
	if setQueue {
		if err = w.late.Set(w.queue); err != nil {
			t.Fatal(err)
		}
	}
	w.units = worktest.Units{Module: "mine", Recorder: recordtest.Memory(), Checker: wall.Checker(t, cell)}
	return w
}

func (w *jobsWorld) pending(t *testing.T, scope tenancy.Scope) int {
	return pendingJobs(t, w.queue, scope)
}

// pendingJobs is how many jobs of the Organization of scope wait in the queue.
func pendingJobs(t *testing.T, queue *jobs.Queue, scope tenancy.Scope) int {
	t.Helper()
	var n int
	err := tenancy.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		s, serr := queue.Stats(ctx, tx, scope)
		n = int(s.Pending)
		return serr
	})
	if err != nil {
		t.Fatal(err)
	}
	return n
}

// A module enqueues a job of its own kind with Kit.Jobs, in its unit, for the unit's Organization only; it commits with the unit.
func TestAModuleEnqueuesItsOwnJobInItsUnitForItsOwnOrganization(t *testing.T) {
	w := newJobsWorld(t, true)
	err := w.units.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.kit.Jobs().EnqueueFor(ctx, u, "mine.note", "x")
		return err
	})
	if err != nil {
		t.Fatalf("enqueue: %v", err)
	}
	if a, b := w.pending(t, w.a), w.pending(t, w.b); a != 1 || b != 0 {
		t.Errorf("pending in the unit's Organization %d (want 1), in the other %d (want 0)", a, b)
	}
}

// The queue runs the job the module enqueued, in the module's name and for the Organization of the unit.
func TestTheJobAModuleEnqueuedRuns(t *testing.T) {
	w := newJobsWorld(t, true)
	err := w.units.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.kit.Jobs().EnqueueFor(ctx, u, "mine.note", "x")
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	runner, err := w.op.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if got := <-w.ran; got != w.a.Organization().ID().String() {
		t.Errorf("the job ran for Organization %s, want %s", got, w.a.Organization().ID())
	}
	if err = runner.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// The job goes with its unit: a unit that fails after it enqueued leaves no job.
func TestAnEnqueueIsRolledBackWithItsUnit(t *testing.T) {
	w := newJobsWorld(t, true)
	err := w.units.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		if _, err := w.kit.Jobs().EnqueueFor(ctx, u, "mine.note", "x"); err != nil {
			return err
		}
		return errRollBack
	})
	if !errors.Is(err, errRollBack) {
		t.Fatalf("the unit: %v", err)
	}
	if n := w.pending(t, w.a); n != 0 {
		t.Errorf("%d jobs are left after the unit rolled back", n)
	}
}

// A module enqueues only what it declared: a kind of its own prefix that no manifest names, and a kernel part's kind, are refused.
func TestAModuleCannotEnqueueAKindItDidNotDeclare(t *testing.T) {
	w := newJobsWorld(t, true)
	err := w.units.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		for _, kind := range []string{"mine.ghost", "access.station-items-lost", "mine.", ""} {
			if _, err := w.kit.Jobs().EnqueueFor(ctx, u, kind, "x"); !errors.Is(err, jobs.ErrInvalid) {
				t.Errorf("kind %q: %v", kind, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := w.pending(t, w.a); n != 0 {
		t.Errorf("%d jobs were queued", n)
	}
}

// A module's enqueuer works only in the module's own unit: another module's unit, with the kind this module declared or the kind
// that module did, queues nothing.
func TestAModulesEnqueuerRefusesAnotherModulesUnit(t *testing.T) {
	w := newJobsWorld(t, true)
	first, again := w.kit.Jobs(), w.kit.Jobs()
	if first != again {
		t.Error("Kit.Jobs makes a new enqueuer on every call")
	}
	theirs := worktest.Units{Module: "other", Recorder: recordtest.Memory(), Checker: w.units.Checker}
	err := theirs.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		for _, kind := range []string{"mine.note", "other.note"} {
			if _, err := w.kit.Jobs().EnqueueFor(ctx, u, kind, "x"); !errors.Is(err, jobs.ErrInvalid) {
				t.Errorf("kind %q in another module's unit: %v", kind, err)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := w.pending(t, w.a); n != 0 {
		t.Errorf("%d jobs were queued", n)
	}
}

// The server's queue is given once.
func TestALateQueueIsSetOnceAndNeverNil(t *testing.T) {
	w := newJobsWorld(t, true)
	if err := w.late.Set(w.queue); !errors.Is(err, jobs.ErrQueueSet) {
		t.Errorf("a second queue: %v", err)
	}
	if err := (&jobs.Late{}).Set(nil); !errors.Is(err, jobs.ErrQueueSet) {
		t.Errorf("no queue: %v", err)
	}
}

// A module cannot start another module's work.
func TestAModuleCannotEnqueueAnotherModulesKind(t *testing.T) {
	w := newJobsWorld(t, true)
	err := w.units.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.kit.Jobs().EnqueueFor(ctx, u, "other.note", "x")
		if !errors.Is(err, jobs.ErrInvalid) {
			t.Errorf("a kind of another module: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if n := w.pending(t, w.a); n != 0 {
		t.Errorf("%d jobs were queued", n)
	}
}

// Until the server makes its queue nothing can be enqueued, and a server that gives no queue gives the module no accessor.
func TestNothingIsEnqueuedBeforeTheQueueExistsAndNoQueueGivesNoAccessor(t *testing.T) {
	w := newJobsWorld(t, false)
	err := w.units.Do(t.Context(), w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.kit.Jobs().EnqueueFor(ctx, u, "mine.note", "x")
		if !errors.Is(err, jobs.ErrNoQueue) {
			t.Errorf("before the queue exists: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	var got *module.Kit
	set, err := module.Load(plain{man: module.Manifest{Name: "bare", Explain: "A module."}, start: func(_ context.Context, kit *module.Kit) error {
		got = kit
		return nil
	}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = set.Start(t.Context(), moduletest.Deps()); err != nil {
		t.Fatal(err)
	}
	if got.Jobs() != nil {
		t.Error("a server that gave no queue gave the module one")
	}
}
