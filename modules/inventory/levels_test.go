package inventory_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
)

func (w *world) levelNames(t *testing.T, scope tenancy.Scope) []inventory.LevelName {
	t.Helper()
	var names []inventory.LevelName
	if err := w.as(t, alice, scope, true, func(ctx context.Context, u *work.Unit) (err error) {
		names, err = w.r.LevelNames(ctx, u)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return names
}

func (w *world) setLevelNames(t *testing.T, scope tenancy.Scope, in ...inventory.LevelName) error {
	t.Helper()
	return w.as(t, alice, scope, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.r.SetLevelNames(ctx, u, in)
		return err
	})
}

// An Organization with no names of its own reads the defaults; naming a level changes that level only, in that Organization only,
// and naming it with empty words returns it to the defaults.
func TestAnOrganizationNamesItsLevelsInItsOwnWords(t *testing.T) {
	w := newWorld(t)
	names := w.levelNames(t, w.a)
	if len(names) != 3 || names[0].Singular != "Product" || names[1].Plural != "Projects" || names[2].Singular != "Component" || !names[0].Default {
		t.Fatalf("the defaults: %+v", names)
	}
	if err := w.setLevelNames(t, w.a, inventory.LevelName{Level: "product", Singular: "Business application", Plural: "Business applications"}); err != nil {
		t.Fatal(err)
	}
	got := w.levelNames(t, w.a)
	if got[0].Singular != "Business application" || got[0].Default || !got[1].Default {
		t.Errorf("after naming: %+v", got)
	}
	if other := w.levelNames(t, w.b); other[0].Singular != "Product" {
		t.Errorf("another Organization: %+v", other)
	}
}

// A level named with empty words returns to its defaults, and each change leaves one entry that names the levels.
func TestALevelNamedWithEmptyWordsReturnsToItsDefaults(t *testing.T) {
	w := newWorld(t)
	if err := w.setLevelNames(t, w.a, inventory.LevelName{Level: "product", Singular: "Business application", Plural: "Business applications"}); err != nil {
		t.Fatal(err)
	}
	if err := w.setLevelNames(t, w.a, inventory.LevelName{Level: "product"}); err != nil {
		t.Fatal(err)
	}
	if back := w.levelNames(t, w.a); !back[0].Default || back[0].Singular != "Product" {
		t.Errorf("after the reset: %+v", back)
	}
	if got := w.kinds(); len(got) != 2 || got[0] != "inventory.level_names_changed" {
		t.Errorf("entries: %v", got)
	}
}

func TestLevelNamesRefuseWhatTheyCannotHold(t *testing.T) {
	w := newWorld(t)
	for name, in := range map[string][]inventory.LevelName{
		"a level that is none": {{Level: "galaxy", Singular: "A", Plural: "As"}},
		"a level twice":        {{Level: "product", Singular: "A", Plural: "As"}, {Level: "product", Singular: "B", Plural: "Bs"}},
		"only one name":        {{Level: "product", Singular: "A"}},
		"a long name":          {{Level: "product", Singular: strings.Repeat("a", 41), Plural: "As"}},
		"a space at the end":   {{Level: "product", Singular: "A ", Plural: "As"}},
		"a control character":  {{Level: "product", Singular: "A\x00", Plural: "As"}},
	} {
		if err := w.setLevelNames(t, w.a, in...); !errors.Is(err, inventory.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
