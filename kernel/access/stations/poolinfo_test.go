package stations_test

import (
	"context"
	"slices"
	"testing"
	"time"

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

// The one rule of who may run on a pool, from what a pool keeps and what the work is.
func TestWhichWorkAPoolTakes(t *testing.T) {
	mine, other := uuid.New(), uuid.New()
	listed := stations.ListedOf([]uuid.UUID{mine, other}, []string{"here"})
	if want := []stationrule.Listing{{ID: mine.String(), Source: "here"}, {ID: other.String()}}; !slices.Equal(listed, want) {
		t.Fatalf("the two columns joined: %+v, want %+v", listed, want)
	}
	of := func(id uuid.UUID, source string) stationrule.Listing {
		return stationrule.Listing{ID: id.String(), Source: source}
	}
	for name, c := range map[string]struct {
		pool    stations.PoolInfo
		own     bool
		event   string
		belongs stationrule.Listing
		want    string
	}{
		"an open pool takes its own":             {stations.PoolInfo{}, true, "push", of(uuid.New(), ""), ""},
		"an open pool takes no other's":          {stations.PoolInfo{}, false, "push", of(uuid.New(), ""), stations.PoolNotListed},
		"a limited pool takes not even its own":  {stations.PoolInfo{Limited: true, Listed: listed}, true, "push", of(uuid.New(), ""), stations.PoolNotListed},
		"what is listed is taken":                {stations.PoolInfo{Limited: true, Listed: listed}, false, "push", of(mine, "here"), ""},
		"a pipeline that reads elsewhere is not": {stations.PoolInfo{Limited: true, Listed: listed}, false, "push", of(mine, "there"), stations.PoolChanged},
		"an event the pool takes":                {stations.PoolInfo{Events: []string{"manual"}}, true, "manual", of(mine, ""), ""},
		"an event the pool does not take":        {stations.PoolInfo{Events: []string{"manual"}}, true, "push", of(mine, ""), stations.PoolNotEvent},
	} {
		if got := c.pool.Refuses(c.own, c.event, c.belongs); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// moduleAt is a module's units over a fixture of one Organization's Stations, with a pool that has two of them.
type moduleAt struct {
	t                  *testing.T
	fx                 *stationsfix.Fixture
	units              worktest.Units
	acme, globex       tenancy.Scope
	pool               uuid.UUID
	plain, hasTheLabel stationsfix.Station
}

func newModuleAt(t *testing.T) *moduleAt {
	t.Helper()
	cell, _ := wall.NewCellWith(t, wall.Pool{})
	keys := crypttest.New(t)
	m := &moduleAt{t: t, acme: wall.NewOrganization(t, cell, "acme"), globex: wall.NewOrganization(t, cell, "globex")}
	crypttest.Provision(t, keys, m.acme)
	m.fx = stationsfix.New(t, cell, keys, m.acme, map[string]string{"ping.echo": "ping"})
	m.pool, m.plain = m.fx.Provision(t)
	m.hasTheLabel = m.fx.JoinPool(t, m.pool, "gpu")
	m.units = worktest.Units{Module: "ping", Recorder: recordtest.Memory(), Checker: wall.Checker(t, cell)}
	return m
}

// in runs fn in a unit of the module for the Organization.
func (m *moduleAt) in(scope tenancy.Scope, fn func(ctx context.Context, u *work.Unit) error) {
	m.t.Helper()
	if err := m.units.Do(m.t.Context(), scope, true, fn); err != nil {
		m.t.Fatal(err)
	}
}

// A module reads a pool of its own Organization by id or by name; a pool that is not there, or is another Organization's, is none.
func TestAModuleReadsAPoolOfItsOwnOrganizationByIDOrName(t *testing.T) {
	m := newModuleAt(t)
	x := m.fx.Units()
	m.in(m.acme, func(ctx context.Context, u *work.Unit) error {
		byName, ok, err := x.PoolByNameIn(ctx, u, "builders")
		if err != nil || !ok || byName.ID != m.pool || byName.Name != "builders" || byName.Limited {
			t.Errorf("by name: %+v %t %v", byName, ok, err)
		}
		if _, ok, err := x.PoolByNameIn(ctx, u, "nobody"); err != nil || ok {
			t.Errorf("a name no pool has: %t %v", ok, err)
		}
		if _, ok, err := x.PoolIn(ctx, u, uuid.New()); err != nil || ok {
			t.Errorf("a pool that is not there: %t %v", ok, err)
		}
		return nil
	})
	m.in(m.globex, func(ctx context.Context, u *work.Unit) error {
		if _, ok, err := x.PoolIn(ctx, u, m.pool); err != nil || ok {
			t.Errorf("another Organization reads the pool: %t %v", ok, err)
		}
		return nil
	})
}

// A Station is there to take work while it was seen lately, with the labels it joined with.
func TestAModuleReadsWhoIsThereToTakeAPoolsWork(t *testing.T) {
	m := newModuleAt(t)
	present := func() (out [][]string) {
		t.Helper()
		m.in(m.acme, func(ctx context.Context, u *work.Unit) (err error) {
			out, err = m.fx.Units().PresentIn(ctx, u, m.pool)
			return err
		})
		return out
	}
	m.fx.Seen(t, m.plain)
	m.fx.Seen(t, m.hasTheLabel)
	if got := present(); len(got) != 2 || !slices.ContainsFunc(got, func(l []string) bool { return slices.Equal(l, []string{"gpu"}) }) {
		t.Errorf("both were just seen: %v", got)
	}
	m.fx.Advance(6 * time.Minute)
	if got := present(); len(got) != 0 {
		t.Errorf("nobody was seen for six minutes: %v", got)
	}
}

// A module reads since when the Station that holds its item is silent, and until when that Station may still run it.
func TestAModuleReadsUntilWhenAStationHoldsItsItem(t *testing.T) {
	m := newModuleAt(t)
	item, _ := m.fx.Claim(t, m.plain, "ping.echo", uuid.New(), nil)
	kept := func() (k stations.Kept, ok bool) {
		t.Helper()
		m.in(m.acme, func(ctx context.Context, u *work.Unit) error {
			all, err := m.fx.Units().KeptIn(ctx, u, []uuid.UUID{item, uuid.New()})
			k, ok = all[item]
			if len(all) > 1 {
				t.Errorf("%d items are held", len(all))
			}
			return err
		})
		return k, ok
	}
	first, ok := kept()
	if !ok || first.Silent || !first.Until.After(first.Renewed) {
		t.Fatalf("just claimed: %+v %t", first, ok)
	}
	m.fx.Advance(first.Until.Sub(first.Renewed) - time.Second)
	if later, ok := kept(); !ok || !later.Silent || !later.Until.Equal(first.Until) {
		t.Errorf("long not renewed: %+v %t", later, ok)
	}
}
