package operate

import (
	"context"
	"errors"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// The reasons of the work done across Organizations, as the outbox of the cell records them.
const (
	reasonTakeTurns = "jobs.take_turns"
	// batchSize is how many Organizations one read of the round returns; defaultWeight is the weight of an Organization with the
	// default limit of running jobs, which earns one turn in each pass.
	batchSize     = 8
	defaultWeight = 20
	reasonHold    = "jobs.hold_organization"
	reasonForget  = "jobs.forget_organization"
)

// The sizes of one visit to an Organization.
const (
	expiredBatch = 100
	promoteBatch = 1000
	// dueBatch is how many Organizations whose time has come join the round in one visit.
	dueBatch = 100
)

// takeTurns is the next batch of Organizations to visit: the ones after the place this server stopped at, in the order of their
// ids, wrapping round at the end; an Organization with a larger weight is in the batch more than once. It writes nothing unless an
// Organization's wait is over, in which case it joins the round first.
func (q *Queue) takeTurns(ctx context.Context) ([]uuid.UUID, error) {
	q.obs.Round("peek")
	orgs, due, err := q.nextBatch(ctx)
	if err != nil {
		return nil, err
	}
	if due {
		q.obs.Round("take_turns")
		err = admin.Global(ctx, q.cell, reasonTakeTurns, func(ctx context.Context, tx tenancy.Tx) error {
			_, perr := claimdb.New(tx).PromoteDueOrganizations(ctx, claimdb.PromoteDueOrganizationsParams{Now: q.now(), BatchSize: dueBatch})
			return perr
		})
		if err != nil {
			return nil, err
		}
		if len(orgs) == 0 {
			orgs, _, err = q.nextBatch(ctx)
		}
	}
	return orgs, err
}

// nextBatch reads the Organizations after the cursor, and whether any Organization is due.
func (q *Queue) nextBatch(ctx context.Context) (orgs []uuid.UUID, due bool, err error) {
	q.cursorMu.Lock()
	defer q.cursorMu.Unlock()
	err = admin.ReadGlobal(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) error {
		cq := claimdb.New(tx)
		var derr error
		if due, derr = cq.HasDue(ctx, q.now()); derr != nil {
			return derr
		}
		next, nerr := cq.NextOrganizations(ctx, q.cursor)
		if nerr != nil {
			return nerr
		}
		for _, r := range next {
			orgs = turnsOf(orgs, r.OrganizationID, r.Weight)
		}
		if len(next) == batchSize {
			return nil
		}
		first, ferr := cq.FirstOrganizations(ctx)
		if ferr != nil {
			return ferr
		}
		for _, r := range first {
			if !slices.Contains(orgs, r.OrganizationID) {
				orgs = turnsOf(orgs, r.OrganizationID, r.Weight)
			}
		}
		return nil
	})
	if len(orgs) > 0 {
		q.cursor = orgs[len(orgs)-1]
	}
	return orgs, due, err
}

// leap moves the place this server stopped at in the round to a random one.
func (q *Queue) leap() error {
	next, err := uuid.NewRandom()
	if err != nil {
		return err
	}
	q.cursorMu.Lock()
	defer q.cursorMu.Unlock()
	q.cursor = next
	return nil
}

// turnsOf adds an Organization to a batch as many times as its weight earns.
func turnsOf(orgs []uuid.UUID, org uuid.UUID, weight int32) []uuid.UUID {
	for range min(max(int(weight)/defaultWeight, 1), batchSize) {
		orgs = append(orgs, org)
	}
	return orgs
}

// claimed is a job a server has taken and holds the lease of.
type claimed struct {
	scope   tenancy.Scope
	id      JobID
	kind    string
	version int
	payload []byte
	fence   int64
	attempt int
	// releases is how many servers have already handed the job back for not knowing its kind or version.
	releases int
	max      int
	timeout  time.Duration
	// record is what a handler of the long form returned, for the short transaction that ends the job.
	record Record
	waited time.Duration
}

// visit is visitMany for one job.
func (q *Queue) visit(ctx context.Context, org uuid.UUID) (*claimed, error) {
	cs, err := q.visitMany(ctx, org, 1)
	if len(cs) == 0 {
		return nil, err
	}
	return cs[0], err
}

// visitMany is the turn of one Organization: it brings the Organization's jobs up to date and claims its next jobs, up to want,
// as far as its limit of running jobs leaves room. It returns none when there was nothing to claim, or when another transaction
// holds the Organization's row of the round (an enqueue that has not ended, another visit): that Organization is left for the next
// pass and nothing waits for it. An Organization that is suspended is left for a while, one that is being deleted is dropped from
// the round.
func (q *Queue) visitMany(ctx context.Context, org uuid.UUID, want int) ([]*claimed, error) {
	got, _, err := q.visitOrg(ctx, org, want)
	return got, err
}

