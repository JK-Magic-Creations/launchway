package operate

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// leaseKind says what a Lease is the lease of.
type leaseKind int

const (
	leaseJob leaseKind = iota
	leaseSchedule
	leaseSingleton
)

// Lease is the right to do one piece of work, and the proof of it: a job's lease, a run of a schedule of the cell or the hold
// of a singleton. Its Fence grows each time the work is taken by someone, so work done under an older fence is known to be
// stale. Fenced checks it in the database.
type Lease struct {
	// Scope is the Organization of a job; the zero Scope for the work of the cell.
	Scope tenancy.Scope
	// Job is the job's id, for the lease of a job.
	Job JobID
	// Name is the name of the schedule or the singleton.
	Name string
	// Fence grows with every claim of the same work.
	Fence int64
	// Attempt is which try of the job this is, from one.
	Attempt int

	kind  leaseKind
	queue *Queue
	// progress is when the run of a singleton last showed it is going (Progress); nil for the other kinds of lease.
	progress *atomic.Int64
}

// Progress tells the server the run is going, which a singleton's run must do at least once in Config.Hang: a run that does not
// is taken to be hung, its context is cancelled and its lease is left to lapse so that another server takes over. It does
// nothing for the lease of a job or a schedule.
func (l Lease) Progress() {
	if l.progress != nil && l.queue != nil {
		l.progress.Store(l.queue.cfg.Clock.Now().UnixNano())
	}
}

// Fenced checks, in the database and in the transaction tx, that the lease is still the caller's: the same fence, not ended.
// If it is, the work is held against any other claim until the transaction ends, so a writer that passes this check cannot
// be overtaken while it writes; if it is not, Fenced returns ErrLeaseLost and the caller returns it, which rolls back what it
// wrote. A handler's transaction was already checked once before the handler was called. Call it before the writes that
// matter after a long wait, or before any other effect that is not part of the transaction.
func (l Lease) Fenced(ctx context.Context, tx tenancy.Tx) error {
	if l.queue == nil {
		return ErrLeaseLost
	}
	var err error
	switch l.kind {
	case leaseJob:
		_, err = jobsdb.New(tx).CheckFence(ctx, jobsdb.CheckFenceParams{OrgID: l.Scope.Organization().ID(), ID: l.Job, Fence: l.Fence, Now: l.queue.now()})
	case leaseSchedule:
		_, err = claimdb.New(tx).CheckSchedule(ctx, claimdb.CheckScheduleParams{Name: l.Name, Fence: l.Fence})
	case leaseSingleton:
		_, err = claimdb.New(tx).CheckSingleton(ctx, claimdb.CheckSingletonParams{Name: l.Name, Fence: l.Fence, Now: l.queue.now()})
	}
	if tenancy.IsNoRows(err) {
		return ErrLeaseLost
	}
	return err
}

// Fenced is Lease.Fenced.
func Fenced(ctx context.Context, tx tenancy.Tx, lease Lease) error { return lease.Fenced(ctx, tx) }

// execute runs one claimed job to its end: the handler and the deletion of the job in one transaction, or the record of its
// failure in another. base outlives the stop of the server (so a job handed back is written down); handlers ends when the server
// gives up waiting for the handlers.
func (q *Queue) execute(base, handlers context.Context, c *claimed) {
	started := q.cfg.Clock.Now()
	outcome := q.runOnce(base, handlers, c)
	q.obs.Finished(c.kind, outcome, q.cfg.Clock.Since(started))
}

