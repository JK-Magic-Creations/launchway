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

// The context of a test is over by the time its cleanups run; this one is not.
func TestTheContextOutlivesTheTestsOwn(t *testing.T) {
	t.Run("inner", func(t *testing.T) {
		t.Cleanup(func() {
			ctx, cancel := Context()
			defer cancel()
			if ctx.Err() != nil {
				t.Error("the cleanup context was over")
			}
		})
	})
}
