package operate

import (
	"context"
	"errors"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

var errBoom = errors.New("boom")

// stats reads an Organization's numbers.
func (w *world) stats(scope tenancy.Scope) Stats {
	w.t.Helper()
	return w.statsAt(w.t.Context(), scope)
}

// statsAt is stats for code that has a context of its own to pass.
func (w *world) statsAt(ctx context.Context, scope tenancy.Scope) Stats {
	w.t.Helper()
	var s Stats
	err := tenancy.InOrg(ctx, scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		s, err = w.q.Stats(ctx, tx, scope)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

// stuck lists an Organization's failed and parked jobs.
func (w *world) stuck(scope tenancy.Scope) []Stuck {
	w.t.Helper()
	var s []Stuck
	err := tenancy.InOrg(w.t.Context(), scope, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		s, err = w.q.Stuck(ctx, tx, scope, uuid.Nil, 100)
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return s
}

func register(t *testing.T, w *world, kind string, h txHandler, opts KindOptions) {
	t.Helper()
	if err := w.reg.register(kind, h, opts); err != nil {
		t.Fatal(err)
	}
}

func TestEnqueueRollsBackWithTheCallersTransaction(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
	a := w.org("rollback-a")
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		if _, err := w.q.Enqueue(ctx, tx, a, "note", `"x"`); err != nil {
			return err
		}
		return errBoom
	})
	if !errors.Is(err, errBoom) {
		t.Fatalf("got %v", err)
	}
	if s := w.stats(a); s != (Stats{}) {
		t.Errorf("a rolled-back enqueue left %+v", s)
	}
	if n := w.step(w.q); n != 0 || runs.Load() != 0 {
		t.Errorf("a rolled-back job ran (%d, %d)", n, runs.Load())
	}
	if w.obs.rounds["take_turns"] != 0 {
		t.Errorf("the round was visited for a job that does not exist")
	}
}

func TestADedupKeyHoldsOneWaitingJobPerOrganizationAndKind(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) {
		register(t, w, "note", noteHandler(&runs), KindOptions{})
		register(t, w, "other", noteHandler(&runs), KindOptions{})
	}, nil)
	a, b := w.org("dedup-a"), w.org("dedup-b")
	first := w.enqueue(a, "note", `"x"`, DedupKey("k"))
	if again := w.enqueue(a, "note", `"y"`, DedupKey("k")); again != first {
		t.Errorf("the second enqueue made job %v, want the first %v", again, first)
	}
	if other := w.enqueue(a, "other", `"x"`, DedupKey("k")); other == first {
		t.Error("the same key in another kind is the same job")
	}
	if other := w.enqueue(b, "note", `"x"`, DedupKey("k")); other == first {
		t.Error("the same key in another Organization is the same job")
	}
	if s := w.stats(a); s.Pending != 2 {
		t.Errorf("Organization a holds %d pending jobs, want 2", s.Pending)
	}
	w.drain(w.q)
	if runs.Load() != 3 {
		t.Errorf("%d runs, want 3", runs.Load())
	}
	// A finished job no longer holds its key.
	if again := w.enqueue(a, "note", `"z"`, DedupKey("k")); again == first {
		t.Error("a finished job still holds its key")
	}
}

// claimRounds takes rounds visits to the round, claims what they give and does not run it: the jobs stay leased.
func (w *world) claimRounds(rounds int) []*claimed {
	w.t.Helper()
	ctx := w.t.Context()
	var held []*claimed
	for range rounds {
		orgs, err := takeTurnsApplied(ctx, w.q)
		if err != nil {
			w.t.Fatal(err)
		}
		for _, org := range orgs {
			c, err := w.q.visit(ctx, org)
			if err != nil {
				w.t.Fatal(err)
			}
			if c != nil {
				held = append(held, c)
			}
		}
	}
	return held
}

