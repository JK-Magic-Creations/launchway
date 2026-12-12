package core

import (
	"context"
	"fmt"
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
	// MaxBatches, when above zero, ends the call after that many batches even if the Organization is not empty, so the job
	// that calls it can give the worker back and come again. Zero runs until the Organization is gone.
	MaxBatches int
}

// SweepResult is what one call of Sweep did.
type SweepResult struct {
	// Removed is how many rows the call deleted.
	Removed int64
	// Batches is how many transactions it ran to delete them.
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
// Before it deletes a row it asks every participant of the cell, in order, to erase what it keeps of the Organization (see
// Participant), on every call: while one has more to do the call ends there, having deleted nothing, and says who it waits
// for (SweepResult.Waiting). The rows are what a participant reads to know what it keeps, so they are the last to go.
//
// It finds the tables from the catalogue: every table with the org_id column, so a module's table is swept the day its
// migration runs, with nothing to register. For each table it deletes batches of rows by (org_id, id), each in its own
// transaction bound to the Organization (the one case where the door serves an Organization that is being deleted), until a
// batch comes back short. It then goes over every table once more and goes on until a whole pass removes nothing, so rows
// another sweeper was deleting at the same moment cannot be missed. Only then does the Organization's own row move to deleted:
// it is the last thing to change.
//
// Errors: ErrNotFound, ErrNotHere, ErrInvalidState (the Organization is not being deleted), ErrNoIDColumn, and what a
// participant failed with.
func (c *Cell) Sweep(ctx context.Context, id uuid.UUID, opts SweepOptions) (SweepResult, error) {
	batch := opts.BatchSize
	if batch <= 0 {
		batch = int32(data.BulkChunk)
	}
	org, err := c.GetByID(ctx, id)
	if err != nil {
		return SweepResult{}, err
	}
	switch org.state {
	case Deleted:
		return SweepResult{Done: true}, nil
	case Deleting:
	default:
		return SweepResult{}, fmt.Errorf("%w: the Organization is %s: begin its deletion first", ErrInvalidState, org.state)
	}
	waiting, err := c.erased(ctx, id)
	if err != nil || waiting != "" {
		return SweepResult{Waiting: waiting}, err
	}
	tables, err := c.sweptTables(ctx)
	if err != nil {
		return SweepResult{}, err
	}
	var res SweepResult
	for {
		before := res.Removed
		for _, tb := range tables {
			stop, serr := c.sweepTable(ctx, id, tb, batch, opts.MaxBatches, &res)
			if serr != nil || stop {
				return res, serr
			}
		}
		if res.Removed == before {
			break
		}
	}
	if _, err = c.finishDeletion(ctx, id); err != nil {
		return res, err
	}
	res.Done = true
	return res, nil
}

// firstSwept names the tables the sweep empties before any other: the wrapped keys of the Organization. Once they are gone nothing
// the Organization sealed can be read by anyone, so a sweep that stops half way leaves nothing readable behind.
const firstSwept = "kernel.org_keys"

// sweptTables are the tables with rows of Organizations, from the catalogue, the wrapped keys first.
func (c *Cell) sweptTables(ctx context.Context) ([]Table, error) {
	all, err := c.Tables(ctx)
	if err != nil {
		return nil, err
	}
	var out []Table
	for _, tb := range all {
		switch {
		case !tb.HasScope:
		case !tb.HasID:
			return nil, fmt.Errorf("%w: %s.%s", ErrNoIDColumn, tb.Schema, tb.Name)
		default:
			out = append(out, tb)
		}
	}
	slices.SortStableFunc(out, func(a, b Table) int {
		return keyFirst(a) - keyFirst(b)
	})
	return out, nil
}

func keyFirst(t Table) int {
	if t.Schema+"."+t.Name == firstSwept {
		return 0
	}
	return 1
}

// sweepTable deletes batches from one table until one comes back short or the call has used its batches. stop is true when
// the call has used them.
func (c *Cell) sweepTable(ctx context.Context, id uuid.UUID, tb Table, batch int32, maxBatches int, res *SweepResult) (stop bool, err error) {
	for {
		if maxBatches > 0 && res.Batches >= maxBatches {
			return true, nil
		}
		var removed int64
		err = c.inOrg(ctx, id, Options{}, modeSweep, func(ctx context.Context, tx Tx) (err error) {
			removed, err = tenancydb.New(tx).SweepBatch(ctx, tenancydb.SweepBatchParams{SchemaName: tb.Schema, TableName: tb.Name, BatchSize: batch})
			return err
		})
		if err != nil {
			return false, err
		}
		res.Removed += removed
		res.Batches++
		if removed < int64(batch) {
			return false, nil
		}
	}
}
