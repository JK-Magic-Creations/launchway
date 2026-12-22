package stations_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations/internal/itemdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// begin marks the item the Station holds as begun, as Units.BeginIn does for a module's unit.
func (f *fixture) begin(st, item uuid.UUID, fence int64) {
	f.t.Helper()
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		n, err := itemdb.New(tx).BeginItem(ctx, itemdb.BeginItemParams{OrgID: f.scope.Organization().ID(), ID: item, Fence: fence, StationID: &st, Now: f.clk.Now()})
		if err == nil && n != 1 {
			f.t.Fatalf("begun %d items", n)
		}
		return err
	})
}

// An item its module began is not handed back, whatever the Station holding it asks; one that was not begun still is.
func TestABegunItemIsNotHandedBack(t *testing.T) {
	f := newFixture(t)
	st := f.station("linux")
	begun, plain := f.enqueue("linux"), f.enqueue("linux")
	claims := f.claim(st, 2)
	byItem := map[uuid.UUID]int64{}
	for _, c := range claims {
		byItem[c.Item] = c.Fence
	}
	f.begin(st, begun, byItem[begun])
	err := f.try(func(ctx context.Context, tx tenancy.Tx) error {
		return f.q.Release(ctx, tx, f.scope, st, begun, byItem[begun])
	})
	if !errors.Is(err, stations.ErrBegun) {
		t.Fatalf("the hand-back of a begun item: %v", err)
	}
	if got := f.get(begun); got.State != "leased" {
		t.Errorf("the begun item is %+v", got)
	}
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		return f.q.Release(ctx, tx, f.scope, st, plain, byItem[plain])
	})
	err = f.try(func(ctx context.Context, tx tenancy.Tx) error {
		return f.q.Release(ctx, tx, f.scope, st, begun, byItem[begun]+1)
	})
	if !errors.Is(err, stations.ErrFence) {
		t.Errorf("the hand-back of a begun item under another fence: %v", err)
	}
}

// The revocation of a Station fails the items it began as lost with the code station_revoked, at once and whether or not their lease
// ended, offers the others again, and the lost hand-off tells the module the code and until when the Station, which may not have heard of it,
// can still be working on the item: the end of the lease it was given last.
func TestARevokedStationsBegunItemsFailAsRevoked(t *testing.T) {
	f := newFixture(t)
	st, next := f.station("linux"), f.station("linux")
	begun, plain := f.enqueue("linux"), f.enqueue("linux")
	claims := f.claim(st, 2)
	byItem := map[uuid.UUID]int64{}
	for _, c := range claims {
		byItem[c.Item] = c.Fence
	}
	f.begin(st, begun, byItem[begun])
	ends := claims[0].LeaseExpires
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		n, err := f.q.ReleaseStation(ctx, tx, f.scope, st)
		if n != 2 {
			t.Errorf("the revocation changed %d items, want 2", n)
		}
		return err
	})
	if got := f.get(begun); got.State != "failed" || got.Outcome != "lost" || got.ResultCode != "station_revoked" {
		t.Errorf("the begun item: %+v", got)
	}
	got := f.claim(next, 2)
	if len(got) != 1 || got[0].Item != plain {
		t.Fatalf("the next claim took %+v, want only the item that was not begun", got)
	}
	var lost []stations.Lost
	kind := f.get(begun).Kind
	f.do(func(ctx context.Context, tx tenancy.Tx) error {
		var err error
		lost, err = f.q.NotifyLost(ctx, tx, f.scope, []string{kind}, 10)
		return err
	})
	if len(lost) != 1 || lost[0].Item != begun || lost[0].Code != "station_revoked" || !lost[0].Until.Equal(ends) {
		t.Errorf("the lost hand-off: %+v, want one until %s", lost, ends)
	}
	err := f.try(func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.q.Finish(ctx, tx, f.scope, st, begun, byItem[begun], stations.OutcomeSucceeded, "ok")
		return err
	})
	if !errors.Is(err, stations.ErrFence) {
		t.Errorf("a late finish by the revoked Station: %v", err)
	}
}

// An item its module began whose lease ended is failed as lost by the next claim that finds it, not handed out again: its work may have
// had effects, and the lease it had is the only time it is waited for.
func TestABegunItemWhoseLeaseEndedFailsAsLostAtTheNextClaim(t *testing.T) {
	f := newFixture(t)
	st, next := f.station("linux"), f.station("linux")
	item := f.enqueue("linux")
	claims := f.claim(st, 1)
	f.begin(st, item, claims[0].Fence)
	f.clk.Advance(48 * time.Hour)
	if got := f.claim(next, 1); len(got) != 0 {
		t.Fatalf("the claim took %+v, want nothing", got)
	}
	if got := f.get(item); got.State != "failed" || got.Outcome != "lost" {
		t.Errorf("the begun item: %+v", got)
	}
}

// A begin and the revocation of the Station that holds the item, at once, leave one of two states and never a begun item that is
// claimable: the revocation either finds the item begun and fails it, or the begin is refused for its fence.
func TestABeginRacingARevocationNeverLeavesABegunItemClaimable(t *testing.T) {
	for i := range 20 {
		f := newFixture(t)
		st := f.station("linux")
		item := f.enqueue("linux")
		claims := f.claim(st, 1)
		var wg sync.WaitGroup
		wg.Add(2)
		go func() {
			defer wg.Done()
			if err := f.try(func(ctx context.Context, tx tenancy.Tx) error {
				_, err := itemdb.New(tx).BeginItem(ctx, itemdb.BeginItemParams{OrgID: f.scope.Organization().ID(), ID: item, Fence: claims[0].Fence, StationID: &st, Now: f.clk.Now()})
				return err
			}); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := f.try(func(ctx context.Context, tx tenancy.Tx) error {
				_, err := f.q.ReleaseStation(ctx, tx, f.scope, st)
				return err
			}); err != nil {
				t.Error(err)
			}
		}()
		wg.Wait()
		var row itemdb.GetItemRow
		f.do(func(ctx context.Context, tx tenancy.Tx) error {
			var err error
			row, err = itemdb.New(tx).GetItem(ctx, itemdb.GetItemParams{OrgID: f.scope.Organization().ID(), ID: item})
			return err
		})
		if row.BegunAt != nil && row.State != "failed" {
			t.Fatalf("round %d: the item was begun and is %s", i, row.State)
		}
	}
}