func TestAnOrganizationNeverRunsMoreJobsThanItsLimit(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
	a := w.org("limit-a")
	if err := w.cell.SetLimit(t.Context(), a.Organization(), tenancy.LimitRunningJobs, 2); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		w.enqueue(a, "note", `"x"`)
	}
	held := w.claimRounds(4)
	if len(held) != 2 {
		t.Fatalf("claimed %d jobs with a limit of 2", len(held))
	}
	if s := w.stats(a); s.Running != 2 || s.Pending != 3 {
		t.Errorf("stats %+v", s)
	}
	// Finishing one makes room for exactly one.
	w.q.execute(t.Context(), t.Context(), held[0])
	if n := len(w.claimRounds(4)); n != 1 {
		t.Errorf("claimed %d jobs after one finished, want 1", n)
	}
}

func TestAFailedJobWaitsForItsBackOffAndIsFailedForGoodAfterItsLastAttempt(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) {
		register(t, w, "bad", func(context.Context, tenancy.Tx, Lease, []byte) error {
			runs.Add(1)
			return errBoom
		}, KindOptions{})
	}, func(c *Config) { c.Retry = Retry{Base: time.Minute, Limit: time.Hour} })
	a := w.org("backoff-a")
	w.enqueue(a, "bad", nil, MaxAttempts(3))
	if n := w.drain(w.q); n != 1 {
		t.Fatalf("first drain ran %d", n)
	}
	// The first retry waits between half a minute and a minute (the jitter), and not less.
	w.clock.Advance(29 * time.Second)
	if n := w.drain(w.q); n != 0 {
		t.Fatalf("the job came back after 29 seconds")
	}
	w.clock.Advance(32 * time.Second)
	if n := w.drain(w.q); n != 1 {
		t.Fatalf("the job did not come back after a minute")
	}
	// The second retry waits one to two minutes.
	w.clock.Advance(59 * time.Second)
	if n := w.drain(w.q); n != 0 {
		t.Fatalf("the second retry came back after 59 seconds")
	}
	w.clock.Advance(62 * time.Second)
	if n := w.drain(w.q); n != 1 {
		t.Fatalf("the second retry did not come back after two minutes")
	}
	if runs.Load() != 3 {
		t.Errorf("%d runs, want 3", runs.Load())
	}
	st := w.stuck(a)
	if len(st) != 1 || st[0].State != "failed" || st[0].Attempts != 3 || st[0].Reason != testlib.ErrorText(errBoom) {
		t.Errorf("stuck: %+v", st)
	}
	w.clock.Advance(48 * time.Hour)
	if n := w.drain(w.q); n != 0 {
		t.Error("a failed job ran again")
	}
	if w.obs.count(Retried) != 2 || w.obs.count(Failed) != 1 {
		t.Errorf("outcomes: retried %d, failed %d", w.obs.count(Retried), w.obs.count(Failed))
	}
}

func TestAPoisonJobDoesNotBlockTheJobsBesideItAndItsErrorIsBounded(t *testing.T) {
	var good atomic.Int64
	w := newWorld(t, func(w *world) {
		register(t, w, "poison", func(context.Context, tenancy.Tx, Lease, []byte) error {
			return errors.New(strings.Repeat("é", 5000))
		}, KindOptions{})
		register(t, w, "good", noteHandler(&good), KindOptions{})
	}, nil)
	a := w.org("poison-a")
	w.enqueue(a, "poison", nil, MaxAttempts(1), Priority(10))
	for range 3 {
		w.enqueue(a, "good", `"x"`)
	}
	if n := w.drain(w.q); n != 4 {
		t.Fatalf("ran %d jobs, want 4", n)
	}
	if good.Load() != 3 {
		t.Errorf("good jobs ran %d times", good.Load())
	}
	st := w.stuck(a)
	if len(st) != 1 || len(st[0].Reason) > 2000 || len(st[0].Reason) < 1900 || !strings.HasPrefix(st[0].Reason, "é") {
		t.Errorf("the recorded error is %d bytes: %+v", len(st[0].Reason), st)
	}
}

