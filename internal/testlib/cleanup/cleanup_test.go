package cleanup

import (
	"testing"
	"time"
)

func TestTheContextIsLiveAndBoundedAndEndsWhenReleased(t *testing.T) {
	ctx, cancel := Context()
	if ctx.Err() != nil {
		t.Fatal("a fresh context was already over")
	}
	if _, ok := ctx.Deadline(); !ok {
		t.Fatal("the context has no bound")
	}
	cancel()
	if ctx.Err() == nil {
		t.Fatal("the context did not end when released")
	}
}

func TestAContextForALimitEndsAtThatLimit(t *testing.T) {
	ctx, cancel := ContextFor(time.Hour)
	defer cancel()
	deadline, ok := ctx.Deadline()
	if !ok || time.Until(deadline) < 59*time.Minute || time.Until(deadline) > time.Hour {
		t.Fatalf("a context for an hour ends in %v", time.Until(deadline))
	}
}
