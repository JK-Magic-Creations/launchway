package operate

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// The reasons of the cell-wide work the servers do, as the outbox of the cell records them.
const (
	reasonRegister  = "jobs.register_schedules"
	reasonFire      = "jobs.fire_schedules"
	reasonFinish    = "jobs.finish_schedule"
	reasonSingleton = "jobs.hold_singleton"
	reasonRelease   = "jobs.release_singleton"
)

// scheduleRunLimit is the least time a run of a schedule is taken to be going on (three periods, if that is more): a run that
// outlives it is taken to be lost, and the schedule fires again.
const scheduleRunLimit = time.Minute

// Running is a started server: its workers, and the task that looks after the schedules and singletons.
type Running struct {
	q *Queue

	stopClaims context.CancelFunc
	stopWork   context.CancelFunc
	// await waits for a task for as long as the server lives (the context Start was given), however short the time Stop was
	// given: a job whose handler was cancelled must still be handed back before Stop returns.
	await func(*spawn.Task) error

	mu    sync.Mutex // guards picks and held and cellTasks
	picks []uuid.UUID
	held  map[string]*hold
	cells []*spawn.Task
	// cellRuns counts the runs of schedules and singletons that have not ended.
	cellRuns atomic.Int64

	tasks []*spawn.Task
}

// hold is a singleton this server holds.
type hold struct {
	fence    int64
	cancel   context.CancelFunc
	finished atomic.Bool
	task     *spawn.Task
	// progress is the time of the run's last Progress, in nanoseconds; hung says the run did not show any in time.
	progress atomic.Int64
	hung     atomic.Bool
	// renewedAt is when the lease was last taken or extended; guarded by Running.mu.
	renewedAt time.Time
}

// Start starts the workers and the task that watches the schedules and singletons, and returns at once. ctx is the life of
// the server: ending it stops everything, at once. To stop gracefully call Stop, which lets running jobs finish.
func (q *Queue) Start(ctx context.Context) (*Running, error) {
	if q.started {
		return nil, ErrStarted
	}
	q.started = true
	if err := q.registerSchedules(ctx); err != nil {
		return nil, err
	}
	r := &Running{q: q, held: map[string]*hold{}}
	claims, stopClaims := context.WithCancel(ctx)
	work, stopWork := context.WithCancel(ctx)
	r.stopClaims, r.stopWork = stopClaims, stopWork
	r.await = func(t *spawn.Task) error { return t.Wait(ctx) }
	for range q.cfg.Concurrency {
		r.tasks = append(r.tasks, spawn.Go(claims, "jobs.worker", func(c context.Context) error { return r.worker(c, ctx, work) }))
	}
	r.tasks = append(r.tasks, spawn.Go(claims, "jobs.watch", func(c context.Context) error { return r.watch(c, ctx, work) }))
	return r, nil
}

// Stop stops the server gracefully: it stops claiming, lets the jobs that are running finish until ctx ends, then cancels
// those still running (their work is rolled back) and hands their leases back, and lets go of its singletons. It returns when
// everything has ended; its error is ctx's when the jobs did not finish in time.
func (r *Running) Stop(ctx context.Context) error {
	r.stopClaims()
	r.mu.Lock()
	for _, h := range r.held {
		h.cancel()
	}
	r.mu.Unlock()
	var late error
	for _, t := range r.tasks {
		if err := t.Wait(ctx); err != nil {
			late = err
			break
		}
	}
	for _, t := range r.cellTasks() {
		if late != nil {
			break
		}
		if err := t.Wait(ctx); err != nil {
			late = err
		}
	}
	if late != nil {
		r.stopWork()
	}
	for _, t := range r.tasks {
		if err := r.await(t); err != nil && !errors.Is(err, context.Canceled) {
			r.q.obs.Error("stop", err)
		}
	}
	r.stopWork()
	if n := r.cellRuns.Load(); n > 0 {
		// Work of the cell that ignores its context is not waited for: Stop is bounded by its deadline whatever a run does.
		r.q.obs.Error("stop", fmt.Errorf("%w: %d runs of the cell's work are still going", ErrIgnoredStop, n))
	}
	return late
}

