package delivery_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
)

func (w *world) mustTier(t *testing.T, scope tenancy.Scope, key string, productionLike bool) delivery.Tier {
	t.Helper()
	var tier delivery.Tier
	if err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		tier, err = w.r.CreateTier(ctx, u, key, strings.ToUpper(key), productionLike)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return tier
}

func TestTiersAreTheOrganizationsOwnNames(t *testing.T) {
	w := newWorld(t)
	uat := w.mustTier(t, w.a, "uat", false)
	if uat.Version != 1 || uat.ProductionLike {
		t.Errorf("%+v", uat)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.CreateTier(ctx, u, "uat", "again", true)
		return err
	}); !errors.Is(err, delivery.ErrTaken) {
		t.Errorf("the same key twice: %v", err)
	}
	for name, in := range map[string][2]string{"an upper-case key": {"UAT2", "x"}, "a spaced key": {"a b", "x"}, "no key": {"", "x"}, "a long key": {strings.Repeat("a", 41), "x"},
		"no label": {"ok1", ""}, "a blank label": {"ok2", "  "}, "a long label": {"ok3", strings.Repeat("l", 81)}} {
		if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			_, err := w.r.CreateTier(ctx, u, in[0], in[1], false)
			return err
		}); !errors.Is(err, delivery.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// An environment may name the tier now, and the other Organization still may not.
	if _, err := w.create(t, w.a, delivery.NewEnvironment{Name: "uat-1", Tier: "uat"}); err != nil {
		t.Errorf("an environment in the Organization's tier: %v", err)
	}
	if _, err := w.create(t, w.b, delivery.NewEnvironment{Name: "uat-1", Tier: "uat"}); !errors.Is(err, delivery.ErrInvalid) {
		t.Errorf("another Organization's tier: %v", err)
	}
}

func TestTiersAreListedInKeyOrderAndBounded(t *testing.T) {
	w := newWorld(t)
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), delivery.Name, delivery.SettingMaxTiers, "3"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"zeta", "alpha", "mid"} {
		w.mustTier(t, w.a, k, false)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.CreateTier(ctx, u, "fourth", "Fourth", false)
		return err
	}); !errors.Is(err, delivery.ErrLimit) {
		t.Errorf("past the limit: %v", err)
	}
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		all, err := w.r.ListTiers(ctx, u, "", 10)
		var keys []string
		for _, tr := range all {
			keys = append(keys, tr.Key)
		}
		if !slices.Equal(keys, []string{"alpha", "mid", "zeta"}) {
			t.Errorf("keys %v", keys)
		}
		rest, rerr := w.r.ListTiers(ctx, u, "alpha", 10)
		if len(rest) != 2 || rest[0].Key != "mid" {
			t.Errorf("after alpha: %v", rest)
		}
		return errors.Join(err, rerr)
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		all, err := w.r.ListTiers(ctx, u, "", 10)
		if len(all) != 0 {
			t.Errorf("the other Organization lists %v", all)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestChangingAndRemovingATier(t *testing.T) {
	w := newWorld(t)
	prod := w.mustTier(t, w.a, "prod-like", true)
	update := func(version int64, c delivery.TierChange) (delivery.Tier, error) {
		var out delivery.Tier
		err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
			out, err = w.r.UpdateTier(ctx, u, "prod-like", version, c)
			return err
		})
		return out, err
	}
	relabelled, err := update(prod.Version, delivery.TierChange{Label: ptr("Prod like")})
	if err != nil || relabelled.Label != "Prod like" || relabelled.Version != 2 {
		t.Fatalf("label: %+v %v", relabelled, err)
	}
	if _, err = update(prod.Version, delivery.TierChange{Label: ptr("stale")}); !errors.Is(err, delivery.ErrVersion) {
		t.Errorf("a stale version: %v", err)
	}
	if _, err = update(relabelled.Version, delivery.TierChange{Label: ptr("")}); !errors.Is(err, delivery.ErrInvalid) {
		t.Errorf("an empty label: %v", err)
	}
	same, err := update(relabelled.Version, delivery.TierChange{Label: ptr("Prod like"), ProductionLike: ptr(true)})
	if err != nil || same.Version != relabelled.Version {
		t.Errorf("a no-op: %+v %v", same, err)
	}
	loosened, err := update(relabelled.Version, delivery.TierChange{ProductionLike: ptr(false)})
	if err != nil || loosened.ProductionLike {
		t.Fatalf("loosen: %+v %v", loosened, err)
	}
	var weaker []bool
	for _, r := range w.rec.Entries() {
		if r.Kind == delivery.KindTierChanged {
			weaker = append(weaker, strings.Contains(string(r.Facts), `"weaker":true`))
		}
	}
	if !slices.Equal(weaker, []bool{false, true}) {
		t.Errorf("weaker flags %v", weaker)
	}
	if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, uerr := w.r.UpdateTier(ctx, u, "nope", 1, delivery.TierChange{Label: ptr("x")})
		return uerr
	}); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("an unknown tier: %v", err)
	}
	// A tier an environment is in is not removed; once the environment moves, it is.
	e, err := w.create(t, w.a, delivery.NewEnvironment{Name: "pl-1", Tier: "prod-like"})
	if err != nil {
		t.Fatal(err)
	}
	remove := func(version int64) error {
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.DeleteTier(ctx, u, "prod-like", version) })
	}
	if err = remove(loosened.Version); !errors.Is(err, delivery.ErrInUse) {
		t.Errorf("a tier in use: %v", err)
	}
	if _, err = w.protect(t, w.a, e.ID, e.Version, delivery.ProtectionChange{Tier: ptr("dev")}); err != nil {
		t.Fatal(err)
	}
	if err = remove(loosened.Version - 1); !errors.Is(err, delivery.ErrVersion) {
		t.Errorf("a stale version: %v", err)
	}
	if err = remove(loosened.Version); err != nil {
		t.Fatal(err)
	}
	if err = remove(loosened.Version); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("a tier already removed: %v", err)
	}
	if got := w.kinds(); got[len(got)-1] != "delivery.tier_deleted" {
		t.Errorf("entries %v", got)
	}
}
