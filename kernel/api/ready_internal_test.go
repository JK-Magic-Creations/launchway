package api

import (
	"context"
	"log/slog"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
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
	cache := &readyCache{}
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
