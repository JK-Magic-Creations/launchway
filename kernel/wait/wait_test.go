package wait_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

func TestForRefusesAWaitWithoutAReason(t *testing.T) {
	if err := wait.For(t.Context(), "", time.Nanosecond); !errors.Is(err, wait.ErrNoReason) {
		t.Fatalf("got %v, want ErrNoReason", err)
	}
}

func TestForWaitsTheFullTime(t *testing.T) {
	if err := wait.For(t.Context(), "a short pause", time.Millisecond); err != nil {
		t.Fatal(err)
	}
	if err := wait.For(t.Context(), "nothing", 0); err != nil {
		t.Fatal(err)
	}
}

func TestForStopsWhenTheContextEnds(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	err := wait.For(ctx, "never", 0)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want context.Canceled", err)
	}
	ctx2, cancel2 := context.WithTimeout(t.Context(), time.Millisecond)
	defer cancel2()
	start := time.Now()
	err = wait.For(ctx2, "an hour", time.Hour)
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > time.Minute {
		t.Fatalf("got %v after %v", err, time.Since(start))
	}
}

func TestBackoffDoublesAndStopsAtTheLimit(t *testing.T) {
	cases := []struct {
		attempt int
		want    time.Duration
	}{{0, 0}, {1, time.Second}, {2, 2 * time.Second}, {3, 4 * time.Second}, {10, 5 * time.Second}}
	for _, c := range cases {
		if got := wait.Backoff(c.attempt, time.Second, 5*time.Second); got != c.want {
			t.Errorf("attempt %d: got %v, want %v", c.attempt, got, c.want)
		}
	}
	if got := wait.Backoff(1, 0, time.Second); got != 0 {
		t.Errorf("zero base gave %v", got)
	}
}

func TestJitterStaysBetweenHalfAndWhole(t *testing.T) {
	for range 200 {
		if got := wait.Jitter(time.Second); got < time.Second/2 || got > time.Second {
			t.Fatalf("jitter %v out of range", got)
		}
	}
	if got := wait.Jitter(1); got != 1 {
		t.Fatalf("tiny duration changed to %v", got)
	}
}

func TestSurfaceIsPinned(t *testing.T) {
	testlib.PinSurface(t, ".", []string{"Backoff", "Beat", "Beat.Stop", "Beat.Ticks", "ErrNoPeriod", "ErrNoReason", "Every", "EveryOn", "FakePacer", "FakePacer.Advance", "FakePacer.Beat", "FakePacer.Beats", "For", "Jitter", "NewFakePacer", "Pacer", "Pacer.Beat", "Real"})
}
