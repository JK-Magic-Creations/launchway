package operate

import (
	"context"
	"errors"
	"fmt"
	"slices"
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

// reasonRegister is the one change of the cell-wide work of the servers the installation's trail records: the schedules and
// singletons registered. The rest (saying a server is alive, taking turns, firing a schedule, holding a singleton) is
// bookkeeping that runs over and over and goes through admin.Housekeep, which records nothing.
const reasonRegister = "jobs.register_schedules"

// TrailKinds are the kinds of entry the job queue writes to the installation's trail.
func TrailKinds() []tenancy.TrailKind {
	return []tenancy.TrailKind{{Kind: reasonRegister, Explain: "A server registered the schedules of the installation's jobs."}}
}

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
	// finish is the end of a stop, on the life of the server (the context Start was given), not the stop's: after a deadline, it
	// waits for the cancelled schedule runs to write that they ended; then for the workers to hand their jobs back; then it takes
	// this server's row away. Each wait on the database is bounded by handBackTime.
	finish func(late bool)

	mu    sync.Mutex // guards picks and held and cellTasks
	picks []uuid.UUID
	held  map[string]*hold
	cells []*spawn.Task
	// cellRuns counts the runs of schedules and singletons that have not ended.
	cellRuns atomic.Int64

	tasks []*spawn.Task

	// slots is how many jobs this server has claimed and not yet finished, or is about to claim. A worker reserves slots before it
	// claims, never more than there are workers, so no claimed job waits for a worker that is not free. handoff holds the jobs a
	// worker claimed beyond the one it runs, for the workers that are free.
	slots atomic.Int32
	// misses is how many visits in a row claimed nothing.
	misses  atomic.Int32
	handoff chan *claimed
	// visiting holds the Organizations a worker of this server is visiting, guarded by mu: a second worker does not visit one
	// the first has, since the database would only tell it to leave it.
	visiting map[uuid.UUID]bool
	// known holds the scope of an Organization served at its limit, for the visit that follows at once; guarded by mu.
	known map[uuid.UUID]again
	// kicked wakes a worker that waits for a poll, one for each value: what it is to look for is there now.
	kicked chan struct{}
	// full and free count the samples (one each PeerEvery) in a row at which every worker was busy, and at which one was not; sat is whether
	// the server says it is saturated. Used by the watch task alone.
	full, free int
	sat        bool
}

// saturationSamples is how many samples in a row say the server is saturated, or that it no longer is: a server is saturated once every
// worker has been busy at two samples (PeerEvery apart) and is not saturated once one has been free at two, so it does not flap.
const saturationSamples = 2

// saturated takes a sample and says whether the server is saturated.
func (r *Running) saturated() bool {
	if r.slots.Load() >= clamp32(r.q.cfg.Concurrency) {
		r.full, r.free = r.full+1, 0
	} else {
		r.full, r.free = 0, r.free+1
	}
	switch {
	case r.full >= saturationSamples:
		r.sat = true
	case r.free >= saturationSamples:
		r.sat = false
	}
	return r.sat
}

// again is what a visit that follows at once needs to know of the Organization.
type again struct{ scope tenancy.Scope }

// handWait is the longest a worker waits for a job another worker claimed for it, when the visit it made found nothing: another visit
// has the Organization, and a moment is all it takes to hand its jobs over or to be done.
const handWait = 10 * time.Millisecond

// maxClaimBatch is the most jobs one visit claims for one Organization.
const maxClaimBatch = 32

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
	r := &Running{q: q, held: map[string]*hold{}, handoff: make(chan *claimed, maxClaimBatch), visiting: map[uuid.UUID]bool{}, known: map[uuid.UUID]again{}, kicked: make(chan struct{}, q.cfg.Concurrency)}
	claims, stopClaims := context.WithCancel(ctx)
	work, stopWork := context.WithCancel(ctx)
	r.stopClaims, r.stopWork = stopClaims, stopWork
	r.await = func(t *spawn.Task) error { return t.Wait(ctx) }
	r.finish = func(late bool) {
		if late {
			runs, cancel := context.WithTimeout(ctx, handBackTime)
			for _, t := range r.cellTasks() {
				if err := t.Wait(runs); err != nil {
					break
				}
			}
			cancel()
		}
		for _, t := range r.tasks {
			if err := r.await(t); err != nil && !errors.Is(err, context.Canceled) {
				r.q.obs.Error("stop", err)
			}
		}
		forget, cancel := context.WithTimeout(ctx, handBackTime)
		defer cancel()
		r.q.forgetServer(forget)
	}
	for range q.cfg.Concurrency {
		r.tasks = append(r.tasks, spawn.Go(claims, "jobs.worker", func(c context.Context) error { return r.worker(c, ctx, work) }))
	}
	if err := q.refreshPeers(ctx, false); err != nil {
		return nil, err
	}
	for i := range foldWorkers {
		r.tasks = append(r.tasks, spawn.Go(claims, "jobs.fold", func(c context.Context) error { return r.fold(c, i >= baseFoldWorkers) }))
	}
	for range wakeWorkers {
		r.tasks = append(r.tasks, spawn.Go(claims, "jobs.wake", func(c context.Context) error { return r.wakes(c) }))
	}
	if len(q.reg.needs) > 0 {
		r.tasks = append(r.tasks, spawn.Go(claims, "jobs.needs", func(c context.Context) error { return r.needs(c) }))
	}
	r.tasks = append(r.tasks, spawn.Go(claims, "jobs.watch", func(c context.Context) error { return r.watch(c, ctx, work) }))
	return r, nil
}

