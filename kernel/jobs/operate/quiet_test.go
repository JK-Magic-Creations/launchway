package operate

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// trailLength counts the entries of the installation's trail.
func trailLength(t *testing.T, w *world) int {
	t.Helper()
	n := 0
	for after := uuid.Nil; ; {
		page, err := w.cell.Trail(t.Context(), after, 500)
		if err != nil {
			t.Fatal(err)
		}
		n += len(page)
		if len(page) < 500 {
			return n
		}
		after = page[len(page)-1].ID
	}
}

// The trail holds the installation's changes, not its pulse: the servers' heartbeats, the turns of the round, firing a schedule,
// holding and handing back a singleton and the sweep finding no Organization to delete add no entry, however often they run.
// Making an Organization, a real change, adds one.
func TestTheServersBookkeepingLeavesNoEntryInTheTrail(t *testing.T) {
	var runs, ticks atomic.Int64
	w := newWorld(t, func(w *world) {
		register(t, w, "note", noteHandler(&runs), KindOptions{})
		if err := w.reg.Every("tick", time.Minute, func(context.Context, Lease) error { ticks.Add(1); return nil }); err != nil {
			t.Fatal(err)
		}
		if err := w.reg.Singleton("keeper", func(ctx context.Context, _ Lease) error { <-ctx.Done(); return nil }); err != nil {
			t.Fatal(err)
		}
	}, func(c *Config) { c.Lease = 30 * time.Second })
	a := w.org("quiet-a")
	w.enqueue(a, "note", `"x"`)
	r := w.runner(w.q)
	ctx := t.Context()
	before := trailLength(t, w)

	for range 3 {
		if err := w.q.refreshPeers(ctx, false); err != nil {
			t.Fatal(err)
		}
	}
	if n := w.drain(w.q); n != 1 {
		t.Fatalf("ran %d jobs, want 1", n)
	}
	w.clock.Advance(time.Minute + time.Second)
	if err := r.fireSchedules(ctx, ctx, ctx); err != nil {
		t.Fatal(err)
	}
	sctx, stop := context.WithCancel(ctx)
	if err := r.mind(ctx, ctx, sctx, w.reg.singletons[0], false); err != nil {
		t.Fatal(err)
	}
	stop()
	r.settle(t)
	if err := sweepDeleting(ctx, w.cell); err != nil {
		t.Fatal(err)
	}
	w.q.forgetServer(ctx)
	if ticks.Load() != 1 || runs.Load() != 1 {
		t.Fatalf("the schedule ran %d times and the job %d", ticks.Load(), runs.Load())
	}
	if after := trailLength(t, w); after != before {
		t.Errorf("the servers' bookkeeping wrote %d entries to the trail", after-before)
	}

	if _, err := w.cell.Create(ctx, admin.CreateParams{Slug: "quiet-b", Name: "quiet-b"}); err != nil {
		t.Fatal(err)
	}
	if after := trailLength(t, w); after != before+1 {
		t.Errorf("making an Organization wrote %d entries, want 1", after-before)
	}
}
