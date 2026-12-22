package core

import (
	"context"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"
)

// ledgerEraser removes the ledger of an Organization being deleted: the tables that only grow and that data.AppendOnly marks
// erased. It is the one seam that says which database login does that and how it is configured; the sweep only calls erase,
// last, after every other table is empty. The login is the erase login (Config.ErasePool, a pool made by data.OpenErase), the
// only one the setup lets delete from those tables. Row-level security holds it to the bound Organization, and a guard in the
// database (kernel.ledger_erasable) refuses its delete unless the Organization is being deleted.
type ledgerEraser struct {
	// pool connects as the login that may delete the ledger; nil when the cell was given none.
	pool *data.Pool
}

// newLedgerEraser checks the configuration of the erasure: a pool given for it must connect as the erase login.
func newLedgerEraser(cfg Config) (ledgerEraser, error) {
	if cfg.ErasePool != nil && !cfg.ErasePool.Erase() {
		return ledgerEraser{}, fmt.Errorf("%w: the erase pool does not connect as the erase login", ErrNoErasePool)
	}
	return ledgerEraser{pool: cfg.ErasePool}, nil
}

// erase deletes the Organization's rows from the ledger's tables, in batches, until a pass removes nothing. With no pool it
// deletes nothing and asks whether there is anything to delete: when there is, it returns ErrNoErasePool, so the deletion is
// not finished with ledger rows left behind. stop is true when the call has used its batches.
func (e ledgerEraser) erase(ctx context.Context, c *Cell, id uuid.UUID, steps []sweepStep, batch int32, maxBatches int, res *SweepResult) (stop bool, err error) {
	if e.pool == nil {
		var holds bool
		err = c.inOrgOn(ctx, c.pool, id, Options{ReadOnly: true}, modeSweep, func(ctx context.Context, tx Tx) (err error) {
			holds, err = tenancydb.New(tx).LedgerHoldsRows(ctx, id)
			return err
		})
		if err == nil && holds {
			err = ErrNoErasePool
		}
		return false, err
	}
	return c.sweepPasses(ctx, e.pool, id, steps, batch, maxBatches, res)
}
