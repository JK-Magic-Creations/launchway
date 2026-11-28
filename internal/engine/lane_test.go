package engine

import (
	"testing"
	"time"
)

// With Stations scarce, a step that follows an approval is given before a build step that was queued earlier; with
// release_first off the order is the queue's own.
func TestReleaseLaneStepsAreGivenFirst(t *testing.T) {
	e, clk := newEngine(t)
	// Older run: a build step. Newer run: an approval has been decided, so its next step is queued.
	create(t, e, "pipeline: demo\nsteps:\n  build: {image: x, run: y}\n", Trigger{})
	clk.Add(time.Second)
	id := create(t, e, "pipeline: demo\nsteps:\n  ok:\n    kind: approval\n    message: Ship it?\n  ship: {image: x, run: y, needs: ok}\n", Trigger{})
	if err := e.Decide(id, "ok", true, "someone", "go"); err != nil {
		t.Fatal(err)
	}
	j := take(t, e)
	if j.StepID != "ship" || !j.Urgent {
		t.Fatalf("the first step given was %s (urgent %v), want ship", j.StepID, j.Urgent)
	}
	if j = take(t, e); j.StepID != "build" || j.Urgent {
		t.Fatalf("then %s (urgent %v), want build", j.StepID, j.Urgent)
	}
}

func TestReleaseFirstCanBeTurnedOff(t *testing.T) {
	off := false
	if (QueueSettings{ReleaseFirst: &off}).releaseFirst() || !(QueueSettings{}).releaseFirst() {
		t.Fatal("release_first default or off")
	}
}
