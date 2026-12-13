package operate

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/organizationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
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

// More servers do not visit what has nothing: one Organization holds a hundred thousand jobs and nine hundred and ninety-nine
// others ten each, and the same thirty-two workers, spread over one, two, four or eight servers, finish the small ones with about
// the same number of visits as one server makes, with no more than a stated share of the visits finding nothing or finding the
// Organization held. The servers' turns are driven one at a time, in a fixed order (stepServers), on Organizations with fixed ids,
// so the same visits happen in the same order whatever the load of the machine: what is measured is how the round is shared, not
// how the scheduler ran. Each number of servers runs in a cell of its own, from the same start, so the four runs do not disturb
// each other and run at once.
func TestSmallOrganizationsFinishAsFastOnManyServersWhileOneHoldsAHundredThousandJobs(t *testing.T) {
	counts := map[int]shareCount{}
	var mu sync.Mutex
	t.Run("servers", func(t *testing.T) {
		for _, servers := range []int{1, 2, 4, 8} {
			t.Run(strconv.Itoa(servers), func(t *testing.T) {
				t.Parallel()
				c := shareRound(t, servers)
				mu.Lock()
				counts[servers] = c
				mu.Unlock()
			})
		}
	})
	if t.Failed() {
		return
	}
	one := counts[1].visits
	for _, servers := range []int{1, 2, 4, 8} {
		c := counts[servers]
		wasted := float64(c.empty) / float64(max(c.visits, 1))
		t.Logf("%d servers: %d visits, %d of them with nothing (%.0f%%), %d held by another visit", servers, c.visits, c.empty, 100*wasted, c.locked)
		// The same jobs cost the cell about the same number of visits however many servers share the work (two servers' parts of the
		// round do not overlap, so they do not repeat each other's visits).
		if c.visits > one+one/4 {
			t.Errorf("%d servers made %d visits for the same jobs, one server %d", servers, c.visits, one)
		}
		if float64(c.locked) > 0.15*float64(max(c.visits, 1)) {
			t.Errorf("%d servers: %d of %d visits found the Organization held by another visit", servers, c.locked, c.visits)
		}
		if wasted > 0.15 {
			t.Errorf("%d servers: %.0f%% of the visits found nothing", servers, 100*wasted)
		}
	}
}

// shareCount is what one run of shareRound counted: the visits, those that found nothing and those that found the Organization held.
type shareCount struct{ visits, empty, locked int }

// shareRound fills a cell of its own with the big Organization's hundred thousand jobs and the small ones' ten each, and has the
// given number of servers, with thirty-two workers between them, take turns (stepServers) until the small ones are done.
func shareRound(t *testing.T, servers int) shareCount {
	var smallDone atomic.Int64
	var bigID atomic.Value
	w := newWorldIn(t, wall.Pool{MaxConns: 80}, func(w *world) {
		register(t, w, "tick", func(_ context.Context, _ tenancy.Tx, lease Lease, _ []byte) error {
			if lease.Scope.Organization().ID() != bigID.Load() {
				smallDone.Add(1)
			}
			return nil
		}, KindOptions{})
	}, nil)
	const smalls, each, workers = 999, 10, 32
	// The Organizations have fixed ids, the n-th 00000000-0000-7000-8000-<n in hex> (scaleOrgID), the big one the last: the order of
	// the round and the part of it each server takes are the same every run, so a failure is the same visits again.
	scopes := w.fixedOrganizations(smalls + 1)
	big := scopes[smalls]
	bigID.Store(big.Organization().ID())
	for range 10 {
		w.enqueueMany(big, "tick", 10000)
	}
	for _, s := range scopes[:smalls] {
		w.enqueueMany(s, "tick", each)
	}
	before := w.obs.roundsNow()
	started := time.Now()
	w.stepServers(servers, workers/servers, func() bool { return smallDone.Load() >= smalls*each })
	after := w.obs.roundsNow()
	t.Logf("%d servers: the small Organizations finished in %s", servers, time.Since(started).Round(time.Millisecond))
	return shareCount{visits: after["claim"] - before["claim"], empty: after["claim_empty"] - before["claim_empty"],
		locked: after["claim_locked"] - before["claim_locked"]}
}

// fixedOrganizations makes n Organizations with the ids scaleOrgID gives the first n numbers, with their keys, and returns their
// scopes in that order.
func (w *world) fixedOrganizations(n int) []tenancy.Scope {
	w.t.Helper()
	ctx := w.t.Context()
	err := organizationsfix.New(testlib.OwnerHandle(w.t, w.url)).SeedOrganizations(ctx,
		organizationsfix.SeedOrganizationsParams{HomeCell: w.cell.Name(), Count: clamp32(n)})
	if err != nil {
		w.t.Fatal(err)
	}
	scopes := make([]tenancy.Scope, n)
	for i := range scopes {
		o, err := w.cell.GetByID(ctx, scaleOrgID(i+1))
		if err != nil {
			w.t.Fatal(err)
		}
		scopes[i] = admin.OrgScope(o)
		if err = w.ensureKeys(ctx, scopes[i]); err != nil {
			w.t.Fatal(err)
		}
	}
	return scopes
}

// stepServers runs n servers of the given number of workers each until done says the work is over, one turn at a time in a fixed
// order: server 0 takes a turn, then server 1, and so on round. A turn is what a worker's turn is (Running.turn): the next
// Organization of the server's picks, a batch of the round read when the picks are empty (after the server applied the wakes of its
// part), and a visit that claims one job, which runs to its end before the next turn. The cell is saturated (the big Organization
// keeps every other worker busy), so a turn has no free worker to claim more for (Running.reserve finds none). Each server takes the part of the round it would take among n servers
// that have seen each other. Nothing here depends on how long anything takes, so the same turns happen at any load.
func (w *world) stepServers(n, workers int, done func() bool) {
	w.t.Helper()
	ctx := w.t.Context()
	runs := make([]*Running, n)
	for i := range runs {
		q := w.another("servers-"+strconv.Itoa(n)+"-"+strconv.Itoa(i), func(c *Config) { c.Concurrency = workers })
		q.useShare(i, n)
		runs[i] = &Running{q: q, held: map[string]*hold{}, handoff: make(chan *claimed, maxClaimBatch), visiting: map[uuid.UUID]bool{},
			known: map[uuid.UUID]again{}}
	}
	// idle counts the turns in a row that found nothing to visit; a full turn of every server twice over with none means the
	// work cannot finish.
	idle := 0
	for turn := 0; !done(); turn++ {
		if idle > 2*n {
			w.t.Fatalf("%d servers: no server has anything to visit and the work is not done", n)
		}
		r := runs[turn%n]
		if len(r.picks) == 0 {
			if _, err := r.q.sweepWakes(ctx); err != nil {
				w.t.Fatal(err)
			}
		}
		org, _, ok, err := r.nextOrg(ctx)
		if err != nil {
			w.t.Fatal(err)
		}
		if !ok {
			idle++
			continue
		}
		idle = 0
		cs, err := r.visit(ctx, org, 1)
		if err != nil {
			w.t.Fatal(err)
		}
		r.remember(org, cs)
		for _, c := range cs {
			r.q.execute(ctx, ctx, c)
		}
	}
}