func (r *Running) cellTasks() []*spawn.Task {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*spawn.Task(nil), r.cells...)
}

// worker claims and runs jobs until the claims stop.
func (r *Running) worker(ctx, base, work context.Context) error {
	q := r.q
	for ctx.Err() == nil {
		org, ok, err := r.nextOrg(ctx)
		if err == nil && ok {
			var c *claimed
			if c, err = q.visit(ctx, org); err == nil {
				if c != nil {
					q.execute(base, work, c)
				}
				continue
			}
		}
		if err != nil && ctx.Err() == nil {
			q.obs.Error("claim", err)
		}
		if !q.pause(ctx, "the next look at the queue for work", q.cfg.Poll) {
			break
		}
	}
	return nil
}

// pause waits and says whether to go on: false when the context ended, which is how a worker is told to stop.
func (*Queue) pause(ctx context.Context, reason string, d time.Duration) bool {
	return wait.For(ctx, reason, d) == nil
}

// nextOrg is the next Organization this server is to serve: one of the turns it has taken, or a visit to the round for more.
func (r *Running) nextOrg(ctx context.Context) (uuid.UUID, bool, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.picks) == 0 {
		orgs, err := r.q.takeTurns(ctx)
		if err != nil || len(orgs) == 0 {
			return uuid.Nil, false, err
		}
		r.picks = orgs
	}
	next := r.picks[0]
	r.picks = r.picks[1:]
	return next, true, nil
}

// registerSchedules writes the schedules of the registry into the table, in one piece of cell-wide work, when a server starts.
func (q *Queue) registerSchedules(ctx context.Context) error {
	if len(q.reg.schedules) == 0 {
		return nil
	}
	return admin.Global(ctx, q.cell, reasonRegister, func(ctx context.Context, tx tenancy.Tx) error {
		cq := claimdb.New(tx)
		for _, s := range q.reg.schedules {
			id, err := uuid.NewV7()
			if err != nil {
				return err
			}
			if err = cq.RegisterSchedule(ctx, claimdb.RegisterScheduleParams{ID: id, Name: s.name, PeriodMs: s.period.Milliseconds(), Now: q.now()}); err != nil {
				return err
			}
		}
		return nil
	})
}

// watch looks after the schedules and singletons once a tick: one read to ask whether any schedule is due, one for each
// singleton this server does not hold, and nothing written unless there is something to do. The cost does not depend on the
// number of Organizations.
func (r *Running) watch(ctx, base, work context.Context) error {
	q := r.q
	renewEvery := max(int(q.cfg.Lease/(3*q.cfg.Tick)), 1)
	viewEvery := max(int(q.cfg.ViewEvery/q.cfg.Tick), 1)
	for tick := 0; ctx.Err() == nil; tick++ {
		q.payOwed(ctx)
		if tick%viewEvery == 0 {
			q.obs.Round("counts")
			if v, err := q.OperatorView(ctx); err != nil {
				if ctx.Err() == nil {
					q.obs.Error("counts", err)
				}
			} else {
				q.obs.Counts(v)
			}
		}
		if len(q.reg.schedules) > 0 {
			if err := r.fireSchedules(ctx, base, work); err != nil && ctx.Err() == nil {
				q.obs.Error("schedules", err)
			}
		}
		for _, s := range q.reg.singletons {
			if err := r.mind(ctx, base, work, s, tick%renewEvery == 0); err != nil && ctx.Err() == nil {
				q.obs.Error("singleton", err)
			}
		}
		if !q.pause(ctx, "the next look at the schedules and singletons", q.cfg.Tick) {
			break
		}
	}
	return nil
}

