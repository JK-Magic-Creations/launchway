package operate

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// FoldCounts adds the changes that statements have made to the counts of the Organizations into each Organization's row of counts,
// one batch of Organizations at a time after the place the last call stopped at, and removes them. It says how many Organizations
// it folded. The numbers OperatorView gives are the same before and after (they add the changes up themselves); what a fold
// settles is the time of the oldest ready job, and the size of the table of changes.
func (q *Queue) FoldCounts(ctx context.Context) (int, error) {
	n, _, err := q.foldBatchOf(ctx)
	return n, err
}

// foldBatchOf is one batch of FoldCounts.
// It says whether the batch was full: when it was not, every Organization that had changes has been looked at.
// changeRows is how many rows of changes one read of the Organizations that changed returns (the statement's own limit).
const changeRows = 512

func (q *Queue) foldBatchOf(ctx context.Context) (folded int, full bool, err error) {
	q.obs.Round("fold_counts")
	q.foldMu.Lock()
	cursors := q.foldAfter
	q.foldMu.Unlock()
	q.cursorMu.Lock()
	buckets := q.share.buckets()
	q.cursorMu.Unlock()
	var orgs []uuid.UUID
	err = admin.ReadGlobal(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		cq := claimdb.New(tx)
		orgs, full, err = cursors.take(ctx, buckets, changeRows, foldBatch, func(ctx context.Context, bucket int32, after uuid.UUID) ([]uuid.UUID, error) {
			return cq.ChangedOrganizations(ctx, claimdb.ChangedOrganizationsParams{Bucket: bucket, After: after})
		})
		return err
	})
	if err != nil {
		return 0, false, err
	}
	q.foldMu.Lock()
	q.foldAfter = cursors
	q.foldMu.Unlock()
	var failed error
	for _, org := range orgs {
		switch ferr := q.foldOrganization(ctx, org); {
		case ferr == nil:
			folded++
		case errors.Is(ferr, tenancy.ErrSuspended), errors.Is(ferr, tenancy.ErrGone), errors.Is(ferr, tenancy.ErrNotFound), errors.Is(ferr, tenancy.ErrNotHere):
			// Its changes wait until it is served again, or go with it.
		default:
			failed = errors.Join(failed, ferr)
		}
	}
	return folded, full, failed
}

// foldBudget is the longest one call of a fold task goes on at once while changes wait, before it looks again at whether to wait.
const foldBudget = 2 * time.Second

// backlogCap is the most changes or wakes the backlog is counted to: a larger one is reported as this many.
const backlogCap = 100000

// FoldUntil folds the changes of the counts until none are left or the budget is spent, and says how many Organizations it folded
// and whether it found none left. A server calls it as fast as changes come, so the table of changes holds the changes of about one
// pass over the Organizations that changed, however many Organizations change at once.
func (q *Queue) FoldUntil(ctx context.Context, budget time.Duration) (folded int, drained bool, err error) {
	started := q.cfg.Clock.Now()
	q.foldMu.Lock()
	wrapped := q.foldAfter.atStart()
	q.foldMu.Unlock()
	for ctx.Err() == nil {
		n, full, ferr := q.foldBatchOf(ctx)
		folded += n
		if ferr != nil {
			return folded, false, ferr
		}
		if n == 0 {
			return folded, true, nil
		}
		if !full {
			// The end of the round: everything that changed after where this call began has been looked at, and what changed before it
			// is looked at by the next batch, which starts again at the beginning.
			if wrapped {
				return folded, true, nil
			}
			wrapped = true
		}
		if q.cfg.Clock.Since(started) >= budget {
			return folded, false, nil
		}
	}
	return folded, false, ctx.Err()
}

