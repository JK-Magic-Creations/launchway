package main

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/graph"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// looked counts the looks at each Organization.
type looked struct {
	mu sync.Mutex
	at map[uuid.UUID]int
}

func (l *looked) look(_ context.Context, _ tenancy.Tx, scope tenancy.Scope) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.at[scope.Organization().ID()]++
	return nil
}

func (l *looked) counts() map[uuid.UUID]int {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := map[uuid.UUID]int{}
	for k, v := range l.at {
		out[k] = v
	}
	return out
}

type sweepWorld struct {
	cell   *admin.Cell
	places *projects.Service
	orgs   []tenancy.Scope
	seen   looked
}

func newSweepWorld(t *testing.T) *sweepWorld {
	t.Helper()
	cell, _ := wall.NewCellAt(t)
	mem := recordtest.Memory()
	if err := projects.DeclareKinds(mem.Registry()); err != nil {
		t.Fatal(err)
	}
	places, err := projects.New(projects.Config{Recorder: mem, Clock: gitDoorClock{}})
	if err != nil {
		t.Fatal(err)
	}
	w := &sweepWorld{cell: cell, places: places, seen: looked{at: map[uuid.UUID]int{}}}
	for _, name := range []string{"sweep-one", "sweep-two", "sweep-three", "sweep-four", "sweep-five"} {
		w.orgs = append(w.orgs, wall.NewOrganization(t, cell, name))
	}
	return w
}

// onceEach fails unless every Organization was looked at n times.
func (w *sweepWorld) onceEach(t *testing.T, n int) {
	t.Helper()
	got := w.seen.counts()
	for _, o := range w.orgs {
		if got[o.Organization().ID()] != n {
			t.Fatalf("Organization %s was looked at %d times, want %d (%v)", o.Organization().ID(), got[o.Organization().ID()], n, got)
		}
	}
}

// Three server processes that start together look at each Organization once: one holds the lease and walks, and the record says it
// is done.
func TestThreeServersStartingTogetherLookAtEachOrganizationOnce(t *testing.T) {
	w := newSweepWorld(t)
	ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
	defer cancel()
	looks, ticks := make(chan struct{}, 100), make(chan struct{}, 1)
	// got waits for one signal.
	got := func(c chan struct{}, what string) {
		t.Helper()
		select {
		case <-c:
		case <-ctx.Done():
			t.Fatalf("waiting for %s: %v", what, ctx.Err())
		}
	}
	for _, name := range []string{"one", "two", "three"} {
		reg := operate.NewRegistry()
		r := newResweeper(w.cell, w.places, gitDoorClock{}, 0, "build-a")
		r.look = func(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope) error {
			err := w.seen.look(ctx, tx, scope)
			looks <- struct{}{}
			return err
		}
		fenced := r.fenced
		r.fenced = func(ctx context.Context, lease operate.Lease, tx tenancy.Tx) error {
			select {
			case ticks <- struct{}{}:
			default:
			}
			return fenced(ctx, lease, tx)
		}
		if err := reg.Singleton(resweepName, r.run); err != nil {
			t.Fatal(err)
		}
		q, err := operate.NewQueue(operate.Config{Cell: w.cell, Registry: reg, Crypt: crypttest.New(t), Recorder: recordtest.Memory(entry.WithClock(gitDoorClock{})), Units: wall.Checker(t, w.cell), Clock: gitDoorClock{}, Server: name, Poll: 10 * time.Millisecond})
		if err != nil {
			t.Fatal(err)
		}
		running, err := q.Start(ctx)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if serr := running.Stop(context.Background()); serr != nil {
				t.Error(serr)
			}
		})
	}
	for range w.orgs {
		got(looks, "every Organization to be looked at")
	}
	// The servers go on ticking: nothing is looked at again.
	for range 3 {
		got(ticks, "the servers to tick some more")
	}
	w.onceEach(t, 1)
}

// The look is made once for each change of build: not again by a server of the same build that starts or takes over, again by
// another build (a rollback, and the roll forward after it), and again when no server of the build was there for a while.
func TestTheLookIsMadeOnceForEachChangeOfBuild(t *testing.T) {
	w := newSweepWorld(t)
	clk := clock.NewFake(time.Now())
	server := func(build string) *resweeper {
		r := newResweeper(w.cell, w.places, clk, time.Minute, build)
		r.look = w.seen.look
		r.fenced = func(context.Context, operate.Lease, tenancy.Tx) error { return nil }
		return r
	}
	// ticks runs a server for some minutes, a tick every ten seconds.
	ticks := func(r *resweeper, minutes int) {
		t.Helper()
		for range minutes * 6 {
			if err := r.run(t.Context(), operate.Lease{}); err != nil {
				t.Fatal(err)
			}
			clk.Advance(10 * time.Second)
		}
	}
	first := server("build-a")
	if err := first.run(t.Context(), operate.Lease{}); err != nil {
		t.Fatal(err)
	}
	w.onceEach(t, 0) // not before the settle delay
	ticks(first, 3)
	w.onceEach(t, 1)
	ticks(server("build-a"), 3)
	w.onceEach(t, 1)
	ticks(server("build-b"), 3)
	w.onceEach(t, 2)
	ticks(server("build-a"), 3)
	w.onceEach(t, 3)
	clk.Advance(resweepGap + time.Second)
	ticks(server("build-a"), 3)
	w.onceEach(t, 4)
}

