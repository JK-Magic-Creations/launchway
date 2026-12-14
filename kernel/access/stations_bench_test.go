package access_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// BenchmarkThreeThousandStationsClaimAtOnce measures the claims a cell serves each second with 3,000 Stations of one pool claiming
// at once through one server's pool of connections, each claim and the finish of what it took in one transaction: the shape of the
// work when every Station is busy and the queue is long. It reports claims/s, each claim taking one item. The pool has 32
// connections, a server's share of a shared database, and a claim waits for one as a request does.
func BenchmarkThreeThousandStationsClaimAtOnce(b *testing.B) {
	const claimers, items = 3000, 30000
	w := newWorldWith(b, wall.Pool{MaxConns: 32, AcquireTimeout: 10 * time.Minute})
	a := w.server()
	scope := a.org("bench")
	pool, ids := benchStations(b, a, scope, claimers)
	for range b.N {
		benchEnqueue(b, a, scope, pool, items)
		b.ReportMetric(benchDrain(b, a, scope, ids, false), "claims/s")
		// The items are leased now; once their leases end they are claimed again and finished, which the sweep then removes.
		w.clk.Advance(a.queue.Limits().Lease + time.Second)
		b.ReportMetric(benchDrain(b, a, scope, ids, true), "claims+finishes/s")
		w.clk.Advance(a.queue.Limits().Retention + time.Hour)
		benchSweep(b, a, scope)
	}
}

// benchDrain has the Stations claim every item, one to a transaction, and returns the claims a second.
func benchDrain(b *testing.B, a *server, scope tenancy.Scope, ids []uuid.UUID, finish bool) float64 {
	b.Helper()
	start := time.Now()
	claimed, twice := drainWith(b, a, scope, ids, 1, finish)
	elapsed := time.Since(start)
	if twice != 0 || len(claimed) == 0 {
		b.Fatalf("%d claims, %d twice", len(claimed), twice)
	}
	return float64(len(claimed)) / elapsed.Seconds()
}

// benchStations makes a pool and n joined Stations of it.
func benchStations(b testing.TB, a *server, scope tenancy.Scope, n int) (uuid.UUID, []uuid.UUID) {
	b.Helper()
	const perCode = 1000
	var pool uuid.UUID
	var codes []string
	err := wall.InOrg(asMemberOf(b), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		p, err := a.svc.CreatePool(ctx, tx, scope, "builders")
		if err != nil {
			return err
		}
		pool = p.ID
		for range (n + perCode - 1) / perCode {
			c, cerr := a.svc.IssueJoinCode(ctx, tx, scope, pool, nil, perCode, 0)
			if cerr != nil {
				return cerr
			}
			codes = append(codes, c.Code)
		}
		return nil
	})
	if err != nil {
		b.Fatal(err)
	}
	ids := make([]uuid.UUID, 0, n)
	for i := range n {
		st := newStationKey(b)
		if err = a.join(b, st, codes[i/perCode]); err != nil {
			b.Fatal(err)
		}
		ids = append(ids, st.joined.Station)
	}
	return pool, ids
}

// benchEnqueue queues n items for the pool, a thousand to a transaction.
func benchEnqueue(b testing.TB, a *server, scope tenancy.Scope, pool uuid.UUID, n int) {
	b.Helper()
	for done := 0; done < n; done += 1000 {
		err := wall.InOrg(asMemberOf(b), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			for range min(1000, n-done) {
				if _, err := a.queue.Enqueue(ctx, tx, scope, stations.Item{Pool: pool, Kind: "bench.step", Subject: uuid.New()}, unwoken); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil {
			b.Fatal(err)
		}
	}
}

// benchSweep removes every finished item, so the benchmark leaves no rows of its work behind.
func benchSweep(b *testing.B, a *server, scope tenancy.Scope) {
	b.Helper()
	for {
		var n int64
		err := wall.InOrg(asMemberOf(b), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			var serr error
			n, serr = a.queue.Sweep(ctx, tx, scope)
			return serr
		})
		if err != nil {
			b.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
}
