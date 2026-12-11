package jobs

import (
	"context"
	"errors"
	"strconv"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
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
// failure in another. base outlives the stop of the server (so a job handed back is written down); work ends when the server
// gives up waiting for the handlers.
func (q *Queue) execute(base, work context.Context, c *claimed) {
	started := q.cfg.Clock.Now()
	outcome := q.runOnce(base, work, c)
	q.obs.Finished(c.kind, outcome, q.cfg.Clock.Since(started))
}

func (q *Queue) runOnce(base, work context.Context, c *claimed) Outcome {
	q.obs.Claimed(c.kind, c.waited)
	entry, ok := q.reg.kinds[c.kind]
	switch {
	case !ok:
		return q.park(base, c, "no handler is registered for the kind on the server that claimed the job")
	case c.version < entry.opts.MinVersion || c.version > entry.opts.Version:
		return q.park(base, c, "the payload is version "+strconv.Itoa(c.version)+", the handler understands "+strconv.Itoa(entry.opts.MinVersion)+" to "+strconv.Itoa(entry.opts.Version))
	}
	lease := Lease{Scope: c.scope, Job: c.id, Fence: c.fence, Attempt: c.attempt, kind: leaseJob, queue: q}

	// The run ends when the timeout passes, when the lease is lost (the heartbeat cancels it) or when the server stops waiting.
	runCtx, cancel := context.WithCancelCause(work)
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

	err := tenancy.InOrg(runCtx, c.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if err := lease.Fenced(ctx, tx); err != nil {
			return err
		}
		herr := q.callHandler(ctx, entry.handler, tx, lease, c)
		stopSchedule := errors.Is(herr, ErrStopSchedule)
		if herr != nil && !stopSchedule {
			return herr
		}
		jq := jobsdb.New(tx)
		done, err := jq.CompleteJob(ctx, jobsdb.CompleteJobParams{OrgID: c.scope.Organization().ID(), ID: c.id, Fence: c.fence})
		if err != nil {
			return err
		}
		if done == 0 {
			return ErrLeaseLost
		}
		if entry.period > 0 && !stopSchedule {
			if err = q.enqueueNext(ctx, tx, c, entry.period); err != nil {
				return err
			}
		}
		return jq.WakeOrganization(ctx, jobsdb.WakeOrganizationParams{OrgID: c.scope.Organization().ID(), Now: q.now()})
	})
	return q.finish(base, work, runCtx, c, entry, err)
}

// callHandler runs the handler on a task of its own, so that a panic comes back as an error of the run, which rolls the
// transaction back and counts as a failed attempt.
func (*Queue) callHandler(ctx context.Context, h Handler, tx tenancy.Tx, lease Lease, c *claimed) error {
	task := spawn.Go(ctx, "jobs.handler."+c.kind, func(ctx context.Context) error { return h(ctx, tx, lease, c.payload) })
	return task.Wait(ctx)
}

// enqueueNext makes the next run of a per-Organization schedule, at the next whole period, in the transaction that ends this one.
func (q *Queue) enqueueNext(ctx context.Context, tx tenancy.Tx, c *claimed, period time.Duration) error {
	now, err := q.databaseNow(ctx, jobsdb.New(tx))
	if err != nil {
		return err
	}
	_, err = q.Enqueue(ctx, tx, c.scope, c.kind, nil, RunAt(nextWholePeriod(now, period)), DedupKey(scheduleKey))
	return err
}

// finish says how a run ended and writes down what the end needs.
func (q *Queue) finish(base, work, run context.Context, c *claimed, entry kindEntry, err error) Outcome {
	switch {
	case err == nil || errors.Is(err, ErrStopSchedule):
		return Succeeded
	case errors.Is(err, ErrLeaseLost):
		return LeaseLost
	case errors.Is(context.Cause(run), ErrLeaseLost):
		return LeaseLost
	case errors.Is(err, tenancy.ErrSuspended), errors.Is(err, tenancy.ErrGone):
		// The Organization is no longer served: the job keeps its lease and is looked at again when the lease ends.
		return Held
	case work.Err() != nil && base.Err() == nil:
		q.release(base, c)
		return Released
	case base.Err() != nil:
		return Released
	}
	return q.fail(base, c, entry, err)
}

// fail records a failed run: the error (bounded), the delay before the next try, or the final state, in a transaction of its own.
func (q *Queue) fail(base context.Context, c *claimed, entry kindEntry, cause error) Outcome {
	out := Retried
	text := recorded(cause).text
	err := tenancy.InOrg(base, c.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		jq := jobsdb.New(tx)
		delay := q.retryDelay(c.attempt)
		row, err := jq.FailJob(ctx, jobsdb.FailJobParams{OrgID: c.scope.Organization().ID(), ID: c.id, Fence: c.fence, Now: q.now(), DelayMs: delay.Milliseconds(), LastError: text})
		if err != nil {
			return err
		}
		if row.State == "failed" {
			out = Failed
			if entry.period > 0 {
				if err = q.enqueueNext(ctx, tx, c, entry.period); err != nil {
					return err
				}
			}
		} else if err = jobsdb.New(tx).TouchOrganization(ctx, jobsdb.TouchOrganizationParams{OrgID: c.scope.Organization().ID(), Ready: false, Now: q.now(), DelayMs: delay.Milliseconds()}); err != nil {
			return err
		}
		return jq.WakeOrganization(ctx, jobsdb.WakeOrganizationParams{OrgID: c.scope.Organization().ID(), Now: q.now()})
	})
	if err != nil {
		q.obs.Error("record failure", err)
		return LeaseLost
	}
	return out
}

// park sets aside a job this server cannot run, with the reason.
func (q *Queue) park(base context.Context, c *claimed, reason string) Outcome {
	err := tenancy.InOrg(base, c.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		jq := jobsdb.New(tx)
		if _, err := jq.ParkJob(ctx, jobsdb.ParkJobParams{OrgID: c.scope.Organization().ID(), ID: c.id, Fence: c.fence, Now: q.now(), ParkReason: reason}); err != nil {
			return err
		}
		return jq.WakeOrganization(ctx, jobsdb.WakeOrganizationParams{OrgID: c.scope.Organization().ID(), Now: q.now()})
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
	err := tenancy.InOrg(base, c.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		jq := jobsdb.New(tx)
		n, err := jq.ReleaseJob(ctx, jobsdb.ReleaseJobParams{OrgID: c.scope.Organization().ID(), ID: c.id, Fence: c.fence, Now: q.now()})
		if err != nil || n == 0 {
			return err
		}
		return jq.TouchOrganization(ctx, jobsdb.TouchOrganizationParams{OrgID: c.scope.Organization().ID(), Ready: true, Now: q.now()})
	})
	if err != nil {
		q.obs.Error("release job", err)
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
		err := tenancy.InOrg(ctx, c.scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
			extended, err = jobsdb.New(tx).ExtendLease(ctx, jobsdb.ExtendLeaseParams{OrgID: c.scope.Organization().ID(), ID: c.id, Fence: c.fence, Now: q.now(), LeaseMs: q.cfg.Lease.Milliseconds()})
			return err
		})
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
