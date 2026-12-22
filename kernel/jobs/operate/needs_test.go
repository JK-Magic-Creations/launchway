package operate

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

func never() bool  { return false }
func always() bool { return true }

// has makes a server that has what have says, as Config.Has.
func has(have func() bool) func(*Config) {
	return func(c *Config) { c.Has = map[string]func() bool{"disk": have} }
}

// needsWorld is a world whose own server has no disk, with a kind any server can run and one that needs the disk, each counting its runs
// and the attempts it was run at.
type needsWorld struct {
	*world
	plain, disk atomic.Int64
	attempts    atomic.Int64
}

func newNeedsWorld(t *testing.T, tune func(*Config)) *needsWorld {
	t.Helper()
	n := &needsWorld{}
	n.world = newWorldIn(t, wall.Pool{MaxConns: 40}, func(w *world) {
		register(t, w, "plain", noteless(&n.plain), KindOptions{})
		register(t, w, "disk", func(_ context.Context, _ tenancy.Tx, lease Lease, _ []byte) error {
			n.disk.Add(1)
			n.attempts.Store(int64(lease.Attempt))
			return nil
		}, KindOptions{Needs: "disk"})
	}, func(c *Config) {
		has(never)(c)
		if tune != nil {
			tune(c)
		}
	})
	return n
}

// roundOf is the Organization's row of the round.
func (n *needsWorld) roundOf(scope tenancy.Scope) (needsRow, bool) {
	n.t.Helper()
	var row needsRow
	found := false
	err := admin.ReadGlobal(n.t.Context(), n.cell, func(ctx context.Context, tx tenancy.Tx) error {
		cq := claimdb.New(tx)
		orgs, err := cq.FirstOrganizations(ctx, claimdb.FirstOrganizationsParams{Parts: 1})
		if err != nil {
			return err
		}
		needing, err := cq.NextNeeding(ctx, claimdb.NextNeedingParams{Has: []int32{needCode("disk")}, Parts: 1})
		if err != nil {
			return err
		}
		id := scope.Organization().ID()
		row.ready = slices.ContainsFunc(orgs, func(r claimdb.FirstOrganizationsRow) bool { return r.OrganizationID == id })
		row.needs = slices.ContainsFunc(needing, func(r claimdb.NextNeedingRow) bool { return r.OrganizationID == id })
		found = row.ready || row.needs
		return nil
	})
	if err != nil {
		n.t.Fatal(err)
	}
	return row, found
}

type needsRow struct{ ready, needs bool }

// A server leaves the jobs it cannot run to one that can, runs the others whatever their order, and does not come back to an Organization
// whose ready jobs are all for another server.
func TestAServerClaimsOnlyTheJobsItCanRun(t *testing.T) {
	w := newNeedsWorld(t, nil)
	git := w.another("git", has(always))
	org := w.org("needs-a")
	w.enqueueMany(org, "disk", 40, Priority(5))
	w.enqueueMany(org, "plain", 3)
	if ran := w.drain(w.q); ran != 3 || w.plain.Load() != 3 || w.disk.Load() != 0 {
		t.Fatalf("the server with no disk ran %d jobs (%d of the disk), want the 3 any server can run", ran, w.disk.Load())
	}
	if row, _ := w.roundOf(org); row != (needsRow{needs: true}) {
		t.Fatalf("the Organization is %+v in the round, want before the servers with a disk alone", row)
	}
	visits := w.obs.roundCount("claim")
	for range 20 {
		w.step(w.q)
	}
	if again := w.obs.roundCount("claim"); again != visits {
		t.Errorf("the server with no disk visited the Organization %d times for jobs it cannot run", again-visits)
	}
	if ran := w.drain(git); ran != 40 || w.disk.Load() != 40 {
		t.Fatalf("the server with the disk ran %d jobs, want 40", ran)
	}
	if w.attempts.Load() != 1 {
		t.Errorf("the last ran at attempt %d, want the first", w.attempts.Load())
	}
	w.clock.Advance(time.Minute) // past the leases, whose end is what the row waits for
	w.step(w.q)
	if n := jobOrgRows(t, w.world); n != 0 {
		t.Errorf("%d Organizations left in the round", n)
	}
}

