package operate

import (
	"context"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// bucketOf is the bucket of an Organization: the last hex digit of its id.
func bucketOf(org tenancy.Scope) int {
	return strings.IndexByte("0123456789abcdef", org.Organization().ID().String()[35])
}

// orgInPart makes Organizations until one is in the part of the round (of the given number of parts) and returns it.
func (w *world) orgInPart(part, parts int, slug string) tenancy.Scope {
	w.t.Helper()
	for i := 0; ; i++ {
		s := w.org(slug + "-" + strconv.Itoa(i))
		if bucketOf(s)%parts == part {
			return s
		}
	}
}

// enqueueQuietly adds a job in a transaction of its own and leaves its wake where the request put it: a row nobody has applied.
func (w *world) enqueueQuietly(scope tenancy.Scope, kind string, payload any) {
	w.t.Helper()
	err := tenancy.InOrg(w.t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := w.q.Enqueue(ctx, tx, scope, kind, payload)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
}

// bareServer is a server that is not started: a test makes its visits and runs by hand, so what it asserts is the order of things,
// never how long they took.
func bareServer(q *Queue) *Running {
	return &Running{q: q, held: map[string]*hold{}, handoff: make(chan *claimed, maxClaimBatch), visiting: map[uuid.UUID]bool{}, known: map[uuid.UUID]again{}}
}

// An Organization whose part belongs to a server that never looks (every worker of it is in a long job, or it is gone and the others
// have not learned of it) is not stranded: its wake is applied by any other server once it is older than staleWakes polls, and not
// before, so the servers do not all take everyone's wakes.
func TestTheWakeOfAnOrganizationInThePartOfABusyServerIsAppliedByAnotherServerOnceItIsOld(t *testing.T) {
	var ran atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "quick", noteless(&ran), KindOptions{}) }, nil)
	busy, other := w.q, w.another("other", nil)
	busy.useShare(0, 2)
	other.useShare(1, 2)
	victim := w.orgInPart(0, 2, "stranded")
	w.enqueueQuietly(victim, "quick", "x")
	ctx := t.Context()
	if n, err := other.sweepWakes(ctx); err != nil || n != 0 {
		t.Fatalf("a young wake of another part was taken: %d, %v", n, err)
	}
	if orgs, err := other.takeTurns(ctx); err != nil || len(orgs) != 0 {
		t.Fatalf("the Organization is in the round before its wake was applied: %v, %v", orgs, err)
	}
	w.clock.Advance(staleWakes*other.cfg.Poll + time.Millisecond)
	if n, err := other.sweepWakes(ctx); err != nil || n != 1 {
		t.Fatalf("the wake older than the bound was not taken by the other server: %d, %v", n, err)
	}
	if got := w.step(other); got != 1 || ran.Load() != 1 {
		t.Errorf("the other server ran %d jobs (%d in all) for the stranded Organization, want one", got, ran.Load())
	}
}

// noteless is a handler that only counts its runs.
func noteless(n *atomic.Int64) txHandler {
	return func(context.Context, tenancy.Tx, Lease, []byte) error { n.Add(1); return nil }
}

// The task that applies wakes never runs a handler, so a server whose only worker is in a long job still puts a new Organization in
// the round.
func TestAServerWhoseOnlyWorkerIsInALongJobStillAppliesTheWakesOfItsPart(t *testing.T) {
	release, started := make(chan struct{}), make(chan struct{})
	w := newWorldIn(t, wall.Pool{MaxConns: 40}, func(w *world) {
		if err := w.reg.registerLong("slow", func(ctx context.Context, _ Lease, _ []byte) (txRecord, error) {
			close(started)
			select {
			case <-release:
			case <-ctx.Done():
			}
			return nil, nil
		}, KindOptions{Timeout: time.Minute}); err != nil {
			t.Fatal(err)
		}
		register(t, w, "quick", noteless(new(atomic.Int64)), KindOptions{})
	}, func(c *Config) { c.StateClock = nil; c.Concurrency = 1 })
	r, err := w.q.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		close(release)
		if serr := r.Stop(t.Context()); serr != nil {
			t.Error(serr)
		}
	}()
	w.enqueue(w.org("long-a"), "slow", "x")
	<-started
	w.enqueueQuietly(w.org("long-b"), "quick", "y")
	await(t.Context(), t, "the wake of the second Organization to be applied while the only worker is in a long job", func(ctx context.Context) bool {
		return jobOrgRowsAt(ctx, t, w) == 2
	})
}