func (q *Queue) runOnce(base, handlers context.Context, c *claimed) Outcome {
	q.obs.Claimed(c.kind, c.waited)
	entry, ok := q.reg.kinds[c.kind]
	switch {
	case !ok:
		return q.unrunnable(base, c, unknownKind)
	case c.version < entry.opts.MinVersion || c.version > entry.opts.Version:
		return q.unrunnable(base, c, "the payload is version "+strconv.Itoa(c.version)+", the handler understands "+strconv.Itoa(entry.opts.MinVersion)+" to "+strconv.Itoa(entry.opts.Version))
	}
	if need := entry.opts.Needs; need != "" && !slices.Contains(q.has(), needCode(need)) {
		return q.sayNeed(base, c, needCode(need))
	}
	c.timeout = q.timeoutOf(c.kind, c.timeout)
	if n := q.leaked.count(c.kind); n >= q.cfg.MaxLeaked {
		return q.park(base, c, leakReason(c.kind, n))
	}
	lease := Lease{Scope: c.scope, Job: c.id, Fence: c.fence, Attempt: c.attempt, kind: leaseJob, queue: q}

	// The run ends when the timeout passes, when the lease is lost (the heartbeat cancels it) or when the server stops waiting.
	runCtx, cancel := context.WithCancelCause(asJob(handlers, c.kind, c.id))
	defer cancel(nil)
	runCtx, stop := context.WithTimeout(runCtx, c.timeout)
	defer stop()
	beatCtx, stopBeat := context.WithCancel(base)
	beat := spawn.Go(beatCtx, "jobs.heartbeat", func(ctx context.Context) error { return q.heartbeat(ctx, runCtx, cancel, c) })
	defer func() {
		stopBeat()
		cancel(nil)
		if err := beat.Wait(base); err != nil && !errors.Is(err, context.Canceled) && !errors.Is(err, ErrLeaseLost) {
			q.obs.Round("heartbeat_error")
		}
	}()

	var err error
	if entry.isLong() {
		err = q.runLong(runCtx, handlers, c, entry, lease)
	} else {
		err = q.runInTransaction(runCtx, c, entry, lease)
	}
	return q.finish(base, handlers, runCtx, c, entry, err)
}

// runInTransaction runs a handler that works inside the transaction that deletes its job, with the unit of work of the kind's
// module. The unit ends when the handler returns, and the transaction is checked before the job is deleted: one that wrote a row
// behind the wall and recorded nothing rolls back (work.ErrUnrecorded, from the end check or, past it, from the database at the
// commit: work.AtCommit) and counts as a failed attempt.
func (q *Queue) runInTransaction(runCtx context.Context, c *claimed, entry kindEntry, lease Lease) error {
	var last *work.End
	err := work.AtCommit(tenancy.InOrg(runCtx, c.scope, q.cfg.Units.Unit(tenancy.Options{}), func(ctx context.Context, tx tenancy.Tx) error {
		if err := lease.Fenced(ctx, tx); err != nil {
			return err
		}
		herr := q.inUnit(ctx, tx, c, entry.module, &last, func(ctx context.Context, u *work.Unit) error {
			return q.runHandler(ctx, c.kind, func(ctx context.Context) error {
				if entry.unit != nil {
					return entry.unit(ctx, u, c.payload)
				}
				return entry.handler(ctx, tx, lease, c.payload)
			})
		})
		stopSchedule := errors.Is(herr, ErrStopSchedule)
		if herr != nil && !stopSchedule {
			return herr
		}
		return q.complete(ctx, tx, c, entry, stopSchedule)
	}))
	if err == nil {
		last.Committed(runCtx)
	}
	return err
}

// inUnit begins the unit of work of a job in its transaction, runs fn with it, ends it, and checks the transaction (work.End). An
// error of fn (ErrStopSchedule too) is returned after the check, so a run that stops its schedule still recorded what it changed.
func (q *Queue) inUnit(ctx context.Context, tx tenancy.Tx, c *claimed, module string, last **work.End, fn func(ctx context.Context, u *work.Unit) error) error {
	uctx, u, end, err := work.Begin(ctx, work.Start{
		Scope: c.scope, Tx: tx, Module: module, Recorder: q.cfg.Recorder, Checker: q.cfg.Units, Clock: q.cfg.Clock,
		Report: func(err error) { q.obs.Error("after commit", err) },
	})
	if err != nil {
		return err
	}
	*last = end
	herr := fn(uctx, u)
	end.Close()
	if herr != nil && !errors.Is(herr, ErrStopSchedule) {
		return herr
	}
	if _, err = end.Check(ctx); err != nil {
		return err
	}
	return herr
}

