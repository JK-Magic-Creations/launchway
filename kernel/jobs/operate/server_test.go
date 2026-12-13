package operate

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/organizationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// runner is a Running that was not started: a test drives its steps by hand.
func (w *world) runner(q *Queue) *Running {
	w.t.Helper()
	if err := q.registerSchedules(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
	ctx := w.t.Context()
	r := &Running{q: q, held: map[string]*hold{}}
	r.await = func(t *spawn.Task) error { return t.Wait(ctx) }
	return r
}

// settle waits for the schedule runs and singleton runs a runner started to end (cancel the singletons first).
func (r *Running) settle(t *testing.T) {
	t.Helper()
	for _, task := range r.cellTasks() {
		if err := r.await(task); err != nil {
			t.Fatal(err)
		}
	}
}

func TestEightWorkersRunTenThousandJobsEachExactlyOnce(t *testing.T) {
	var runs atomic.Int64
	w := newWorldIn(t, wall.Pool{MaxConns: 20}, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, func(c *Config) {
		c.StateClock = nil
		c.Concurrency = 8
		c.Poll = 20 * time.Millisecond
	})
	const orgs, each = 5, 2000
	w.obs.target, w.obs.done = orgs*each, make(chan struct{})
	scopes := make([]tenancy.Scope, orgs)
	for i := range scopes {
		scopes[i] = w.org("once-" + strconv.Itoa(i))
		payloads := make([]any, each)
		for j := range payloads {
			payloads[j] = i*each + j
		}
		err := tenancy.InOrg(t.Context(), scopes[i], tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			_, err := w.q.EnqueueMany(ctx, tx, scopes[i], "note", payloads)
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	r, err := w.q.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	<-w.obs.done
	if err = r.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	total := 0
	for _, s := range scopes {
		for _, n := range notes(t, s) {
			total++
			if seen[n.Body] {
				t.Fatalf("job %s took effect twice", n.Body)
			}
			seen[n.Body] = true
		}
	}
	if total != orgs*each || runs.Load() != int64(total) {
		t.Errorf("%d notes and %d runs for %d jobs", total, runs.Load(), orgs*each)
	}
	if got := w.obs.count(Succeeded); got != orgs*each {
		t.Errorf("%d jobs reported as succeeded", got)
	}
}

func TestAStoppingServerLetsRunningJobsFinishAndClaimsNoMore(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	var runs atomic.Int64
	w := newWorld(t, func(w *world) {
		register(t, w, "slow", func(ctx context.Context, tx tenancy.Tx, lease Lease, _ []byte) error {
			if runs.Add(1) == 1 {
				close(started)
				<-release
			}
			return addNote(ctx, tx, lease.Scope, "done")
		}, KindOptions{})
	}, func(c *Config) { c.StateClock = nil; c.Concurrency = 1; c.Poll = 10 * time.Millisecond })
	a := w.org("stop-a")
	for range 3 {
		w.enqueue(a, "slow", nil)
	}
	r, err := w.q.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	<-started
	r.stopClaims()
	stopped := spawn.Go(t.Context(), "stop", r.Stop)
	close(release)
	if err = stopped.Wait(t.Context()); err != nil {
		t.Fatalf("a graceful stop returned %v", err)
	}
	if n := len(notes(t, a)); n != 1 {
		t.Errorf("%d jobs finished, want the one that was running", n)
	}
	if s := w.stats(a); s.Pending != 2 || s.Running != 0 {
		t.Errorf("after the stop: %+v, want two pending and none running", s)
	}
}

func TestAServerThatIsStoppedTooSlowlyCancelsTheHandlerAndHandsTheJobBack(t *testing.T) {
	started := make(chan struct{})
	var runs atomic.Int64
	w := newWorld(t, func(w *world) {
		register(t, w, "stuck", func(ctx context.Context, tx tenancy.Tx, lease Lease, _ []byte) error {
			if err := addNote(ctx, tx, lease.Scope, "effect"); err != nil {
				return err
			}
			if runs.Add(1) == 1 {
				close(started)
			}
			<-ctx.Done()
			return ctx.Err()
		}, KindOptions{})
	}, func(c *Config) { c.StateClock = nil; c.Concurrency = 1; c.Poll = 10 * time.Millisecond })
	a := w.org("stop-b")
	w.enqueue(a, "stuck", nil)
	r, err := w.q.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	<-started
	deadline, cancel := context.WithCancel(t.Context())
	cancel()
	if err = r.Stop(deadline); !errors.Is(err, context.Canceled) {
		t.Fatalf("a stop that ran out of time returned %v", err)
	}
	if len(notes(t, a)) != 0 {
		t.Error("the effect of a cancelled handler was kept")
	}
	s := w.stats(a)
	if s.Pending != 1 || s.Running != 0 {
		t.Fatalf("the job was not handed back: %+v", s)
	}
	// The attempt that was cut short does not count against the job.
	var attempts int
	for _, row := range w.stuck(a) {
		attempts += row.Attempts
	}
	if attempts != 0 || w.obs.count(Released) != 1 {
		t.Errorf("attempts %d, released %d", attempts, w.obs.count(Released))
	}
}

// rig is three servers of one cell that all have the same schedule, driven by hand.
type rig struct {
	t    *testing.T
	w    *world
	rs   []*Running
	runs atomic.Int64
	gate chan struct{}
}

// newRig makes the three servers; the fourth run of the schedule waits at the gate.
func newRig(t *testing.T) *rig {
	t.Helper()
	g := &rig{t: t, gate: make(chan struct{})}
	g.w = newWorld(t, func(w *world) {
		err := w.reg.Every("tick", time.Minute, func(ctx context.Context, _ Lease) error {
			if g.runs.Add(1) == 4 {
				select {
				case <-g.gate:
				case <-ctx.Done():
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}, nil)
	for _, q := range []*Queue{g.w.q, g.w.another("s2", nil), g.w.another("s3", nil)} {
		g.rs = append(g.rs, g.w.runner(q))
	}
	return g
}

// race has the three servers look at their schedules at the same moment, and waits for the runs they started to end.
func (g *rig) race() {
	g.t.Helper()
	g.fire()
	g.settle()
}

// fire is race without the wait for the runs.
func (g *rig) fire() {
	g.t.Helper()
	ctx := g.t.Context()
	var tasks []*spawn.Task
	for _, r := range g.rs {
		tasks = append(tasks, spawn.Go(ctx, "fire", func(c context.Context) error { return r.fireSchedules(c, ctx, ctx) }))
	}
	for _, task := range tasks {
		if err := task.Wait(ctx); err != nil {
			g.t.Fatal(err)
		}
	}
}

func (g *rig) settle() {
	g.t.Helper()
	for _, r := range g.rs {
		r.settle(g.t)
	}
}

func TestThreeSchedulersFireAScheduleOncePerPeriodAndAMissedPeriodSaysWhy(t *testing.T) {
	g := newRig(t)
	g.w.clock.Advance(time.Minute + 500*time.Millisecond)
	g.race()
	if g.runs.Load() != 1 {
		t.Fatalf("three servers ran the first period %d times", g.runs.Load())
	}
	g.race()
	if g.runs.Load() != 1 {
		t.Fatalf("firing again in the same period ran it %d times", g.runs.Load())
	}
	g.w.clock.Advance(time.Minute)
	g.race()
	if g.runs.Load() != 2 || len(g.w.obs.late) != 0 {
		t.Fatalf("second period: %d runs, late %v", g.runs.Load(), g.w.obs.late)
	}
	// Five periods pass with no server looking: one run, and the lateness is recorded.
	g.w.clock.Advance(5 * time.Minute)
	g.race()
	if g.runs.Load() != 3 || len(g.w.obs.late) != 1 || g.w.obs.late[0] != "tick:server_down" {
		t.Fatalf("after the gap: %d runs, late %v", g.runs.Load(), g.w.obs.late)
	}
}

func TestARunThatOutlastsItsPeriodHoldsTheNextBackAndTheNextOneSaysTheQueueWasBackedUp(t *testing.T) {
	g := newRig(t)
	g.w.clock.Advance(time.Minute + 500*time.Millisecond)
	g.race()
	for range 2 {
		g.w.clock.Advance(time.Minute)
		g.race()
	}
	g.w.clock.Advance(time.Minute)
	g.fire() // the fourth run starts and waits at the gate
	g.w.clock.Advance(2 * time.Minute)
	g.fire()
	if g.runs.Load() != 4 {
		t.Fatalf("a schedule was fired again while its last run went on (%d runs)", g.runs.Load())
	}
	close(g.gate)
	g.settle()
	g.race()
	if g.runs.Load() != 5 || len(g.w.obs.late) != 1 || g.w.obs.late[0] != "tick:queue_backed_up" {
		t.Errorf("after the long run: %d runs, late %v", g.runs.Load(), g.w.obs.late)
	}
}

func TestOneServerRunsASingletonAndAnotherTakesOverWhenItsLeaseEnds(t *testing.T) {
	type start struct {
		fence int64
		ended chan struct{}
	}
	starts := make(chan start, 4)
	w := newWorld(t, func(w *world) {
		if err := w.reg.Singleton("sweeper", func(ctx context.Context, lease Lease) error {
			s := start{fence: lease.Fence, ended: make(chan struct{})}
			starts <- s
			<-ctx.Done()
			close(s.ended)
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}, func(c *Config) { c.Lease = 30 * time.Second })
	second := w.another("second", func(c *Config) { c.Lease = 30 * time.Second })
	r1, r2 := w.runner(w.q), w.runner(second)
	ctx := t.Context()
	s := w.reg.singletons[0]
	if err := r1.mind(ctx, ctx, ctx, s, false); err != nil {
		t.Fatal(err)
	}
	first := <-starts
	if err := r2.mind(ctx, ctx, ctx, s, false); err != nil {
		t.Fatal(err)
	}
	if len(starts) != 0 {
		t.Fatal("two servers run the singleton")
	}
	// The first server goes quiet; its lease ends; the second takes over with a higher fence.
	w.clock.Advance(31 * time.Second)
	if err := r2.mind(ctx, ctx, ctx, s, false); err != nil {
		t.Fatal(err)
	}
	next := <-starts
	if first.fence != 1 || next.fence != 2 {
		t.Errorf("fences %d and %d, want 1 and 2", first.fence, next.fence)
	}
	// The old holder's lease is refused in the database.
	old := Lease{Name: "sweeper", Fence: first.fence, kind: leaseSingleton, queue: w.q}
	err := testGlobal(t, w, func(ctx context.Context, tx tenancy.Tx) error { return old.Fenced(ctx, tx) })
	if !errors.Is(err, ErrLeaseLost) {
		t.Errorf("the old holder's fence was accepted: %v", err)
	}
	cur := Lease{Name: "sweeper", Fence: next.fence, kind: leaseSingleton, queue: second}
	if err = testGlobal(t, w, func(ctx context.Context, tx tenancy.Tx) error { return cur.Fenced(ctx, tx) }); err != nil {
		t.Errorf("the holder's fence was refused: %v", err)
	}
	// When the old holder next looks it finds it lost the singleton and stops the run.
	if err = r1.mind(ctx, ctx, ctx, s, true); err != nil {
		t.Fatal(err)
	}
	<-first.ended
	r2.drop("sweeper")
	<-next.ended
	r1.settle(t)
	r2.settle(t)
}

// idleHour runs an hour of a cell that has nothing to do, a minute at a time, with the given number of other Organizations that
// never have a job, and returns what the part did and how many Organizations are in the round at the end.
func idleHour(t *testing.T, others int32) (rounds map[string]int, inRound int) {
	t.Helper()
	var runs atomic.Int64
	w := newWorld(t, func(w *world) {
		register(t, w, "note", noteHandler(&runs), KindOptions{})
		if err := w.reg.Every("sweep", 10*time.Minute, func(context.Context, Lease) error { return nil }); err != nil {
			t.Fatal(err)
		}
	}, nil)
	if others > 0 {
		err := organizationsfix.New(testlib.OwnerHandle(t, w.url)).SeedOrganizations(t.Context(),
			organizationsfix.SeedOrganizationsParams{HomeCell: w.cell.Name(), Count: others})
		if err != nil {
			t.Fatal(err)
		}
	}
	r := w.runner(w.q)
	ctx := t.Context()
	for range 60 {
		w.clock.Advance(time.Minute)
		if n := w.step(w.q); n != 0 {
			t.Fatalf("an idle cell ran %d jobs", n)
		}
		if err := r.fireSchedules(ctx, ctx, ctx); err != nil {
			t.Fatal(err)
		}
		r.settle(t)
	}
	w.obs.mu.Lock()
	defer w.obs.mu.Unlock()
	rounds = map[string]int{}
	for k, v := range w.obs.rounds {
		rounds[k] = v
	}
	return rounds, jobOrgRows(t, w)
}

func TestAnIdleCellWritesNoJobRowsAndAHourCostsTheSameWithAThousandOrganizations(t *testing.T) {
	few, fewRows := idleHour(t, 0)
	many, manyRows := idleHour(t, 1000)
	if fewRows != 0 || manyRows != 0 {
		t.Errorf("an idle cell has rows in the round: %d and %d", fewRows, manyRows)
	}
	if few["peek"] != 60 || few["schedules"] != 60 || few["take_turns"] != 0 || few["claim"] != 0 {
		t.Errorf("an idle hour made rounds %v, want one peek and one look at the schedules a minute and nothing else", few)
	}
	for k, v := range many {
		if few[k] != v {
			t.Errorf("round %q: %d with 1000 more Organizations, %d without", k, v, few[k])
		}
	}
}

func TestStopIsBoundedByItsDeadlineWhenAScheduleRunOrASingletonIgnoresItsContext(t *testing.T) {
	release := make(chan struct{})
	entered := make(chan struct{}, 2)
	w := newWorld(t, func(w *world) {
		stubborn := func(_ context.Context, _ Lease) error {
			entered <- struct{}{}
			<-release // ignores the context
			return nil
		}
		if err := w.reg.Every("tick", time.Minute, stubborn); err != nil {
			t.Fatal(err)
		}
		if err := w.reg.Singleton("sweeper", stubborn); err != nil {
			t.Fatal(err)
		}
	}, func(c *Config) { c.StateClock = nil; c.Tick = 10 * time.Millisecond })
	r, err := w.q.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	<-entered // the singleton is running
	stopCtx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	err = r.Stop(stopCtx)
	close(release)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Stop returned %v, want the deadline", err)
	}
	if w.obs.errors("stop") == 0 {
		t.Error("the runs left behind were not reported")
	}
}

func TestASingletonThatShowsNoProgressIsCancelledAndNotRenewedAndAnotherServerTakesOver(t *testing.T) {
	started := make(chan int64, 4)
	w := newWorld(t, func(w *world) {
		if err := w.reg.Singleton("sweeper", func(ctx context.Context, lease Lease) error {
			started <- lease.Fence
			lease.Progress() // once, at the start
			<-ctx.Done()
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}, func(c *Config) { c.Lease = 30 * time.Second; c.Hang = time.Minute })
	second := w.another("second", func(c *Config) { c.Lease = 30 * time.Second; c.Hang = time.Minute })
	r1, r2 := w.runner(w.q), w.runner(second)
	ctx := t.Context()
	s := w.reg.singletons[0]
	if err := r1.mind(ctx, ctx, ctx, s, false); err != nil {
		t.Fatal(err)
	}
	<-started
	// Renewed every 10 seconds, the run shows nothing for a minute and ten seconds.
	for range 7 {
		w.clock.Advance(10 * time.Second)
		if err := r1.mind(ctx, ctx, ctx, s, true); err != nil {
			t.Fatal(err)
		}
	}
	if w.obs.errors("singleton sweeper") != 1 {
		t.Fatalf("the hang was reported %d times, want once", w.obs.errors("singleton sweeper"))
	}
	// The hung run is no longer renewed: its lease ends and the second server holds the singleton with a larger fence.
	w.clock.Advance(31 * time.Second)
	if err := r2.mind(ctx, ctx, ctx, s, false); err != nil {
		t.Fatal(err)
	}
	if fence := <-started; fence != 2 {
		t.Errorf("the second server has fence %d, want 2", fence)
	}
	r1.drop("sweeper")
	r2.drop("sweeper")
	r1.settle(t)
	r2.settle(t)
}

// A schedule run that is still going when the stop's deadline ends is cancelled; the stop still writes that it ended, so another
// server fires the schedule at its next time, and takes this server's row away, though the stop's own context has ended.
func TestARunCancelledAtTheStopsDeadlineIsFinishedAndTheServerIsForgotten(t *testing.T) {
	entered := make(chan struct{}, 4)
	var runs atomic.Int64
	w := newWorld(t, func(w *world) {
		if err := w.reg.Every("tick", time.Minute, func(ctx context.Context, _ Lease) error {
			if runs.Add(1) == 1 {
				entered <- struct{}{}
				<-ctx.Done()
				return ctx.Err()
			}
			return nil
		}); err != nil {
			t.Fatal(err)
		}
	}, nil)
	life, endLife := context.WithCancel(t.Context())
	defer endLife()
	r, err := w.q.Start(life)
	if err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(time.Minute + time.Second)
	<-entered
	ended, cancel := context.WithCancel(t.Context())
	cancel() // the deadline has passed
	if err = r.Stop(ended); !errors.Is(err, context.Canceled) {
		t.Errorf("Stop returned %v, want its context's end", err)
	}
	endLife()
	if n := serverRows(t, w); n != 0 {
		t.Errorf("the stopped server left %d rows", n)
	}
	other := w.runner(w.another("other", nil))
	w.clock.Advance(time.Minute)
	if err = other.fireSchedules(t.Context(), t.Context(), t.Context()); err != nil {
		t.Fatal(err)
	}
	other.settle(t)
	if runs.Load() != 2 {
		t.Errorf("the schedule ran %d times: the cancelled run was not written down as ended", runs.Load())
	}
}
