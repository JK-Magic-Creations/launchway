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

// sweepDeleting sweeps every Organization that is being deleted, one page of them at a time.
func sweepDeleting(ctx context.Context, cell *admin.Cell) error {
	deleting := tenancy.Deleting
	var after uuid.UUID
	var failed error
	for ctx.Err() == nil {
		page, err := cell.List(ctx, admin.ListParams{After: after, State: &deleting})
		if err != nil {
			return errors.Join(failed, err)
		}
		for _, o := range page.Items {
			res, err := cell.Sweep(ctx, o.ID(), admin.SweepOptions{MaxBatches: sweepBatches})
			if err == nil && res.Done {
				// Its jobs went with its rows; its place in the round goes too, now and not when its next job would have come due.
				err = admin.Global(ctx, cell, reasonForget, func(ctx context.Context, tx tenancy.Tx) error {
					return claimdb.New(tx).ForgetOrganization(ctx, o.ID())
				})
			}
			if err != nil && !errors.Is(err, tenancy.ErrNotFound) {
				// One Organization that cannot be swept does not hold back the others.
				failed = errors.Join(failed, err)
			}
		}
		if page.Next == uuid.Nil {
			break
		}
		after = page.Next
	}
	return failed
}
