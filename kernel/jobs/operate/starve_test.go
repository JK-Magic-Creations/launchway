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
	run := func() int {
		before := w.obs.roundsNow()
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
		w.finishRun(r, started, finished)
		return tripsSince(before, w.obs.roundsNow())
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
	t.Logf("%d jobs: %d trips to the database with no request open, %d with four always open", jobs, free, blocked)
	// The same work with and without the requests, counted in trips the part made for the jobs: a request that was in the way would
	// show as visits that find the Organization held or empty, and as claims that take one job. That the run finishes at all (it has a
	// deadline that tells a stall from a slow run) is the other half. No elapsed time is compared.
	if blocked > 3*free+100 {
		t.Errorf("%d trips for the jobs while four requests overlapped, and %d when none did", blocked, free)
	}
	if n := w.obs.errors("claim"); n != 0 {
		t.Errorf("%d claims failed", n)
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

// tripsSince is how many trips to the database the part made for jobs between two readings of the rounds: not the polls and peeks of
// idle workers or the tick's own, which depend on how long the run took.
func tripsSince(before, after map[string]int) int {
	n := 0
	for kind, v := range after {
		if kind != "peek" && kind != "poll" && kind != "counts" {
			n += v - before[kind]
		}
	}
	return n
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

// An Organization at a limit of one running job runs its jobs one after another with no idle gap: the end of one job puts the
// Organization back in the round at once (or leaves a wake that is applied on the next pass), so nothing waits for a poll or a
// recheck after a job. Asserted by counting the waits for a poll, not by elapsed time.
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
	}, func(c *Config) { c.StateClock = nil; c.Concurrency = 1; c.Poll = 100 * time.Millisecond })
	const jobs = 300
	one := w.org("limit-one")
	if err := w.cell.SetLimit(t.Context(), one.Organization(), tenancy.LimitRunningJobs, 1); err != nil {
		t.Fatal(err)
	}
	finished = make(chan struct{})
	target.Store(jobs)
	w.enqueueMany(one, "slow", jobs)
	started := databaseTime(t, w)
	r, err := w.q.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	before := w.obs.roundsNow()
	took := w.finishRun(r, started, finished)
	after := w.obs.roundsNow()
	polls, claims := after["poll"]-before["poll"], after["claim"]-before["claim"]
	t.Logf("a limit of one, a handler of three milliseconds: %d jobs in %s; %d waits for a poll, %d claims; rounds %v", jobs, took.Round(time.Millisecond), polls, claims, after)
	// No idle gap: the end of a job puts the Organization back in the round at once, so the next job is claimed without anyone waiting
	// for a poll interval (a hundred milliseconds here; one worker, so none waits for another reason). A lost wake leaves the Organization out until its recheck and every worker
	// waits polls meanwhile: the design this replaced waited about once for every job. How long anything took is not asserted.
	if polls > jobs/20 {
		t.Errorf("%d waits for a poll while %d jobs ran one after another: the Organization was not put back in the round at the end of a job", polls, jobs)
	}
	if claims > jobs+jobs/2 {
		t.Errorf("%d claims for %d jobs of a limit of one: the visits find nothing to claim", claims, jobs)
	}
}