// runLong runs a handler of the long form with no transaction held, then the short transaction that records its result and
// deletes the job. The record has its own time (RecordTimeout), whatever is left of the run's, and its own unit of work.
func (q *Queue) runLong(runCtx, jobCtx context.Context, c *claimed, entry kindEntry, lease Lease) error {
	herr := q.runHandler(runCtx, c.kind, func(ctx context.Context) error {
		rec, err := callLong(ctx, entry, lease, c)
		if err == nil || errors.Is(err, ErrStopSchedule) {
			c.record = rec
		}
		return err
	})
	stopSchedule := errors.Is(herr, ErrStopSchedule)
	if herr != nil && !stopSchedule {
		return herr
	}
	if err := context.Cause(runCtx); err != nil {
		return err
	}
	recCtx, stop := context.WithTimeout(asJob(jobCtx, c.kind, c.id), RecordTimeout)
	defer stop()
	var last *work.End
	err := work.AtCommit(tenancy.InOrg(recCtx, c.scope, q.cfg.Units.Unit(tenancy.Options{}), func(ctx context.Context, tx tenancy.Tx) error {
		if err := lease.Fenced(ctx, tx); err != nil {
			return err
		}
		if c.record != nil {
			rerr := q.inUnit(ctx, tx, c, entry.module, &last, func(ctx context.Context, u *work.Unit) error { return c.record(ctx, tx, u) })
			if rerr != nil {
				return rerr
			}
		}
		return q.complete(ctx, tx, c, entry, stopSchedule)
	}))
	if err == nil {
		last.Committed(recCtx)
	}
	return err
}

// callLong runs the slow part of a job of the long form, in whichever form it was registered, and returns its record.
func callLong(ctx context.Context, entry kindEntry, lease Lease, c *claimed) (func(ctx context.Context, tx tenancy.Tx, u *work.Unit) error, error) {
	if entry.unitLng != nil {
		rec, err := entry.unitLng(ctx, work.NewRef(c.scope, c.id, c.kind, c.attempt), c.payload)
		if rec == nil {
			return nil, err
		}
		return func(ctx context.Context, _ tenancy.Tx, u *work.Unit) error { return rec(ctx, u) }, err
	}
	rec, err := entry.long(ctx, lease, c.payload)
	if rec == nil {
		return nil, err
	}
	return func(ctx context.Context, tx tenancy.Tx, _ *work.Unit) error { return rec(ctx, tx) }, err
}

// complete deletes the job in the transaction that holds what it wrote, makes the next run of a schedule and wakes the
// Organization.
func (q *Queue) complete(ctx context.Context, tx tenancy.Tx, c *claimed, entry kindEntry, stopSchedule bool) error {
	jq := jobsdb.New(tx)
	done, err := jq.CompleteJob(ctx, jobsdb.CompleteJobParams{OrgID: c.scope.Organization().ID(), ID: c.id, Fence: c.fence})
	if err != nil {
		return err
	}
	if done == 0 {
		return ErrLeaseLost
	}
	if entry.recurring() && !stopSchedule {
		if err = q.enqueueNext(ctx, tx, c, entry); err != nil {
			return err
		}
	}
	return q.ended(ctx, tx, c)
}

// ended tells the round a job of an Organization that was at its limit when the job was claimed has ended, so its next job can be
// claimed: it adds a wake, which takes no lock.
func (q *Queue) ended(ctx context.Context, tx tenancy.Tx, c *claimed) error {
	org := c.scope.Organization().ID()
	jq := jobsdb.New(tx)
	// The limit is the one now, not the one the job was claimed under: one that was lowered since may put the Organization at its limit
	// with fewer jobs than the one the job saw.
	limit, err := tenancy.Limit(ctx, tx, c.scope, tenancy.LimitRunningJobs)
	if err != nil {
		return err
	}
	// The job is already gone from this transaction's view: the Organization was at its limit when the others still running are one
	// short of it. Two jobs that end at once may both see it and both add a wake, which costs a row.
	if limit > 1 {
		running, cerr := jq.CountRunning(ctx, jobsdb.CountRunningParams{OrgID: org, Cap: clamp32(int(min(limit, 1<<30)))})
		if cerr != nil || int64(running)+1 < limit {
			return cerr
		}
	}
	// The Organization's row is written at once when no one holds it (this is the server's own path, which skips a held row and never
	// waits); when a visit holds it the wake is added as a row, to be applied on a later pass.
	applied, err := jq.ApplyWake(ctx, jobsdb.ApplyWakeParams{OrgID: org, Ready: true, Clears: true, DueAt: q.now()})
	if err != nil || applied {
		return err
	}
	return q.wake(ctx, jq, org, true, true, nil, 0)
}

