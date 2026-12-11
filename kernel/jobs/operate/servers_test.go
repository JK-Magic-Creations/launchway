package operate

import (
	"context"
	"strconv"
	"testing"
	"time"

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

// More servers do not make the cell slower: the same thirty-two workers, spread over one, two, four or eight servers, work through
// the same jobs of many Organizations at about the same rate, and no more than a stated share of the visits come back with
// nothing (visits a server makes to an Organization that another server holds, or has just emptied).
func TestMoreServersServeTheSameJobsNoSlowerAndWithFewWastedVisits(t *testing.T) {
	w := newWorldIn(t, wall.Pool{MaxConns: 120}, func(w *world) {
		register(t, w, "tick", func(context.Context, tenancy.Tx, Lease, []byte) error { return nil }, KindOptions{})
	}, func(c *Config) { c.StateClock = nil })
	const orgs, each, workers = 200, 60, 32
	scopes := make([]tenancy.Scope, orgs)
	for i := range scopes {
		scopes[i] = w.org("servers-" + strconv.Itoa(i))
	}
	done := 0
	var first float64
	for _, servers := range []int{1, 2, 4, 8} {
		for _, s := range scopes {
			w.enqueueMany(s, "tick", each)
		}
		done += orgs * each
		before := w.obs.roundsNow()
		took := w.runServers(servers, workers/servers, done)
		after := w.obs.roundsNow()
		visits, empty := after["claim"]-before["claim"], after["claim_empty"]-before["claim_empty"]
		rate := float64(orgs*each) / took.Seconds()
		wasted := float64(empty) / float64(max(visits, 1))
		t.Logf("%d servers: %.0f jobs a second, %d visits, %d of them with nothing (%.0f%%), %d held by another transaction", servers, rate, visits, empty, 100*wasted, after["claim_locked"]-before["claim_locked"])
		if servers == 1 {
			first = rate
		}
		if rate < first*0.8 {
			t.Errorf("%d servers served %.0f jobs a second, one server %.0f", servers, rate, first)
		}
		if wasted > 0.15 {
			t.Errorf("%d servers: %.0f%% of the visits found nothing", servers, 100*wasted)
		}
	}
}

// runServers starts n servers of the given number of workers each, stops them when target jobs have succeeded in all, and says how
// long that took by the database's clock.
func (w *world) runServers(n, workers, target int) time.Duration {
	w.t.Helper()
	w.obs.mu.Lock()
	w.obs.target, w.obs.done = target, make(chan struct{})
	done := w.obs.done
	w.obs.mu.Unlock()
	var runs []*Running
	started := databaseTime(w.t, w)
	for i := range n {
		q := w.another("servers-"+strconv.Itoa(n)+"-"+strconv.Itoa(i), func(c *Config) { c.StateClock = nil; c.Concurrency = workers })
		r, err := q.Start(w.t.Context())
		if err != nil {
			w.t.Fatal(err)
		}
		runs = append(runs, r)
	}
	<-done
	took := databaseTime(w.t, w).Sub(started)
	for _, r := range runs {
		if err := r.Stop(w.t.Context()); err != nil {
			w.t.Fatal(err)
		}
	}
	return took
}
