package module_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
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

// A lookup may also be found by a key; the key is bounded, the kind must be one of a module the asker needs, and a kind with no function
// by key is not found that way.
func TestAModuleFindsByKeyWhatTheModulesItNeedsBind(t *testing.T) {
	provider := finding(func(*module.Manifest) {})
	provider.start = func(_ context.Context, kit *module.Kit) error {
		return errors.Join(
			kit.Lookup("finder.thing", func(context.Context, *work.Unit, uuid.UUID) (module.Found, bool, error) {
				return module.Found{}, false, nil
			}),
			kit.LookupByKey("finder.thing", func(_ context.Context, _ *work.Unit, key string) (module.Found, bool, error) {
				return module.Found{Name: key}, key == "known", nil
			}),
			kit.LookupByKey("finder.ghost", func(context.Context, *work.Unit, string) (module.Found, bool, error) {
				return module.Found{}, false, nil
			}),
		)
	}
	set, err := module.Load(provider, named("asker", "finder"))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = set.Start(t.Context(), deps()); err == nil {
		t.Fatal("a lookup by key of a kind the manifest does not declare was bound")
	}
	provider.start = func(_ context.Context, kit *module.Kit) error {
		return errors.Join(
			kit.Lookup("finder.thing", func(context.Context, *work.Unit, uuid.UUID) (module.Found, bool, error) {
				return module.Found{}, false, nil
			}),
			kit.LookupByKey("finder.thing", func(_ context.Context, _ *work.Unit, key string) (module.Found, bool, error) {
				return module.Found{Name: key}, key == "known", nil
			}),
		)
	}
	asker := named("asker", "finder")
	stranger := named("stranger")
	var finder, outsider *module.Lookups
	asker.start = func(_ context.Context, kit *module.Kit) error { finder = kit.Lookups(); return nil }
	stranger.start = func(_ context.Context, kit *module.Kit) error { outsider = kit.Lookups(); return nil }
	set, err = module.Load(provider, asker, stranger)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = set.Start(t.Context(), deps()); err != nil {
		t.Fatal(err)
	}
	if got, ok, ferr := finder.FindByKey(t.Context(), nil, "finder.thing", "known"); ferr != nil || !ok || got.Name != "known" {
		t.Errorf("a key the provider knows: %+v %v %v", got, ok, ferr)
	}
	if _, ok, ferr := finder.FindByKey(t.Context(), nil, "finder.thing", "other"); ferr != nil || ok {
		t.Errorf("a key it does not: %v %v", ok, ferr)
	}
	for name, c := range map[string]struct {
		l         *module.Lookups
		kind, key string
	}{
		"a module that does not need it": {outsider, "finder.thing", "known"},
		"no finder":                      {nil, "finder.thing", "known"},
		"a kind nobody declared":         {finder, "finder.ghost", "known"},
		"an empty key":                   {finder, "finder.thing", ""},
		"a key over the bound":           {finder, "finder.thing", strings.Repeat("k", module.MaxLookupKey+1)},
	} {
		if _, _, ferr := c.l.FindByKey(t.Context(), nil, c.kind, c.key); !errors.Is(ferr, module.ErrLookup) {
			t.Errorf("%s: %v", name, ferr)
		}
	}
	if _, ok, ferr := finder.FindByKey(t.Context(), nil, "finder.thing", strings.Repeat("k", module.MaxLookupKey)); ferr != nil || ok {
		t.Errorf("a key at the bound is asked: %v %v", ok, ferr)
	}
}

// A kind found by id and not bound by key is not found by key.
func TestAKindNotBoundByKeyIsNotFoundByKey(t *testing.T) {
	provider := finding(func(*module.Manifest) {})
	provider.start = func(_ context.Context, kit *module.Kit) error {
		return kit.Lookup("finder.thing", func(context.Context, *work.Unit, uuid.UUID) (module.Found, bool, error) {
			return module.Found{Name: "x"}, true, nil
		})
	}
	var finder *module.Lookups
	asker := named("asker", "finder")
	asker.start = func(_ context.Context, kit *module.Kit) error { finder = kit.Lookups(); return nil }
	set, err := module.Load(provider, asker)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = set.Start(t.Context(), deps()); err != nil {
		t.Fatal(err)
	}
	if _, _, err = finder.FindByKey(t.Context(), nil, "finder.thing", "x"); !errors.Is(err, module.ErrLookup) {
		t.Errorf("by key, with no function bound: %v", err)
	}
}

// What a lookup answers is bounded: 16 attributes at most, each named in lower case and underscores, each value 256 bytes at most.
func TestWhatALookupAnswersIsBounded(t *testing.T) {
	many, exact := map[string]string{}, map[string]string{}
	for i := range module.MaxFoundAttributes + 1 {
		many[fmt.Sprintf("k%d", i)] = "v"
		if i < module.MaxFoundAttributes {
			exact[fmt.Sprintf("k%d", i)] = strings.Repeat("v", module.MaxFoundValue)
		}
	}
	exact["a"+strings.Repeat("b", 31)] = "v"
	delete(exact, "k0")
	cases := map[string]struct {
		attrs map[string]string
		ok    bool
	}{
		"none":                 {nil, true},
		"the most, at the max": {exact, true},
		"one too many":         {many, false},
		"a capital":            {map[string]string{"Tier": "x"}, false},
		"a leading digit":      {map[string]string{"1tier": "x"}, false},
		"a dash":               {map[string]string{"a-b": "x"}, false},
		"an empty name":        {map[string]string{"": "x"}, false},
		"a name too long":      {map[string]string{"a" + strings.Repeat("b", 32): "x"}, false},
		"a value too long":     {map[string]string{"tier": strings.Repeat("v", module.MaxFoundValue+1)}, false},
	}
	for name, c := range cases {
		provider := finding(func(*module.Manifest) {})
		provider.start = func(_ context.Context, kit *module.Kit) error {
			return errors.Join(
				kit.Lookup("finder.thing", func(context.Context, *work.Unit, uuid.UUID) (module.Found, bool, error) {
					return module.Found{Name: "x", Attributes: c.attrs}, true, nil
				}),
				kit.LookupByKey("finder.thing", func(context.Context, *work.Unit, string) (module.Found, bool, error) {
					return module.Found{Name: "x", Attributes: c.attrs}, true, nil
				}),
			)
		}
		var finder *module.Lookups
		asker := named("asker", "finder")
		asker.start = func(_ context.Context, kit *module.Kit) error { finder = kit.Lookups(); return nil }
		set, err := module.Load(provider, asker)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = set.Start(t.Context(), deps()); err != nil {
			t.Fatal(err)
		}
		_, ok, err := finder.Find(t.Context(), nil, "finder.thing", uuid.New())
		if c.ok != (err == nil && ok) || (!c.ok && !errors.Is(err, module.ErrLookup)) {
			t.Errorf("%s by id: %v %v", name, ok, err)
		}
		_, ok, err = finder.FindByKey(t.Context(), nil, "finder.thing", "k")
		if c.ok != (err == nil && ok) || (!c.ok && !errors.Is(err, module.ErrLookup)) {
			t.Errorf("%s by key: %v %v", name, ok, err)
		}
	}
}