// enqueueNext makes the next run of a per-Organization schedule, at the next whole period, in the transaction that ends this one.
func (q *Queue) enqueueNext(ctx context.Context, tx tenancy.Tx, c *claimed, entry kindEntry) error {
	now, err := q.databaseNow(ctx, jobsdb.New(tx))
	if err != nil {
		return err
	}
	_, err = q.Enqueue(ctx, tx, c.scope, c.kind, nil, RunAt(nextRun(entry, c.scope.Organization().ID(), now)), DedupKey(scheduleKey))
	return err
}

// finish says how a run ended and writes down what the end needs.
func (q *Queue) finish(base, handlers, run context.Context, c *claimed, entry kindEntry, err error) Outcome {
	switch {
	case err == nil || errors.Is(err, ErrStopSchedule):
		return Succeeded
	case errors.Is(err, ErrLeaseLost):
		return LeaseLost
	case errors.Is(context.Cause(run), ErrLeaseLost):
		return LeaseLost
	case errors.Is(err, tenancy.ErrSuspended), errors.Is(err, tenancy.ErrGone):
		// The Organization was suspended or is going between the claim and the handler: nothing of the job ran, so the attempt must
		// not count. The write that hands it back is refused until the Organization is served again; the server owes it and pays
		// it as soon as it can (a lease that ends first still hands the job back, but counts the attempt).
		q.owe(c)
		return Held
	case handlers.Err() != nil && base.Err() == nil:
		q.release(base, c)
		return Released
	case base.Err() != nil:
		return Released
	}
	if tenancy.IsIdleInTransaction(err) {
		// A handler fault, not bad luck: it will happen again at once, so it waits the longest back-off, and its attempts are
		// the job's own bound.
		return q.fail(base, c, entry, fmt.Errorf("the handler left its transaction idle longer than the pool allows; slow work belongs outside a transaction (RegisterLong): %w", err), true)
	}
	return q.fail(base, c, entry, err, false)
}

// fail records a failed run (fault: the handler broke a rule, so the next try waits the longest back-off): the error (bounded), the delay before the next try, or the final state, in a transaction of its own.
func (q *Queue) fail(base context.Context, c *claimed, entry kindEntry, cause error, fault bool) Outcome {
	out := Retried
	text := recorded(cause).text
	err := tenancy.InOrg(base, c.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		jq := jobsdb.New(tx)
		delay := q.retryDelay(c.attempt)
		if fault {
			delay = q.cfg.Retry.Limit
		}
		row, err := jq.FailJob(ctx, jobsdb.FailJobParams{OrgID: c.scope.Organization().ID(), ID: c.id, Fence: c.fence, Now: q.now(), DelayMs: delay.Milliseconds(), LastErrorSealed: q.sealError(ctx, tx, c.scope, c.id, text)})
		if err != nil {
			return err
		}
		if row.State == "failed" {
			out = Failed
			if entry.recurring() {
				if err = q.enqueueNext(ctx, tx, c, entry); err != nil {
					return err
				}
			}
		} else if err = q.wake(ctx, jq, c.scope.Organization().ID(), false, false, nil, delay); err != nil {
			return err
		}
		return q.ended(ctx, tx, c)
	})
	if err != nil {
		q.obs.Error("record failure", err)
		return LeaseLost
	}
	return out
}

// MaxHandBacks is how many times servers hand a job back for not knowing its kind or version before it is parked: a deploy that
// rolls servers one at a time has some of each build for a while, and the job goes to one that knows it.
const MaxHandBacks = 20

// unrunnable handles a job this server cannot run: another server may be able to (a rolling deploy), so it is handed back to wait
// the Hold, a bounded number of times, and then parked with the reason and how many servers refused it.
func (q *Queue) unrunnable(base context.Context, c *claimed, reason string) Outcome {
	if c.releases >= MaxHandBacks {
		return q.park(base, c, reason+"; "+strconv.Itoa(c.releases)+" servers handed it back before this one")
	}
	err := tenancy.InOrg(base, c.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		jq := jobsdb.New(tx)
		n, err := jq.DeferJob(ctx, jobsdb.DeferJobParams{OrgID: c.scope.Organization().ID(), ID: c.id, Fence: c.fence, Now: q.now(), DelayMs: q.cfg.Hold.Milliseconds(), LastErrorSealed: q.sealError(ctx, tx, c.scope, c.id, reason)})
		if err != nil || n == 0 {
			return err
		}
		if err = q.wake(ctx, jq, c.scope.Organization().ID(), false, false, nil, q.cfg.Hold); err != nil {
			return err
		}
		return q.ended(ctx, tx, c)
	})
	if err != nil {
		q.obs.Error("hand back job", err)
		return LeaseLost
	}
	return Released
}

