package work_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// BenchmarkTheEndCheck measures the full end check, the two statements a unit pays when it wrote and recorded no entry, on the
// kernel's catalogue and the example module's. Each iteration is one unit that changes a row of bookkeeping; only End.Check is
// timed, and its 50th and 99th percentiles are reported.
func BenchmarkTheEndCheck(b *testing.B) {
	w := newWorld(b)
	ctx := actortest.Job(b.Context(), "example.tidy", uuid.New())
	var took []time.Duration
	b.ResetTimer()
	for b.Loop() {
		err := w.rec.InOrg(ctx, w.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			uctx, u, end, err := work.Begin(ctx, work.Start{Scope: w.a, Tx: tx, Module: example.Name, Recorder: w.rec, Checker: w.checker, Clock: clock.NewFake(time.Now())})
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
			took = append(took, time.Since(start))
			return err
		})
		if err != nil {
			b.Fatal(err)
		}
	}
	slices.Sort(took)
	if len(took) > 0 {
		b.ReportMetric(float64(took[len(took)/2].Microseconds()), "p50-us")
		b.ReportMetric(float64(took[len(took)*99/100].Microseconds()), "p99-us")
	}
	b.ReportMetric(float64(len(w.checker.Tables())), "checked-tables")
}
