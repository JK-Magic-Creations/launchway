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
	q.obs.Round("fold_counts")
	q.foldMu.Lock()
	after := q.foldAfter
	q.foldMu.Unlock()
	var orgs []uuid.UUID
	err := admin.ReadGlobal(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		orgs, err = claimdb.New(tx).ChangedOrganizations(ctx, after)
		return err
	})
	if err != nil {
		return 0, err
	}
	q.foldMu.Lock()
	if len(orgs) < foldBatch {
		q.foldAfter = uuid.Nil
	} else {
		q.foldAfter = orgs[len(orgs)-1]
	}
	q.foldMu.Unlock()
	var failed error
	folded := 0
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
	return folded, failed
}

// foldBatch is how many Organizations one call of FoldCounts looks after (the statement that finds them returns at most this many).
const foldBatch = 64

// foldOrganization folds one Organization's changes in a transaction that sees one snapshot, so that the changes it adds up are
// exactly the ones it removes. The row of counts is locked first; a fold that finds it locked leaves the work to the one that has it.
func (q *Queue) foldOrganization(ctx context.Context, org uuid.UUID) error {
	o, err := q.cell.GetByID(ctx, org)
	if err != nil {
		return err
	}
	scope := admin.OrgScope(o)
	return tenancy.InOrg(ctx, scope, tenancy.Options{Isolation: tenancy.RepeatableRead}, func(ctx context.Context, tx tenancy.Tx) error {
		jq := jobsdb.New(tx)
		if err := jq.EnsureCounts(ctx, org); err != nil {
			return err
		}
		base, err := jq.LockCountsRow(ctx, org)
		if err != nil {
			if tenancy.IsNoRows(err) {
				return nil
			}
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
			Failed: sum.Failed, Parked: sum.Parked, Oldest: oldest(base.Pending + sum.Pending)}); err != nil {
			return err
		}
		return jq.DropEmptyCounts(ctx, org)
	})
}

// foldOldest says when the Organization's oldest ready job was due once the changes are added: the earlier of the row's time and
// the earliest that joined; looked up again in the index when a job that may have been the oldest left; none when no job is ready.
// It returns a function of the number of ready jobs there will be, which is known only to the caller that applies the sum.
func (*Queue) foldOldest(ctx context.Context, jq *jobsdb.Queries, org uuid.UUID, base jobsdb.LockCountsRowRow, sum jobsdb.SumChangesRow) (func(pending int64) *time.Time, error) {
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
	return func(pending int64) *time.Time {
		if pending <= 0 {
			return nil
		}
		return candidate
	}, nil
}