// The rows of servers that were killed are removed by the servers that live, once they are older than forgetServersAfter periods.
func TestTheRowsOfKilledServersAreRemovedByTheServersThatLive(t *testing.T) {
	w := newWorld(t, nil, nil)
	ctx := t.Context()
	servers := []*Queue{w.q, w.another("b", nil), w.another("c", nil), w.another("d", nil)}
	for _, q := range servers {
		if err := q.refreshPeers(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	count := func() int { return serverRows(t, w) }
	if n := count(); n != 4 {
		t.Fatalf("%d rows of servers, want 4", n)
	}
	// Three of the four are killed: they do not say they are alive again. One period short of the bound their rows are still there.
	w.clock.Advance((forgetServersAfter - 1) * w.q.cfg.PeerEvery)
	if err := w.q.refreshPeers(ctx, false); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 4 {
		t.Errorf("%d rows of servers before the bound, want 4", n)
	}
	w.clock.Advance(2 * w.q.cfg.PeerEvery)
	if err := w.q.refreshPeers(ctx, false); err != nil {
		t.Fatal(err)
	}
	if n := count(); n != 1 {
		t.Errorf("%d rows of servers after the bound, want only the live one", n)
	}
}

// The wakes of a suspended Organization are paid once, not at every pass: the Organization is parked (out of the round for a wait,
// its wakes gone), and when it resumes the look after the wait finds its job.
func TestTheWakesOfASuspendedOrganizationArePaidOnceAndResumingFindsItsJobs(t *testing.T) {
	var ran atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "quick", noteless(&ran), KindOptions{}) }, func(c *Config) { c.Hold = 10 * time.Second })
	ctx := t.Context()
	a := w.org("parked")
	w.enqueueQuietly(a, "quick", "x")
	if _, err := w.cell.Suspend(ctx, a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	before := w.obs.roundsNow()["wake"]
	if n, err := w.q.sweepWakes(ctx); err != nil || n != 1 {
		t.Fatalf("first sweep looked at %d Organizations, %v, want the suspended one", n, err)
	}
	for range 5 {
		if n, err := w.q.sweepWakes(ctx); err != nil || n != 0 {
			t.Fatalf("a later sweep looked at %d Organizations, %v: the wakes of a suspended Organization were kept and paid again", n, err)
		}
	}
	if paid := w.obs.roundsNow()["wake"] - before; paid != 1 {
		t.Errorf("%d applications of wakes for one suspended Organization, want 1", paid)
	}
	if got := w.drain(w.q); got != 0 {
		t.Fatalf("ran %d jobs of a suspended Organization", got)
	}
	if _, err := w.cell.Resume(ctx, a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(11 * time.Second)
	if got := w.drain(w.q); got != 1 || ran.Load() != 1 {
		t.Errorf("after resuming ran %d jobs (%d in all), want its one", got, ran.Load())
	}
}

// A job that ends on a server other than the one that holds the Organization (it claimed the job, and takes the Organization again at
// once) still puts the Organization back in the round at the moment it ends, in its own transaction, with nothing left for a pass; and
// the holder's next visit takes what it remembers of the Organization instead of reading it again.
func TestAJobThatEndsOnAnotherServerThanTheOneHoldingTheOrganizationPutsItBackInTheRoundAtOnce(t *testing.T) {
	var ran atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "one", noteless(&ran), KindOptions{}) }, nil)
	ctx := t.Context()
	one := w.org("limit-of-one")
	org := one.Organization().ID()
	if err := w.cell.SetLimit(ctx, one.Organization(), tenancy.LimitRunningJobs, 1); err != nil {
		t.Fatal(err)
	}
	w.enqueueMany(one, "one", 3)
	holder, ender := bareServer(w.q), w.another("ender", nil)
	cs, err := holder.visit(ctx, org, 1)
	if err != nil || len(cs) != 1 || !cs[0].atLimit {
		t.Fatalf("the holder's visit: %d jobs, at the limit %v, %v", len(cs), len(cs) == 1 && cs[0].atLimit, err)
	}
	holder.remember(org, cs)
	holder.mu.Lock()
	picks := slices.Clone(holder.picks)
	holder.mu.Unlock()
	if !slices.Contains(picks, org) {
		t.Errorf("the holder does not take the Organization again at once: its turns are %v", picks)
	}
	ender.execute(ctx, ctx, cs[0])
	if ran.Load() != 1 {
		t.Fatalf("%d runs, want the one job", ran.Load())
	}
	if orgs, terr := ender.takeTurns(ctx); terr != nil || !slices.Contains(orgs, org) {
		t.Errorf("the Organization is not in the round when its job has ended on the other server (no wake was applied by a pass): %v, %v", orgs, terr)
	}
	if err = w.cell.SetLimit(ctx, one.Organization(), tenancy.LimitRunningJobs, 5); err != nil {
		t.Fatal(err)
	}
	// A job whose time has come, but that nobody has promoted: the visit that follows at once leaves it, since the visit before it has
	// just promoted what was due; and it takes the limit as it is now, not as it was.
	w.enqueue(one, "one", "later", Delay(time.Second))
	w.clock.Advance(2 * time.Second)
	next, err := holder.visit(ctx, org, 3)
	if err != nil || len(next) != 2 {
		t.Errorf("the visit that follows at once claimed %d jobs, want the two that were ready: it promoted again, or used the old limit (%v)", len(next), err)
	}
}

