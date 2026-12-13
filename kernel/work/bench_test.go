package work_test

import (
	"context"
	"slices"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// benchClients is how many units run at once in BenchmarkTheEndCheck.
const benchClients = 32

// BenchmarkTheEndCheck measures the end check of a unit that wrote a row of bookkeeping and recorded no entry, the case that
// reads the mark of the transaction's writes: 32 units at once, each in its own transaction on its own connection. Only
// End.Check is timed; its 50th and 99th percentiles over every unit are reported, in microseconds.
func BenchmarkTheEndCheck(b *testing.B) {
	cell, _ := wall.NewCellWith(b, wall.Pool{MaxConns: benchClients}, wall.SourceOf(example.Name, example.Migrations()))
	org := wall.NewOrganization(b, cell, "acme")
	rec := recordtest.Memory()
	if err := rec.Registry().Declare(example.Name, example.Kinds()...); err != nil {
		b.Fatal(err)
	}
	checker := worktest.Checker(b, cell, reads)
	ctx := actortest.Job(b.Context(), "example.tidy", uuid.New())
	var (
		mu   sync.Mutex
		took []time.Duration
	)
	var next atomic.Int64
	client := func(context.Context) error {
		var mine []time.Duration
		defer func() {
			mu.Lock()
			took = append(took, mine...)
			mu.Unlock()
		}()
		for next.Add(1) <= int64(b.N) {
			err := rec.InOrg(ctx, org, checker.Unit(tenancy.Options{}), func(ctx context.Context, tx tenancy.Tx) error {
				uctx, u, end, err := work.Begin(ctx, work.Start{Scope: org, Tx: tx, Module: example.Name, Recorder: rec, Checker: checker, Clock: clock.NewFake(time.Now())})
				if err != nil {
					return err
				}
				err = notesdb.New(u.Tx()).CountRead(uctx, notesdb.CountReadParams{OrgID: u.Organization(), ID: uuid.New()})
				end.Close()
				if err != nil {
					return err
				}
				start := time.Now()
				_, err = end.Check(ctx)
				mine = append(mine, time.Since(start))
				return err
			})
			if err != nil {
				return err
			}
		}
		return nil
	}
	b.ResetTimer()
	tasks := make([]*spawn.Task, benchClients)
	for i := range tasks {
		tasks[i] = spawn.Go(ctx, "unit", client)
	}
	for _, task := range tasks {
		if err := task.Wait(ctx); err != nil {
			b.Fatal(err)
		}
	}
	b.StopTimer()
	slices.Sort(took)
	if len(took) > 0 {
		b.ReportMetric(float64(took[len(took)/2].Nanoseconds())/1e3, "p50-us")
		b.ReportMetric(float64(took[len(took)*99/100].Nanoseconds())/1e3, "p99-us")
	}
}