// fireSchedules asks the database which schedules are due and, if any, takes them: the one UPDATE hands each to one server.
func (r *Running) fireSchedules(ctx, base, work context.Context) error {
	q := r.q
	q.obs.Round("schedules")
	var due bool
	if err := admin.ReadGlobal(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		due, err = claimdb.New(tx).SchedulesDue(ctx, q.now())
		return err
	}); err != nil || !due {
		return err
	}
	var fired []claimdb.FireSchedulesRow
	err := admin.Global(ctx, q.cell, reasonFire, func(ctx context.Context, tx tenancy.Tx) (err error) {
		fired, err = claimdb.New(tx).FireSchedules(ctx, claimdb.FireSchedulesParams{
			Now: q.now(), FiredBy: q.name, RunLimitMs: scheduleRunLimit.Milliseconds(), GraceMs: q.lateGrace().Milliseconds(), BatchSize: 100})
		return err
	})
	if err != nil {
		return err
	}
	for _, f := range fired {
		if f.LateReason != nil {
			q.obs.Late(f.Name, time.Duration(f.LateMs)*time.Millisecond, *f.LateReason)
		}
		for _, s := range q.reg.schedules {
			if s.name == f.Name {
				r.runCell(base, work, s, f.Fence)
			}
		}
	}
	return nil
}

// lateGrace is how late a schedule may fire before the lateness is recorded: a few ticks.
func (q *Queue) lateGrace() time.Duration { return 3*q.cfg.Tick + time.Second }

// runCell runs the work of a schedule on a task of its own, and writes down that it ended.
func (r *Running) runCell(base, work context.Context, entry cellEntry, fence int64) {
	lease := Lease{Name: entry.name, Fence: fence, kind: leaseSchedule, queue: r.q}
	r.cellRuns.Add(1)
	t := spawn.Go(work, "jobs.run."+entry.name, func(ctx context.Context) error {
		defer r.cellRuns.Add(-1)
		err := entry.run(ctx, lease)
		ferr := admin.Global(base, r.q.cell, reasonFinish, func(ctx context.Context, tx tenancy.Tx) error {
			return claimdb.New(tx).FinishSchedule(ctx, claimdb.FinishScheduleParams{Name: entry.name, Fence: fence, Now: r.q.now()})
		})
		if err = errors.Join(err, ferr); err != nil && !errors.Is(err, context.Canceled) {
			r.q.obs.Error("run "+entry.name, err)
		}
		return nil
	})
	r.mu.Lock()
	r.cells = append(r.cells, t)
	r.mu.Unlock()
}

// mind keeps one singleton: renews it if this server holds it, takes it if nobody does. A run whose lease the server could not
// renew for two thirds of the lease is cancelled: by the time the lease ends in the database the run has been told to stop.
func (r *Running) mind(ctx, base, work context.Context, s cellEntry, renew bool) error {
	q := r.q
	r.mu.Lock()
	h := r.held[s.name]
	r.mu.Unlock()
	if h != nil && !renew {
		if h.finished.Load() {
			r.start(base, work, s, h.fence)
		}
		return nil
	}
	if h != nil && r.hang(s.name, h) {
		return nil
	}
	if h == nil {
		q.obs.Round("singleton")
		var other bool
		if err := admin.ReadGlobal(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
			other, err = claimdb.New(tx).SingletonHeld(ctx, claimdb.SingletonHeldParams{Name: s.name, Holder: q.name, Now: q.now()})
			return err
		}); err != nil || other {
			return err
		}
	}
	fence, got, err := r.takeSingleton(ctx, s, h)
	if err != nil {
		r.expire(s.name, h)
		return err
	}
	switch {
	case !got:
		r.drop(s.name)
	case h == nil || h.fence != fence:
		r.drop(s.name)
		r.start(base, work, s, fence)
	case h.finished.Load():
		r.start(base, work, s, fence)
	default:
		r.renewed(h)
	}
	return nil
}

// hang says whether the run of a held singleton is hung, which it is when it has shown no progress for Config.Hang: its
// context is cancelled and its lease is no longer renewed, so another server takes over when the lease ends. This server does not
// start the singleton again while the hung run lives.
func (r *Running) hang(name string, h *hold) bool {
	if h.finished.Load() {
		h.hung.Store(false)
		return false
	}
	if !h.hung.Load() && r.q.cfg.Clock.Now().UnixNano()-h.progress.Load() > r.q.cfg.Hang.Nanoseconds() {
		h.hung.Store(true)
		h.cancel()
		r.q.obs.Error("singleton "+name, ErrHung)
	}
	return h.hung.Load()
}