// A job goes before one of lower priority whether or not it needs something, on a server that can run both.
func TestAServerThatHasEverythingRunsByPriorityAcrossNeeds(t *testing.T) {
	var order []string
	w := newWorld(t, func(w *world) {
		for _, kind := range []string{"plain", "disk"} {
			opts := KindOptions{}
			if kind == "disk" {
				opts.Needs = "disk"
			}
			register(t, w, kind, func(_ context.Context, _ tenancy.Tx, _ Lease, payload []byte) error {
				order = append(order, string(payload))
				return nil
			}, opts)
		}
	}, nil)
	org := w.org("needs-order")
	w.enqueue(org, "plain", 1, Priority(1))
	w.enqueue(org, "disk", 3, Priority(3))
	w.enqueue(org, "plain", 2, Priority(2))
	w.enqueue(org, "disk", 0)
	w.drain(w.q)
	if want := []string{"3", "2", "1", "0"}; !slices.Equal(order, want) {
		t.Errorf("ran in the order %v, want %v", order, want)
	}
}

// A server that gets what it lacked (a disk that is checked first) begins to claim then, and what waited has all its attempts.
func TestAServerThatGetsWhatItLackedClaimsThen(t *testing.T) {
	w := newNeedsWorld(t, nil)
	var ready atomic.Bool
	git := w.another("git", has(ready.Load))
	w.enqueue(w.org("needs-late"), "disk", nil)
	for range 30 {
		w.step(git)
		w.step(w.q)
	}
	if w.disk.Load() != 0 {
		t.Fatal("a job ran on a server whose disk was not ready")
	}
	ready.Store(true)
	if ran := w.step(git); ran != 1 || w.attempts.Load() != 1 {
		t.Errorf("once it was ready it ran %d jobs, at attempt %d, want 1 at the first", ran, w.attempts.Load())
	}
}