// handBackTime bounds what a stop does after its deadline: waiting for the cancelled runs to end and write so, handing back the
// leases and taking this server's row away.
const handBackTime = 5 * time.Second

// foldWorkers is how many tasks of one server fold the counts: they take the Organizations that changed in turn. The first
// baseFoldWorkers always run; the others only while a pass has just found it could not empty the backlog in its budget, so the
// folding takes no more of the database than the backlog needs.
const (
	foldWorkers     = 8
	baseFoldWorkers = 2
)

// fold folds the changes of the counts: a pass folds every change there is, then waits FoldEvery; a pass that spent its budget without
// finishing (a backlog) goes on at once.
// The Organizations it takes are the ones after the place the last call stopped at, so the workers and the servers share the work.
func (r *Running) fold(ctx context.Context, extra bool) error {
	q := r.q
	for ctx.Err() == nil {
		if extra && !q.behind.Load() {
			if !q.pause(ctx, "the backlog of changes of the counts", q.cfg.FoldEvery) {
				break
			}
			continue
		}
		_, drained, err := q.FoldUntil(ctx, foldBudget)
		if err != nil && ctx.Err() == nil {
			q.obs.Error("fold counts", err)
		}
		if !extra && err == nil {
			q.behind.Store(!drained)
		}
		if (drained || err != nil) && !q.pause(ctx, "the next fold of the counts", q.cfg.FoldEvery) {
			break
		}
	}
	return nil
}

// Stop stops the server gracefully: it stops claiming, lets the jobs that are running finish until ctx ends, then cancels
// those still running (their work is rolled back) and hands their leases back, and lets go of its singletons. The hand-back, the
// record that a cancelled schedule run ended and the removal of this server's row run after ctx has ended, so they run on the life
// of the server given to Start, bounded by handBackTime. It returns when everything has ended; its error is ctx's when the jobs did
// not finish in time.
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
	r.finish(late != nil)
	r.stopWork()
	if n := r.cellRuns.Load(); n > 0 {
		// Work of the cell that ignores its context is not waited for past handBackTime: Stop is bounded whatever a run does.
		r.q.obs.Error("stop", fmt.Errorf("%w: %d runs of the cell's work are still going", ErrIgnoredStop, n))
	}
	return late
}

func (r *Running) cellTasks() []*spawn.Task {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]*spawn.Task(nil), r.cells...)
}

// worker claims and runs jobs until the claims stop. A visit to an Organization that is alone in the pass claims as many jobs as
// this server has workers free, so that the Organization's workers do not take turns on one visit for each job; the one that
// claimed runs the first, and the others are taken from the handoff by the workers that are free.
func (r *Running) worker(ctx, base, work context.Context) error {
	q := r.q
	defer r.releaseHanded(base)
	for ctx.Err() == nil {
		if c := r.handedOver(ctx, 0); c != nil {
			r.run(base, work, c)
			continue
		}
		if r.reserve(1) == 0 {
			r.runHanded(ctx, base, work)
			continue
		}
		idle, err := r.turn(ctx, base, work)
		if err != nil && ctx.Err() == nil {
			q.obs.Error("claim", err)
		}
		if idle || err != nil {
			q.obs.Round("poll")
			if !r.idle(ctx, q.cfg.Poll) {
				break
			}
		}
	}
	return nil
}

// runHanded waits a moment for a job another worker claimed for the free ones, and runs it.
func (r *Running) runHanded(ctx, base, work context.Context) {
	if c := r.handedOver(ctx, min(r.q.cfg.Poll, handWait)); c != nil {
		r.run(base, work, c)
	}
}

