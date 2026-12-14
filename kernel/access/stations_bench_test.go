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
// work when every Station is busy and the queue is long. It reports claims/s, each claim taking one item.
func BenchmarkThreeThousandStationsClaimAtOnce(b *testing.B) {
	const claimers, items = 3000, 30000
	w := newWorld(b)
	a := w.server()
	scope := a.org("bench")
	pool, ids := benchStations(b, a, scope, claimers)
	for range b.N {
		benchEnqueue(b, a, scope, pool, items)
		start := time.Now()
		claimed, twice := drain(b, a, scope, ids, 1)
		elapsed := time.Since(start)
		if twice != 0 || len(claimed) != items {
			b.Fatalf("%d claims of %d items, %d twice", len(claimed), items, twice)
		}
		b.ReportMetric(float64(len(claimed))/elapsed.Seconds(), "claims/s")
		w.clk.Advance(a.queue.Limits().Retention + time.Hour)
		benchSweep(b, a, scope)
	}
}

// benchStations makes a pool and n joined Stations of it.
func benchStations(b *testing.B, a *server, scope tenancy.Scope, n int) (uuid.UUID, []uuid.UUID) {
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
func benchEnqueue(b *testing.B, a *server, scope tenancy.Scope, pool uuid.UUID, n int) {
	b.Helper()
	for done := 0; done < n; done += 1000 {
		err := wall.InOrg(asMemberOf(b), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			for range min(1000, n-done) {
				if _, err := a.queue.Enqueue(ctx, tx, scope, stations.Item{Pool: pool, Kind: "bench.step", Subject: uuid.New()}); err != nil {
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