// A limit lowered while jobs run is the one the end of a job goes by: when the last jobs that kept the Organization over its new limit
// end, the Organization is put back in the round, though the limit the jobs were claimed under would not have said so.
func TestLoweringAnOrganizationsLimitDoesNotLoseTheWakeWhenTheJobsThatKeptItFullEnd(t *testing.T) {
	var ran atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "five", noteless(&ran), KindOptions{}) }, nil)
	ctx := t.Context()
	org := w.org("lowered")
	id := org.Organization().ID()
	if err := w.cell.SetLimit(ctx, org.Organization(), tenancy.LimitRunningJobs, 5); err != nil {
		t.Fatal(err)
	}
	w.enqueueMany(org, "five", 8)
	cs, err := w.q.visitMany(ctx, id, 5)
	if err != nil || len(cs) != 5 {
		t.Fatalf("claimed %d jobs, %v, want five", len(cs), err)
	}
	if err = w.cell.SetLimit(ctx, org.Organization(), tenancy.LimitRunningJobs, 2); err != nil {
		t.Fatal(err)
	}
	other := w.another("other", nil)
	other.execute(ctx, ctx, cs[0])
	// A visit finds the Organization over its new limit and leaves it full.
	if got, verr := w.q.visitMany(ctx, id, 1); verr != nil || len(got) != 0 {
		t.Fatalf("a visit over the new limit claimed %d jobs, %v", len(got), verr)
	}
	for _, c := range cs[1:4] {
		other.execute(ctx, ctx, c)
	}
	if orgs, terr := other.takeTurns(ctx); terr != nil || !slices.Contains(orgs, id) {
		t.Errorf("the Organization is not in the round after the jobs that kept it over its new limit ended: %v, %v", orgs, terr)
	}
}

// serverRows is how many rows of servers the cell holds, alive or not.
func serverRows(t *testing.T, w *world) int {
	t.Helper()
	return serverRowsAt(t.Context(), t, w)
}