// turn is one turn of a worker that holds a slot: it visits the next Organization of the round and runs what it claimed. It
// gives the slot back when there is nothing to run. It says whether the round had no Organization to visit (the worker waits a poll),
// and the error of a visit that failed or of a round that could not be read.
func (r *Running) turn(ctx, base, work context.Context) (idle bool, err error) {
	org, alone, ok, err := r.nextOrg(ctx)
	if err != nil || !ok {
		r.slots.Add(-1)
		return err == nil, err
	}
	if !r.begin(org) {
		r.slots.Add(-1)
		r.putBack(org)
		r.runHanded(ctx, base, work)
		return false, nil
	}
	n := 1
	if alone {
		n += r.reserve(maxClaimBatch - 1)
	}
	cs, err := r.visit(ctx, org, n)
	r.end(org)
	r.slots.Add(-clamp32(n - len(cs)))
	if err != nil {
		return false, err
	}
	r.dispatch(base, work, cs)
	r.remember(org, cs)
	if len(cs) > 0 {
		r.misses.Store(0)
		return false, nil
	}
	// Another visit holds the Organization (or a request does), or it has nothing. Alone in the pass, the worker waits for what
	// that visit hands over; and when as many visits as there are workers in a row found nothing, the round has no work for this
	// server now and the workers wait a poll instead of asking again at once.
	if alone || r.misses.Add(1) >= clamp32(r.q.cfg.Concurrency) {
		r.runHanded(ctx, base, work)
	}
	return false, nil
}

// visit claims up to n jobs of the Organization, by what the server remembers of it when it has just served it.
func (r *Running) visit(ctx context.Context, org uuid.UUID, n int) ([]*claimed, error) {
	var cs []*claimed
	var err error
	if known, ok := r.takeKnown(org); ok {
		cs, _, err = r.q.visitScope(ctx, known.scope, n, true)
	} else {
		cs, _, err = r.q.visitOrg(ctx, org, n)
	}
	return cs, err
}

// remember keeps what a visit found for the next: an Organization that was at its limit is taken again at once by the worker that
// runs its job, without looking at the round (the end of the job has made room for the next); one with nothing to claim is left out
// of the rest of this pass, since another server holds it or has just emptied it.
func (r *Running) remember(org uuid.UUID, cs []*claimed) {
	if len(cs) == 0 {
		r.dropPicks(org)
		return
	}
	if cs[0].atLimit {
		r.putBack(org)
		r.mu.Lock()
		r.known[org] = again{scope: cs[0].scope}
		r.mu.Unlock()
	}
}

// begin says a worker is to visit the Organization, and false when another worker of this server is already visiting it.
func (r *Running) begin(org uuid.UUID) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.visiting[org] {
		return false
	}
	r.visiting[org] = true
	return true
}

// takeKnown is the scope of an Organization this server has just served and means to serve again at once.
func (r *Running) takeKnown(org uuid.UUID) (again, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	s, ok := r.known[org]
	delete(r.known, org)
	return s, ok
}

// putBack gives a turn back that could not be taken, to be the next one.
func (r *Running) putBack(org uuid.UUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.picks = slices.Insert(r.picks, 0, org)
}

// dropPicks removes the turns of an Organization that are left in this pass.
func (r *Running) dropPicks(org uuid.UUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.picks = slices.DeleteFunc(r.picks, func(o uuid.UUID) bool { return o == org })
}

// end says the visit is over.
func (r *Running) end(org uuid.UUID) {
	r.mu.Lock()
	defer r.mu.Unlock()
	delete(r.visiting, org)
}

// handedOver is a job another worker claimed for the free ones: at once when d is zero (none when there is none), else when one
// comes or d has passed. Only one visit at a time works on an Organization, so the workers of a busy one that did not get the visit
// wait here for the jobs it claims, and the visit claims as many as there are workers free.
func (r *Running) handedOver(ctx context.Context, d time.Duration) *claimed {
	if d <= 0 {
		select {
		case c := <-r.handoff:
			return c
		default:
			return nil
		}
	}
	waitCtx, stop := context.WithTimeout(ctx, d)
	defer stop()
	select {
	case c := <-r.handoff:
		return c
	case <-waitCtx.Done():
		return nil
	}
}

// dispatch hands all but the first of the claimed jobs to the workers that are free and runs the first.
func (r *Running) dispatch(base, work context.Context, cs []*claimed) {
	if len(cs) == 0 {
		return
	}
	for _, c := range cs[1:] {
		select {
		case r.handoff <- c:
		default:
			r.slots.Add(-1)
			r.q.release(base, c)
		}
	}
	r.run(base, work, cs[0])
}

