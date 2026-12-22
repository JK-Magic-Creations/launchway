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

func (w *world) mustStage(t *testing.T, scope tenancy.Scope, key string, productionLike bool) delivery.Stage {
	t.Helper()
	var stage delivery.Stage
	if err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) (err error) {
		stage, err = w.r.CreateStage(ctx, u, key, strings.ToUpper(key), productionLike)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return stage
}

func TestStagesAreTheOrganizationsOwnNames(t *testing.T) {
	w := newWorld(t)
	uat := w.mustStage(t, w.a, "uat", false)
	if uat.Version != 1 || uat.ProductionLike {
		t.Errorf("%+v", uat)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.CreateStage(ctx, u, "uat", "again", true)
		return err
	}); !errors.Is(err, delivery.ErrTaken) {
		t.Errorf("the same key twice: %v", err)
	}
	for name, in := range map[string][2]string{"an upper-case key": {"UAT2", "x"}, "a spaced key": {"a b", "x"}, "no key": {"", "x"}, "a long key": {strings.Repeat("a", 41), "x"},
		"no label": {"ok1", ""}, "a blank label": {"ok2", "  "}, "a long label": {"ok3", strings.Repeat("l", 81)}} {
		if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			_, err := w.r.CreateStage(ctx, u, in[0], in[1], false)
			return err
		}); !errors.Is(err, delivery.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// An environment may name the tier now, and the other Organization still may not.
	if _, err := w.create(t, w.a, delivery.NewEnvironment{Name: "uat-1", Stage: "uat"}); err != nil {
		t.Errorf("an environment in the Organization's tier: %v", err)
	}
	if _, err := w.create(t, w.b, delivery.NewEnvironment{Name: "uat-1", Stage: "uat"}); !errors.Is(err, delivery.ErrInvalid) {
		t.Errorf("another Organization's tier: %v", err)
	}
}

func TestStagesAreListedInKeyOrderAndBounded(t *testing.T) {
	w := newWorld(t)
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), delivery.Name, delivery.SettingMaxStages, "3"); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"zeta", "alpha", "mid"} {
		w.mustStage(t, w.a, k, false)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.CreateStage(ctx, u, "fourth", "Fourth", false)
		return err
	}); !errors.Is(err, delivery.ErrLimit) {
		t.Errorf("past the limit: %v", err)
	}
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		all, err := w.r.ListStages(ctx, u, "", 10)
		var keys []string
		for _, tr := range all {
			keys = append(keys, tr.Key)
		}
		if !slices.Equal(keys, []string{"alpha", "mid", "zeta"}) {
			t.Errorf("keys %v", keys)
		}
		rest, rerr := w.r.ListStages(ctx, u, "alpha", 10)
		if len(rest) != 2 || rest[0].Key != "mid" {
			t.Errorf("after alpha: %v", rest)
		}
		return errors.Join(err, rerr)
	}); err != nil {
		t.Fatal(err)
	}
	if err := w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		all, err := w.r.ListStages(ctx, u, "", 10)
		if len(all) != 0 {
			t.Errorf("the other Organization lists %v", all)
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

func TestChangingAndRemovingAStage(t *testing.T) {
	w := newWorld(t)
	prod := w.mustStage(t, w.a, "prod-like", true)
	update := func(version int64, c delivery.StageChange) (delivery.Stage, error) {
		var out delivery.Stage
		err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
			out, err = w.r.UpdateStage(ctx, u, "prod-like", version, c)
			return err
		})
		return out, err
	}
	relabeled, err := update(prod.Version, delivery.StageChange{Label: ptr("Prod like")})
	if err != nil || relabeled.Label != "Prod like" || relabeled.Version != 2 {
		t.Fatalf("label: %+v %v", relabeled, err)
	}
	if _, err = update(prod.Version, delivery.StageChange{Label: ptr("stale")}); !errors.Is(err, delivery.ErrVersion) {
		t.Errorf("a stale version: %v", err)
	}
	if _, err = update(relabeled.Version, delivery.StageChange{Label: ptr("")}); !errors.Is(err, delivery.ErrInvalid) {
		t.Errorf("an empty label: %v", err)
	}
	same, err := update(relabeled.Version, delivery.StageChange{Label: ptr("Prod like"), ProductionLike: ptr(true)})
	if err != nil || same.Version != relabeled.Version {
		t.Errorf("a no-op: %+v %v", same, err)
	}
	loosened, err := update(relabeled.Version, delivery.StageChange{ProductionLike: ptr(false)})
	if err != nil || loosened.ProductionLike {
		t.Fatalf("loosen: %+v %v", loosened, err)
	}
	var weaker []bool
	for _, r := range w.rec.Entries() {
		if r.Kind == delivery.KindStageChanged {
			weaker = append(weaker, strings.Contains(string(r.Facts), `"weaker":true`))
		}
	}
	if !slices.Equal(weaker, []bool{false, true}) {
		t.Errorf("weaker flags %v", weaker)
	}
	if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, uerr := w.r.UpdateStage(ctx, u, "nope", 1, delivery.StageChange{Label: ptr("x")})
		return uerr
	}); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("an unknown tier: %v", err)
	}
}

