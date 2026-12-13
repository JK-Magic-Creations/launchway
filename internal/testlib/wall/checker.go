package wall

import (
	"context"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// Checker reads the catalogue of the cell's database and makes the end check of units, with the kernel's bookkeeping and the
// tables given (as a module's manifest declares them).
func Checker(t testing.TB, cell *admin.Cell, kept ...work.Bookkeeping) *work.Checker {
	t.Helper()
	c, err := NewChecker(t.Context(), cell, append(work.KernelBookkeeping(), kept...))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// NewChecker is work.NewChecker on the cell's catalogue, with exactly the bookkeeping given, for a test of what it refuses.
func NewChecker(ctx context.Context, cell *admin.Cell, kept []work.Bookkeeping) (*work.Checker, error) {
	var c *work.Checker
	err := Housekeep(cell)(ctx, func(ctx context.Context, tx tenancy.Tx) (err error) {
		c, err = work.NewChecker(ctx, tx, kept)
		return err
	})
	return c, err
}

// Housekeep is the housekeeping door of the cell, in the form the ledger's recorder takes (records.New), for a test that makes
// its own recorder.
func Housekeep(cell *admin.Cell) func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
	return func(ctx context.Context, fn func(context.Context, tenancy.Tx) error) error {
		return admin.Housekeep(ctx, cell, fn)
	}
}
