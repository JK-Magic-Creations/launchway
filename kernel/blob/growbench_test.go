package blob_test

import (
	"bytes"
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// The appends a cell takes with thousands of objects growing at once. The figure is printed, not asserted against a fixed number
// (it depends on the machine); what is asserted is the cost of each append in transactions, which does not.
const (
	benchObjects = 3500    // objects growing at once
	benchWriters = 64      // requests appending at once
	benchPart    = 4 << 10 // a flush of a few seconds of a busy log
)

// BenchmarkAppendsWithThousandsOfObjectsGrowing appends to 3,500 growing objects at once, spread over one Organization or over many,
// and reports the appends a second the cell took and the transactions each append cost. At a flush of DefaultFlushInterval, 3,500
// writers need 700 appends a second.
func BenchmarkAppendsWithThousandsOfObjectsGrowing(b *testing.B) {
	for _, orgs := range []int{1, 35} {
		b.Run(fmt.Sprintf("organizations=%d", orgs), func(b *testing.B) {
			w := buildWorld(b, worldOptions{PoolSize: wall.Pool{MaxConns: benchWriters}})
			scopes := make([]tenancy.Scope, orgs)
			for i := range scopes {
				scopes[i] = w.NewOrg(fmt.Sprintf("bench-grow-%d", i))
				w.PlaceAll(scopes[i], FSStore)
				setLimit(b, w, scopes[i], 1<<50)
			}
			growers := benchStart(b, w, scopes)
			goal := max(int64(b.N), 4*benchObjects)
			var done atomic.Int64
			part := content(benchPart)
			txs := w.Svc.Transactions()
			b.ResetTimer()
			start := time.Now()
			sum := store.SHA256Hex(part)
			// Each writer appends to its own objects in turn (object j is writer j%benchWriters's), as one writer holds each lease.
			benchRun(b, w, benchWriters, func(ctx context.Context, k int) error {
				for i := k; ; i += benchWriters {
					if i >= len(growers) {
						i = k
					}
					if done.Add(1) > goal {
						return nil
					}
					gr := growers[i]
					got, err := w.Svc.Append(ctx, gr.scope, gr.g.ID, gr.lease.Token, gr.size, bytes.NewReader(part), benchPart, sum)
					if err != nil {
						return err
					}
					gr.size = got.Received
				}
			})
			took := time.Since(start)
			b.StopTimer()
			b.ReportMetric(float64(goal)/took.Seconds(), "appends/s")
			b.ReportMetric(float64(w.Svc.Transactions()-txs)/float64(goal), "tx/append")
			if per := float64(w.Svc.Transactions()-txs) / float64(goal); per > 1.01 {
				b.Errorf("an append cost %.3f transactions, want one (and a few for the steps of room)", per)
			}
		})
	}
}

// benchStart starts the growing objects, spread over the Organizations: the Organizations in parallel, the objects of one in turn
// (a start takes room from the quota, and an Organization's quota is a few rows that starts at once would wait on).
func benchStart(b *testing.B, w *testWorld, scopes []tenancy.Scope) []*benchGrower {
	b.Helper()
	growers := make([]*benchGrower, benchObjects)
	n := min(benchWriters, len(scopes))
	benchRun(b, w, n, func(ctx context.Context, k int) error {
		for i := k; i < benchObjects; i += n {
			scope := scopes[i%len(scopes)]
			g, lease, err := w.Svc.CreateGrowing(ctx, scope, blob.GrowParams{Kind: blob.KindLog, Holder: newHolder()})
			if err != nil {
				return err
			}
			growers[i] = &benchGrower{scope: scope, g: g, lease: lease}
		}
		return nil
	})
	return growers
}

// benchGrower is a growing object of the benchmark and how much it holds.
type benchGrower struct {
	scope tenancy.Scope
	g     blob.Growing
	lease blob.Lease
	size  int64
}

// benchRun runs fn in n goroutines and waits for them.
func benchRun(b *testing.B, w *testWorld, n int, fn func(ctx context.Context, k int) error) {
	b.Helper()
	ctx := w.Ctx()
	tasks := make([]*spawn.Task, n)
	for k := range tasks {
		tasks[k] = spawn.Go(ctx, "bench writer", func(ctx context.Context) error { return fn(ctx, k) })
	}
	for _, task := range tasks {
		if err := task.Wait(ctx); err != nil {
			b.Fatal(err)
		}
	}
}
