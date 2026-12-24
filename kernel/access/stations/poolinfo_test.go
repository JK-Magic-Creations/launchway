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
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// The one rule of who may run on a pool, from what a pool keeps and what the work is.
func TestWhichWorkAPoolTakes(t *testing.T) {
	mine, other := uuid.New(), uuid.New()
	listed := stations.ListedOf([]uuid.UUID{mine, other}, []string{"here"})
	if want := []stationrule.Listing{{ID: mine.String(), Source: "here"}, {ID: other.String()}}; !slices.Equal(listed, want) {
		t.Fatalf("the two columns joined: %+v, want %+v", listed, want)
	}
	work := func(id uuid.UUID, source string) stationrule.Listing {
		return stationrule.Listing{ID: id.String(), Source: source}
	}
	for name, c := range map[string]struct {
		pool    stations.PoolInfo
		own     bool
		event   string
		belongs stationrule.Listing
		want    string
	}{
		"an open pool takes its own":             {stations.PoolInfo{}, true, "push", work(uuid.New(), ""), ""},
		"an open pool takes no other's":          {stations.PoolInfo{}, false, "push", work(uuid.New(), ""), stations.PoolNotListed},
		"a limited pool takes not even its own":  {stations.PoolInfo{Limited: true, Listed: listed}, true, "push", work(uuid.New(), ""), stations.PoolNotListed},
		"what is listed is taken":                {stations.PoolInfo{Limited: true, Listed: listed}, false, "push", work(mine, "here"), ""},
		"a pipeline that reads elsewhere is not": {stations.PoolInfo{Limited: true, Listed: listed}, false, "push", work(mine, "there"), stations.PoolChanged},
		"an event the pool takes":                {stations.PoolInfo{Events: []string{"manual"}}, true, "manual", work(mine, ""), ""},
		"an event the pool does not take":        {stations.PoolInfo{Events: []string{"manual"}}, true, "push", work(mine, ""), stations.PoolNotEvent},
	} {
		if got := c.pool.Refuses(c.own, c.event, c.belongs); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// A module reads a pool of its own Organization by id or by name, and who is there to take its work; a pool that is not there, or
// is another Organization's, is none.
func TestAModuleReadsAPoolAndWhoIsThere(t *testing.T) {
	cell, _ := wall.NewCellWith(t, wall.Pool{})
	keys := crypttest.New(t)
	acme, globex := wall.NewOrganization(t, cell, "acme"), wall.NewOrganization(t, cell, "globex")
	crypttest.Provision(t, keys, acme)
	fx := stationsfix.New(t, cell, keys, acme, map[string]string{"ping.echo": "ping"})
	pool, st := fx.Provision(t)
	labelled := fx.JoinPool(t, pool, "gpu")
	units := worktest.Units{Module: "ping", Recorder: recordtest.Memory(), Checker: wall.Checker(t, cell)}
	x := fx.Units()
	in := func(fn func(ctx context.Context, u *work.Unit) error) {
		t.Helper()
		if err := units.Do(t.Context(), acme, true, fn); err != nil {
			t.Fatal(err)
		}
	}
	in(func(ctx context.Context, u *work.Unit) error {
		byName, ok, err := x.PoolByNameIn(ctx, u, "builders")
		if err != nil || !ok || byName.ID != pool || byName.Name != "builders" || !byName.Strict && byName.Limited {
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
	if err := units.Do(t.Context(), globex, true, func(ctx context.Context, u *work.Unit) error {
		if _, ok, err := x.PoolIn(ctx, u, pool); err != nil || ok {
			t.Errorf("another Organization reads the pool: %t %v", ok, err)
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	present := func() (out [][]string) {
		t.Helper()
		in(func(ctx context.Context, u *work.Unit) (err error) {
			out, err = x.PresentIn(ctx, u, pool)
			return err
		})
		return out
	}
	fx.Seen(t, st)
	fx.Seen(t, labelled)
	if got := present(); len(got) != 2 || !slices.ContainsFunc(got, func(l []string) bool { return slices.Equal(l, []string{"gpu"}) }) {
		t.Errorf("both were just seen: %v", got)
	}
	fx.Advance(6 * time.Minute)
	if got := present(); len(got) != 0 {
		t.Errorf("nobody was seen for six minutes: %v", got)
	}

	// Since when a Station holds an item of the module, and until when it may still run it.
	item, _ := fx.Claim(t, st, "ping.echo", uuid.New(), nil)
	kept := func() (k stations.Kept, ok bool) {
		t.Helper()
		in(func(ctx context.Context, u *work.Unit) error {
			all, err := x.KeptIn(ctx, u, []uuid.UUID{item, uuid.New()})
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
	fx.Advance(first.Until.Sub(first.Renewed) - time.Second)
	if later, ok := kept(); !ok || !later.Silent || !later.Until.Equal(first.Until) {
		t.Errorf("long not renewed: %+v %t", later, ok)
	}
}
