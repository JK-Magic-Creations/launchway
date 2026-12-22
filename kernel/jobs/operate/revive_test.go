package operate

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// newerBuild is a queue of a newer build on the older one's database: it knows a kind the older one does not, with a schedule for each
// Organization that asks, and puts back what was parked.
func newerBuild(t *testing.T, older *world, runs *atomic.Int64) *Queue {
	t.Helper()
	reg := NewRegistry()
	if err := reg.register("sweep", noteHandler(runs), KindOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := reg.register("note", noteHandler(runs), KindOptions{Version: 2, MinVersion: 2}); err != nil {
		t.Fatal(err)
	}
	if err := reg.EveryOrganization("sweep", time.Minute); err != nil {
		t.Fatal(err)
	}
	if err := ReviveParked(reg, time.Minute); err != nil {
		t.Fatal(err)
	}
	newer, err := NewQueue(Config{Cell: older.cell, Registry: reg, Crypt: older.keys, Recorder: recordtest.Memory(), Units: older.units, Clock: older.clock, StateClock: older.clock, Server: "newer", Poll: time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return newer
}

// After a rollback the servers know none of the kinds the newer build brought, and in the end they park the job of an Organization's
// schedule. When the newer build is back the schedule goes on by itself: what deletes on time would stop for good otherwise. A server
// puts back no kind it does not know, and no job that was parked for another reason.
func TestAScheduleThatARollbackParkedGoesOnWhenTheNewerBuildIsBack(t *testing.T) {
	var runs atomic.Int64
	older := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{Version: 2, MinVersion: 2}) }, nil)
	newer := newerBuild(t, older, &runs)
	a := older.org("rolled-back")
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return newer.Subscribe(ctx, tx, a, "sweep")
	})
	if err != nil {
		t.Fatal(err)
	}
	older.enqueue(a, "note", `"old"`, PayloadVersion(1))
	older.clock.Advance(2 * time.Minute)
	for range MaxHandBacks + 1 {
		older.drain(older.q)
		older.clock.Advance(31 * time.Second)
	}
	older.drain(older.q)
	if st := older.stuck(a); len(st) != 2 || runs.Load() != 0 {
		t.Fatalf("after the rollback: %d runs, %+v", runs.Load(), st)
	}
	checkCounts(t, older, a)
	if err = older.q.reviveParked(t.Context()); err != nil || len(older.stuck(a)) != 2 {
		t.Fatalf("the older build put back a kind it does not know: %v %+v", err, older.stuck(a))
	}
	r := older.runner(newer)
	if err = newer.registerSchedules(t.Context()); err != nil {
		t.Fatal(err)
	}
	older.clock.Advance(2 * time.Minute)
	if err = r.fireSchedules(t.Context(), t.Context(), t.Context()); err != nil {
		t.Fatal(err)
	}
	r.settle(t)
	older.drain(newer)
	if runs.Load() != 1 {
		t.Fatalf("%d runs of the sweep once the newer build is back, want 1", runs.Load())
	}
	if st := older.stuck(a); len(st) != 1 || st[0].Kind != "note" {
		t.Errorf("what is still parked: %+v, want only the job of a version nobody runs", st)
	}
	older.clock.Advance(time.Minute)
	older.drain(newer)
	if runs.Load() != 2 {
		t.Errorf("%d runs a period later: the schedule did not go on", runs.Load())
	}
}
