package delivery_test

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
)

// hasProduction asks the lookup, as a module that needs delivery does, whether the Organization has a production-like environment.
func (w *world) hasProduction(t *testing.T, asking, about tenancy.Scope) bool {
	t.Helper()
	var has bool
	if err := w.do(t, asking, true, func(ctx context.Context, u *work.Unit) (err error) {
		_, has, err = w.finder.Find(ctx, u, delivery.LookupProduction, about.Organization().ID())
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return has
}

// An Organization has production while it holds an environment that is not archived and whose tier is production-like, as Meaning
// says it; it answers of itself only.
func TestTheProductionLookupSaysWhetherAnyEnvironmentIsProductionLike(t *testing.T) {
	w := newWorld(t)
	want := func(has bool, when string) {
		t.Helper()
		if got := w.hasProduction(t, w.a, w.a); got != has {
			t.Errorf("%s: %v, want %v", when, got, has)
		}
	}
	want(false, "no environment")
	w.mustCreate(t, w.a, "dev")
	w.mustCreate(t, w.a, "staging")
	want(false, "dev and staging")
	prod := w.mustCreate(t, w.a, "prod")
	want(true, "a production tier")
	if w.hasProduction(t, w.b, w.b) || w.hasProduction(t, w.b, w.a) {
		t.Error("another Organization answered for this one")
	}
	w.holds.set(delivery.PermissionProtect, true)
	if err := w.update(t, w.a, prod, delivery.Change{Archived: ptr(true)}); err != nil {
		t.Fatal(err)
	}
	want(false, "production archived")
	w.mustStage(t, w.a, "live-eu", true)
	w.mustCreateIn(t, w.a, "eu", "live-eu")
	want(true, "a tier of the Organization's own that is production-like")
	var unknown bool
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		_, unknown, err = w.finder.Find(ctx, u, delivery.LookupProduction, uuid.New())
		return err
	}); err != nil || unknown {
		t.Errorf("an id that is no Organization: %v %v", unknown, err)
	}
}
