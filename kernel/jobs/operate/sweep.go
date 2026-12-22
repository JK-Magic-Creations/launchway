package operate

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// SweepName is the name of the schedule that completes the deletion of Organizations.
const SweepName = "tenancy.sweep"

// sweepBatches is how many batches of rows one sweep of one Organization deletes before it hands on to the next: a large
// Organization is finished over several runs, and a small one never waits behind it.
const sweepBatches = 20

// SweepDeletions registers the schedule that finishes what BeginDeletion starts: once for each period, one server looks for
// the Organizations that are being deleted and sweeps each of them, a bounded number of batches at a time, until its rows are
// gone and it is deleted. Nothing else completes a deletion; the program's wiring registers this once, with the registry the
// jobs part is made from.
func SweepDeletions(reg *Registry, cell *admin.Cell, period time.Duration) error {
	return reg.Every(SweepName, period, func(ctx context.Context, _ Lease) error { return sweepDeleting(ctx, cell) })
}

// stuckDeletion is why the deletion of an Organization did not go on in a run.
type stuckDeletion struct {
	org uuid.UUID
	err error
}

func (s *stuckDeletion) Error() string {
	return "the deletion of Organization " + s.org.String() + " is stuck: " + s.err.Error()
}

func (s *stuckDeletion) Unwrap() error { return s.err }

// sweepDeleting sweeps every Organization that is being deleted, one page of them at a time.
func sweepDeleting(ctx context.Context, cell *admin.Cell) error {
	var after uuid.UUID
	var failed error
	for ctx.Err() == nil {
		page, err := cell.Deleting(ctx, after)
		if err != nil {
			return errors.Join(failed, err)
		}
		for _, o := range page.Items {
			res, err := cell.Sweep(ctx, o.ID(), admin.SweepOptions{MaxBatches: sweepBatches})
			if err == nil && res.Done {
				// Its jobs went with its rows; its place in the round goes too, now and not when its next job would have come due.
				err = admin.Housekeep(ctx, cell, func(ctx context.Context, tx tenancy.Tx) error {
					return forgetRows(ctx, claimdb.New(tx), o.ID())
				})
			}
			if err != nil && !errors.Is(err, tenancy.ErrNotFound) {
				// One Organization that cannot be swept does not hold back the others.
				// The run's error is logged by the queue's observer, and the next period's run goes on from what is left.
				failed = errors.Join(failed, &stuckDeletion{o.ID(), err})
			}
		}
		if page.Next == uuid.Nil {
			break
		}
		after = page.Next
	}
	return failed
}