// visitOrg is visitMany that also says whether the visit found the Organization's row held by another transaction.
func (q *Queue) visitOrg(ctx context.Context, org uuid.UUID, want int) (got []*claimed, locked bool, err error) {
	o, err := q.cell.GetByID(ctx, org)
	if err != nil {
		if errors.Is(err, tenancy.ErrNotFound) || errors.Is(err, tenancy.ErrNotHere) {
			return nil, false, q.forget(ctx, org)
		}
		return nil, false, err
	}
	scope := admin.OrgScope(o)
	q.obs.Round("claim")
	err = tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		got, locked, err = q.claimIn(ctx, tx, scope, want)
		return err
	})
	switch {
	case err == nil:
		if len(got) == 0 {
			q.obs.Round("claim_empty")
		}
		return got, locked, nil
	case errors.Is(err, tenancy.ErrSuspended):
		return nil, false, q.hold(ctx, org)
	case errors.Is(err, tenancy.ErrGone):
		return nil, false, q.forget(ctx, org)
	}
	return nil, false, err
}

// claimIn is the visit inside the Organization's transaction. The Organization's row of the round is locked first, so one visit
// at a time works on an Organization, and a job being enqueued (whose transaction holds the row shared) is either seen or makes
// the visit leave the Organization alone; the lock is never waited for. Every lock this visit takes after it is on a row it has
// already locked or skips (docs/jobs.md lists them).
func (q *Queue) claimIn(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, want int) (got []*claimed, locked bool, err error) {
	org := scope.Organization().ID()
	jq := jobsdb.New(tx)
	if _, err = jq.LockOrganization(ctx, org); err != nil {
		if !tenancy.IsNoRows(err) {
			return nil, false, err
		}
		exists, eerr := jq.OrganizationRowExists(ctx, org)
		if exists {
			q.obs.Round("claim_locked")
		}
		return nil, exists, eerr
	}
	limit, err := tenancy.Limit(ctx, tx, scope, tenancy.LimitRunningJobs)
	if err != nil {
		return nil, false, err
	}
	if err = q.expireLeases(ctx, tx, scope); err != nil {
		return nil, false, err
	}
	if err = q.promote(ctx, jq, org); err != nil {
		return nil, false, err
	}
	running, err := jq.CountRunning(ctx, jobsdb.CountRunningParams{OrgID: org, Cap: clamp32(int(min(max(limit, 0), 1<<30)))})
	if err != nil {
		return nil, false, err
	}
	if room := limit - int64(running); room > 0 {
		rows, cerr := jq.ClaimJobs(ctx, jobsdb.ClaimJobsParams{OrgID: org, Now: q.now(), LeaseMs: q.cfg.Lease.Milliseconds(), LeasedBy: q.name,
			Batch: clamp32(int(min(int64(max(want, 1)), room, maxClaimBatch)))})
		if cerr != nil {
			return nil, false, cerr
		}
		for _, row := range rows {
			got = append(got, &claimed{scope: scope, id: row.ID, kind: row.Topic, version: int(row.PayloadVersion), payload: row.Payload, fence: row.Fence,
				attempt: int(row.Attempts), releases: int(row.Releases), max: int(row.MaxAttempts), timeout: time.Duration(row.TimeoutMs) * time.Millisecond,
				waited: time.Duration(row.WaitedMs) * time.Millisecond})
		}
		running = clamp32(int(running) + len(rows))
	}
	return got, false, q.settle(ctx, jq, org, int(running), limit)
}

