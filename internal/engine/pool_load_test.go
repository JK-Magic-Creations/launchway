package engine

import (
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/metrics"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The autoscaler's inputs: steps waiting by pool, Stations online and Stations holding a step.
func TestPoolLoads(t *testing.T) {
	clk := newClock()
	e, err := Open(Options{Database: testdb.New(t), LeaseTTL: ttl, Now: clk.Now, RunnerPools: testPools})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	load := func(pool string) PoolLoad {
		t.Helper()
		all, err := e.PoolLoads()
		if err != nil {
			t.Fatal(err)
		}
		for _, l := range all {
			if l.Pool == pool {
				return l
			}
		}
		return PoolLoad{Pool: pool}
	}
	web := enrol(t, e, "web")
	if got := load("web"); got.Queued != 0 || got.Busy != 0 {
		t.Fatalf("an empty installation: %+v", got)
	}
	id := createIn(t, e, "web-shop", strings.Replace(imagePipeline, "pipeline: shop", "pipeline: web-shop", 1), Trigger{Event: "push", Branch: "main", Ref: "refs/heads/main"})
	if got := load("web"); got.Queued < 1 || got.Busy != 0 {
		t.Fatalf("a step waits for the web pool: %+v", got)
	}
	// A step is counted for the one pool that serves it, not for every pool that could.
	for _, other := range []string{"default", "nightly", "locked"} {
		if load(other).Queued != 0 {
			t.Fatalf("the step of a web Flight is counted for %s", other)
		}
	}
	if metrics.QueueDepth.Value("web") != 0 {
		t.Fatal("a metric nobody collected yet already has a value")
	}
	e.collectMetrics()
	if want := float64(load("web").Queued); metrics.QueueDepth.Value("web") != want {
		t.Fatalf("launchway_queue_depth{pool=web} = %v, the autoscaler counts %v", metrics.QueueDepth.Value("web"), want)
	}
	// A retry that is not due does not call for a Station.
	if _, err := e.db.Exec(`UPDATE steps SET not_before = ? WHERE run_id = ? AND status = 'queued'`, e.now().Add(time.Hour).UnixMilli(), id); err != nil {
		t.Fatal(err)
	}
	if got := load("web").Queued; got != 0 {
		t.Fatalf("%d steps counted that are not due for an hour", got)
	}
	if _, err := e.db.Exec(`UPDATE steps SET not_before = 0 WHERE run_id = ?`, id); err != nil {
		t.Fatal(err)
	}
	info := web.info(t, e)
	info.Features = FeatureArtifacts + " " + FeatureImages
	if j := leaseAs(t, e, info); j == nil {
		t.Fatal("the web Station took nothing")
	}
	got := load("web")
	if got.Queued != 0 {
		t.Fatalf("the steps of a Sortie a live Station holds call for no new Station: %+v", got)
	}
	if got.Busy != 1 || got.Leases < 1 || got.Online < 1 {
		t.Fatalf("one web Station is busy: %+v", got)
	}
	if load("default").Busy != 0 {
		t.Fatal("another pool's Stations are not busy")
	}
}
