package module_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt/sealer"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
)

func sealing(cols ...module.SealedColumn) plain {
	return with("notes", func(m *module.Manifest) { m.Sealed = cols })
}

// A module declares the sealed columns of its own schema, once each, with the names the key service takes.
func TestLoadRefusesASealedColumnItCannotHold(t *testing.T) {
	cases := map[string][]module.Module{
		"another module's table":      {sealing(module.SealedColumn{Table: "billing.hooks", Column: "key_sealed"})},
		"a table with no schema":      {sealing(module.SealedColumn{Table: "hooks", Column: "key_sealed"})},
		"a column not named sealed":   {sealing(module.SealedColumn{Table: "notes.hooks", Column: "key"})},
		"a column twice":              {sealing(module.SealedColumn{Table: "notes.hooks", Column: "key_sealed"}, module.SealedColumn{Table: "notes.hooks", Column: "key_sealed"})},
		"a module name that prefixes": {sealing(module.SealedColumn{Table: "notesy.hooks", Column: "key_sealed"})},
	}
	for name, mods := range cases {
		if _, err := module.Load(mods...); !errors.Is(err, module.ErrManifest) {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err := module.Load(sealing(module.SealedColumn{Table: "notes.hooks", Column: "key_sealed"})); err != nil {
		t.Errorf("a column of its own: %v", err)
	}
}

// The forms are given to the module that declared a column, and to no other; the kernel must have a key service to give them.
func TestAModuleThatDeclaredASealedColumnIsGivenTheFormsAndOthersAreNot(t *testing.T) {
	var given, notGiven *sealer.Units
	declares := plain{man: sealing(module.SealedColumn{Table: "notes.hooks", Column: "key_sealed"}).man, start: func(_ context.Context, k *module.Kit) error {
		given = k.Sealer()
		return nil
	}}
	plainMod := plain{man: named("other").man, start: func(_ context.Context, k *module.Kit) error {
		notGiven = k.Sealer()
		return nil
	}}
	set, err := module.Load(declares, plainMod)
	if err != nil {
		t.Fatal(err)
	}
	d := deps()
	d.Crypt = crypttest.New(t)
	if _, err = set.Start(t.Context(), d); err != nil {
		t.Fatal(err)
	}
	if given == nil || notGiven != nil {
		t.Errorf("the forms: declaring module %v, other module %v", given, notGiven)
	}
}

func TestAModuleThatDeclaredASealedColumnDoesNotStartWithoutAKeyService(t *testing.T) {
	set, err := module.Load(sealing(module.SealedColumn{Table: "notes.hooks", Column: "key_sealed"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = set.Start(t.Context(), deps()); !errors.Is(err, module.ErrStart) {
		t.Fatalf("start without a key service: %v", err)
	}
}
