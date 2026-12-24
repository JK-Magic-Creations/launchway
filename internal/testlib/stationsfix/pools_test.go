package stationsfix_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/stationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stationrule"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// What a test says a pool serves and may install is what a module then reads of the pool, and a Station counts as there from the time
// it was seen.
func TestWhatAPoolIsGivenIsWhatAModuleReadsOfIt(t *testing.T) {
	cell, _ := wall.NewCellWith(t, wall.Pool{})
	keys := crypttest.New(t)
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	fx := stationsfix.New(t, cell, keys, scope, nil)
	pool := fx.NewPool(t, "deployers")
	repository := uuid.New()
	units := worktest.Units{Module: "example", Recorder: recordtest.Memory(), Checker: wall.Checker(t, cell)}
	read := func() (stations.PoolInfo, [][]string) { t.Helper(); return readPool(t, units, scope, fx, pool) }
	if info, present := read(); info.Name != "deployers" || info.Limited || len(info.Listed) != 0 || len(present) != 0 {
		t.Errorf("a new pool: %+v with %d Stations there", info, len(present))
	}

	fx.Serves(t, pool, stationsfix.PoolServes{Repositories: []uuid.UUID{repository}})
	fx.Installs(t, pool, false)
	info, _ := read()
	if !info.Limited || len(info.Listed) != 1 || info.Listed[0] != (stationrule.Listing{ID: repository.String()}) || !info.Strict {
		t.Errorf("a pool that serves one repository and installs nothing: %+v", info)
	}
	fx.Installs(t, pool, true)
	if info, _ := read(); info.Strict {
		t.Error("a pool that may install is still strict")
	}

	st := fx.JoinPool(t, pool, "gpu")
	fx.Seen(t, st)
	if _, present := read(); len(present) != 1 || len(present[0]) != 1 || present[0][0] != "gpu" {
		t.Errorf("the Stations there: %v", present)
	}
}

// readPool reads the pool and who is there as a module does, in a unit of its own.
func readPool(t *testing.T, units worktest.Units, scope tenancy.Scope, fx *stationsfix.Fixture, pool uuid.UUID) (info stations.PoolInfo, present [][]string) {
	t.Helper()
	if err := units.Do(t.Context(), scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		var ok bool
		if info, ok, err = fx.Units().PoolIn(ctx, u, pool); err != nil || !ok {
			t.Fatalf("the pool: %t, %v", ok, err)
		}
		present, err = fx.Units().PresentIn(ctx, u, pool)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return info, present
}

// TryClaim says whether there was an item, and gives the item with its fence when there was.
func TestTryClaimSaysWhetherThereWasAnItem(t *testing.T) {
	cell, _ := wall.NewCellWith(t, wall.Pool{})
	keys := crypttest.New(t)
	scope := wall.NewOrganization(t, cell, "acme")
	crypttest.Provision(t, keys, scope)
	fx := stationsfix.New(t, cell, keys, scope, nil)
	_, st := fx.Provision(t)
	if item, fence, got := fx.TryClaim(t, st); got || item != uuid.Nil || fence != 0 {
		t.Errorf("with nothing queued: %v %d %t", item, fence, got)
	}
	var queued uuid.UUID
	if err := wall.InOrg(t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		queued, err = fx.Queue.Enqueue(ctx, tx, scope, stations.Item{Pool: st.Pool, Kind: "test.step", Subject: uuid.New()}, func(func()) error { return nil })
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if item, fence, got := fx.TryClaim(t, st); !got || item != queued || fence != 1 {
		t.Errorf("with one queued: %v %d %t, want %v", item, fence, got, queued)
	}
}