// takeSingleton renews the singleton for the server that holds it, or takes it over: a takeover first waits for the writers
// under the old fence to end, so the old holder and the new one never write at the same time.
func (r *Running) takeSingleton(ctx context.Context, s cellEntry, h *hold) (fence int64, got bool, err error) {
	q := r.q
	id, err := uuid.NewV7()
	if err != nil {
		return 0, false, err
	}
	err = admin.Global(ctx, q.cell, reasonSingleton, func(ctx context.Context, tx tenancy.Tx) error {
		cq := claimdb.New(tx)
		if h != nil {
			n, rerr := cq.RenewSingleton(ctx, claimdb.RenewSingletonParams{Name: s.name, Holder: q.name, Fence: h.fence, Now: q.now(), LeaseMs: q.cfg.Lease.Milliseconds()})
			if rerr != nil {
				return rerr
			}
			if n == 1 {
				fence, got = h.fence, true
				return nil
			}
		}
		if _, lerr := cq.LockSingleton(ctx, s.name); lerr != nil && !tenancy.IsNoRows(lerr) {
			return lerr
		}
		f, aerr := cq.AcquireSingleton(ctx, claimdb.AcquireSingletonParams{ID: id, Name: s.name, Holder: q.name, Now: q.now(), LeaseMs: q.cfg.Lease.Milliseconds()})
		if tenancy.IsNoRows(aerr) {
			return nil
		}
		fence, got = f, aerr == nil
		return aerr
	})
	return fence, got, err
}

// renewed notes the time the lease of a hold was last extended.
func (r *Running) renewed(h *hold) {
	r.mu.Lock()
	h.renewedAt = r.q.cfg.Clock.Now()
	r.mu.Unlock()
}

// expire cancels the run of a singleton whose renewals have failed for two thirds of the lease.
func (r *Running) expire(name string, h *hold) {
	if h == nil {
		return
	}
	r.mu.Lock()
	late := r.q.cfg.Clock.Since(h.renewedAt) >= 2*r.q.cfg.Lease/3
	r.mu.Unlock()
	if late {
		r.drop(name)
	}
}

// start runs a singleton under a fence, on a task of its own that the server can cancel. When the run ends the hold is
// given back, so another server takes over at once.
func (r *Running) start(base, work context.Context, s cellEntry, fence int64) {
	ctx, cancel := context.WithCancel(work)
	h := &hold{fence: fence, cancel: cancel, renewedAt: r.q.cfg.Clock.Now()}
	lease := Lease{Name: s.name, Fence: fence, kind: leaseSingleton, queue: r.q}
	r.cellRuns.Add(1)
	h.task = spawn.Go(ctx, "jobs.singleton."+s.name, func(ctx context.Context) error {
		defer h.finished.Store(true)
		defer r.cellRuns.Add(-1)
		if err := s.run(ctx, lease); err != nil && !errors.Is(err, context.Canceled) {
			r.q.obs.Error("singleton "+s.name, err)
		}
		r.giveBack(base, s.name, fence)
		return nil
	})
	r.mu.Lock()
	r.held[s.name] = h
	r.cells = append(r.cells, h.task)
	r.mu.Unlock()
}

// drop cancels the run of a singleton this server no longer holds.
func (r *Running) drop(name string) {
	r.mu.Lock()
	h := r.held[name]
	delete(r.held, name)
	r.mu.Unlock()
	if h != nil {
		h.cancel()
	}
}

// giveBack lets go of a singleton this server held.
func (r *Running) giveBack(base context.Context, name string, fence int64) {
	err := admin.Global(base, r.q.cell, reasonRelease, func(ctx context.Context, tx tenancy.Tx) error {
		return claimdb.New(tx).ReleaseSingleton(ctx, claimdb.ReleaseSingletonParams{Name: name, Holder: r.q.name, Fence: fence, Now: r.q.now()})
	})
	if err != nil {
		r.q.obs.Error("release singleton "+name, err)
	}
}