// reportBacklog tells the Observer how many changes of the counts and how many wakes wait, and how long the oldest change has.
func (q *Queue) reportBacklog(ctx context.Context) error {
	var changes, wakes, oldestMs int64
	err := admin.ReadGlobal(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) error {
		cq := claimdb.New(tx)
		b, err := cq.ChangesBacklog(ctx, backlogCap)
		if err != nil {
			return err
		}
		w, err := cq.WakeBacklog(ctx, backlogCap)
		if err != nil {
			return err
		}
		changes, oldestMs, wakes = b.Rows, b.OldestMs, w
		return nil
	})
	if err == nil {
		q.obs.Backlog(changes, time.Duration(oldestMs)*time.Millisecond, wakes)
	}
	return err
}

// foldBatch is how many Organizations one call of FoldCounts looks after (the statement that finds them returns at most this many).
const foldBatch = 64

// foldOrganization folds one Organization's changes in a transaction that sees one snapshot, so that the changes it adds up are
// exactly the ones it removes. The row of counts is locked first; a fold that finds it locked leaves the work to the one that has it.
func (q *Queue) foldOrganization(ctx context.Context, org uuid.UUID) error {
	if !q.folding.begin(org) {
		return nil
	}
	defer q.folding.end(org)
	scope, err := q.scopeOf(ctx, org)
	if err != nil {
		return err
	}
	return tenancy.InOrg(ctx, scope, tenancy.Options{Isolation: tenancy.RepeatableRead, RerunUpTo: 5}, func(ctx context.Context, tx tenancy.Tx) error {
		jq := jobsdb.New(tx)
		base, err := jq.LockCountsRow(ctx, org)
		if tenancy.IsNoRows(err) {
			// No row of counts yet, or another fold holds it: make the row (a row that is there is left as it is) and look again.
			if err = jq.EnsureCounts(ctx, org); err != nil {
				return err
			}
			base, err = jq.LockCountsRow(ctx, org)
			if tenancy.IsNoRows(err) {
				return nil
			}
		}
		if err != nil {
			return err
		}
		sum, err := jq.SumChanges(ctx, org)
		if err != nil {
			return err
		}
		oldest, err := q.foldOldest(ctx, jq, org, base, sum)
		if err != nil {
			return err
		}
		if err = jq.DeleteChanges(ctx, org); err != nil {
			return err
		}
		if err = jq.ApplyCounts(ctx, jobsdb.ApplyCountsParams{OrgID: org, Scheduled: sum.Scheduled, Pending: sum.Pending, Running: sum.Running,
			Failed: sum.Failed, Parked: sum.Parked, Oldest: oldest}); err != nil {
			return err
		}
		if base.Scheduled+base.Pending+base.Running+base.Failed+base.Parked+sum.Scheduled+sum.Pending+sum.Running+sum.Failed+sum.Parked != 0 {
			return nil
		}
		return jq.DropEmptyCounts(ctx, org)
	})
}

// foldOldest says when the Organization's oldest ready job was due once the changes are added: the earlier of the row's time and
// the earliest that joined; looked up again in the index when a job that may have been the oldest left (which finds none when none
// is ready). Every change of the state of a job names the times it joined or left, so no count of ready jobs is needed.
func (*Queue) foldOldest(ctx context.Context, jq *jobsdb.Queries, org uuid.UUID, base jobsdb.LockCountsRowRow, sum jobsdb.SumChangesRow) (*time.Time, error) {
	var candidate *time.Time
	if base.HasOldest {
		t := base.OldestReadyAt
		candidate = &t
	}
	if sum.HasJoined && (candidate == nil || sum.JoinedOldestAt.Before(*candidate)) {
		t := sum.JoinedOldestAt
		candidate = &t
	}
	if sum.HasLeft && (candidate == nil || !sum.LeftOldestAt.After(*candidate)) {
		// A job that was ready as early as the candidate left: the candidate may be gone, and the index says what is oldest now.
		found, err := jq.OldestPending(ctx, org)
		if err != nil {
			return nil, err
		}
		candidate = nil
		if found.Found {
			t := found.Oldest
			candidate = &t
		}
	}
	return candidate, nil
}
