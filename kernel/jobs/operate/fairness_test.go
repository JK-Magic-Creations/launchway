package operate

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// enqueueMany adds n jobs of the kind to the Organization in one transaction.
func (w *world) enqueueMany(scope tenancy.Scope, kind string, n int, opts ...Option) {
	w.t.Helper()
	payloads := make([]any, n)
	for i := range payloads {
		payloads[i] = i
	}
	err := tenancy.InOrg(w.t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		ids, err := w.q.EnqueueMany(ctx, tx, scope, kind, payloads, opts...)
		if err == nil && len(ids) != n {
			w.t.Errorf("EnqueueMany returned %d ids for %d jobs", len(ids), n)
		}
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	w.wakeUp(scope)
}

// perOrg counts the runs of a kind for each Organization.
type perOrg struct {
	mu   sync.Mutex
	runs map[uuid.UUID]int
}

func (p *perOrg) handler(_ context.Context, _ tenancy.Tx, lease Lease, _ []byte) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.runs[lease.Scope.Organization().ID()]++
	return nil
}

func (p *perOrg) of(id uuid.UUID) int {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.runs[id]
}

func TestSmallOrganizationsFinishWhileOneOrganizationHoldsAHundredThousandJobs(t *testing.T) {
	counts := &perOrg{runs: map[uuid.UUID]int{}}
	w := newWorld(t, func(w *world) { register(t, w, "tick", counts.handler, KindOptions{}) }, nil)
	big := w.org("fair-big")
	for range 10 {
		w.enqueueMany(big, "tick", 10000)
	}
	small := make([]tenancy.Scope, 99)
	for i := range small {
		small[i] = w.org("fair-small-" + string(rune('a'+i/26)) + string(rune('a'+i%26)))
		w.enqueueMany(small[i], "tick", 10)
	}
	claims := 0
	for {
		done := true
		for _, s := range small {
			if counts.of(s.Organization().ID()) < 10 {
				done = false
				break
			}
		}
		if done {
			break
		}
		claims += w.step(w.q)
		if claims > 5000 {
			t.Fatalf("the small Organizations are not done after %d claims", claims)
		}
	}
	// 99 Organizations with 10 jobs each is 990 claims; the big one takes a turn in each round of 100, so about ten more,
	// and never a share of the round that grows with its backlog.
	bigRuns := counts.of(big.Organization().ID())
	if bigRuns > 20 {
		t.Errorf("the big Organization ran %d jobs while the small ones finished; its backlog took the round", bigRuns)
	}
	t.Logf("the small Organizations finished after %d claims; the big one ran %d", claims, bigRuns)
}

