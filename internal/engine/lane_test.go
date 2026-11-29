package engine

import (
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

func laneEngine(t *testing.T, releaseFirst bool) (*Engine, *clock) {
	t.Helper()
	clk := &clock{t: time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)}
	e, err := Open(Options{Database: testdb.New(t), LeaseTTL: ttl, Now: clk.Now,
		RunnerPools: []RunnerPool{{Name: DefaultPool, Kind: PoolBuild, ReleaseFirst: releaseFirst}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	return e, clk
}

const (
	laneBuild   = "pipeline: demo\nsteps:\n  build: {image: x, run: y}\n"
	laneRelease = "pipeline: demo\nsteps:\n  ok:\n    kind: approval\n    message: Ship it?\n  ship: {image: x, run: y, needs: ok}\n"
)

// In a pool that gives the lane precedence, a step that follows an approval is given a Station before a build step
// that was queued earlier.
func TestReleaseLaneStepsAreGivenFirstInAPoolThatAsks(t *testing.T) {
	e, clk := laneEngine(t, true)
	create(t, e, laneBuild, Trigger{})
	clk.Add(time.Second)
	id := create(t, e, laneRelease, Trigger{})
	if err := e.Decide(e.LiveScope(), id, "ok", true, "someone", "go"); err != nil {
		t.Fatal(err)
	}
	if j := take(t, e); j.StepID != "ship" || !j.Urgent {
		t.Fatalf("the first step given was %s (urgent %v), want ship", j.StepID, j.Urgent)
	}
	if j := take(t, e); j.StepID != "build" || j.Urgent {
		t.Fatalf("then %s (urgent %v), want build", j.StepID, j.Urgent)
	}
}

// Without the setting, the queue's own order holds.
func TestReleaseLaneIsOffByDefault(t *testing.T) {
	e, clk := laneEngine(t, false)
	create(t, e, laneBuild, Trigger{})
	clk.Add(time.Second)
	id := create(t, e, laneRelease, Trigger{})
	if err := e.Decide(e.LiveScope(), id, "ok", true, "someone", "go"); err != nil {
		t.Fatal(err)
	}
	if j := take(t, e); j.StepID != "build" {
		t.Fatalf("the first step given was %s, want build (queued first)", j.StepID)
	}
}

// Builds cannot starve: one that has waited longer than the cap goes before newer steps on the lane, however many.
func TestBuildsDoNotStarveBehindTheReleaseLane(t *testing.T) {
	e, clk := laneEngine(t, true)
	create(t, e, laneBuild, Trigger{})
	clk.Add(DefaultReleaseFirstMaxWait + time.Second)
	for i := 0; i < 3; i++ {
		id := create(t, e, laneRelease, Trigger{})
		if err := e.Decide(e.LiveScope(), id, "ok", true, "someone", "go"); err != nil {
			t.Fatal(err)
		}
		clk.Add(time.Second)
	}
	if j := take(t, e); j.StepID != "build" {
		t.Fatalf("the old build was passed over for %s", j.StepID)
	}
	for i := 0; i < 3; i++ {
		if j := take(t, e); j.StepID != "ship" {
			t.Fatalf("then %s, want ship", j.StepID)
		}
	}
}
