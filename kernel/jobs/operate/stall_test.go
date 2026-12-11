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
	free := w.runUntil(w.q, jobs)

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
	blocked := w.runUntil(second, 2*jobs)
	t.Logf("%d jobs: %s with nothing held, %s with %d open requests", jobs, free, blocked, holders)
	if blocked > 5*free+time.Second {
		t.Errorf("the jobs took %s while %d requests held their transactions, and %s when none did", blocked, holders, free)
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

// runUntil starts a server and stops it when target jobs have succeeded in all, and says how long that took by the database's clock.
func (w *world) runUntil(q *Queue, target int) time.Duration {
	w.t.Helper()
	w.obs.mu.Lock()
	w.obs.target, w.obs.done = target, make(chan struct{})
	done := w.obs.done
	w.obs.mu.Unlock()
	r, err := q.Start(w.t.Context())
	if err != nil {
		w.t.Fatal(err)
	}
	started := databaseTime(w.t, w)
	<-done
	took := databaseTime(w.t, w).Sub(started)
	if err = r.Stop(w.t.Context()); err != nil {
		w.t.Fatal(err)
	}
	return took
}
