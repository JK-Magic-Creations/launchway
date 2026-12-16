package stations_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// loseItem queues an item and lets the leases of three claims end, so that the fourth claim fails it as lost, and returns the item.
func (f *fixture) loseItem(st uuid.UUID) uuid.UUID {
	f.t.Helper()
	item := f.enqueue("linux")
	for range 3 {
		if got := f.claim(st, 1); len(got) != 1 || got[0].Item != item {
			f.t.Fatalf("claimed %v, want the item %v", got, item)
		}
		f.clk.Advance(stations.Defaults().Lease + time.Second)
	}
	if got := f.claim(st, 1); len(got) != 0 {
		f.t.Fatalf("the fourth claim returned %v; it fails the item as lost", got)
	}
	if s := f.get(item); s.State != "failed" || s.Outcome != "lost" {
		f.t.Fatalf("the item after its last lease: %+v", s)
	}
	return item
}

// An item a claim failed as lost is handed on once, for the kinds asked for and no others; a take that rolls back hands on none; the
// take writes no entry; a finished item is never handed on.
func TestNotifyLostHandsOnEachLostItemOnceForItsKinds(t *testing.T) {
	f := newFixture(t)
	st := f.station("linux")
	lost := f.loseItem(st)
	done := f.enqueue("linux")
	f.claim(st, 1)
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.q.Finish(ctx, tx, f.scope, st, done, 1, stations.OutcomeSucceeded, "ok")
		return err
	})
	entries := len(f.rec.entries)
	take := func(kinds ...string) []stations.Lost {
		t.Helper()
		var got []stations.Lost
		f.do(func(ctx context.Context, tx tenancy.Tx) error {
			var err error
			got, err = f.q.NotifyLost(ctx, tx, f.scope, kinds, 10)
			return err
		})
		return got
	}
	if got := take("other.step"); len(got) != 0 {
		t.Fatalf("a kind not asked for was taken: %v", got)
	}
	got := take("test.step")
	if len(got) != 1 || got[0].Item != lost || got[0].Kind != "test.step" || got[0].Attempt != 3 || got[0].Fence != 4 {
		t.Fatalf("the lost items taken: %+v, want the one lost item at attempt 3 under fence 4", got)
	}
	if n := len(f.rec.entries); n != entries {
		t.Errorf("taking the lost items wrote %d entries, want none", n-entries)
	}
	if again := take("test.step"); len(again) != 0 {
		t.Errorf("a second take handed on %v again", again)
	}

	second := f.loseItem(st)
	stop := errors.New("the unit rolls back")
	if err := f.try(func(ctx context.Context, tx tenancy.Tx) error {
		if rolled, err := f.q.NotifyLost(ctx, tx, f.scope, []string{"test.step"}, 10); err != nil || len(rolled) != 1 {
			t.Errorf("the take in the unit that rolls back: %v, %v", rolled, err)
		}
		return stop
	}); !errors.Is(err, stop) {
		t.Fatalf("the rolled-back unit: %v", err)
	}
	if got := take("test.step"); len(got) != 1 || got[0].Item != second {
		t.Errorf("after the rolled-back take: %v, want the second lost item again", got)
	}
}

// The sweep removes at most its batch of finished items past their retention, in as many runs as it takes; an item still queued is kept.
func TestTheSweepRemovesFinishedItemsAtMostABatchAtATime(t *testing.T) {
	f := newFixture(t)
	st := f.station("linux")
	q, err := stations.New(stations.Config{Clock: f.clk, Recorder: f.rec, Limits: stations.Limits{SweepBatch: 2}})
	if err != nil {
		t.Fatal(err)
	}
	for range 3 {
		item := f.enqueue("linux")
		f.claim(st, 1)
		f.do(func(ctx context.Context, tx tenancy.Tx) error {
			_, err := f.q.Finish(ctx, tx, f.scope, st, item, 1, stations.OutcomeSucceeded, "ok")
			return err
		})
	}
	pending := f.enqueue("linux")
	f.clk.Advance(stations.Defaults().Retention + time.Hour)
	sweep := func() int64 {
		t.Helper()
		var n int64
		f.do(func(ctx context.Context, tx tenancy.Tx) error {
			var err error
			n, err = q.Sweep(ctx, tx, f.scope)
			return err
		})
		return n
	}
	for _, want := range []int64{2, 1, 0} {
		if got := sweep(); got != want {
			t.Errorf("a sweep removed %d, want %d", got, want)
		}
	}
	if s := f.get(pending); s.State != "queued" {
		t.Errorf("the queued item after the sweeps: %+v", s)
	}
}
