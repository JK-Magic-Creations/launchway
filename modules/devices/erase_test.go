package devices_test

import (
	"context"
	"fmt"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices"
)

// The module's part in the deletion of an Organization erases its devices with their identifiers, facts and history, and its
// profiles, versions, targets and assignments, more than one batch of them, and leaves another Organization's alone.
// fill makes more than one batch of devices, with identifiers, some facts and history, and three profiles with a version, a target and
// an assignment each, in one unit of the first Organization.
func (w *world) fill(t *testing.T) {
	t.Helper()
	err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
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

// The module's part in the deletion of an Organization erases its devices with their identifiers, facts and history, and its
// profiles, versions, targets and assignments, more than one batch of them, and leaves another Organization's alone.
func TestTheModuleErasesWhatItKeepsOfADeletedOrganization(t *testing.T) {
	w := newWorld(t)
	other := w.mustCreate(t, w.b, laptop("stays", serial("STAYS")))
	w.fill(t)
	wall.DeleteOrganization(t, w.cell, w.a, 40)
	got := w.mustGet(t, w.b, other.ID)
	if got.Name != "stays" || len(got.Identifiers) != 1 {
		t.Errorf("another Organization's device: %+v", got)
	}
	err := w.do(t, w.b, true, func(ctx context.Context, u *work.Unit) error {
		page, lerr := w.r.ListDevices(ctx, u, devices.Filter{}, uuid.Nil, 10)
		if lerr == nil && len(page) != 1 {
			lerr = fmt.Errorf("devices: %d", len(page))
		}
		return lerr
	})
	if err != nil {
		t.Error(err)
	}
}
