// Package worktest stands in for the kernel paths that make units of work (the API door, the stream door, the jobs server), so a
// module's own tests can hand its code a unit the way the kernel does: inside a transaction bound to an Organization, ended when
// the code returns, and checked before the commit. It is test code: no product imports it.
package worktest

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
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

// Start is the time the fake clock of a unit stands at when the test gives none.
func startTime() time.Time { return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC) }

// Units makes units of work for one module, as the kernel would.
type Units struct {
	// Module is the module the units are for.
	Module string
	// Recorder writes the entries; a *recordtest.MemoryRecorder keeps them until the transaction ends. Checker is the end check.
	Recorder entry.Recorder
	Checker  *work.Checker
	// Clock is the kernel's clock; nil is a fake one that stands at a fixed time.
	Clock clock.Clock
}

// Do runs fn with a unit of work for the Organization of scope, in a transaction of its own (read-only when asked), in the name
// of a person (actortest sets one in ctx; none is the system). The unit ends when fn returns; the transaction is then checked as
// the kernel checks it (work.End.Check), and commits only when fn and the check both pass.
func (w Units) Do(ctx context.Context, scope tenancy.Scope, readOnly bool, fn func(ctx context.Context, u *work.Unit) error) error {
	clk := w.Clock
	if clk == nil {
		clk = clock.NewFake(startTime())
	}
	in := tenancy.InOrg
	if m, ok := w.Recorder.(*recordtest.MemoryRecorder); ok {
		in = m.InOrg
	}
	if _, ok := entry.ActorFrom(ctx); !ok {
		ctx = actortest.Job(ctx, w.Module+".test", uuid.New()) // no one asked: the system acts, as for a job
	}
	return in(ctx, scope, w.Checker.Unit(tenancy.Options{ReadOnly: readOnly}), func(ctx context.Context, tx tenancy.Tx) error {
		uctx, u, end, err := work.Begin(ctx, work.Start{
			Scope: scope, Tx: tx, Module: w.Module, ReadOnly: readOnly, Recorder: w.Recorder, Checker: w.Checker, Clock: clk,
		})
		if err != nil {
			return err
		}
		ferr := fn(uctx, u)
		end.Close()
		if ferr != nil {
			return ferr
		}
		_, err = end.Check(ctx)
		return err
	})
}