// An Organization that is suspended when the look is made is looked at once it is resumed, and only once.
func TestASuspendedOrganizationIsLookedAtWhenItIsResumed(t *testing.T) {
	w := newSweepWorld(t)
	clk := clock.NewFake(time.Now())
	r := newResweeper(w.cell, w.places, clk, 0, "build-a")
	r.look = w.seen.look
	r.fenced = func(context.Context, operate.Lease, tenancy.Tx) error { return nil }
	ticks := func() {
		t.Helper()
		for range 12 {
			if err := r.run(t.Context(), operate.Lease{}); err != nil {
				t.Fatal(err)
			}
			clk.Advance(10 * time.Second)
		}
	}
	held := w.orgs[2].Organization().ID()
	if _, err := w.cell.Suspend(t.Context(), held); err != nil {
		t.Fatal(err)
	}
	ticks()
	if n := w.seen.counts()[held]; n != 0 {
		t.Fatalf("a suspended Organization was looked at %d times", n)
	}
	if _, err := w.cell.Resume(t.Context(), held); err != nil {
		t.Fatal(err)
	}
	ticks()
	ticks()
	w.onceEach(t, 1)
}

// After the look, the look fills what an older build left out: batch after batch, each in a transaction of its own, until a batch
// finds nothing.
func TestTheLookFillsBatchAfterBatchUntilNoneAreLeft(t *testing.T) {
	w := newSweepWorld(t)
	r := newResweeper(w.cell, w.places, clock.NewFake(time.Now()), 0, "build-a")
	r.look = w.seen.look
	r.fenced = func(context.Context, operate.Lease, tenancy.Tx) error { return nil }
	left, batches, inOne := map[uuid.UUID]int{}, map[uuid.UUID]int{}, map[tenancy.Tx]int{}
	for _, o := range w.orgs {
		left[o.Organization().ID()] = 5
	}
	clk := clock.NewFake(time.Now())
	r.clock = clk
	asked, answers := make(chan struct{}), make(chan projects.Sweep)
	defer close(asked)
	go func() {
		for range asked {
			answers <- w.sweep(t)
		}
	}()
	r.fill = func(_ context.Context, tx tenancy.Tx, scope tenancy.Scope, after graph.FillPosition) (int, graph.FillPosition, error) {
		// Each batch takes most of what a look may be silent for: the record must never be found older than that.
		// Read outside the fill: its transaction is this one's, and the record is the cell's.
		asked <- struct{}{}
		seen := <-answers
		if silent := clk.Now().Sub(seen.SeenAt); silent > resweepGap {
			t.Errorf("the record of the look is %v old in the middle of a fill", silent)
		}
		clk.Advance(2 * time.Minute)
		id := scope.Organization().ID()
		n := min(2, left[id])
		left[id] -= n
		batches[id]++
		inOne[tx]++
		return n, after, nil
	}
	if err := r.run(t.Context(), operate.Lease{}); err != nil {
		t.Fatal(err)
	}
	for _, o := range w.orgs {
		id := o.Organization().ID()
		if left[id] != 0 || batches[id] != 5 { // 2, 2, 1, the one that finds no more, and a pass from the front that finds nothing
			t.Errorf("%d rows are left after %d batches", left[id], batches[id])
		}
	}
	if len(inOne) != 5*len(w.orgs) {
		t.Errorf("%d transactions for %d batches", len(inOne), 5*len(w.orgs))
	}
}

// A batch that took longer than a look may be silent for leaves the record old: a rollback and a return in that time looks no
// different, so the next server must begin the look again.
func TestAFillThatWasSilentTooLongDoesNotSayTheBuildWasThere(t *testing.T) {
	w := newSweepWorld(t)
	clk := clock.NewFake(time.Now())
	r := newResweeper(w.cell, w.places, clk, 0, "build-a")
	r.look = w.seen.look
	r.fenced = func(context.Context, operate.Lease, tenancy.Tx) error { return nil }
	began := clk.Now().Truncate(time.Microsecond)
	r.fill = func(_ context.Context, _ tenancy.Tx, _ tenancy.Scope, after graph.FillPosition) (int, graph.FillPosition, error) {
		if clk.Now().Truncate(time.Microsecond).Equal(began) {
			clk.Advance(2 * resweepGap)
		}
		return 0, after, nil
	}
	if err := r.run(t.Context(), operate.Lease{}); err != nil {
		t.Fatal(err)
	}
	if err := r.stillThere(t.Context(), operate.Lease{}, clk.Now().Add(3*resweepGap)); err != nil {
		t.Fatal(err)
	}
	seen := w.sweep(t)
	if late := clk.Now().Add(3 * resweepGap); seen.SeenAt.After(late.Add(-resweepGap)) {
		t.Errorf("the record says the build was there at %v, after a silence", seen.SeenAt)
	}
}

// sweep is the record of the look as it is kept.
func (w *sweepWorld) sweep(t *testing.T) (seen projects.Sweep) {
	t.Helper()
	if err := admin.Housekeep(t.Context(), w.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		seen, _, err = w.places.LockSweep(ctx, tx, resweepName)
		return err
	}); err != nil {
		t.Error(err)
	}
	return seen
}
