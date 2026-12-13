package records_test

import (
	"context"
	"embed"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/ledgerfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// noMonths is a source of migrations that detaches every month of the ledger of the Organizations (see the file).
//
//go:embed testdata/nomonths/*.sql
var noMonths embed.FS

// An insert into a month that has no partition is a fault of the installation: Record says ErrNoPartition, and nothing about it
// reads as a value the caller got wrong, so an API answers it as the server's fault and not as bad input.
func TestAMonthWithNoPartitionIsTheServersFaultNotBadInput(t *testing.T) {
	cell := wall.NewCell(t, wall.SourceOf("nomonths", module.Migrations{FS: noMonths, Dir: "testdata/nomonths"}))
	scope := wall.NewOrganization(t, cell, "no-months")
	reg := entry.NewRegistry()
	declare(t, reg)
	// The recorder was made while the months ran ahead (on a healthy database); they ran out after.
	healthy := wall.NewOrganization(t, wall.NewCell(t), "months-ahead")
	rec, err := records.New(t.Context(), reg, catalogIn(healthy), entry.WithClock(clock.NewFake(fakeStart)))
	if err != nil {
		t.Fatal(err)
	}
	err = tenancy.InOrg(actorCtx(t.Context()), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return rec.Record(ctx, tx, scope, tombstone(nil))
	})
	if !errors.Is(err, records.ErrNoPartition) {
		t.Errorf("an insert with no month to go into: %v", err)
	}
	if tenancy.IsRefusedValue(err) || tenancy.IsWallViolation(err) || errors.Is(err, records.ErrNotRecorded) {
		t.Errorf("a missing month reads as a refused value, the wall or another refusal: %v", err)
	}
}

// The binding to the Organization is checked by the insert itself (the wall's check of the new row), not by a read before it: a
// refused entry leaves the transaction failed, which a read before the insert would not.
func TestTheOrganizationIsCheckedByTheInsertItself(t *testing.T) {
	w := newWorld(t)
	var recordErr, after error
	err := tenancy.InOrg(actorCtx(t.Context()), w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		recordErr = w.rec.Record(ctx, tx, w.b, tombstone(nil))
		_, after = records.List(ctx, tx, w.a, searchable(records.Query{}))
		return nil
	})
	if !errors.Is(recordErr, entry.ErrWrongOrganization) {
		t.Errorf("another Organization's scope: %v", recordErr)
	}
	if tenancy.IsWallViolation(recordErr) || tenancy.IsRefusedValue(recordErr) {
		t.Errorf("the refusal is told as the database's: %v", recordErr)
	}
	if after == nil || err == nil {
		t.Errorf("the transaction went on after the insert was refused: the read gave %v, the commit %v", after, err)
	}
}

// BenchmarkRecord is the cost of one entry in a transaction of its own: the transaction, its binding, and the one INSERT.
func BenchmarkRecord(b *testing.B) {
	cell := wall.NewCell(b)
	scope := wall.NewOrganization(b, cell, "bench")
	reg := entry.NewRegistry()
	declare(b, reg)
	rec, err := records.New(b.Context(), reg, catalogIn(scope), entry.WithClock(clock.NewFake(fakeStart)))
	if err != nil {
		b.Fatal(err)
	}
	ctx := actorCtx(b.Context())
	for b.Loop() {
		err = tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			return rec.Record(ctx, tx, scope, tombstone(nil))
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkRecordInOneTransaction is the cost of one entry written beside many others in one transaction: the INSERT and the
// upkeep of the ledger's indexes, without the commit, which BenchmarkRecord counts once per entry.
func BenchmarkRecordInOneTransaction(b *testing.B) {
	cell := wall.NewCell(b)
	scope := wall.NewOrganization(b, cell, "bench")
	reg := entry.NewRegistry()
	declare(b, reg)
	rec, err := records.New(b.Context(), reg, catalogIn(scope), entry.WithClock(clock.NewFake(fakeStart)))
	if err != nil {
		b.Fatal(err)
	}
	err = tenancy.InOrg(actorCtx(b.Context()), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		for b.Loop() {
			if rerr := rec.Record(ctx, tx, scope, tombstone(nil)); rerr != nil {
				return rerr
			}
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
}

// BenchmarkLedgerBulkInsert is the cost of the ledger's indexes on the rawest write: 10,000 entries of one Organization by one
// INSERT ... SELECT (each with a new actor, thing and request), with every index of the ledger, and again without the index of the
// search by request, so the share of that index can be read off the two. The ledger is never written this way (Record writes
// one row per statement, beside the work it records); it is the upper bound of what an index costs a write.
func BenchmarkLedgerBulkInsert(b *testing.B) {
	for _, c := range []struct {
		name string
		drop string
	}{{"every index", ""}, {"without the index of requests", "kernel." + records.RequestIndex}} {
		b.Run(c.name, func(b *testing.B) {
			cell, url := wall.NewCellAt(b)
			org := wall.NewOrganization(b, cell, "bench").Organization().ID()
			if c.drop != "" {
				testlib.DropIndex(b, url, c.drop)
			}
			const rows = 10_000
			start := month(2027, 3)
			n := 0
			for b.Loop() {
				ledgerfix.WriteBulk(b, url, org, ledgerfix.Bulk{Count: rows, Start: start.Add(time.Duration(n) * time.Second), Step: time.Millisecond})
				n++
			}
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(n*rows), "ns/entry")
		})
	}
}
