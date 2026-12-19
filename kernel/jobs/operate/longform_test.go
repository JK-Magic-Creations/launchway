package operate

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

func TestAKindInATransactionIsRefusedATimeoutThePoolCouldNotHold(t *testing.T) {
	w := newWorld(t, nil, nil)
	reg := NewRegistry()
	h := func(context.Context, tenancy.Tx, Lease, []byte) error { return nil }
	// The limit itself is under what the pool lets a transaction sit idle, so a handler held to it is never ended by the pool.
	if MaxTxTimeout >= DefaultTxLimit {
		t.Errorf("a handler may hold its transaction %s, not less than the %s the pool lets one sit idle", MaxTxTimeout, DefaultTxLimit)
	}
	if err := reg.register("slow", h, KindOptions{Timeout: MaxTxTimeout + time.Second}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a timeout over the limit was accepted: %v", err)
	}
	if err := reg.register("ok", h, KindOptions{Timeout: MaxTxTimeout}); err != nil {
		t.Errorf("the limit itself was refused: %v", err)
	}
	long := func(context.Context, Lease, []byte) (txRecord, error) { return nil, nil }
	if err := reg.registerLong("long", long, KindOptions{Timeout: MaxLongTimeout + time.Second}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a long timeout over the limit was accepted: %v", err)
	}
	if err := reg.registerLong("long", long, KindOptions{Timeout: 30 * time.Minute}); err != nil {
		t.Errorf("a long run of the long form was refused: %v", err)
	}
	// The queue refuses a pool whose idle limit the kind would reach.
	cfg := Config{Cell: w.cell, Registry: reg, Crypt: w.keys, Recorder: recordtest.Memory(), Units: w.units, Clock: w.clock, TxLimit: 20 * time.Second}
	if _, err := NewQueue(cfg); !errors.Is(err, ErrInvalid) {
		t.Errorf("a kind that may hold its transaction as long as the pool's idle limit: %v", err)
	}
}

func TestAHandlerIdleInItsTransactionPastThePoolsLimitFailsWithBackOffAndAttemptsBounded(t *testing.T) {
	for _, transport := range testlib.Transports() {
		t.Run(string(transport), func(t *testing.T) { handlerIdleInItsTransaction(t, transport) })
	}
}

// handlerIdleInItsTransaction is the test above over one transport: the database's reason reaches the job's record
// on a Unix socket as on TCP. The idle limit is cut for the queue's pool only: the world makes its start-up check on the
// pool's default (newWorldIn).
func handlerIdleInItsTransaction(t *testing.T, transport testlib.Transport) {
	var runs atomic.Int64
	w := newWorldIn(t, wall.Pool{IdleInTx: 300 * time.Millisecond, Transport: transport}, func(w *world) {
		watch := testlib.Watch(t, w.url)
		register(t, w, "idle", func(ctx context.Context, tx tenancy.Tx, lease Lease, _ []byte) error {
			runs.Add(1)
			await(ctx, t, "the idle transactions to end", func(ctx context.Context) bool { return !watch.IdleInTransaction(ctx) })
			return addNote(ctx, tx, lease.Scope, "late")
		}, KindOptions{})
	}, func(c *Config) { c.Retry = Retry{Base: time.Second, Limit: time.Hour} })
	a := w.org("idle-a")
	w.enqueue(a, "idle", nil, MaxAttempts(2))
	if n := w.drain(w.q); n != 1 {
		t.Fatalf("first drain ran %d", n)
	}
	// A handler fault waits the longest back-off, not the first one.
	w.clock.Advance(10 * time.Minute)
	if n := w.drain(w.q); n != 0 {
		t.Fatal("the job came back after the first back-off, not the longest")
	}
	w.clock.Advance(2 * time.Hour)
	if n := w.drain(w.q); n != 1 {
		t.Fatal("the job did not come back")
	}
	st := w.stuck(a)
	if len(st) != 1 || st[0].State != "failed" || !strings.Contains(st[0].Reason, "RegisterLong") {
		t.Errorf("stuck: %+v", st)
	}
	if runs.Load() != 2 {
		t.Errorf("%d runs, want 2", runs.Load())
	}
}

// The pool keeps its own idle limit: one cut short to make a held transaction fail fast also ends the short transactions of the
// cell's own setup and of the queue when a loaded machine stalls between their statements.
func TestALongHandlerWorksWithNoTransactionAndItsResultIsWrittenInAShortOne(t *testing.T) {
	var held atomic.Int64
	w := newWorld(t, func(w *world) {
		watch := testlib.Watch(t, w.url)
		if err := w.reg.registerLong("slow", func(ctx context.Context, lease Lease, _ []byte) (txRecord, error) {
			// No transaction is held while the work goes on: the work waits until none sits idle, and one held across it would sit
			// idle until the wait gave up (or the pool ended it, failing the record that came after).
			await(ctx, t, "the idle transactions to end", func(ctx context.Context) bool { return !watch.IdleInTransaction(ctx) })
			held.Add(1)
			return func(ctx context.Context, tx tenancy.Tx) error { return addNote(ctx, tx, lease.Scope, "done") }, nil
		}, KindOptions{}); err != nil {
			t.Fatal(err)
		}
	}, nil)
	a := w.org("long-a")
	w.enqueue(a, "slow", nil)
	if n := w.drain(w.q); n != 1 {
		t.Fatalf("ran %d", n)
	}
	if got := notes(t, a); len(got) != 1 || got[0].Body != "done" || held.Load() != 1 {
		t.Errorf("notes %+v after %d runs", got, held.Load())
	}
	if s := w.stats(a); s != (Stats{}) {
		t.Errorf("the job is still there: %+v", s)
	}
}

func TestAKindWhoseHandlersIgnoreCancellationIsParkedAfterAFewLeakedRunsWithAMessage(t *testing.T) {
	release := make(chan struct{})
	w := newWorld(t, func(w *world) {
		register(t, w, "stubborn", func(context.Context, tenancy.Tx, Lease, []byte) error {
			<-release // ignores its context
			return nil
		}, KindOptions{Timeout: 50 * time.Millisecond})
	}, func(c *Config) {
		c.StateClock = nil
		c.MaxLeaked = 2
		c.Retry = Retry{Base: time.Hour, Limit: time.Hour}
	})
	a := w.org("leak-a")
	// A run whose 50 ms ran out before the handler started (the transaction, the lease and the unit come first) is an ordinary
	// timeout, retried later, and leaks nothing. So jobs are run one at a time until two handlers have started and leaked.
	for range 20 {
		if w.obs.leaked("stubborn") == 2 {
			break
		}
		w.enqueue(a, "stubborn", nil)
		w.drain(w.q)
	}
	if got := w.obs.leaked("stubborn"); got != 2 {
		t.Fatalf("%d runs leaked after 20 jobs, want 2", got)
	}
	for range 2 {
		w.enqueue(a, "stubborn", nil)
	}
	w.drain(w.q)
	var parked []Stuck
	for _, s := range w.stuck(a) {
		if s.State == "parked" {
			parked = append(parked, s)
		}
	}
	if len(parked) != 2 || !strings.Contains(parked[0].Reason, "ignored their cancellation") || !strings.Contains(parked[1].Reason, "ignored their cancellation") {
		t.Errorf("the kind was not parked with a message after two leaked runs: %+v", parked)
	}
	if w.obs.leakedMax != 2 {
		t.Errorf("the observer saw at most %d leaked runs, want 2", w.obs.leakedMax)
	}
	close(release)
	for w.obs.leaked("stubborn") != 0 {
		if err := wait.For(t.Context(), "the abandoned handlers to end", 5*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
}
