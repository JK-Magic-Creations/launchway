package delivery_test

import (
	"context"
	"fmt"
	"maps"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
)

// fill makes more than one batch of environments, a few tiers, and freezes of one environment and of all, in the Organization of the scope.
func (w *world) fill(t *testing.T, scope tenancy.Scope) {
	t.Helper()
	if err := w.cell.SetModuleSetting(t.Context(), scope.Organization(), delivery.Name, delivery.SettingMaxEnvironments, "1000"); err != nil {
		t.Fatal(err)
	}
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) error {
		for _, k := range []string{"uat", "sandbox"} {
			if _, err := w.r.CreateStage(ctx, u, k, k, false); err != nil {
				return err
			}
		}
		for i := range 520 {
			if _, err := w.r.Create(ctx, u, delivery.NewEnvironment{Name: fmt.Sprintf("env-%d", i)}); err != nil {
				return err
			}
		}
		for _, env := range []string{"env-1", ""} {
			if _, _, err := w.r.CreateFreeze(ctx, u, delivery.NewFreeze{Environment: env, Reason: "r", StartsAt: u.Now(), EndsAt: u.Now().Add(time.Hour)}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func (w *world) holdings(t *testing.T, scope tenancy.Scope) map[string]int {
	t.Helper()
	out := map[string]int{}
	err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) error {
		envs, err := w.r.List(ctx, u, -1, nil, 1000)
		if err != nil {
			return err
		}
		out["environments"] = len(envs)
		stages, err := w.r.ListStages(ctx, u, "", 100)
		if err != nil {
			return err
		}
		out["stages"] = len(stages)
		freezes, err := w.r.ListFreezes(ctx, u, "", false, delivery.FirstFreezePage(), 100)
		out["freezes"] = len(freezes)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// The module's part in the deletion of an Organization works through more than one batch of its environments and leaves another
// Organization's rows in each table as they were.
func TestTheModuleErasesWhatItKeepsOfADeletedOrganization(t *testing.T) {
	w := newWorld(t)
	w.fill(t, w.b)
	want := map[string]int{"environments": 520, "stages": 2, "freezes": 2}
	if kept := w.holdings(t, w.b); !maps.Equal(kept, want) {
		t.Fatalf("the Organization that stays holds %v, want %v", kept, want)
	}
	w.fill(t, w.a)
	wall.DeleteOrganization(t, w.cell, w.a, 40)
	if after := w.holdings(t, w.b); !maps.Equal(after, want) {
		t.Errorf("another Organization's rows after the deletion: %v, want %v", after, want)
	}
}
