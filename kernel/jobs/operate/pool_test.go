package operate

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

func TestAServerWhoseWorkersCouldFillThePoolIsRefused(t *testing.T) {
	w := newWorld(t, nil, nil)
	for _, c := range []struct {
		workers, pool int
		ok            bool
	}{{12, 10, false}, {10, 10, false}, {5, 10, false}, {4, 10, true}, {12, 30, true}, {16, 30, false}} {
		_, err := NewQueue(Config{Cell: w.cell, Registry: NewRegistry(), Crypt: w.keys, Recorder: recordtest.Memory(), Units: w.units, Clock: w.clock, Concurrency: c.workers, Pool: c.pool})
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

// runningEndBound is the longest the test waits for the handlers that were running at a suspension to end and for the claims it caught
// to be held back: each takes a moment, so minutes is a bound only a job left behind reaches.
const runningEndBound = 3 * time.Minute

// A state change does not wait for a stream of jobs to end: the change waits for the handlers running now (each holds the
// Organization's lock only for the few seconds its transaction may last), and the jobs that were to begin after it queue behind it
// and find the new state. A job claimed just before the change, whose handler had not begun, is held back (LEASE-8): it stays marked
// running, with no handler, until the Organization is resumed.
func TestSuspendingAnOrganizationWinsAgainstAContinuousStreamOfJobs(t *testing.T) {
	var started, ended atomic.Int64
	w := newWorldIn(t, wall.Pool{MaxConns: 20}, func(w *world) {
		register(t, w, "slow", func(ctx context.Context, _ tenancy.Tx, _ Lease, _ []byte) error {
			started.Add(1)
			defer ended.Add(1)
			return wait.For(ctx, "a handler's work", 150*time.Millisecond)
		}, KindOptions{})
	}, func(c *Config) {
		c.StateClock = nil
		c.Concurrency = 4
		c.Poll = 5 * time.Millisecond
		c.Hold = time.Hour
	})
	a := w.org("stream-a")
	w.enqueueMany(a, "slow", 400)
	r, err := w.q.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	for started.Load() < 8 {
		if err = wait.For(t.Context(), "the stream to begin", 5*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = w.cell.Suspend(t.Context(), a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	atSuspend := started.Load()
	if atSuspend >= 400 {
		t.Errorf("the suspension waited for the whole stream: %d of 400 jobs had begun", atSuspend)
	}
	// The handlers that were running finish, and every row still marked running is a claim this server held back: no handler is
	// left. The wait is bounded so that a job left behind fails the test in minutes, with what is left, instead of at the timeout of
	// the whole run.
	bounded, stop := context.WithTimeout(t.Context(), runningEndBound)
	defer stop()
	for {
		running, held, live := w.stats(a).Running, int64(w.obs.count(Held)), started.Load()-ended.Load()
		if live == 0 && running == held {
			break
		}
		if err = wait.For(bounded, "the running handlers to end", 5*time.Millisecond); err != nil {
			t.Fatalf("%s after the suspension: %d handlers still running, %d jobs marked running, %d claims held back: %v",
				runningEndBound, live, running, held, err)
		}
	}
	if now := started.Load(); now > atSuspend+int64(w.q.cfg.Concurrency) {
		t.Errorf("%d handlers began after the suspension went through", now-atSuspend)
	}
	if err = r.Stop(t.Context()); err != nil {
		t.Fatal(err)
	}
}
