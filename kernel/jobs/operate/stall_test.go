package operate

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Eight Organizations whose requests have added a job and not ended their transactions hold the rows of the round and nothing
// else: the work of another Organization goes on as fast as when nothing is held, and nothing waits for a lock until it times out.
func TestRequestsHoldingTransactionsOpenDoNotSlowAnotherOrganizationsJobs(t *testing.T) {
	var runs atomic.Int64
	w := newWorldIn(t, wall.Pool{MaxConns: 60}, func(w *world) {
		register(t, w, "tick", func(context.Context, tenancy.Tx, Lease, []byte) error { runs.Add(1); return nil }, KindOptions{})
	}, func(c *Config) {
		c.StateClock = nil
		c.Concurrency = 8
		c.Poll = 5 * time.Millisecond
	})
	const holders, jobs = 8, 50
	other := w.org("stall-other")
	w.enqueueMany(other, "tick", jobs)
	before := w.obs.roundsNow()
	w.runUntil(w.q, jobs)
	free := tripsSince(before, w.obs.roundsNow())

	second := w.another("stall-second", func(c *Config) { c.StateClock = nil; c.Concurrency = 8 })
	// Each of the eight Organizations has a ready job whose row of the round is committed, and a request that adds another and
	// holds its transaction open: the row is locked, and a server that waits for it waits for the request.
	release, held := make(chan struct{}), make(chan struct{}, holders)
	var once sync.Once
	open := func() { once.Do(func() { close(release) }) }
	defer open()
	var tasks []*spawn.Task
	for i := range holders {
		scope := w.org("stall-holder-" + strconv.Itoa(i))
		w.enqueue(scope, "tick", i)
		tasks = append(tasks, spawn.Go(t.Context(), "holder", func(ctx context.Context) error {
			return tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
				if _, err := w.q.Enqueue(ctx, tx, scope, "tick", i); err != nil {
					return err
				}
				held <- struct{}{}
				<-release
				return nil
			})
		}))
	}
	for range holders {
		<-held
	}
	w.enqueueMany(other, "tick", jobs)
	before = w.obs.roundsNow()
	w.runUntil(second, 2*jobs)
	blocked := tripsSince(before, w.obs.roundsNow())
	t.Logf("%d jobs: %d trips to the database with nothing held, %d (for twice the jobs) with %d open requests", jobs, free, blocked, holders)
	// Counted in trips, not time: a claim that waited for a request's lock would have failed on the lock timeout (no claim fails
	// below), and one that found the row held would show as a visit that found nothing. The run finishing is checked by the test's
	// own deadline.
	if blocked > 6*free+100 {
		t.Errorf("%d trips for the jobs while %d requests held their transactions, and %d when none did", blocked, holders, free)
	}
	if n := w.obs.errors("claim"); n != 0 {
		t.Errorf("%d claims failed", n)
	}
	open()
	for _, task := range tasks {
		if err := task.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
	w.runUntil(w.another("stall-third", func(c *Config) { c.StateClock = nil; c.Concurrency = 8 }), 2*jobs+2*holders)
	if n := runs.Load(); n != 2*jobs+2*holders {
		t.Errorf("%d runs, want %d", n, 2*jobs+2*holders)
	}
}

// runUntil starts a server and stops it when target jobs have succeeded in all.
func (w *world) runUntil(q *Queue, target int) {
	w.t.Helper()
	w.obs.mu.Lock()
	w.obs.target, w.obs.done = target, make(chan struct{})
	done := w.obs.done
	w.obs.mu.Unlock()
	r, err := q.Start(w.t.Context())
	if err != nil {
		w.t.Fatal(err)
	}
	<-done
	if err = r.Stop(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
}