func TestAJobOfAnUnknownKindOrVersionIsHandedBackForAnotherServerAndParkedWithAReasonWhenNoneCanRunIt(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{Version: 2, MinVersion: 2}) }, nil)
	a := w.org("park-a")
	w.enqueue(a, "ghost", `{}`)
	w.enqueue(a, "note", `"old"`, PayloadVersion(1))
	w.enqueue(a, "note", `"new"`, PayloadVersion(3))
	w.enqueue(a, "note", `"fit"`, PayloadVersion(2))
	w.drain(w.q)
	// A rolling deploy: the jobs are handed back, not parked, and the attempt did not count; a server that knows the kind runs it.
	if st := w.stuck(a); len(st) != 0 || w.stats(a).Scheduled != 3 {
		t.Fatalf("parked at once: %+v, %+v", st, w.stats(a))
	}
	reg := NewRegistry()
	if err := reg.register("ghost", noteHandler(&runs), KindOptions{}); err != nil {
		t.Fatal(err)
	}
	newer, err := NewQueue(Config{Cell: w.cell, Registry: reg, Crypt: w.keys, Recorder: recordtest.Memory(), Units: w.units, Clock: w.clock, StateClock: w.clock, Server: "newer", Poll: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	w.clock.Advance(31 * time.Second)
	w.drain(newer)
	if runs.Load() != 2 {
		t.Fatalf("the server that knows the kind ran %d jobs", runs.Load())
	}
	for range MaxHandBacks {
		w.clock.Advance(31 * time.Second)
		w.drain(w.q)
	}
	w.clock.Advance(31 * time.Second)
	w.drain(w.q)
	if runs.Load() != 2 {
		t.Errorf("%d runs, want only the version the handler understands", runs.Load())
	}
	st := w.stuck(a)
	if len(st) != 2 {
		t.Fatalf("parked %d jobs, want the 2 of a version nobody runs: %+v", len(st), st)
	}
	for _, s := range st {
		if s.State != "parked" || s.Reason == "" {
			t.Errorf("not parked with a reason: %+v", s)
		}
	}
	if w.obs.count(Parked) != 2 {
		t.Errorf("%d parked outcomes", w.obs.count(Parked))
	}
	if v := checkCounts(t, w, a); v.Parked != 2 {
		t.Errorf("%d parked jobs by the counts", v.Parked)
	}
}

func TestAHandlerThatPanicsFailsTheAttemptAndLeavesNoEffect(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) {
		register(t, w, "flaky", func(ctx context.Context, tx tenancy.Tx, lease Lease, _ []byte) error {
			if err := addNote(ctx, tx, lease.Scope, "effect"); err != nil {
				return err
			}
			if runs.Add(1) == 1 {
				panic("the handler fell over")
			}
			return nil
		}, KindOptions{})
	}, func(c *Config) { c.Retry = Retry{Base: time.Second, Limit: time.Second} })
	a := w.org("panic-a")
	w.enqueue(a, "flaky", nil)
	w.drain(w.q)
	if len(notes(t, a)) != 0 {
		t.Fatal("the effect of a panicking run was kept")
	}
	if w.obs.count(Retried) != 1 {
		t.Errorf("a panic was not counted as a failed attempt: %v", w.obs.finished)
	}
	w.clock.Advance(2 * time.Second)
	w.drain(w.q)
	if got := notes(t, a); len(got) != 1 {
		t.Errorf("%d notes after the retry, want exactly 1", len(got))
	}
}

