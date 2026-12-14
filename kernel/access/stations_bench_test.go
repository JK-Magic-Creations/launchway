package access_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// BenchmarkThreeThousandStationsClaimAtOnce measures the claims a cell serves each second with 3,000 Stations of one pool claiming
// at once, through the server's pool of connections, each claim and its finish in one transaction: the shape of the work when
// every Station is busy and the queue is long. It reports claims/s (each claim takes one item and finishes it).
func BenchmarkThreeThousandStationsClaimAtOnce(b *testing.B) {
	const claimers, items = 3000, 30000
	w := newWorld(b)
	a := w.server()
	scope := a.org("bench")
	var pool uuid.UUID
	var codes []string
	err := wall.InOrg(asMemberOf(b), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		p, err := a.svc.CreatePool(ctx, tx, scope, "builders")
		if err != nil {
			return err
		}
		pool = p.ID
		for range claimers / 1000 {
			c, cerr := a.svc.IssueJoinCode(ctx, tx, scope, pool, nil, 1000, 0)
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
	ids := make([]uuid.UUID, 0, claimers)
	for i := range claimers {
		st := newStationKey(b)
		if err = a.join(b, st, codes[i/1000]); err != nil {
			b.Fatal(err)
		}
		ids = append(ids, st.joined.Station)
	}
	for range b.N {
		for done := 0; done < items; done += 1000 {
			err = wall.InOrg(asMemberOf(b), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
				for range 1000 {
					if _, qerr := a.queue.Enqueue(ctx, tx, scope, stations.Item{Pool: pool, Kind: "bench.step", Subject: uuid.New()}); qerr != nil {
						return qerr
					}
				}
				return nil
			})
			if err != nil {
				b.Fatal(err)
			}
		}
		var mu sync.Mutex
		claimed := 0
		var wg sync.WaitGroup
		start := time.Now()
		for _, st := range ids {
			wg.Add(1)
			go func() {
				defer wg.Done()
				for {
					var got []stations.Claim
					cerr := wall.InOrg(asMemberOf(b), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
						var err error
						if got, err = a.queue.Claim(ctx, tx, scope, st, 1); err != nil {
							return err
						}
						for _, c := range got {
							if _, err = a.queue.Finish(ctx, tx, scope, st, c.Item, c.Fence, stations.OutcomeSucceeded, "ok"); err != nil {
								return err
							}
						}
						return nil
					})
					if cerr != nil {
						b.Error(cerr)
						return
					}
					if len(got) == 0 {
						return
					}
					mu.Lock()
					claimed += len(got)
					mu.Unlock()
				}
			}()
		}
		wg.Wait()
		elapsed := time.Since(start)
		if claimed != items {
			b.Fatalf("%d claimed of %d", claimed, items)
		}
		b.ReportMetric(float64(claimed)/elapsed.Seconds(), "claims/s")
		// Clean up: the finished items go at once.
		w.clk.Advance(a.queue.Limits().Retention + time.Hour)
		for {
			var n int64
			err = wall.InOrg(asMemberOf(b), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
				var serr error
				n, serr = a.queue.Sweep(ctx, tx, scope)
				return serr
			})
			if err != nil {
				b.Fatal(err)
			}
			if n == 0 {
				break
			}
		}
	}
}