// A tier an environment is in is not removed; once the environment moves, it is.
func TestATierInUseIsNotRemoved(t *testing.T) {
	w := newWorld(t)
	stage := w.mustStage(t, w.a, "prod-like", true)
	e, err := w.create(t, w.a, delivery.NewEnvironment{Name: "pl-1", Stage: "prod-like"})
	if err != nil {
		t.Fatal(err)
	}
	remove := func(version int64) error {
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.DeleteStage(ctx, u, "prod-like", version) })
	}
	if err = remove(stage.Version); !errors.Is(err, delivery.ErrInUse) {
		t.Errorf("a tier in use: %v", err)
	}
	if _, err = w.protect(t, w.a, e.ID, e.Version, delivery.ProtectionChange{Stage: ptr("dev")}); err != nil {
		t.Fatal(err)
	}
	if err = remove(stage.Version - 1); !errors.Is(err, delivery.ErrVersion) {
		t.Errorf("a stale version: %v", err)
	}
	if err = remove(stage.Version); err != nil {
		t.Fatal(err)
	}
	if err = remove(stage.Version); !errors.Is(err, delivery.ErrNotFound) {
		t.Errorf("a tier already removed: %v", err)
	}
	if got := w.kinds(); got[len(got)-1] != "delivery.tier_deleted" {
		t.Errorf("entries %v", got)
	}
}

// Removing a tier can loosen what comes after. An Organization's own tier may stand over a built-in one of its key and be stricter; with it
// gone the built-in meaning is back, and the next environment of the same tier is held to less. So the operation is a decision
// (TestTheDecisionsAreTheOnesTheRulingNames), as is the change of a tier.
func TestRemovingATierLoosensTheNextEnvironmentOfItsKey(t *testing.T) {
	w := newWorld(t)
	own := w.mustStage(t, w.a, delivery.StageStaging, true)
	strict, err := w.create(t, w.a, delivery.NewEnvironment{Name: "staging-1", Stage: delivery.StageStaging})
	if err != nil {
		t.Fatal(err)
	}
	like := func(e delivery.Environment) (out string) {
		if derr := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
			f, _, ferr := w.finder.FindByKey(ctx, u, delivery.LookupEnvironment, e.Name)
			out = f.Attributes["production_like"]
			return ferr
		}); derr != nil {
			t.Fatal(derr)
		}
		return out
	}
	before := like(strict)
	if _, err = w.protect(t, w.a, strict.ID, strict.Version, delivery.ProtectionChange{Stage: ptr("dev")}); err != nil {
		t.Fatal(err)
	}
	if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.r.DeleteStage(ctx, u, own.Key, own.Version) }); err != nil {
		t.Fatal(err)
	}
	loose, err := w.create(t, w.a, delivery.NewEnvironment{Name: "staging-2", Stage: delivery.StageStaging})
	if err != nil {
		t.Fatal(err)
	}
	if after := like(loose); before != "true" || after != "false" {
		t.Errorf("production-like before the removal: %s, and after: %s: the removal loosens nothing, and need not be a decision", before, after)
	}
}
