package wait_test

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// runEvery runs Every on a fake pacer, waits (by the pacer, not by time) until its rhythm exists, and returns what the test needs.
func runEvery(t *testing.T, period time.Duration, fn func(context.Context)) (*wait.FakePacer, context.CancelFunc, <-chan error) {
	t.Helper()
	p := wait.NewFakePacer()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- wait.EveryOn(ctx, p, period, fn) }()
	for p.Beats() == 0 {
		runtime.Gosched()
		select {
		case err := <-done:
			t.Fatalf("Every ended before it started: %v", err)
		default:
		}
	}
	return p, cancel, done
}

func TestEveryRunsOnceEachPeriodThatPassedAndStopsWithItsContext(t *testing.T) {
	ran := make(chan struct{})
	p, cancel, done := runEvery(t, time.Minute, func(context.Context) { ran <- struct{}{} })
	p.Advance(59 * time.Second)
	select {
	case <-ran:
		t.Fatal("fn ran before the period was over")
	default:
	}
	p.Advance(time.Second)
	<-ran
	p.Advance(time.Minute)
	<-ran
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("Every ended with %v, want the context's error", err)
	}
	if p.Beats() != 0 {
		t.Error("the rhythm was left running")
	}
}

func TestEverySkipsTheTicksAnFnThatOutlastsThePeriodMissed(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	calls := 0
	p, cancel, done := runEvery(t, time.Second, func(context.Context) {
		calls++
		started <- struct{}{}
		<-release
	})
	p.Advance(time.Second)
	<-started
	p.Advance(10 * time.Second) // ten periods pass while fn runs
	release <- struct{}{}
	<-started // one more run, for the one tick that was kept
	cancel()
	release <- struct{}{}
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("Every ended with %v", err)
	}
	if calls != 2 {
		t.Errorf("fn ran %d times, want 2: ticks missed while it ran are skipped, not queued", calls)
	}
}

func TestEveryRefusesAPeriodOfNothing(t *testing.T) {
	if err := wait.Every(t.Context(), 0, func(context.Context) {}); !errors.Is(err, wait.ErrNoPeriod) {
		t.Errorf("a period of zero: %v", err)
	}
}

func TestTheRealPacerTicksAndStops(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	ran := 0
	err := wait.Every(ctx, time.Millisecond, func(context.Context) {
		ran++
		cancel()
	})
	if !errors.Is(err, context.Canceled) || ran != 1 {
		t.Errorf("ended with %v after %d runs", err, ran)
	}
}
