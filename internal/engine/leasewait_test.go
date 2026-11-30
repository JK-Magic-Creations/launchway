package engine

import (
	"context"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/accept"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

const wakeStep = "pipeline: demo\nsteps:\n  a: {image: x, run: a}\n"

// register puts a waiter in the registry without a Lease call, so that a test can see who is woken.
func register(e *Engine, r RunnerInfo) *leaseWaiter {
	w := &leaseWaiter{ch: make(chan struct{}, 1), info: r, sig: leaseSignature(r)}
	e.leases.add(w)
	return w
}

func wokenOf(e *Engine, ws ...*leaseWaiter) []bool {
	e.leases.mu.Lock()
	defer e.leases.mu.Unlock()
	out := make([]bool, len(ws))
	for i, w := range ws {
		out[i] = w.woken
	}
	return out
}

// waitingCount waits until n Stations wait in Lease.
func waitingCount(t *testing.T, e *Engine, n int) {
	t.Helper()
	for i := 0; i < 500; i++ {
		e.leases.mu.Lock()
		got := e.leases.n
		e.leases.mu.Unlock()
		if got == n {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("%d runners are not waiting", n)
}

// A step queued while a Station waits reaches it at once, far sooner than the sweep.
func TestLeaseWakeIsNotLost(t *testing.T) {
	e, _ := newEngine(t)
	type res struct {
		j   *Job
		err error
	}
	got := make(chan res, 1)
	go func() {
		j, err := e.Lease(context.Background(), runner, 20*time.Second)
		got <- res{j, err}
	}()
	waitingCount(t, e, 1)
	start := time.Now()
	create(t, e, wakeStep, Trigger{})
	select {
	case r := <-got:
		if r.err != nil || r.j == nil {
			t.Fatalf("%v %v", r.j, r.err)
		}
		if d := time.Since(start); d > time.Second {
			t.Fatalf("the step waited %s for a runner that was asleep", d)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("the runner slept through a queued step")
	}
}

// A wake that comes before the Station sleeps is kept.
func TestWakeBeforeSleepIsKept(t *testing.T) {
	e, _ := newEngine(t)
	w := register(e, runner)
	e.leases.wakeOnePerKind(nil)
	select {
	case <-w.ch:
	default:
		t.Fatal("the wake was dropped")
	}
}

// A step is offered to the Stations that may take it and to no others.
func TestOnlyMatchingStationsAreWoken(t *testing.T) {
	e, _ := newEngine(t)
	elsewhere := RunnerInfo{Scope: testScope, ID: "x", Accept: &accept.Config{Projects: []string{"other"}}}
	a, b, c := register(e, elsewhere), register(e, RunnerInfo{Scope: testScope, ID: "m1"}), register(e, RunnerInfo{Scope: testScope, ID: "m2"})
	e.wakeLeases(&wakeHint{Project: "demo", N: 1})
	if got := wokenOf(e, a, b, c); got[0] || !got[1] || got[2] {
		t.Fatalf("woken %v, want only the first runner that may take it", got)
	}
}

// Steps of a held run are offered to the holder alone.
func TestHeldRunWakesOnlyItsHolder(t *testing.T) {
	e, _ := newEngine(t)
	a, b := register(e, RunnerInfo{Scope: testScope, ID: "holder"}), register(e, RunnerInfo{Scope: testScope, ID: "other"})
	e.wakeLeases(&wakeHint{Holder: "other", Project: "demo", N: 3})
	if got := wokenOf(e, a, b); got[0] || !got[1] {
		t.Fatalf("woken %v", got)
	}
}

// As many Stations are woken as there are steps, and no more.
func TestWakesAreAsManyAsSteps(t *testing.T) {
	e, _ := newEngine(t)
	var ws []*leaseWaiter
	for i := 0; i < 10; i++ {
		ws = append(ws, register(e, RunnerInfo{Scope: testScope, ID: string(rune('a' + i))}))
	}
	e.wakeLeases(&wakeHint{Project: "demo", N: 3})
	n := 0
	for _, w := range wokenOf(e, ws...) {
		if w {
			n++
		}
	}
	if n != 3 {
		t.Fatalf("%d woken, want 3", n)
	}
}

// The longest-waiting Station is woken first, and one that found nothing goes to the back, so a
// Station is not passed over for ever while others are asked again and again.
func TestWakeOrderIsFair(t *testing.T) {
	e, _ := newEngine(t)
	a, b, c := register(e, RunnerInfo{Scope: testScope, ID: "a"}), register(e, RunnerInfo{Scope: testScope, ID: "b"}), register(e, RunnerInfo{Scope: testScope, ID: "c"})
	seen := map[*leaseWaiter]int{}
	for round := 0; round < 9; round++ {
		e.leases.wakeFor(e, wakeHint{Project: "demo", N: 1}, 0)
		for _, w := range []*leaseWaiter{a, b, c} {
			if wokenOf(e, w)[0] {
				seen[w]++
				tk := e.leases.settle(w)
				e.leases.foundNothing(e, w, tk, true) // it looked and found nothing
			}
		}
	}
	if seen[a] != 3 || seen[b] != 3 || seen[c] != 3 {
		t.Fatalf("wakes %d %d %d, want 3 each", seen[a], seen[b], seen[c])
	}
}

// A woken Station that finds nothing passes the wake on, a bounded number of times.
func TestFruitlessWakeIsPassedOnAFewTimes(t *testing.T) {
	e, _ := newEngine(t)
	var ws []*leaseWaiter
	for i := 0; i < 10; i++ {
		ws = append(ws, register(e, RunnerInfo{Scope: testScope, ID: string(rune('a' + i))}))
	}
	e.wakeLeases(&wakeHint{Project: "demo", N: 1})
	looked := 0
	for round := 0; round < 20; round++ {
		for _, w := range ws {
			if wokenOf(e, w)[0] {
				looked++
				tk := e.leases.settle(w)
				e.leases.foundNothing(e, w, tk, true)
			}
		}
	}
	if looked != leaseHops+1 {
		t.Fatalf("%d runners looked, want %d", looked, leaseHops+1)
	}
}

// A Station of a pool that the first Station of the sweep cannot serve is still found: the sweep
// wakes one of each kind.
func TestSweepWakesOneOfEachKind(t *testing.T) {
	e, _ := newEngine(t)
	x1, x2 := RunnerInfo{Scope: testScope, ID: "x1", Features: "a"}, RunnerInfo{Scope: testScope, ID: "x2", Features: "a"}
	y := RunnerInfo{Scope: testScope, ID: "y", Features: "b"}
	w1, w2, w3 := register(e, x1), register(e, x2), register(e, y)
	e.leases.wakeOnePerKind(nil)
	if got := wokenOf(e, w1, w2, w3); !got[0] || got[1] || !got[2] {
		t.Fatalf("woken %v", got)
	}
}

// Work queued through one server reaches a Station waiting on another one that shares the
// database, at once on PostgreSQL and, at the latest, at the next sweep.
func TestWorkQueuedOnAnotherServerIsFound(t *testing.T) {
	clk := &clock{t: time.Date(2026, 11, 14, 9, 0, 0, 0, time.UTC)}
	addr := testdb.New(t)
	one, two := open(t, addr, clk), open(t, addr, clk)
	t.Cleanup(func() { one.Close(); two.Close() })
	got := make(chan *Job, 1)
	go func() {
		j, _ := two.Lease(context.Background(), runner, 20*time.Second)
		got <- j
	}()
	waitingCount(t, two, 1)
	create(t, one, wakeStep, Trigger{})
	select {
	case j := <-got:
		if j == nil {
			t.Fatal("the runner got nothing")
		}
	case <-time.After(recheckEvery + 3*time.Second):
		t.Fatal("the runner on the other server slept through queued work")
	}
}

// Under a steady stream of steps, every waiting Station gets some.
func TestNoStationStarves(t *testing.T) {
	e, _ := newEngine(t)
	const stations, steps = 4, 40
	counts := make(chan string, steps)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < stations; i++ {
		r := RunnerInfo{Scope: testScope, ID: string(rune('a' + i)), Features: FeatureArtifacts + " " + FeatureCoverage + " " + FeatureCache}
		go func() {
			for ctx.Err() == nil {
				j, err := e.Lease(ctx, r, 5*time.Second)
				if err != nil || j == nil {
					continue
				}
				_, _ = e.Start(e.LiveScope(), j.LeaseID)
				time.Sleep(20 * time.Millisecond)
				zero := 0
				_ = e.Finish(e.LiveScope(), j.LeaseID, Result{Outcome: "succeeded", ExitCode: &zero})
				counts <- r.ID
			}
		}()
	}
	waitingCount(t, e, stations)
	for i := 0; i < steps; i++ {
		create(t, e, wakeStep, Trigger{})
		time.Sleep(5 * time.Millisecond)
	}
	per := map[string]int{}
	deadline := time.After(30 * time.Second)
	for n := 0; n < steps; n++ {
		select {
		case id := <-counts:
			per[id]++
		case <-deadline:
			t.Fatalf("only %d of %d steps were taken: %v", n, steps, per)
		}
	}
	for i := 0; i < stations; i++ {
		if per[string(rune('a'+i))] == 0 {
			t.Fatalf("a runner took no step: %v", per)
		}
	}
}