// A worker that claimed a job and stopped (a crash) leaves a lease that ends; another server then runs the job once.
func TestAClaimedJobWhoseWorkerDiedIsRunAgainOnceAfterItsLeaseEnds(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) },
		func(c *Config) { c.Lease = 30 * time.Second; c.Retry = Retry{Base: time.Second, Limit: time.Second} })
	a := w.org("crash-a")
	w.enqueue(a, "note", `"x"`)
	ctx := t.Context()
	orgs, err := takeTurnsApplied(ctx, w.q)
	if err != nil || len(orgs) != 1 {
		t.Fatalf("%v %v", orgs, err)
	}
	if c, err := w.q.visit(ctx, orgs[0]); err != nil || c == nil {
		t.Fatalf("claim: %v %v", c, err)
	}
	// The worker is gone: nothing runs, nothing renews. Before the lease ends nobody can take the job.
	if n := w.drain(w.q); n != 0 {
		t.Fatal("a job under a live lease was taken")
	}
	w.clock.Advance(31 * time.Second)
	w.drain(w.q) // finds the lease ended and makes the job wait for its back-off
	w.clock.Advance(2 * time.Second)
	if n := w.drain(w.q); n != 1 {
		t.Fatalf("the job did not run again, ran %d", n)
	}
	if runs.Load() != 1 || len(notes(t, a)) != 1 {
		t.Errorf("effects: %d runs, %d notes, want 1 and 1", runs.Load(), len(notes(t, a)))
	}
}

// claimFrom claims the next job a queue can, in a few rounds, or returns nil.
func claimFrom(t *testing.T, q *Queue) *claimed {
	t.Helper()
	ctx := t.Context()
	for range 3 {
		orgs, err := takeTurnsApplied(ctx, q)
		if err != nil {
			t.Fatal(err)
		}
		for _, org := range orgs {
			c, err := q.visit(ctx, org)
			if err != nil {
				t.Fatal(err)
			}
			if c != nil {
				return c
			}
		}
	}
	return nil
}

func TestAWorkerPausedPastItsLeaseCannotWrite(t *testing.T) {
	var runs atomic.Int64
	slow := func(c *Config) { c.Lease = 30 * time.Second; c.Retry = Retry{Base: time.Second, Limit: time.Second} }
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, slow)
	second := w.another("second", slow)
	a := w.org("fence-a")
	w.enqueue(a, "note", `"x"`)
	ctx := t.Context()
	first := claimFrom(t, w.q)
	if first == nil || first.fence != 1 {
		t.Fatalf("first claim: %+v", first)
	}
	// The first worker is paused (a stop of the process, a long pause of the machine). Its lease ends and a second server
	// takes the job, with a higher fence.
	w.clock.Advance(31 * time.Second)
	if claimFrom(t, second) != nil {
		t.Fatal("the job was claimed before its back-off ended")
	}
	w.clock.Advance(2 * time.Second)
	next := claimFrom(t, second)
	if next == nil || next.fence != 2 {
		t.Fatalf("second claim: %+v", next)
	}
	// The first worker wakes and goes on. Its fence is stale in the database, so it cannot write, and it says why.
	lease := Lease{Scope: a, Job: first.id, Fence: first.fence, kind: leaseJob, queue: w.q}
	err := tenancy.InOrg(ctx, a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error { return lease.Fenced(ctx, tx) })
	if !errors.Is(err, ErrLeaseLost) {
		t.Fatalf("a stale lease was accepted: %v", err)
	}
	if out := w.q.runOnce(ctx, ctx, first); out != LeaseLost {
		t.Errorf("the paused worker's run ended %v, want lease_lost", out)
	}
	if len(notes(t, a)) != 0 || runs.Load() != 0 {
		t.Fatal("the paused worker wrote")
	}
	// The second worker finishes the job, once.
	w.q.execute(ctx, ctx, next)
	if len(notes(t, a)) != 1 || runs.Load() != 1 {
		t.Errorf("%d notes, %d runs, want 1 and 1", len(notes(t, a)), runs.Load())
	}
	if s := w.stats(a); s != (Stats{}) {
		t.Errorf("left behind: %+v", s)
	}
}
