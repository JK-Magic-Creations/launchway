package jobs

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func TestAServerWhoseWorkersCouldFillThePoolIsRefused(t *testing.T) {
	w := newWorld(t, nil, nil)
	for _, c := range []struct {
		workers, pool int
		ok            bool
	}{{12, 10, false}, {10, 10, false}, {5, 10, false}, {4, 10, true}, {12, 30, true}, {16, 30, false}} {
		_, err := NewQueue(Config{Cell: w.cell, Registry: NewRegistry(), Clock: w.clock, Concurrency: c.workers, Pool: c.pool})
		if c.ok != (err == nil) || (!c.ok && !errors.Is(err, ErrInvalid)) {
			t.Errorf("%d workers on a pool of %d: %v", c.workers, c.pool, err)
		}
	}
}

// With every worker inside a handler's transaction, a request of the program still finds a connection at once.
func TestARequestFindsAConnectionWhileEveryWorkerHoldsATransaction(t *testing.T) {
	inside, release := make(chan struct{}, 8), make(chan struct{})
	w := newWorldIn(t, wall.Pool{MaxConns: 10, AcquireTimeout: 500 * time.Millisecond}, func(w *world) {
		register(t, w, "hold", func(ctx context.Context, tx tenancy.Tx, lease Lease, _ []byte) error {
			if err := addNote(ctx, tx, lease.Scope, "held"); err != nil {
				return err
			}
			inside <- struct{}{}
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil
		}, KindOptions{})
	}, func(c *Config) { c.Concurrency = 4; c.StateClock = nil; c.Poll = 10 * time.Millisecond })
	a := w.org("pool-a")
	w.enqueueMany(a, "hold", 8)
	r, err := w.q.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for range 4 {
		<-inside
	}
	if s := w.stats(a); s.Running != 4 {
		t.Errorf("%d jobs run, want 4", s.Running)
	}
	close(release)
	if err = r.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}
