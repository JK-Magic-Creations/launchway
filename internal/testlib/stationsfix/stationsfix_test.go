package stationsfix_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/stationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// A Station joined through the identity part is the Station the identity part's check accepts, on the key version the token reference
// names, and its claim gives the item it was queued with.
func TestAJoinedStationIsAcceptedAndClaimsItsItem(t *testing.T) {
	cell, _ := wall.NewCellWith(t, wall.Pool{})
	keys := crypttest.New(t)
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	fx := stationsfix.New(t, cell, keys, scope, nil)
	pool, st := fx.Provision(t)
	if st.Pool != pool {
		t.Fatalf("the Station's pool %v, want %v", st.Pool, pool)
	}
	if err := wall.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return access.HoldStation(ctx, tx, scope, st.ID, st.TokenRef)
	}); err != nil {
		t.Fatalf("the identity part refuses the Station on its first key version: %v", err)
	}
	subject := uuid.New()
	item, fence := fx.Claim(t, st, "test.step", subject, nil)
	if item == uuid.Nil || fence != 1 {
		t.Fatalf("claimed item %v with fence %d", item, fence)
	}
}

// An item a Station released is the pool's to claim again, under a newer fence; a release under a fence the Station no longer holds is
// refused; the revocation of a Station releases what it holds; a second Station of the pool joins through the same fixture.
func TestAReleasedItemIsClaimedAgainAndARevokedStationReleasesWhatItHolds(t *testing.T) {
	cell, _ := wall.NewCellWith(t, wall.Pool{})
	keys := crypttest.New(t)
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	fx := stationsfix.New(t, cell, keys, scope, nil)
	pool, first := fx.Provision(t)
	second := fx.JoinPool(t, pool)
	if second.Pool != pool || second.ID == first.ID {
		t.Fatalf("the second Station %+v of the pool %v is not another Station than %v", second, pool, first.ID)
	}
	if fx.Units() == nil {
		t.Fatal("the fixture gives no units of the queue")
	}

	item, fence := fx.Claim(t, first, "test.step", uuid.New(), nil)
	fx.Release(t, first, item, fence)
	if err := fx.TryRelease(t, first, item, fence); !errors.Is(err, stations.ErrFence) {
		t.Fatalf("a second release under the same fence answered %v, want the refusal of the fence", err)
	}
	again, newer := fx.ClaimQueued(t, second)
	if again != item || newer <= fence {
		t.Fatalf("the released item came back as %v under fence %d, want %v under a fence after %d", again, newer, item, fence)
	}
	if n := fx.ReleaseStation(t, second); n != 1 {
		t.Fatalf("the revocation of the Station released %d items, want 1", n)
	}
	if n := fx.ReleaseStation(t, second); n != 0 {
		t.Fatalf("a Station that holds nothing released %d items", n)
	}

	// A lease that has run out is ended by the next claim of the pool, whether or not that claim gets an item.
	held, _ := fx.ClaimQueued(t, first)
	if held != item {
		t.Fatalf("the Station claimed %v, want %v", held, item)
	}
	fx.Advance(24 * time.Hour)
	fx.Claim2(t, second)
}

// A renewal gives a full lease from the fixture's time; what a Station drops is the pool's to claim again at once, one time; and while a
// Station holds the pool's only item there is none for another.
func TestARenewedItemIsHeldAndADroppedOneIsClaimable(t *testing.T) {
	cell, _ := wall.NewCellWith(t, wall.Pool{})
	keys := crypttest.New(t)
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	fx := stationsfix.New(t, cell, keys, scope, nil)
	pool, first := fx.Provision(t)
	second := fx.JoinPool(t, pool)
	item, fence := fx.Claim(t, first, "test.step", uuid.New(), nil)

	at := time.Date(2026, 1, 1, 0, 0, 10, 0, time.UTC)
	fx.AdvanceTo(at)
	if got := fx.Renew(t, first, item, fence); got.Stop || got.Lease <= 0 || !got.LeaseExpires.Equal(at.Add(got.Lease)) {
		t.Fatalf("the renewal answered %+v, want a full lease from %v and no stop", got, at)
	}
	fx.NothingQueued(t, second)

	if n := fx.Drop(t, first, item, fence); n != 1 {
		t.Fatalf("the Station dropped %d items, want 1", n)
	}
	if n := fx.Drop(t, first, item, fence); n != 0 {
		t.Fatalf("a second drop changed %d items, want none", n)
	}
	if again, newer := fx.ClaimQueued(t, second); again != item || newer <= fence {
		t.Fatalf("the dropped item came back as %v under fence %d, want %v under a fence after %d", again, newer, item, fence)
	}
}