func TestASuspendedOrganizationsJobsWaitAndRunAfterItResumes(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, func(c *Config) { c.Hold = 10 * time.Second })
	a, b := w.org("susp-a"), w.org("susp-b")
	w.enqueue(a, "note", `"a"`)
	w.enqueue(b, "note", `"b"`)
	if _, err := w.cell.Suspend(t.Context(), a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	if n := w.drain(w.q); n != 1 {
		t.Fatalf("ran %d jobs while one Organization was suspended, want only the other's", n)
	}
	if len(notes(t, a)) != 0 || len(notes(t, b)) != 1 {
		t.Errorf("notes: a %d, b %d", len(notes(t, a)), len(notes(t, b)))
	}
	if _, err := w.cell.Resume(t.Context(), a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(11 * time.Second)
	if n := w.drain(w.q); n != 1 || len(notes(t, a)) != 1 {
		t.Errorf("after resuming ran %d, %d notes", n, len(notes(t, a)))
	}
	if st := w.stats(a); st != (Stats{}) {
		t.Errorf("left behind: %+v", st)
	}
}

func TestADeletingOrganizationsJobsAreNotRunAndAreSweptAway(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
	a, b := w.org("del-a"), w.org("del-b")
	w.enqueue(a, "note", `"a"`)
	w.enqueue(a, "note", `"a2"`)
	w.enqueue(b, "note", `"b"`)
	if _, err := w.cell.BeginDeletion(t.Context(), a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	if n := w.drain(w.q); n != 1 || runs.Load() != 1 {
		t.Fatalf("ran %d jobs, want only the other Organization's", n)
	}
	res, err := w.cell.Sweep(t.Context(), a.Organization().ID(), admin.SweepOptions{})
	if err != nil || !res.Done || res.Removed < 2 {
		t.Fatalf("sweep: %+v, %v (the two jobs are rows of the Organization and go with it)", res, err)
	}
	// The round forgets the gone Organization; the other one is untouched.
	w.drain(w.q)
	var has bool
	if err = admin.ReadGlobal(t.Context(), w.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		has, err = hasWork(ctx, w.q, tx)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if has {
		t.Error("the round still has work after everything ran and the Organization was swept")
	}
}

func TestAJobClaimedJustBeforeSuspensionIsHandedBackWithItsAttemptAndRunsOnce(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, func(c *Config) { c.Hold = time.Second })
	a := w.org("claimed-a")
	w.enqueue(a, "note", `"a"`, MaxAttempts(1))
	c := claimFrom(t, w.q)
	if _, err := w.cell.Suspend(t.Context(), a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	// The handler's transaction is refused: the Organization is suspended. The job is not failed, and nothing ran.
	if w.q.execute(t.Context(), t.Context(), c); runs.Load() != 0 || w.obs.count(Held) != 1 || w.obs.count(Failed) != 0 {
		t.Fatalf("runs %d, held %d, failed %d", runs.Load(), w.obs.count(Held), w.obs.count(Failed))
	}
	w.q.payOwed(t.Context())
	// The hand-back is a write, which the suspended Organization refuses: the claim stays running, with no handler, for as long as
	// the suspension lasts.
	if s := w.stats(a); s.Running != 1 || s.Pending != 0 {
		t.Fatalf("while suspended: %d running, %d pending; want the claim still running", s.Running, s.Pending)
	}
	if _, err := w.cell.Resume(t.Context(), a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	w.q.payOwed(t.Context())
	if s := w.stats(a); s.Running != 0 || s.Pending != 1 {
		t.Fatalf("after resuming and one payment of what is owed: %d running, %d pending; want the claim handed back", s.Running, s.Pending)
	}
	w.clock.Advance(time.Minute)
	if n := w.drain(w.q); n != 1 || runs.Load() != 1 || len(notes(t, a)) != 1 {
		t.Errorf("after resuming ran %d jobs, %d runs, %d notes", n, runs.Load(), len(notes(t, a)))
	}
	if st := w.stuck(a); len(st) != 0 {
		t.Errorf("the job is stuck: %+v", st)
	}
}

// attemptsSeen is a handler that writes a note and keeps the attempt of each run it was given.
func attemptsSeen(mu *sync.Mutex, seen *[]int) txHandler {
	return func(ctx context.Context, tx tenancy.Tx, lease Lease, payload []byte) error {
		mu.Lock()
		*seen = append(*seen, lease.Attempt)
		mu.Unlock()
		return addNote(ctx, tx, lease.Scope, string(payload))
	}
}

// A claim held back by a suspension and handed back at the resume runs as the attempt it was claimed as: the hand-back does not use
// up one of the job's attempts (LEASE-8).
func TestAClaimHeldBackBySuspensionKeepsItsAttemptWhenHandedBackAtResume(t *testing.T) {
	var mu sync.Mutex
	var seen []int
	w := newWorld(t, func(w *world) { register(t, w, "note", attemptsSeen(&mu, &seen), KindOptions{}) }, func(c *Config) { c.Hold = time.Second })
	a := w.org("attempt-a")
	w.enqueue(a, "note", `"a"`)
	c := claimFrom(t, w.q)
	if _, err := w.cell.Suspend(t.Context(), a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	if w.q.execute(t.Context(), t.Context(), c); w.obs.count(Held) != 1 {
		t.Fatalf("held %d, want 1", w.obs.count(Held))
	}
	if _, err := w.cell.Resume(t.Context(), a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	w.q.payOwed(t.Context())
	w.clock.Advance(time.Minute)
	if n := w.drain(w.q); n != 1 {
		t.Fatalf("ran %d jobs after resuming, want 1", n)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(seen) != 1 || seen[0] != 1 {
		t.Errorf("attempts of the runs: %v, want one run as attempt 1", seen)
	}
}

// When the server that held a claim back stops while the Organization is suspended, nobody hands the claim back: after the resume
// the first visit finds its lease ended and expires it, which counts the attempt the claim began, and the job runs as its next
// attempt. A job with no attempt left is failed instead, without its handler having run (LEASE-8).
func TestAClaimHeldBackByAServerThatStoppedDuringTheSuspensionIsExpiredAfterTheResume(t *testing.T) {
	for _, c := range []struct {
		name     string
		attempts int
		runs     []int
	}{{"attempts left", DefaultMaxAttempts, []int{2}}, {"no attempt left", 1, nil}} {
		t.Run(c.name, func(t *testing.T) {
			var mu sync.Mutex
			var seen []int
			tune := func(c *Config) {
				c.Hold = time.Second
				c.Lease = 30 * time.Second
				c.Retry = Retry{Base: time.Second, Limit: time.Second}
			}
			w := newWorld(t, func(w *world) { register(t, w, "note", attemptsSeen(&mu, &seen), KindOptions{}) }, tune)
			a := w.org("gone-" + strconv.Itoa(c.attempts))
			w.enqueue(a, "note", `"a"`, MaxAttempts(c.attempts))
			claim := claimFrom(t, w.q)
			if _, err := w.cell.Suspend(t.Context(), a.Organization().ID()); err != nil {
				t.Fatal(err)
			}
			// The first server holds the claim back, then stops for good: what it owes is never paid.
			w.q.execute(t.Context(), t.Context(), claim)
			if _, err := w.cell.Resume(t.Context(), a.Organization().ID()); err != nil {
				t.Fatal(err)
			}
			second := w.another("second", tune)
			if n := w.drain(second); n != 0 {
				t.Fatalf("a claim under a live lease was taken: ran %d", n)
			}
			w.clock.Advance(31 * time.Second)
			w.drain(second) // finds the lease ended
			w.clock.Advance(2 * time.Second)
			w.drain(second)
			mu.Lock()
			defer mu.Unlock()
			if len(seen) != len(c.runs) || (len(seen) == 1 && seen[0] != c.runs[0]) {
				t.Errorf("attempts of the runs: %v, want %v", seen, c.runs)
			}
			if s := w.stats(a); s.Running != 0 || s.Failed != int64(1-len(c.runs)) {
				t.Errorf("after the resume: %+v", s)
			}
		})
	}
}

func TestTheSweepScheduleTakesADeletingOrganizationToDeletedWithAllItsJobsGone(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) {
		register(t, w, "note", noteHandler(&runs), KindOptions{})
		if err := SweepDeletions(w.reg, w.cell, time.Minute); err != nil {
			t.Fatal(err)
		}
	}, nil)
	a, b := w.org("sweep-a"), w.org("sweep-b")
	w.enqueueMany(a, "note", 30)
	w.enqueue(a, "note", `"later"`, Delay(time.Hour))
	w.enqueue(b, "note", `"b"`)
	if _, err := w.cell.BeginDeletion(t.Context(), a.Organization().ID()); err != nil {
		t.Fatal(err)
	}
	r := w.runner(w.q)
	w.clock.Advance(61 * time.Second)
	ctx := t.Context()
	if err := r.fireSchedules(ctx, ctx, ctx); err != nil {
		t.Fatal(err)
	}
	r.settle(t)
	org, err := w.cell.GetByID(ctx, a.Organization().ID())
	if err != nil || org.State() != tenancy.Deleted {
		t.Fatalf("the Organization is %v after the sweep ran (%v)", org.State(), err)
	}
	if s := w.stats(b); s.Pending != 1 {
		t.Errorf("the other Organization's job was touched: %+v", s)
	}
	// Right after the sweep, before any worker has looked: the swept Organization's place in the round went with it.
	if n := jobOrgRows(t, w); n != 1 {
		t.Errorf("%d Organizations are in the round right after the sweep, want only the other one", n)
	}
	w.drain(w.q)
	if runs.Load() != 1 {
		t.Errorf("%d jobs ran, want only the other Organization's", runs.Load())
	}
	// The Organization that was swept has no place in the round; the other leaves it when its lease time passes with nothing to do.
	if n := jobOrgRows(t, w); n != 1 {
		t.Errorf("%d Organizations are in the round, want only the other one", n)
	}
	w.clock.Advance(time.Minute)
	w.drain(w.q)
	if n := jobOrgRows(t, w); n != 0 {
		t.Errorf("%d Organizations are still in the round", n)
	}
}
