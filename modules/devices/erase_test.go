package devices_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices"
)

// fill makes more than one batch of devices, with identifiers, some facts and history, and three profiles with a version, a target and
// an assignment each, in one unit of the Organization of the scope.
func (w *world) fill(t *testing.T, scope tenancy.Scope) {
	t.Helper()
	err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) error {
		for i := range 520 {
			d, err := w.r.CreateDevice(ctx, u, laptop(fmt.Sprintf("d%d", i), serial(fmt.Sprintf("SER-%d", i))))
			if err == nil && i%100 == 0 {
				_, err = w.r.ReportFacts(ctx, u, d.ID, "manual", []devices.FactIn{fact("a.b", "1", 1)})
			}
			if err != nil {
				return err
			}
		}
		for i := range 3 {
			p, err := w.r.CreateProfile(ctx, u, devices.NewProfile{Name: fmt.Sprintf("p%d", i)})
			if err != nil {
				return err
			}
			if _, err = w.r.CreateVersion(ctx, u, p.ID, devices.NewVersion{Content: []byte(`{}`)}); err != nil {
				return err
			}
			tg, err := w.r.CreateTarget(ctx, u, devices.NewTarget{Name: fmt.Sprintf("t%d", i), Expression: "true"})
			if err != nil {
				return err
			}
			if _, err = w.r.CreateAssignment(ctx, u, devices.NewAssignment{Target: tg.ID, Profile: p.ID, Number: 1}); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// holdings counts what an Organization holds in each of the eight tables of the module, read through the module's own reads.
func (w *world) holdings(t *testing.T, scope tenancy.Scope) map[string]int {
	t.Helper()
	out := map[string]int{}
	err := w.do(t, scope, true, func(ctx context.Context, u *work.Unit) error {
		all, err := w.r.ListDevices(ctx, u, devices.Filter{}, uuid.Nil, 1000)
		if err != nil {
			return err
		}
		out["devices"] = len(all)
		for _, d := range all {
			out["device_identifiers"] += len(d.Identifiers)
			facts, ferr := w.r.ListFacts(ctx, u, d.ID, "", "", 100)
			history, herr := w.r.History(ctx, u, d.ID, uuid.Nil, 100)
			if err = errors.Join(ferr, herr); err != nil {
				return err
			}
			out["device_facts"] += len(facts)
			out["enrollment_history"] += len(history)
		}
		return w.holdingsOfProfiles(ctx, u, out)
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (w *world) holdingsOfProfiles(ctx context.Context, u *work.Unit, out map[string]int) error {
	profiles, err := w.r.ListProfiles(ctx, u, uuid.Nil, 100)
	if err != nil {
		return err
	}
	out["profiles"] = len(profiles)
	for _, p := range profiles {
		versions, verr := w.r.ListVersions(ctx, u, p.ID, 0, 100)
		if verr != nil {
			return verr
		}
		out["profile_versions"] += len(versions)
	}
	targets, err := w.r.ListTargets(ctx, u, uuid.Nil, 100)
	if err != nil {
		return err
	}
	out["targets"] = len(targets)
	assignments, err := w.r.ListAssignments(ctx, u, uuid.Nil, uuid.Nil, 100)
	out["assignments"] = len(assignments)
	return err
}

// The module's part in the deletion of an Organization works through more than one batch of its devices and leaves another
// Organization's rows in each of the eight tables as they were. What the deleted Organization still holds is not read here: no
// door a module's test may use reads an Organization that is being deleted or is deleted.
func TestTheModuleErasesWhatItKeepsOfADeletedOrganization(t *testing.T) {
	w := newWorld(t)
	w.fill(t, w.b)
	kept := w.holdings(t, w.b)
	want := map[string]int{
		"devices": 520, "device_identifiers": 520, "device_facts": 6, "enrollment_history": 520,
		"profiles": 3, "profile_versions": 3, "targets": 3, "assignments": 3,
	}
	if !maps.Equal(kept, want) {
		t.Fatalf("the Organization that stays holds %v, want %v", kept, want)
	}
	w.fill(t, w.a)
	wall.DeleteOrganization(t, w.cell, w.a, 40)
	if after := w.holdings(t, w.b); !maps.Equal(after, want) {
		t.Errorf("another Organization's rows after the deletion: %v, want %v", after, want)
	}
}
