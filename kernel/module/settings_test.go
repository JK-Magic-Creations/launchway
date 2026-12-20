package module_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// limit is a setting the tests change one field of.
func limit(change func(s *module.Setting)) plain {
	return with("notes", func(m *module.Manifest) {
		s := module.Setting{Name: "max", Explain: "The most notes.", Class: blob.ClassOperational, Type: module.SettingInt, Default: "10", Min: 1, Max: 100, Organization: true}
		change(&s)
		m.Settings = []module.Setting{s, {Name: "shared", Explain: "The cell's alone.", Class: blob.ClassPublic, Type: module.SettingBool, Default: "false"}}
	})
}

// A setting is declared with a type, bounds its type takes and a default inside them, and only of a class whose values may be
// kept and shown in the clear.
func TestASettingIsDeclaredWithItsTypeBoundsAndDefault(t *testing.T) {
	cases := map[string]func(s *module.Setting){
		"a secret value":            func(s *module.Setting) { s.Class = blob.ClassSecret },
		"a personal value":          func(s *module.Setting) { s.Class = blob.ClassPersonal },
		"a value of customers":      func(s *module.Setting) { s.Class = blob.ClassCustomerContent },
		"no type":                   func(s *module.Setting) { s.Type = "" },
		"a type of its own":         func(s *module.Setting) { s.Type = "float" },
		"a Min above its Max":       func(s *module.Setting) { s.Min, s.Max = 5, 4 },
		"a default above its Max":   func(s *module.Setting) { s.Default = "101" },
		"a default not a number":    func(s *module.Setting) { s.Default = "ten" },
		"no default":                func(s *module.Setting) { s.Default = "" },
		"a bool with bounds":        func(s *module.Setting) { s.Type, s.Default = module.SettingBool, "true" },
		"a bool default of its own": func(s *module.Setting) { s.Type, s.Default, s.Min, s.Max = module.SettingBool, "yes", 0, 0 },
		"a text with no length":     func(s *module.Setting) { s.Type, s.Default, s.Min, s.Max = module.SettingText, "", 0, 0 },
		"a text longer than kept":   func(s *module.Setting) { s.Type, s.Default, s.Max = module.SettingText, "a", module.MaxSettingText+1 },
		"a text default too short":  func(s *module.Setting) { s.Type, s.Default, s.Min, s.Max = module.SettingText, "a", 2, 9 },
		"a text with a control":     func(s *module.Setting) { s.Type, s.Default, s.Min = module.SettingText, "a\nb", 0 },
	}
	for name, change := range cases {
		if _, err := module.Load(limit(change)); !errors.Is(err, module.ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := module.Load(limit(func(*module.Setting) {})); err != nil {
		t.Errorf("a declaration the kernel takes: %v", err)
	}
}

// The cell's values come from the server's configuration and are checked against the declarations before the modules start: a
// module or a setting the server does not have, or a value the declaration does not take, refuses the start.
func TestTheCellsValuesAreCheckedBeforeTheModulesStart(t *testing.T) {
	set, err := module.Load(limit(func(*module.Setting) {}))
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []map[string]string{
		{"max": "5"}, {"billing.max": "5"}, {"notes.min": "5"}, {"notes.max": "0"}, {"notes.max": "101"}, {"notes.max": "5.5"},
		{"notes.shared": "yes"}, {"notes.max": ""},
	} {
		if err := set.Configure(bad); !errors.Is(err, module.ErrSetting) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if err := set.Configure(map[string]string{"notes.max": "+007", "notes.shared": "true"}); err != nil {
		t.Fatal(err)
	}
	if set.Settings("billing") != nil || set.Settings("notes") == nil {
		t.Error("the settings of a module the set does not have, or none of one it has")
	}
}

// The rule the tenancy part asks takes a value only for a setting an Organization may be given, and keeps it in one form.
func TestOnlyASettingOfOrganizationsTakesAnOrganizationsValue(t *testing.T) {
	set, err := module.Load(limit(func(*module.Setting) {}))
	if err != nil {
		t.Fatal(err)
	}
	if kept, err := set.CheckSetting("notes", "max", "+042"); err != nil || kept != "42" {
		t.Errorf("a value is kept as %q, %v", kept, err)
	}
	for _, bad := range [][3]string{{"notes", "shared", "true"}, {"notes", "max", "0"}, {"billing", "max", "5"}, {"notes", "nothing", "5"}} {
		if _, err := set.CheckSetting(bad[0], bad[1], bad[2]); !errors.Is(err, module.ErrSetting) {
			t.Errorf("%v: %v", bad, err)
		}
	}
	if !set.Declares("notes", "max") || set.Declares("notes", "shared") || set.Declares("billing", "max") {
		t.Error("Declares does not say which settings an Organization may be given")
	}
	if _, err := set.CheckSetting("notes", "max", strings.Repeat("9", 30)); !errors.Is(err, module.ErrSetting) {
		t.Errorf("a number past 64 bits: %v", err)
	}
}

// A kernel part that works for a module's kind of item reads the module's own integer setting for an Organization: the Organization's own
// value where the operator gave one, else the cell's, else the default; a setting of another type or that the module does not have is not one.
func TestAKernelPartReadsAModulesIntegerSettingForAnOrganization(t *testing.T) {
	set, err := module.Load(limit(func(*module.Setting) {}))
	if err != nil {
		t.Fatal(err)
	}
	cell, _ := wall.NewCellWith(t, wall.Pool{Settings: set})
	acme := wall.NewOrganization(t, cell, "acme")
	read := func(name string) (int64, error) {
		var got int64
		ierr := wall.InOrg(t.Context(), acme, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (rerr error) {
			got, rerr = set.IntIn(ctx, tx, acme, "notes", name)
			return rerr
		})
		return got, ierr
	}
	if got, rerr := read("max"); rerr != nil || got != 10 {
		t.Errorf("the default: %d %v", got, rerr)
	}
	if err = set.Configure(map[string]string{"notes.max": "20"}); err != nil {
		t.Fatal(err)
	}
	if got, rerr := read("max"); rerr != nil || got != 20 {
		t.Errorf("the cell's value: %d %v", got, rerr)
	}
	if err = cell.SetModuleSetting(t.Context(), acme.Organization(), "notes", "max", "30"); err != nil {
		t.Fatal(err)
	}
	if got, rerr := read("max"); rerr != nil || got != 30 {
		t.Errorf("the Organization's value: %d %v", got, rerr)
	}
	for _, name := range []string{"shared", "missing"} {
		if _, rerr := read(name); !errors.Is(rerr, module.ErrSetting) {
			t.Errorf("the setting %s: %v", name, rerr)
		}
	}
}
