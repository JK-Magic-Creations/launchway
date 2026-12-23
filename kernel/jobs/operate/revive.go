package operate

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

const (
	// ReviveName is the name of the schedule that puts parked jobs back once a server knows their kind.
	ReviveName = "jobs.revive"
	// DefaultReviveEvery is its period.
	DefaultReviveEvery = 10 * time.Minute
	// reviveBatch is how many Organizations are read at once, and how many jobs of one are put back in a run.
	reviveBatch = 100
	// unknownKind is the start of the reason a job is parked with when no server that claimed it had a handler for its kind.
	unknownKind = "no handler is registered for the kind on the server that claimed the job"
)

// ReviveParked registers the schedule that puts back the jobs that servers without a handler for their kind parked: after a rollback the
// servers of the older build know none of the kinds the newer one brought, and when the newer one is back nothing else would run those
// jobs again. A job of a schedule of an Organization is one, so a sweep that deletes on time would stop for good. A server puts back only
// the kinds it has a handler for. A job parked for another reason waits for a person, as before.
func ReviveParked(reg *Registry, period time.Duration) error {
	return reg.Every(ReviveName, period, func(ctx context.Context, lease Lease) error { return lease.queue.reviveParked(ctx) })
}

// reviveParked looks at every Organization whose counts say it has a parked job, a page of them at a time.
func (q *Queue) reviveParked(ctx context.Context) error {
	kinds := slices.Sorted(maps.Keys(q.reg.kinds))
	var after uuid.UUID
	var failed error
	for ctx.Err() == nil {
		var orgs []uuid.UUID
		if err := admin.ReadGlobal(ctx, q.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
			orgs, err = claimdb.New(tx).OrganizationsWithParked(ctx, claimdb.OrganizationsWithParkedParams{After: after, RowLimit: reviveBatch})
			return err
		}); err != nil {
			return errors.Join(failed, err)
		}
		for _, org := range orgs {
			// One Organization that cannot be served now does not hold back the others; the next run looks at it again.
			if err := q.reviveIn(ctx, org, kinds); err != nil && !notServed(err) {
				failed = errors.Join(failed, err)
			}
		}
		if len(orgs) < reviveBatch {
			break
		}
		after = orgs[len(orgs)-1]
	}
	return failed
}

// notServed says that an Organization is suspended, gone or not of this cell.
func notServed(err error) bool {
	return errors.Is(err, tenancy.ErrSuspended) || errors.Is(err, tenancy.ErrGone) || errors.Is(err, tenancy.ErrNotFound) || errors.Is(err, tenancy.ErrNotHere)
}

// reviveIn puts back the jobs of one Organization, each as a person's Retry does.
func (q *Queue) reviveIn(ctx context.Context, org uuid.UUID, kinds []string) error {
	scope, err := q.scopeOf(ctx, org)
	if err != nil {
		return err
	}
	return tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		ids, lerr := jobsdb.New(tx).ListParkedOfKinds(ctx, jobsdb.ListParkedOfKindsParams{OrgID: org, Topics: kinds, Reason: unknownKind, RowLimit: reviveBatch})
		if lerr != nil {
			return lerr
		}
		for _, id := range ids {
			if _, rerr := q.Retry(ctx, tx, scope, id); rerr != nil {
				return rerr
			}
		}
		return nil
	})
}
