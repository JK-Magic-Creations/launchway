package api_test

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
)

func TestAHandlerThatIgnoresTheEndOfItsStreamKeepsItsSlotsAndIsCountedAsALeak(t *testing.T) {
	ledger := &slotLedger{events: make(chan struct{}, 8)}
	w := newWorld(t, options{tweak: func(w *world, cfg *api.Config) {
		ledger.RateLimiter = api.NewTokenBucket(w.clk, api.DefaultBuckets())
		cfg.Limiter = ledger
	}})
	s := w.watch("alice")
	w.things.feed <- feedItem{Stubborn: true}
	w.audit.phase()
	s.leave()
	if got := w.audit.phase(); got.Phase != "close" || got.Reason != "client_gone" {
		t.Fatalf("the close record: %+v", got)
	}
	// The grace is over: the handler is counted as a leak, and its slots are still counted as held.
	w.grace <- struct{}{}
	<-w.metrics.leaked
	if got := ledger.held.Load(); got != 2 {
		t.Fatalf("slots held while the handler runs: %d, want 2", got)
	}
	// The handler returns at last: the slots are given back, once each.
	close(w.things.hold)
	ledger.settle(t, 4)
	if got := ledger.held.Load(); got != 0 {
		t.Fatalf("slots held after the handler returned: %d", got)
	}
	if got := w.metrics.leaks.Load(); got != 1 {
		t.Fatalf("leaks counted: %d, want 1", got)
	}
}

func TestAHandlerThatReturnsInTimeIsNotALeak(t *testing.T) {
	ledger := &slotLedger{events: make(chan struct{}, 8)}
	w := newWorld(t, options{tweak: func(w *world, cfg *api.Config) {
		ledger.RateLimiter = api.NewTokenBucket(w.clk, api.DefaultBuckets())
		cfg.Limiter = ledger
	}})
	s := w.watch("alice")
	w.audit.phase()
	s.leave()
	w.audit.phase()
	<-w.things.ended
	ledger.settle(t, 4)
	if got, leaks := ledger.held.Load(), w.metrics.leaks.Load(); got != 0 || leaks != 0 {
		t.Fatalf("held %d, leaks %d", got, leaks)
	}
}
