package engine

import (
	"strings"
	"testing"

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
	createIn(t, e, "web-shop", strings.Replace(imagePipeline, "pipeline: shop", "pipeline: web-shop", 1), Trigger{Event: "push", Branch: "main", Ref: "refs/heads/main"})
	if got := load("web"); got.Queued < 1 || got.Busy != 0 {
		t.Fatalf("a step waits for the web pool: %+v", got)
	}
	info := web.info(t, e)
	info.Features = FeatureArtifacts + " " + FeatureImages
	if j := leaseAs(t, e, info); j == nil {
		t.Fatal("the web Station took nothing")
	}
	got := load("web")
	if got.Busy != 1 || got.Online < 1 {
		t.Fatalf("one web Station is busy: %+v", got)
	}
	if load("default").Busy != 0 {
		t.Fatal("another pool's Stations are not busy")
	}
}
