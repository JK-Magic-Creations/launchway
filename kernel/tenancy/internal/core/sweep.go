package core

import (
	"context"
	"fmt"
	"math"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// ErrNoIDColumn means a table that holds rows of Organizations has no id column, so the sweep cannot delete it in batches by
// (org_id, id). Every table of an Organization has one.
const ErrNoIDColumn Err = "tenancy: a table of Organizations has no id column"

// SweepOptions says how much one call of Sweep does.
type SweepOptions struct {
	// BatchSize is the most rows one transaction deletes: data.BulkChunk when not above zero.
	BatchSize int32
	// MaxBatches, when above zero, ends the call after that many batches that deleted rows even if the Organization is not
	// empty, so the job that calls it can give the worker back and come again. Zero runs until the Organization is gone. A
	// statement that finds a table empty is not counted: every call starts again at the first table, so a bound that counted
	// them would, with more tables than batches, never reach the last one. Such a statement is one probe of an index, and a
	// call makes at most two of them for each table.
	MaxBatches int
}

// SweepResult is what one call of Sweep did.
type SweepResult struct {
	// Removed is how many rows the call deleted.
	Removed int64
	// Batches is how many transactions it ran that deleted rows.
	Batches int
	// Done is true when no table holds a row of the Organization and its own row has moved to deleted.
	Done bool
	// Waiting names the participant that has not finished erasing what it keeps: while there is one, the call deleted no
	// row. Empty when every participant is done.
	Waiting string
}

// Sweep deletes an Organization that is being deleted (BeginDeletion), a batch at a time, and is the entry point the jobs part
// will schedule: it can be stopped (by MaxBatches or by the context) and called again, any number of times, from any process,
// and picks up where the rows are.
//
// A schema it could not empty (ErrNoIDColumn, ErrCannotSweep) is refused first, with nothing destroyed, and BeginDeletion refuses
// it before the deletion begins.
//
// Before it deletes a row it asks every participant of the cell, in order, to erase what it keeps of the Organization (see
// Participant), on every call: while one has more to do the call ends there, having deleted nothing, and says who it waits
// for (SweepResult.Waiting). The rows are what a participant reads to know what it keeps, so they are the last to go. When
// the start of the deletion recorded a participant this cell does not have, the call asks nobody and deletes nothing
// (ErrParticipantMissing); a participant this cell has and the start did not record is asked like the others.
//
// Once the Organization's row is deleted, every participant that is a Finisher is told, in order, on this call and on every
// later call of a deleted Organization; a failure is returned with Done true.
//
// It finds the tables from the catalogue: every table with the org_id column, so a module's table is swept the day its
// migration runs, with nothing to register. For each table it deletes batches of rows by (org_id, id), each in its own
// transaction bound to the Organization (the one case where the door serves an Organization that is being deleted), until a
// batch comes back short. It then goes over every table once more and goes on until a whole pass removes nothing, so rows
// another sweeper was deleting at the same moment cannot be missed. The ledger of the Organization (the tables that only grow
// and are erased with it, data.AppendOnly) goes last, the same way, on the erase login (Config.ErasePool), the only login that
// may delete from it. Only then does the Organization's own row move to deleted: it is the last thing to change, and the
// installation's trail records it, which is what is left to show the Organization was erased.
//
// Calls for one Organization may run at the same time: one that fails because another has finished the deletion meanwhile says Done.
//
// Errors: ErrNotFound, ErrNotHere, ErrInvalidState (the Organization is not being deleted), ErrNoIDColumn, ErrCannotSweep (a
// table of Organizations the application may not delete from that is not on the list), ErrNoErasePool (ledger rows to delete
// and no erase pool), ErrParticipantMissing, and what a participant failed with.
func (c *Cell) Sweep(ctx context.Context, id uuid.UUID, opts SweepOptions) (SweepResult, error) {
	res, err := c.sweep(ctx, id, opts)
	if err == nil || res.Done {
		return res, err
	}
	// Another sweep may have ended the deletion under this one, whose doors then found the Organization deleted.
	if org, gerr := c.GetByID(ctx, id); gerr != nil || org.State() != Deleted {
		return res, err
	}
	res.Done, res.Waiting = true, ""
	return res, c.finished(ctx, id)
}

// sweep is one call of Sweep, as if no other ran beside it.
func (c *Cell) sweep(ctx context.Context, id uuid.UUID, opts SweepOptions) (SweepResult, error) {
	batch := opts.BatchSize
	if batch <= 0 {
		batch = int32(data.BulkChunk)
	}
	row, err := c.getRow(ctx, func(ctx context.Context, q *tenancydb.Queries) (tenancydb.KernelOrganization, error) {
		return q.GetOrganizationByID(ctx, id)
	})
	if err != nil {
		return SweepResult{}, err
	}
	org, err := c.organizationFrom(row)
	if err != nil {
		return SweepResult{}, err
	}
	switch org.state {
	case Deleted:
		return SweepResult{Done: true}, c.finished(ctx, id)
	case Deleting:
	default:
		return SweepResult{}, fmt.Errorf("%w: the Organization is %s: begin its deletion first", ErrInvalidState, org.state)
	}
	// The plan is made before anything is destroyed: a schema the sweep cannot empty leaves the keys and the blobs where they are.
	plan, err := c.sweptTables(ctx)
	if err != nil {
		return SweepResult{}, err
	}
	waiting, err := c.erased(ctx, id, row.Erasers)
	if err != nil || waiting != "" {
		return SweepResult{Waiting: waiting}, err
	}
	var res SweepResult
	if stop, perr := c.sweepPasses(ctx, c.pool, id, plan.appSteps, batch, opts.MaxBatches, &res); perr != nil || stop {
		return res, perr
	}
	// The ledger goes last, on the erase login: it says what the Organization did up to its deletion, so it outlives the rest.
	if stop, lerr := c.ledger.erase(ctx, c, id, plan.ledgerSteps, batch, opts.MaxBatches, &res); lerr != nil || stop {
		return res, lerr
	}
	// The participants were asked once, at the start of this call, and are not asked again before the step: every row they
	// added was there before the passes began, and the last pass removed nothing.
	if _, err = c.finishDeletion(ctx, id); err != nil {
		return res, err
	}
	res.Done = true
	return res, c.finished(ctx, id)
}

// sweepPlan is what the sweep deletes from: app, the tables the application login deletes from; ledger, the tables that only
// grow and are erased with the Organization, which only the erase login may delete from.
type sweepPlan struct {
	app, ledger           []Table
	appSteps, ledgerSteps []sweepStep
}

// sweptTables are the tables with rows of Organizations, from the catalogue, split by the login that deletes from them. A table
// with rows of Organizations that the application login may not delete from and that is not on the pinned list of the tables
// that only grow is ErrCannotSweep, and so is one on that list that is kept for good: the sweep could never empty either. The steps
// are ordered by the foreign keys of the catalogue, rows that refer before the rows they refer to (sweepOrder).
func (c *Cell) sweptTables(ctx context.Context) (sweepPlan, error) {
	all, err := c.Tables(ctx)
	if err != nil {
		return sweepPlan{}, err
	}
	growing := map[string]bool{}
	for _, t := range data.AppendOnly() {
		growing[t.Name] = t.Erased
	}
	plan, err := splitByLogin(all, growing)
	if err != nil {
		return sweepPlan{}, err
	}
	keys, err := c.foreignKeys(ctx)
	if err != nil {
		return sweepPlan{}, err
	}
	if err = refuseKeysAcrossTheWall(all, keys); err != nil {
		return sweepPlan{}, err
	}
	if plan.appSteps, err = sweepOrder(plan.app, keys); err != nil {
		return sweepPlan{}, err
	}
	if plan.ledgerSteps, err = sweepOrder(plan.ledger, keys); err != nil {
		return sweepPlan{}, err
	}
	if err = refuseKeysFromTheLedger(plan.app, keys, growing); err != nil {
		return sweepPlan{}, err
	}
	return plan, nil
}

// splitByLogin splits the tables with rows of Organizations into those the application empties and those of the ledger.
func splitByLogin(all []Table, growing map[string]bool) (sweepPlan, error) {
	var plan sweepPlan
	for _, tb := range all {
		name := tb.Schema + "." + tb.Name
		erased, pinned := growing[name]
		switch {
		case !tb.HasScope:
		case !tb.HasID:
			return sweepPlan{}, fmt.Errorf("%w: %s", ErrNoIDColumn, name)
		case pinned && erased:
			plan.ledger = append(plan.ledger, tb)
		case pinned || !tb.CanDelete:
			return sweepPlan{}, fmt.Errorf("%w: %s", ErrCannotSweep, name)
		default:
			plan.app = append(plan.app, tb)
		}
	}
	return plan, nil
}

// refuseKeysFromTheLedger refuses a key from the ledger to a table emptied before it: the ledger goes last, so a row of it may not
// hold a row of another table in place.
func refuseKeysFromTheLedger(app []Table, keys []foreignKey, growing map[string]bool) error {
	for _, k := range keys {
		_, child := growing[k.child]
		if !k.cascades && !k.deferred && child && slices.ContainsFunc(app, func(tb Table) bool { return tb.Schema+"."+tb.Name == k.parent }) {
			return fmt.Errorf("%w: %s of %s, which is emptied last, refers to %s", ErrCannotSweep, k.name, k.child, k.parent)
		}
	}
	return nil
}

// refuseKeysAcrossTheWall refuses a key by which emptying an Organization's rows could reach beyond them: one from a table with
// no Organization into one that has it, and one between two tables of Organizations that does not pair their Organization columns.
// The migration check refuses both when a schema is written; this refuses them again before anything is destroyed. A key from a
// table of Organizations into one without (the Organizations themselves, a catalog) holds nothing of another's.
func refuseKeysAcrossTheWall(all []Table, keys []foreignKey) error {
	scoped := make(map[string]bool, len(all))
	for _, tb := range all {
		scoped[tb.Schema+"."+tb.Name] = tb.HasScope
	}
	for _, k := range keys {
		if scoped[k.parent] && (!scoped[k.child] || !k.paired) {
			return fmt.Errorf("%w: %s of %s reaches %s across the wall: it must pair org_id with org_id", ErrCannotSweep, k.name, k.child, k.parent)
		}
	}
	return nil
}

// sweepPasses goes over the steps in their order, on the pool given, until a whole pass removes nothing, so rows another sweeper was
// deleting at the same moment cannot be missed. stop is true when the call has used its batches.
func (c *Cell) sweepPasses(ctx context.Context, pool *data.Pool, id uuid.UUID, steps []sweepStep, batch int32, maxBatches int, res *SweepResult) (stop bool, err error) {
	for {
		before := res.Removed
		for _, step := range steps {
			if stop, err = c.sweepStep(ctx, pool, id, step, batch, maxBatches, res); err != nil || stop {
				return stop, err
			}
		}
		if res.Removed == before {
			return false, nil
		}
	}
}

// sweepStep empties the tables of one step, on the pool given: one batch after another until one comes back short, or all of a whole
// step's rows in one transaction. A single table that refers to itself first loses, a batch at a time, the rows nobody refers to
// (an Organization may have too many for one transaction); the one statement then takes what is left. stop is true when the call
// has used its batches.
func (c *Cell) sweepStep(ctx context.Context, pool *data.Pool, id uuid.UUID, step sweepStep, batch int32, maxBatches int, res *SweepResult) (stop bool, err error) {
	// Only the application login's tables refer to themselves, and only it may run the statement.
	if step.selfReferring && pool == c.pool {
		stop, err = c.sweepBatches(ctx, pool, id, maxBatches, res, int64(batch), func(ctx context.Context, q *tenancydb.Queries) (int64, error) {
			return q.SweepBatch(ctx, tenancydb.SweepBatchParams{SchemaName: step.tables[0].Schema, TableName: step.tables[0].Name, BatchSize: batch})
		})
		// Until the migration that teaches the batch which rows to take has run, after a rollout, a batch may take a row that
		// another refers to. Nothing of it is removed, and the one statement below takes them all.
		if kind, _, ok := data.Violation(err); ok && kind == data.ForeignKeyViolation {
			err = nil
		}
		if err != nil || stop {
			return stop, err
		}
	}
	short := int64(batch)
	if step.whole {
		batch, short = math.MaxInt32, math.MaxInt64
	}
	return c.sweepBatches(ctx, pool, id, maxBatches, res, short, func(ctx context.Context, q *tenancydb.Queries) (removed int64, err error) {
		for _, tb := range step.tables {
			n, serr := q.SweepBatch(ctx, tenancydb.SweepBatchParams{SchemaName: tb.Schema, TableName: tb.Name, BatchSize: batch})
			if serr != nil {
				return 0, fmt.Errorf("sweeping %s.%s: %w", tb.Schema, tb.Name, serr)
			}
			removed += n
		}
		return removed, nil
	})
}

// sweepBatches runs batch, each in a transaction of its own, until one removes fewer than short rows. stop is true when the call
// has used its batches.
func (c *Cell) sweepBatches(ctx context.Context, pool *data.Pool, id uuid.UUID, maxBatches int, res *SweepResult, short int64,
	batch func(context.Context, *tenancydb.Queries) (int64, error)) (stop bool, err error) {
	for {
		if maxBatches > 0 && res.Batches >= maxBatches {
			return true, nil
		}
		var removed int64
		err = c.inOrgOn(ctx, pool, id, Options{}, modeSweep, func(ctx context.Context, tx Tx) (err error) {
			removed, err = batch(ctx, tenancydb.New(tx))
			return err
		})
		if err != nil {
			return false, err
		}
		res.Removed += removed
		if removed > 0 {
			res.Batches++
		}
		if removed < short {
			return false, nil
		}
	}
}
