package ping

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// echoIn echoes a message of n characters in a unit of the module, for the Organization of the scope.
func (w *world) echoIn(t *testing.T, scope tenancy.Scope, n int) error {
	t.Helper()
	return w.units.Do(t.Context(), scope, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.echo.echo(ctx, &api.OrgCall{Call: &api.Call{Principal: api.Principal{ID: user7}}, Unit: u}, EchoRequest{Message: strings.Repeat("é", n)})
		return err
	})
}

func refused(err error) bool {
	var e *api.Error
	return errors.As(err, &e) && e.Code() == "unprocessable"
}

// An Organization's own value replaces the cell's at run time: the next unit reads it, with no restart, and no other
// Organization's; when the operator takes it away the cell's is read again.
func TestAnOrganizationsValueIsReadByTheNextUnitAndNoOtherOrganizations(t *testing.T) {
	w := newWorld(t)
	other := wall.NewOrganization(t, w.cell, "bravo")
	if err := w.echoIn(t, w.scope, 200); err != nil {
		t.Fatalf("a message of the default's length: %v", err)
	}
	if err := w.echoIn(t, w.scope, 201); !refused(err) {
		t.Fatalf("a message past the default: %v", err)
	}
	if err := w.cell.SetModuleSetting(t.Context(), w.scope.Organization(), Name, SettingMaxMessage, "3"); err != nil {
		t.Fatal(err)
	}
	if err := w.echoIn(t, w.scope, 4); !refused(err) {
		t.Errorf("a message past the Organization's value: %v", err)
	}
	if err := w.echoIn(t, w.scope, 3); err != nil {
		t.Errorf("a message of the Organization's value: %v", err)
	}
	if err := w.echoIn(t, other, 4); err != nil {
		t.Errorf("another Organization read the value: %v", err)
	}
	if err := w.cell.ClearModuleSetting(t.Context(), w.scope.Organization(), Name, SettingMaxMessage); err != nil {
		t.Fatal(err)
	}
	if err := w.echoIn(t, w.scope, 4); err != nil {
		t.Errorf("the cleared value is still read: %v", err)
	}
}

// The operator gives an Organization only a value the declaration takes, and only for a setting of the module that allows one.
func TestTheOperatorGivesOnlyAValueTheDeclarationTakes(t *testing.T) {
	w := newWorld(t)
	org := w.scope.Organization()
	for _, bad := range [][3]string{{Name, SettingMaxMessage, "0"}, {Name, SettingMaxMessage, "201"}, {Name, SettingMaxMessage, "ten"}, {Name, "nothing", "1"}, {"example", "max_notes", "1"}} {
		if err := w.cell.SetModuleSetting(t.Context(), org, bad[0], bad[1], bad[2]); !errors.Is(err, tenancy.ErrInvalidSetting) {
			t.Errorf("%v: %v", bad, err)
		}
	}
}

// The cell's value is the server's configuration, given before the modules start.
func TestTheCellsValueComesFromTheConfiguration(t *testing.T) {
	w := newWorld(t)
	set, err := module.Load(Module{})
	if err == nil {
		err = set.Configure(map[string]string{Name + "." + SettingMaxMessage: "2"})
	}
	if err != nil {
		t.Fatal(err)
	}
	w.echo = echoer{settings: set.Settings(Name)}
	if err := w.echoIn(t, w.scope, 3); !refused(err) {
		t.Errorf("a message past the cell's value: %v", err)
	}
}

// A module reads its own settings, of their own type, in its own units: the settings of one module read in a unit of another, a
// setting it did not declare and a read of the other type are refused.
func TestAModuleReadsOnlyItsOwnSettingsInItsOwnUnits(t *testing.T) {
	w := newWorld(t)
	s := w.echo.settings
	foreign := worktest.Units{Module: "example", Recorder: w.rec, Checker: w.units.Checker}
	err := foreign.Do(t.Context(), w.scope, true, func(ctx context.Context, u *work.Unit) error {
		_, err := s.Int(ctx, u, SettingMaxMessage)
		return err
	})
	if !errors.Is(err, module.ErrSetting) {
		t.Errorf("a read in a unit of another module: %v", err)
	}
	err = w.units.Do(t.Context(), w.scope, true, func(ctx context.Context, u *work.Unit) error {
		if _, boolErr := s.Bool(ctx, u, SettingMaxMessage); !errors.Is(boolErr, module.ErrSetting) {
			t.Errorf("a read of the other type: %v", boolErr)
		}
		if _, textErr := s.Text(ctx, u, "nothing"); !errors.Is(textErr, module.ErrSetting) {
			t.Errorf("a setting not declared: %v", textErr)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
