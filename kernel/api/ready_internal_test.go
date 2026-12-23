package api

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// readyConfig is a configuration with one readiness check that fails when its context has ended, as a ping of the database does.
func readyConfig(seen func(context.Context)) Config {
	return Config{
		Clock: clock.NewFake(time.Unix(1_700_000_000, 0)), ReadyCacheFor: time.Minute, Logger: slog.New(slog.DiscardHandler),
		Ready: []ReadyCheck{{Name: "database", Check: func(ctx context.Context) error {
			if seen != nil {
				seen(ctx)
			}
			return ctx.Err()
		}}},
	}
}

// The readiness answer is kept for everybody, so a caller that hangs up must not decide it.
func TestACallerThatHangsUpDoesNotMakeTheNextSeeNotReady(t *testing.T) {
	deadline := false
	cfg := readyConfig(func(ctx context.Context) { _, deadline = ctx.Deadline() })
	cache := newReadyCache()
	gone, hangUp := context.WithCancel(t.Context())
	hangUp()
	if _, err := cache.answer(gone, cfg); err != nil {
		t.Errorf("the caller that hung up: %v", err)
	}
	if _, err := cache.answer(t.Context(), cfg); err != nil {
		t.Errorf("the next caller: %v", err)
	}
	if !deadline {
		t.Error("the check ran with no deadline of its own")
	}
}

// A check may take longer than the answer is kept, as one that runs to its deadline does: the answer is as old as the check's end, not
// its start, or every caller that waited would run a check of its own.
func TestASlowFailureIsKeptFromWhenTheCheckEnded(t *testing.T) {
	cfg := readyConfig(nil)
	cfg.ReadyCacheFor = 2 * time.Second
	clk := clock.NewFake(time.Unix(1_700_000_000, 0))
	cfg.Clock = clk
	runs := 0
	cfg.Ready = []ReadyCheck{{Name: "database", Check: func(context.Context) error {
		runs++
		clk.Advance(3 * time.Second)
		return context.DeadlineExceeded
	}}}
	cache := newReadyCache()
	for range 2 {
		if _, err := cache.answer(t.Context(), cfg); err == nil {
			t.Error("a failed check answered ready")
		}
	}
	if runs != 1 {
		t.Errorf("the check ran %d times, want once", runs)
	}
}

// A caller whose request has ended does not wait for the check another one is running.
func TestAWaiterWhoseRequestEndedStopsWaiting(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	cfg := readyConfig(func(context.Context) {
		close(started)
		<-release
	})
	cache := newReadyCache()
	first := spawn.Go(t.Context(), "first", func(ctx context.Context) error {
		_, err := cache.answer(ctx, cfg)
		return err
	})
	<-started
	gone, hangUp := context.WithCancel(t.Context())
	hangUp()
	second := spawn.Go(t.Context(), "second", func(context.Context) error {
		_, err := cache.answer(gone, cfg)
		return err
	})
	limit, stop := context.WithTimeout(t.Context(), 10*time.Second)
	defer stop()
	if err := second.Wait(limit); err == nil || limit.Err() != nil {
		t.Errorf("the caller that hung up: %v (still waiting: %t)", err, limit.Err() != nil)
	}
	close(release)
	if err := first.Wait(t.Context()); err != nil {
		t.Errorf("the caller that ran the check: %v", err)
	}
}
