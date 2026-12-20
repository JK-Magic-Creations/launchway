package module_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

func finding(change func(m *module.Manifest)) plain {
	return with("finder", func(m *module.Manifest) {
		m.Lookups = []module.LookupKind{{Kind: "finder.thing", Explain: "A thing."}}
		change(m)
	})
}

// The manifest of a module that declares lookups is held to its rules: a name of the module's own, once, that says what it finds.
func TestLoadRefusesAManifestWhoseLookupsBreakTheRules(t *testing.T) {
	good := module.LookupKind{Kind: "finder.thing", Explain: "A thing."}
	for name, change := range map[string]func(m *module.Manifest){
		"another module's name": func(m *module.Manifest) { m.Lookups = []module.LookupKind{{Kind: "other.thing", Explain: "x"}} },
		"no dot":                func(m *module.Manifest) { m.Lookups = []module.LookupKind{{Kind: "finderthing", Explain: "x"}} },
		"twice":                 func(m *module.Manifest) { m.Lookups = []module.LookupKind{good, good} },
		"says nothing":          func(m *module.Manifest) { m.Lookups = []module.LookupKind{{Kind: "finder.thing", Explain: " "}} },
	} {
		if _, err := module.Load(finding(change)); !errors.Is(err, module.ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A lookup is bound by the module that declared it, and by no other function than its own; a module that declares one and binds none does
// not start, and one that binds what it did not declare does not either.
func TestAModuleThatDeclaresALookupMustBindIt(t *testing.T) {
	for name, c := range map[string]struct {
		kind string
		fn   module.LookupFunc
		bind bool
	}{
		"bound": {"finder.thing", func(context.Context, *work.Unit, uuid.UUID) (module.Found, bool, error) {
			return module.Found{}, true, nil
		}, true},
		"not bound": {"", nil, false},
		"another kind": {"finder.other", func(context.Context, *work.Unit, uuid.UUID) (module.Found, bool, error) {
			return module.Found{}, true, nil
		}, true},
		"no function at all": {"finder.thing", nil, true},
	} {
		m := finding(func(*module.Manifest) {})
		m.start = func(_ context.Context, kit *module.Kit) error {
			if !c.bind {
				return nil
			}
			return kit.Lookup(c.kind, c.fn)
		}
		set, err := module.Load(m)
		if err != nil {
			t.Fatal(err)
		}
		_, err = set.Start(t.Context(), deps())
		if (name == "bound") != (err == nil) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A module finds the things of a module it needs, in the unit it asks from, and of no other: the lookup of a module that is not in Needs
// is refused, and so is one nobody declared.
func TestAModuleFindsOnlyWhatTheModulesItNeedsDeclare(t *testing.T) {
	want := uuid.New()
	provider := finding(func(*module.Manifest) {})
	provider.start = func(_ context.Context, kit *module.Kit) error {
		return kit.Lookup("finder.thing", func(_ context.Context, _ *work.Unit, id uuid.UUID) (module.Found, bool, error) {
			return module.Found{Name: "named"}, id == want, nil
		})
	}
	var asker, stranger *module.Lookups
	needing := named("asker", "finder")
	needing.start = func(_ context.Context, kit *module.Kit) error { asker = kit.Lookups(); return nil }
	other := named("stranger")
	other.start = func(_ context.Context, kit *module.Kit) error { stranger = kit.Lookups(); return nil }
	set, err := module.Load(provider, needing, other)
	if err != nil {
		t.Fatal(err)
	}
	started, err := set.Start(t.Context(), deps())
	if err != nil {
		t.Fatal(err)
	}
	if started.Lookups("asker") != asker || started.Lookups("nobody") != nil {
		t.Error("the set does not hand out the finder of a module that started")
	}
	got, ok, err := asker.Find(t.Context(), nil, "finder.thing", want)
	if err != nil || !ok || got.Name != "named" {
		t.Errorf("a module that needs the provider: %+v %v %v", got, ok, err)
	}
	if _, ok, err = asker.Find(t.Context(), nil, "finder.thing", uuid.New()); err != nil || ok {
		t.Errorf("an id the provider does not know: %v %v", ok, err)
	}
	for name, l := range map[string]*module.Lookups{"a module that does not need it": stranger, "no finder": nil} {
		if _, _, err = l.Find(t.Context(), nil, "finder.thing", want); !errors.Is(err, module.ErrLookup) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, _, err = asker.Find(t.Context(), nil, "finder.ghost", want); !errors.Is(err, module.ErrLookup) {
		t.Errorf("a lookup nobody declared: %v", err)
	}
}