// reserve takes up to n more slots, as many as there are workers allow, and says how many it took.
func (r *Running) reserve(n int) int {
	for {
		cur := r.slots.Load()
		free := clamp32(r.q.cfg.Concurrency) - cur
		take := min(clamp32(n), free)
		if take <= 0 {
			return 0
		}
		if r.slots.CompareAndSwap(cur, cur+take) {
			return int(take)
		}
	}
}

// run runs one job; its slot is given back when it ends.
func (r *Running) run(base, work context.Context, c *claimed) {
	defer r.slots.Add(-1)
	r.q.execute(base, work, c)
}

// releaseHanded gives back the jobs claimed for the workers that are free when the claims stop: they have not begun, so the
// attempt does not count.
func (r *Running) releaseHanded(base context.Context) {
	for {
		select {
		case c := <-r.handoff:
			r.slots.Add(-1)
			r.q.release(base, c)
		default:
			return
		}
	}
}

// pause waits and says whether to go on: false when the context ended, which is how a worker is told to stop.
func (*Queue) pause(ctx context.Context, reason string, d time.Duration) bool {
	return wait.For(ctx, reason, d) == nil
}

// nextOrg is the next Organization this server is to serve: one of the turns it has taken, or a visit to the round for more. It
// says whether the Organization is alone in the pass (no other is waiting for its turn among the ones taken).
func (r *Running) nextOrg(ctx context.Context) (org uuid.UUID, alone, ok bool, err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.picks) == 0 {
		orgs, terr := r.q.takeTurns(ctx)
		if terr != nil || len(orgs) == 0 {
			return uuid.Nil, false, false, terr
		}
		r.picks = orgs
	}
	next := r.picks[0]
	r.picks = r.picks[1:]
	return next, !slices.ContainsFunc(r.picks, func(o uuid.UUID) bool { return o != next }), true, nil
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
	peerEvery := max(int(q.cfg.PeerEvery/q.cfg.Tick), 1)
	for tick := 0; ctx.Err() == nil; tick++ {
		q.payOwed(ctx)
		if tick%peerEvery == 0 && tick > 0 {
			if err := q.refreshPeers(ctx, r.saturated()); err != nil && ctx.Err() == nil {
				q.obs.Error("servers", err)
			}
		}
		if tick%viewEvery == 0 {
			q.report(ctx)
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

// report tells the Observer the backlog and the operator's view of the cell's counts.
func (q *Queue) report(ctx context.Context) {
	q.obs.Round("counts")
	if err := q.reportBacklog(ctx); err != nil && ctx.Err() == nil {
		q.obs.Error("backlog", err)
	}
	v, err := q.OperatorView(ctx)
	if err == nil {
		v.Unserved, err = q.unservedNow(ctx)
	}
	switch {
	case err == nil:
		q.obs.Counts(v)
	case ctx.Err() == nil:
		q.obs.Error("counts", err)
	}
}

// fireSchedules asks the database which schedules are due and, if any, takes them: the one UPDATE hands each to one server.
func (r *Running) fireSchedules(ctx, base, work context.Context) error {
	q := r.q
	q.obs.Round("schedules")
	leave := q.leftToOthers()
	var due bool
	if err := admin.ReadGlobal(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		due, err = claimdb.New(tx).SchedulesDue(ctx, claimdb.SchedulesDueParams{Now: q.now(), Leave: leave})
		return err
	}); err != nil || !due {
		return err
	}
	var fired []claimdb.FireSchedulesRow
	err := admin.Housekeep(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		fired, err = claimdb.New(tx).FireSchedules(ctx, claimdb.FireSchedulesParams{
			Now: q.now(), FiredBy: q.name, RunLimitMs: scheduleRunLimit.Milliseconds(), GraceMs: q.lateGrace().Milliseconds(), BatchSize: 100, Leave: leave})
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
		ferr := admin.Housekeep(base, r.q.cell, func(ctx context.Context, tx tenancy.Tx) error {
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
	err = admin.Housekeep(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) error {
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
	err := admin.Housekeep(base, r.q.cell, func(ctx context.Context, tx tenancy.Tx) error {
		return claimdb.New(tx).ReleaseSingleton(ctx, claimdb.ReleaseSingletonParams{Name: name, Holder: r.q.name, Fence: fence, Now: r.q.now()})
	})
	if err != nil {
		r.q.obs.Error("release singleton "+name, err)
	}
}
