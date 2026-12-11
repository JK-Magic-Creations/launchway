package operate

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// A busy Organization's own jobs run while its own requests overlap without a break: four request transactions are open at every
// moment (each adds a job and stays open until a few jobs have run, then another begins), and the jobs that were waiting run at
// close to the rate they do when no request is open. A request takes no lock the claim path needs, so none of them is ever in its way.
func TestAnOrganizationsJobsRunAtTheSameRateWhileItsOwnRequestsOverlapWithoutABreak(t *testing.T) {
	var finished chan struct{}
	var done, target atomic.Int64
	progress := make(chan struct{}, 256)
	w := newWorldIn(t, wall.Pool{MaxConns: 60}, func(w *world) {
		register(t, w, "tick", func(context.Context, tenancy.Tx, Lease, []byte) error {
			select {
			case progress <- struct{}{}:
			default:
			}
			if done.Add(1) == target.Load() {
				close(finished)
			}
			return nil
		}, KindOptions{})
		register(t, w, "side", func(context.Context, tenancy.Tx, Lease, []byte) error {
			select {
			case progress <- struct{}{}:
			default:
			}
			return nil
		}, KindOptions{})
	}, func(c *Config) { c.StateClock = nil; c.Concurrency = 8; c.Poll = 5 * time.Millisecond })
	const jobs = 500
	busy := w.org("starve-busy")
	run := func() time.Duration {
		finished = make(chan struct{})
		done.Store(0)
		target.Store(jobs)
		w.enqueueMany(busy, "tick", jobs)
		q := w.another("starve-"+strconv.Itoa(int(w.clock.Now().UnixNano()%1000)), func(c *Config) { c.StateClock = nil; c.Concurrency = 8; c.Poll = 5 * time.Millisecond })
		started := databaseTime(t, w)
		r, err := q.Start(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return w.finishRun(r, started, finished)
	}
	free := run()

	// Four requests at a time, always: each adds a job of its own and stays open until two jobs have run.
	stop := make(chan struct{})
	tasks := w.overlappingRequests(busy, 4, progress, stop)
	blocked := run()
	close(stop)
	for _, task := range tasks {
		if err := task.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	t.Logf("%d jobs: %s with no request open, %s with four always open", jobs, free, blocked)
	if blocked > 3*free+time.Second {
		t.Errorf("the jobs took %s while four requests overlapped, and %s when none did", blocked, free)
	}
}

// overlappingRequests starts n requests of the Organization that run one after another without a break: each adds a job and stays open
// until two jobs have run, or stop is closed.
func (w *world) overlappingRequests(scope tenancy.Scope, n int, progress, stop chan struct{}) []*spawn.Task {
	var tasks []*spawn.Task
	for range n {
		tasks = append(tasks, spawn.Go(w.t.Context(), "request", func(ctx context.Context) error {
			for {
				select {
				case <-stop:
					return nil
				default:
				}
				err := tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
					if _, err := w.q.Enqueue(ctx, tx, scope, "side", 0); err != nil {
						return err
					}
					for range 2 {
						select {
						case <-progress:
						case <-stop:
							return nil
						}
					}
					return nil
				})
				if err != nil {
					return err
				}
			}
		}))
	}
	return tasks
}

// finishRun waits for the run to finish, or for a deadline that tells a stalled run from a slow one, stops the server and says how long it took.
func (w *world) finishRun(r *Running, started time.Time, finished chan struct{}) time.Duration {
	w.t.Helper()
	late := make(chan struct{})
	wctx, cancel := context.WithCancel(w.t.Context())
	defer cancel()
	watchdog := spawn.Go(wctx, "deadline", func(ctx context.Context) error {
		if wait.For(ctx, "the deadline of a run that may stall", 40*time.Second) == nil {
			close(late)
		}
		return nil
	})
	select {
	case <-finished:
	case <-late:
		w.t.Error("the run did not finish: its jobs are stalled")
	}
	took := databaseTime(w.t, w).Sub(started)
	if err := r.Stop(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
	cancel()
	if err := watchdog.Wait(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
	return took
}

// pauseOfThreeMilliseconds is how long a wait of three milliseconds takes on this machine now, by the database's clock: the mean of
// fifty.
func (w *world) pauseOfThreeMilliseconds() time.Duration {
	w.t.Helper()
	const n = 50
	from := databaseTime(w.t, w)
	for range n {
		if err := wait.For(w.t.Context(), "a wait the rate is measured against", 3*time.Millisecond); err != nil {
			w.t.Fatal(err)
		}
	}
	return databaseTime(w.t, w).Sub(from) / n
}

// An Organization at a limit of one running job runs its jobs one after another at close to the rate the handler allows: the end of
// one job puts the Organization back in the round at once (or leaves a wake that is applied on the next pass), so nothing waits for
// a recheck after a job.
func TestAnOrganizationWithALimitOfOneRunsOneJobAfterAnotherAtTheHandlersPace(t *testing.T) {
	var finished chan struct{}
	var done, target atomic.Int64
	w := newWorldIn(t, wall.Pool{MaxConns: 60}, func(w *world) {
		register(t, w, "slow", func(ctx context.Context, _ tenancy.Tx, _ Lease, _ []byte) error {
			if err := wait.For(ctx, "a handler that takes a few milliseconds", 3*time.Millisecond); err != nil {
				return err
			}
			if done.Add(1) == target.Load() {
				close(finished)
			}
			return nil
		}, KindOptions{})
	}, func(c *Config) { c.StateClock = nil; c.Concurrency = 4; c.Poll = 100 * time.Millisecond })
	const jobs = 300
	one := w.org("limit-one")
	if err := w.cell.SetLimit(t.Context(), one.Organization(), tenancy.LimitRunningJobs, 1); err != nil {
		t.Fatal(err)
	}
	pause := w.pauseOfThreeMilliseconds()
	finished = make(chan struct{})
	target.Store(jobs)
	w.enqueueMany(one, "slow", jobs)
	started := databaseTime(t, w)
	r, err := w.q.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	took := w.finishRun(r, started, finished)
	rate := float64(jobs) / took.Seconds()
	t.Logf("a limit of one, a handler of three milliseconds: %.0f jobs a second; rounds %v", rate, w.obs.roundsNow())
	// The handler alone allows about 300 a second when the machine is idle. On a busy one (or under the race detector) a wait of
	// three milliseconds takes longer, and the floor follows what a wait took just now: at least 200 a second, or at least six tenths
	// of what the waits alone allow. The design this replaced ran about 22 a second, a few percent of either.
	floor := min(200.0, 0.6/pause.Seconds())
	if underRace() {
		floor = 40 // the claim and the end of a job cost several times as much under the race detector; still nearly twice the old rate
	}
	if rate < floor {
		t.Errorf("%.0f jobs a second, want at least %.0f (a wait of three milliseconds took %s)", rate, floor, pause.Round(100*time.Microsecond))
	}
}