// When no server that is alive has what a job needs, the operator is told so by name, with how many Organizations wait, and the job has
// used no attempt when one comes. A server of an older build may have it, so while one is alive nothing is said to be missing.
func TestJobsNoServerCanRunWaitAndAreToldByName(t *testing.T) {
	w := newNeedsWorld(t, nil)
	ctx := t.Context()
	for i := range 3 {
		w.enqueue(w.org("needs-none-"+strconv.Itoa(i)), "disk", nil)
	}
	alive := func(name string, have []int32) {
		t.Helper()
		if err := testGlobal(t, w.world, func(ctx context.Context, tx tenancy.Tx) error {
			return claimdb.New(tx).RegisterServer(ctx, claimdb.RegisterServerParams{ID: uuid.New(), Name: name, Now: w.q.now(), Has: have})
		}); err != nil {
			t.Fatal(err)
		}
	}
	if err := w.q.refreshPeers(ctx, false); err != nil {
		t.Fatal(err)
	}
	w.drain(w.q)
	told := func() []Unserved {
		t.Helper()
		out, err := w.q.unservedNow(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	if got := told(); !slices.Equal(got, []Unserved{{Need: "disk", Organizations: 3}}) {
		t.Fatalf("told %+v, want the disk, for 3 Organizations", got)
	}
	w.clock.Advance(time.Second)
	if got := told(); len(got) != 1 || got[0].For != time.Second {
		t.Errorf("told %+v a second later, want for a second", got)
	}
	alive("older", nil)
	if got := told(); len(got) != 0 {
		t.Errorf("told %+v while a server that does not say what it has is alive", got)
	}
	alive("older", []int32{})
	if got := told(); len(got) != 1 {
		t.Errorf("told %+v with no server that has it", got)
	}
	git := w.another("git", has(always))
	if err := git.refreshPeers(ctx, false); err != nil {
		t.Fatal(err)
	}
	if got := told(); len(got) != 0 {
		t.Errorf("told %+v once a server has it", got)
	}
	if ran := w.drain(git); ran != 3 || w.attempts.Load() != 1 {
		t.Errorf("ran %d jobs, the last at attempt %d, want 3 at the first", ran, w.attempts.Load())
	}
}

// A job a server of an older build made does not say what it needs. The first server that claims it and cannot run it says so, without a
// wait and without using an attempt.
func TestAJobAnOlderBuildMadeIsHandedToAServerThatCanRunIt(t *testing.T) {
	w := newNeedsWorld(t, nil)
	git := w.another("git", has(always))
	org := w.org("needs-old")
	id := w.enqueue(org, "disk", nil)
	// What the older build's insert and wake leave.
	if err := tenancy.InOrg(t.Context(), org, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		jq := jobsdb.New(tx)
		row, err := jq.ClaimJobs(ctx, jobsdb.ClaimJobsParams{OrgID: org.Organization().ID(), Now: w.q.now(), LeaseMs: 1000, LeasedBy: "x", Batch: 1, Has: []int32{needCode("disk")}})
		if err != nil || len(row) != 1 {
			return errors.Join(err, errors.New("no job to make old"))
		}
		if _, err = jq.NeedJob(ctx, jobsdb.NeedJobParams{OrgID: org.Organization().ID(), ID: id, Fence: row[0].Fence, Now: w.q.now()}); err != nil {
			return err
		}
		return w.q.wake(ctx, jq, org.Organization().ID(), true, false, nil, 0)
	}); err != nil {
		t.Fatal(err)
	}
	if ran := w.step(w.q); ran != 1 || w.disk.Load() != 0 || w.obs.count(Released) != 1 {
		t.Fatalf("the server with no disk claimed %d, ran %d and handed on %d, want it claimed once and handed on", ran, w.disk.Load(), w.obs.count(Released))
	}
	if ran := w.drain(w.q); ran != 0 {
		t.Errorf("it claimed the job again (%d times)", ran)
	}
	if ran := w.step(git); ran != 1 || w.attempts.Load() != 1 {
		t.Errorf("the server with the disk ran %d, at attempt %d, want 1 at the first", ran, w.attempts.Load())
	}
}

// While a server of an older build is alive, which finds an Organization only when it is due, one whose jobs all need something comes up
// for a look every second; else once a minute.
func TestAnOlderBuildFindsTheJobsThatNeedSomething(t *testing.T) {
	w := newNeedsWorld(t, nil)
	ctx := t.Context()
	org := w.org("needs-look")
	dueAfter := func(d time.Duration) bool {
		t.Helper()
		var due bool
		at := w.clock.Now().Add(d)
		if err := admin.ReadGlobal(ctx, w.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
			due, err = claimdb.New(tx).HasDue(ctx, &at)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return due
	}
	w.enqueue(org, "disk", nil) // the servers that are alive are not read yet: one may be of an older build
	if !dueAfter(time.Second) {
		t.Error("the Organization is not due a second later while an older build may be alive")
	}
	if err := w.q.refreshPeers(ctx, false); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(time.Second)
	w.step(w.q)
	if dueAfter(time.Minute-time.Second) || !dueAfter(time.Minute) {
		t.Error("with no older build alive the Organization is not due once a minute")
	}
}

// At its limit an Organization is before no server, whatever its jobs need, and a job that ends puts it back before the server that can run
// the next.
func TestAnOrganizationAtItsLimitWaitsForAJobToEndWhateverItsJobsNeed(t *testing.T) {
	w := newNeedsWorld(t, nil)
	git := w.another("git", has(always))
	org := w.org("needs-full")
	if err := w.cell.SetLimit(t.Context(), org.Organization(), tenancy.LimitRunningJobs, 1); err != nil {
		t.Fatal(err)
	}
	w.enqueueMany(org, "disk", 3)
	c, err := git.visit(t.Context(), org.Organization().ID())
	if err != nil || c == nil {
		t.Fatalf("claimed %v: %v", c, err)
	}
	if row, found := w.roundOf(org); found {
		t.Errorf("at its limit the Organization is %+v in the round", row)
	}
	w.enqueue(org, "disk", nil)
	if row, found := w.roundOf(org); found {
		t.Errorf("a new job put an Organization at its limit in the round: %+v", row)
	}
	git.execute(t.Context(), t.Context(), c)
	w.step(w.q)
	if ran := w.drain(git); ran != 3 {
		t.Errorf("%d jobs ran after the first ended, want 3", ran)
	}
}

// A schedule of an Organization whose kind needs something runs, every time, on a server that has it.
func TestARecurringKindThatNeedsSomethingRunsOnAServerThatHasIt(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) {
		register(t, w, "disk", noteless(&runs), KindOptions{Needs: "disk"})
		if err := w.reg.EveryOrganization("disk", time.Minute); err != nil {
			t.Fatal(err)
		}
	}, has(never))
	git := w.another("git", has(always))
	org := w.org("needs-every")
	if err := tenancy.InOrg(t.Context(), org, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return w.q.Subscribe(ctx, tx, org, "disk")
	}); err != nil {
		t.Fatal(err)
	}
	for i := range 3 {
		w.clock.Advance(2 * time.Minute)
		if ran := w.drain(w.q); ran != 0 {
			t.Fatalf("the server with no disk ran %d", ran)
		}
		if ran := w.drain(git); ran != 1 {
			t.Fatalf("period %d ran %d times on the server with the disk, want once", i, ran)
		}
	}
}

// A suspended Organization with a job that needs something is left alone by the server that could run it, as any suspended one.
func TestASuspendedOrganizationWhoseJobsNeedSomethingIsLeftAlone(t *testing.T) {
	w := newNeedsWorld(t, nil)
	git := w.another("git", has(always))
	org := w.org("needs-suspended")
	w.enqueue(org, "disk", nil)
	if _, err := w.cell.Suspend(t.Context(), org.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		w.step(git)
	}
	if n := w.obs.roundCount("hold"); n != 1 {
		t.Errorf("the suspended Organization was visited %d times, want once", n)
	}
}