// serverRowsAt is serverRows for code that has a context of its own to pass.
func serverRowsAt(ctx context.Context, t *testing.T, w *world) int {
	t.Helper()
	var n int64
	if err := admin.ReadGlobal(ctx, w.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		n, err = claimdb.New(tx).CountServers(ctx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return int(n)
}

// An Organization that is ready in the part of a server that never visits (every worker in a long job) is visited by the other
// servers though their own parts always have somebody ready: every stealEvery-th batch is of the whole round, from a place of its own
// that starts anywhere, and a batch is batchSize Organizations, so the bound is stealEvery batches for each batchSize Organizations
// ready in the round (here two, so one steal batch).
func TestAnOrganizationReadyInThePartOfABusyServerIsVisitedByAnotherWithinAFewBatches(t *testing.T) {
	w := newWorld(t, func(w *world) { register(t, w, "quick", noteless(new(atomic.Int64)), KindOptions{}) }, nil)
	busy, other := w.q, w.another("other", nil)
	busy.useShare(0, 2)
	other.useShare(1, 2)
	victim := w.orgInPart(0, 2, "stranded")
	own := w.orgInPart(1, 2, "own")
	w.enqueue(victim, "quick", "x")
	w.enqueue(own, "quick", "y")
	ctx := t.Context()
	const bound = stealEvery // two Organizations are ready: one steal batch holds both
	for batch := 1; batch <= bound; batch++ {
		orgs, err := other.takeTurns(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(orgs, victim.Organization().ID()) {
			if batch != bound {
				t.Errorf("the other server read the busy server's part in batch %d, before its turn to", batch)
			}
			return
		}
	}
	t.Errorf("the Organization in the busy server's part was not in any of the other server's first %d batches", stealEvery)
}

// One Organization with more old wakes than a read returns, and whose row is held so they cannot be applied, does not keep the other
// Organizations' old wakes from being applied: the reads move on past what they have read.
func TestAnOrganizationWhoseOldWakesCannotBeAppliedDoesNotHideTheOthers(t *testing.T) {
	var ran atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "quick", noteless(&ran), KindOptions{}) }, nil)
	other := w.another("other", nil)
	other.useShare(1, 2)
	hog := w.orgInPart(0, 2, "hog")
	victim := w.orgInPart(0, 2, "victim")
	w.enqueue(hog, "quick", "first")
	ctx := t.Context()
	locked, release := make(chan struct{}), make(chan struct{})
	holder := spawn.Go(ctx, "holds the row", func(ctx context.Context) error {
		return tenancy.InOrg(ctx, hog, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			if _, err := jobsdb.New(tx).LockOrganization(ctx, hog.Organization().ID()); err != nil {
				return err
			}
			close(locked)
			<-release
			return nil
		})
	})
	<-locked
	for i := range staleRows + 44 {
		w.enqueueQuietly(hog, "quick", i)
	}
	w.clock.Advance(time.Millisecond)
	w.enqueueQuietly(victim, "quick", "v")
	w.clock.Advance(time.Hour)
	// Two sweeps read the hog's rows and then the victim's, whatever the hog's row does.
	for range 2 {
		if _, err := other.sweepWakes(ctx); err != nil {
			t.Fatal(err)
		}
	}
	got, err := other.visit(ctx, victim.Organization().ID())
	close(release)
	if werr := holder.Wait(ctx); werr != nil {
		t.Fatal(werr)
	}
	if err != nil || got == nil {
		t.Errorf("the other Organization's old wake was not applied behind the held one's: %v, %v", got, err)
	}
}

// A park that finds the Organization no longer suspended (it resumed while the park waited) leaves it and its wakes as they are.
func TestAParkOfAnOrganizationThatHasResumedKeepsItsWakes(t *testing.T) {
	var ran atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "quick", noteless(&ran), KindOptions{}) }, func(c *Config) { c.Hold = time.Hour })
	ctx := t.Context()
	a := w.org("resumed")
	w.enqueueQuietly(a, "quick", "x")
	if err := w.q.parkOrganization(ctx, a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	if n, err := w.q.sweepWakes(ctx); err != nil || n != 1 {
		t.Fatalf("the wake of the Organization that was not suspended was removed by the park: %d, %v", n, err)
	}
	if got := w.drain(w.q); got != 1 {
		t.Errorf("ran %d jobs, want the one of the Organization that was never suspended", got)
	}
}
