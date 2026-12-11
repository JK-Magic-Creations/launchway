package cleanup

import "testing"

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