func TestAConfigurationThatLeavesOutANeedIsRefused(t *testing.T) {
	w := newNeedsWorld(t, nil)
	cfg := w.q.cfg
	cfg.Has = map[string]func() bool{"other": always}
	if _, err := NewQueue(cfg); !errors.Is(err, ErrInvalid) {
		t.Errorf("a server that does not say whether it has the disk: %v", err)
	}
	reg := NewRegistry()
	if err := reg.register("bad", noteless(new(atomic.Int64)), KindOptions{Needs: "No Name"}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a need with no plain name: %v", err)
	}
}

// startFor starts a server and returns what stops it.
func startFor(t *testing.T, q *Queue) (stop func()) {
	t.Helper()
	r, err := q.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	return func() {
		if serr := r.Stop(t.Context()); serr != nil {
			t.Error(serr)
		}
	}
}

// Two servers of which one has the disk, at the pace a server runs at (a poll a second): two hundred Organizations each make a job that
// needs it, one after the other, and none waits for more than a second, in the best of three rounds. (The wait is the time from when the job was ready to its claim, by
// the database's clock, as the observer is told.)
func TestNoJobWaitsLongForTheOnlyServerThatCanRunIt(t *testing.T) {
	const jobs = 200
	w := newNeedsWorld(t, func(c *Config) { c.StateClock, c.Poll, c.Tick = nil, time.Second, time.Second })
	git := w.another("git", func(c *Config) { has(always)(c); c.StateClock, c.Poll, c.Tick = nil, time.Second, time.Second })
	scopes := make([]tenancy.Scope, jobs)
	for i := range scopes {
		scopes[i] = w.org("needs-wait-" + strconv.Itoa(i))
	}
	w.obs.target, w.obs.done = jobs, make(chan struct{})
	stopOrdinary, stopGit := startFor(t, w.q), startFor(t, git)
	defer stopOrdinary()
	defer stopGit()
	longest := time.Duration(0)
	for round := range int64(3) { // a machine busy with other work can hold up one round; what is wrong in the queue holds up each
		w.obs.mu.Lock()
		w.obs.longestWait = 0
		w.obs.mu.Unlock()
		for _, s := range scopes {
			w.enqueueQuietly(s, "disk", nil)
		}
		await(t.Context(), t, "every job to run", func(context.Context) bool { return w.disk.Load() == (round+1)*jobs })
		w.obs.mu.Lock()
		longest = w.obs.longestWait
		w.obs.mu.Unlock()
		t.Logf("round %d: the longest wait was %s", round+1, longest)
		if longest <= time.Second {
			break
		}
	}
	if longest > time.Second {
		t.Errorf("in each of three rounds a job waited more than a second for the server that can run it, in the last %s", longest)
	}
	if n := w.obs.count(Retried) + w.obs.count(Released); n != 0 {
		t.Errorf("%d jobs were tried where they could not run", n)
	}
}

// A schedule of the cell that prefers a server with something is left to such a server while one is alive, and runs on any other when none is.
func TestAScheduleIsLeftToTheServerItPrefersWhileOneIsAlive(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) {
		if err := w.reg.Every("tidy", time.Minute, func(context.Context, Lease) error { runs.Add(1); return nil }); err != nil {
			t.Fatal(err)
		}
		if err := w.reg.Prefer("tidy", "disk"); err != nil {
			t.Fatal(err)
		}
		if err := w.reg.Prefer("nothing", "disk"); !errors.Is(err, ErrInvalid) {
			t.Errorf("a preference of a schedule there is none of: %v", err)
		}
	}, has(never))
	git := w.another("git", has(always))
	if err := w.q.registerSchedules(t.Context()); err != nil {
		t.Fatal(err)
	}
	fires := func(q *Queue) bool {
		t.Helper()
		before := runs.Load()
		r := w.runner(q)
		if err := r.fireSchedules(t.Context(), t.Context(), t.Context()); err != nil {
			t.Fatal(err)
		}
		r.settle(t)
		return runs.Load() != before
	}
	if err := errors.Join(git.refreshPeers(t.Context(), false), w.q.refreshPeers(t.Context(), false)); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(time.Minute + time.Second)
	if fires(w.q) {
		t.Error("a server without the disk ran the schedule while one that has it is alive")
	}
	if !fires(git) {
		t.Error("the server with the disk did not run the schedule")
	}
	w.clock.Advance(time.Minute + time.Second) // the server with the disk was last seen a minute ago
	if err := w.q.refreshPeers(t.Context(), false); err != nil {
		t.Fatal(err)
	}
	if !fires(w.q) {
		t.Error("with no server that has the disk alive the schedule does not run")
	}
}