// expireLeases turns the running jobs whose lease has ended into failed attempts. A job a handler holds is skipped.
func (q *Queue) expireLeases(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
	jq, org := jobsdb.New(tx), scope.Organization().ID()
	var expired []jobsdb.ListExpiredLeasesRow
	var err error
	if now := q.now(); now == nil {
		expired, err = jq.ListExpiredLeases(ctx, jobsdb.ListExpiredLeasesParams{OrgID: org, BatchSize: expiredBatch})
	} else {
		var rows []jobsdb.ListExpiredLeasesAtRow
		if rows, err = jq.ListExpiredLeasesAt(ctx, jobsdb.ListExpiredLeasesAtParams{OrgID: org, Now: *now, BatchSize: expiredBatch}); err == nil {
			for _, r := range rows {
				expired = append(expired, jobsdb.ListExpiredLeasesRow(r))
			}
		}
	}
	if err != nil {
		return err
	}
	for _, e := range expired {
		row, eerr := jq.ExpireJob(ctx, jobsdb.ExpireJobParams{OrgID: org, ID: e.ID, Fence: e.Fence, Now: q.now(), DelayMs: q.retryDelay(int(e.Attempts)).Milliseconds()})
		if eerr != nil {
			return eerr
		}
		if row.State != "failed" {
			q.obs.Finished(row.Topic, LeaseLost, 0)
			continue
		}
		// The last attempt ended with its lease: the job is failed for good, and a schedule of the Organization goes on with its
		// next run as it does when a handler fails.
		q.obs.Finished(row.Topic, Failed, 0)
		if entry, ok := q.reg.kinds[row.Topic]; ok && entry.recurring() {
			if err = q.enqueueNext(ctx, tx, &claimed{scope: scope, kind: row.Topic}, entry); err != nil {
				return err
			}
		}
	}
	return nil
}

// promote makes the jobs of the Organization whose time has come pending. The time is the database's own unless the queue was
// given a clock: the two are two statements because a comparison with a coalesce cannot use the index under the wall.
func (q *Queue) promote(ctx context.Context, jq *jobsdb.Queries, org uuid.UUID) error {
	var err error
	if now := q.now(); now == nil {
		_, err = jq.PromoteScheduled(ctx, jobsdb.PromoteScheduledParams{OrgID: org, BatchSize: promoteBatch})
	} else {
		_, err = jq.PromoteScheduledAt(ctx, jobsdb.PromoteScheduledAtParams{OrgID: org, Now: *now, BatchSize: promoteBatch})
	}
	return err
}

// settle writes down what the Organization needs next, or removes its row when it has no work.
func (q *Queue) settle(ctx context.Context, jq *jobsdb.Queries, org uuid.UUID, running int, limit int64) error {
	needs, err := jq.OrganizationNeeds(ctx, org)
	if err != nil {
		return err
	}
	if !needs.HasPending && needs.NextRunMs == 0 && needs.NextLeaseMs == 0 {
		return jq.DropIdleOrganization(ctx, org)
	}
	_, err = jq.SettleOrganization(ctx, jobsdb.SettleOrganizationParams{
		OrgID: org, HasPending: needs.HasPending, Running: clamp32(running), RunLimit: clamp32(int(min(max(limit, 0), 1<<30))), Now: q.now(),
		NextRun: fromMillis(needs.NextRunMs), NextLease: fromMillis(needs.NextLeaseMs), RecheckMs: q.cfg.FullRecheck.Milliseconds(),
		Weight: clamp32(int(min(max(limit, 1), 1000000))),
	})
	return err
}

func fromMillis(ms int64) *time.Time {
	if ms == 0 {
		return nil
	}
	t := time.UnixMilli(ms).UTC()
	return &t
}

// hold takes a suspended Organization out of the round for a while: its jobs wait.
func (q *Queue) hold(ctx context.Context, org uuid.UUID) error {
	q.obs.Round("hold")
	return admin.Global(ctx, q.cell, reasonHold, func(ctx context.Context, tx tenancy.Tx) error {
		return claimdb.New(tx).HoldOrganization(ctx, claimdb.HoldOrganizationParams{OrganizationID: org, Now: q.now(), DelayMs: q.cfg.Hold.Milliseconds()})
	})
}

// forget drops an Organization that is being deleted (or is gone) from the round. Its jobs are swept with the rest of its rows.
func (q *Queue) forget(ctx context.Context, org uuid.UUID) error {
	q.obs.Round("forget")
	return admin.Global(ctx, q.cell, reasonForget, func(ctx context.Context, tx tenancy.Tx) error {
		return forgetRows(ctx, claimdb.New(tx), org)
	})
}

// retryDelay is the wait before the next attempt, after the given number of attempts: doubled each time, spread by the jitter.
func (q *Queue) retryDelay(attempts int) time.Duration {
	return wait.Jitter(wait.Backoff(attempts, q.cfg.Retry.Base, q.cfg.Retry.Limit))
}

// forgetRows removes what the cell keeps of an Organization outside its own rows: its place in the round, its counts and the
// changes not yet folded into them.
func forgetRows(ctx context.Context, cq *claimdb.Queries, org uuid.UUID) error {
	if err := cq.ForgetOrganization(ctx, org); err != nil {
		return err
	}
	if err := cq.ForgetCounts(ctx, org); err != nil {
		return err
	}
	return cq.ForgetChanges(ctx, org)
}
