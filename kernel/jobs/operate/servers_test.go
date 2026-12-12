package operate

import (
	"context"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// rounds is a copy of what the observer counted of each round so far.
func (c *counter) roundsNow() map[string]int {
	c.mu.Lock()
	defer c.mu.Unlock()
	out := make(map[string]int, len(c.rounds))
	for k, v := range c.rounds {
		out[k] = v
	}
	return out
}

// More servers do not make the cell slower, and do not visit what has nothing: one Organization holds a hundred thousand jobs and
// nine hundred and ninety-nine others ten each, and the same thirty-two workers, spread over one, two, four or eight servers,
// finish the small ones with about the same number of trips to the database as one server makes, with no more than a stated share of
// the visits finding nothing or finding the Organization held. How long they take is logged, not asserted (it is in `make bench-jobs`).
func TestSmallOrganizationsFinishAsFastOnManyServersWhileOneHoldsAHundredThousandJobs(t *testing.T) {
	counts := &perOrg{runs: map[uuid.UUID]int{}}
	var smallDone atomic.Int64
	var finished chan struct{}
	var target atomic.Int64
	var bigID atomic.Value
	w := newWorldIn(t, wall.Pool{MaxConns: 160}, func(w *world) {
		register(t, w, "tick", func(ctx context.Context, tx tenancy.Tx, lease Lease, p []byte) error {
			if lease.Scope.Organization().ID() == bigID.Load() {
				return nil
			}
			if smallDone.Add(1) == target.Load() {
				close(finished)
			}
			return counts.handler(ctx, tx, lease, p)
		}, KindOptions{})
	}, func(c *Config) { c.StateClock = nil })
	const smalls, each, workers = 999, 10, 32
	big := w.org("servers-big")
	bigID.Store(big.Organization().ID())
	for range 10 {
		w.enqueueMany(big, "tick", 10000)
	}
	scopes := make([]tenancy.Scope, smalls)
	for i := range scopes {
		scopes[i] = w.org("servers-" + strconv.Itoa(i))
	}
	var one int
	for _, servers := range []int{1, 2, 4, 8} {
		for _, s := range scopes {
			w.enqueueMany(s, "tick", each)
		}
		finished = make(chan struct{})
		smallDone.Store(0)
		target.Store(smalls * each)
		before := w.obs.roundsNow()
		started := databaseTime(t, w)
		runs := w.startServers(servers, workers/servers)
		<-finished
		took := databaseTime(t, w).Sub(started)
		w.stopServers(runs)
		after := w.obs.roundsNow()
		visits, empty := after["claim"]-before["claim"], after["claim_empty"]-before["claim_empty"]
		wasted := float64(empty) / float64(max(visits, 1))
		t.Logf("%d servers: the small Organizations finished in %s, %d visits, %d of them with nothing (%.0f%%), %d held by another visit",
			servers, took.Round(time.Millisecond), visits, empty, 100*wasted, after["claim_locked"]-before["claim_locked"])
		trips := visits // the visits: what the folds and the ticks make depends on how long the run took
		if servers == 1 {
			one = trips
		}
		// Counted, not timed: the same jobs cost the cell about the same number of trips to the database however many servers share
		// the work (two servers never hold the same Organization, so they do not repeat each other's visits).
		if trips > one+one/4 {
			t.Errorf("%d servers made %d visits for the same jobs, one server %d", servers, trips, one)
		}
		if locked := after["claim_locked"] - before["claim_locked"]; float64(locked) > 0.15*float64(max(visits, 1)) {
			t.Errorf("%d servers: %d of %d visits found the Organization held by another visit", servers, locked, visits)
		}
		if wasted > 0.15 {
			t.Errorf("%d servers: %.0f%% of the visits found nothing", servers, 100*wasted)
		}
	}
}

// startServers starts n servers of the given number of workers each.
func (w *world) startServers(n, workers int) []*Running {
	w.t.Helper()
	runs := make([]*Running, 0, n)
	for i := range n {
		q := w.another("servers-"+strconv.Itoa(n)+"-"+strconv.Itoa(i), func(c *Config) {
			c.StateClock = nil
			c.Concurrency = workers
			c.Tick = 50 * time.Millisecond
			c.PeerEvery = 100 * time.Millisecond
		})
		r, err := q.Start(w.t.Context())
		if err != nil {
			w.t.Fatal(err)
		}
		runs = append(runs, r)
	}
	return runs
}

// stopServers stops the servers.
func (w *world) stopServers(runs []*Running) {
	w.t.Helper()
	for _, r := range runs {
		if err := r.Stop(w.t.Context()); err != nil {
			w.t.Fatal(err)
		}
	}
}