// park sets aside a job this server cannot run, with the reason.
func (q *Queue) park(base context.Context, c *claimed, reason string) Outcome {
	err := tenancy.InOrg(base, c.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		jq := jobsdb.New(tx)
		if _, err := jq.ParkJob(ctx, jobsdb.ParkJobParams{OrgID: c.scope.Organization().ID(), ID: c.id, Fence: c.fence, Now: q.now(), ParkReason: reason}); err != nil {
			return err
		}
		return q.ended(ctx, tx, c)
	})
	if err != nil {
		q.obs.Error("park job", err)
		return LeaseLost
	}
	return Parked
}

// release hands a job back as it was: pending again, and the attempt it began does not count.
func (q *Queue) release(base context.Context, c *claimed) {
	q.obs.Round("release")
	if err := q.releaseJob(base, c); err != nil {
		q.obs.Error("release job", err)
	}
}

// releaseJob is the write that hands a job back.
func (q *Queue) releaseJob(ctx context.Context, c *claimed) error {
	return tenancy.InOrg(ctx, c.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		jq := jobsdb.New(tx)
		n, err := jq.ReleaseJob(ctx, jobsdb.ReleaseJobParams{OrgID: c.scope.Organization().ID(), ID: c.id, Fence: c.fence, Now: q.now()})
		if err != nil || n == 0 {
			return err
		}
		return q.wake(ctx, jq, c.scope.Organization().ID(), true, true, nil, 0)
	})
}

// owe notes a job whose hand-back was refused because its Organization is not served.
func (q *Queue) owe(c *claimed) {
	q.owedMu.Lock()
	defer q.owedMu.Unlock()
	q.owed = append(q.owed, c)
}

// payOwed hands back the jobs the server owes, for the Organizations that are served again; one whose Organization is gone is
// forgotten (its rows go with it), one still suspended stays owed.
func (q *Queue) payOwed(ctx context.Context) {
	q.owedMu.Lock()
	owed := q.owed
	q.owed = nil
	q.owedMu.Unlock()
	for _, c := range owed {
		err := q.releaseJob(ctx, c)
		switch {
		case err == nil, errors.Is(err, tenancy.ErrGone):
			q.obs.Round("release")
		case errors.Is(err, tenancy.ErrSuspended):
			q.owe(c)
		default:
			q.obs.Error("release job", err)
		}
	}
}

// heartbeat extends the lease every third of its length while the handler runs, and cancels the run when the lease is lost.
func (q *Queue) heartbeat(ctx, run context.Context, cancel context.CancelCauseFunc, c *claimed) error {
	every := max(q.cfg.Lease/3, time.Millisecond)
	for {
		if err := wait.For(ctx, "the next heartbeat of a running job", every); err != nil {
			return err
		}
		if err := run.Err(); err != nil {
			return err
		}
		q.obs.Round("heartbeat")
		var extended int64
		if err := q.takeBeatSlot(ctx); err != nil {
			return err
		}
		err := tenancy.InOrg(ctx, c.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
			extended, err = jobsdb.New(tx).ExtendLease(ctx, jobsdb.ExtendLeaseParams{OrgID: c.scope.Organization().ID(), ID: c.id, Fence: c.fence, Now: q.now(), LeaseMs: q.cfg.Lease.Milliseconds()})
			return err
		})
		q.releaseBeatSlot()
		switch {
		case err == nil && extended == 0:
			cancel(ErrLeaseLost)
			return ErrLeaseLost
		case errors.Is(err, tenancy.ErrGone):
			cancel(ErrLeaseLost)
			return ErrLeaseLost
		}
		// Any other error (a suspended Organization, a database that did not answer): try again at the next beat. The lease
		// is the judge: if it ends, the job is taken and the handler's transaction cannot complete.
	}
}

// takeBeatSlot waits for the one connection the heartbeats of all the running jobs share: a beat is a short statement, and one
// at a time is enough, so the heartbeats cost the pool one connection however many jobs run.
func (q *Queue) takeBeatSlot(ctx context.Context) error {
	select {
	case q.beat <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (q *Queue) releaseBeatSlot() { <-q.beat }
