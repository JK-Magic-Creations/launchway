package migcheck

import (
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/modules/delivery"
	"github.com/jk-magic-creations/launchway-kernel/modules/devices"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/inventory"
	"github.com/jk-magic-creations/launchway-kernel/modules/ping"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/registry"
	"github.com/jk-magic-creations/launchway-kernel/modules/toggles"
	"github.com/jk-magic-creations/launchway-kernel/modules/vault"
)

// servedModules are the modules the server serves (cmd/server modules()). The next test holds this list to the modules the
// repository has migrations for, so a module that is left out fails the gate.
func servedModules() []module.Module {
	return []module.Module{delivery.Module{}, devices.Module{}, git.Module{}, inventory.Module{}, ping.Module{}, pipelines.Module{}, registry.Module{}, toggles.Module{}, vault.Module{}}
}

func TestEveryModuleWithMigrationsIsInTheListOfServedModules(t *testing.T) {
	sources, err := Discover(testlib.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	set, err := module.Load(servedModules()...)
	if err != nil {
		t.Fatal(err)
	}
	var onDisk, served []string
	for _, s := range sources {
		if s.Name != "kernel" {
			onDisk = append(onDisk, s.Name)
		}
	}
	for _, m := range set.Manifests() {
		if m.Migrations != nil {
			served = append(served, m.Name)
		}
	}
	slices.Sort(onDisk)
	slices.Sort(served)
	if !slices.Equal(onDisk, served) {
		t.Fatalf("modules with migrations on disk %v, in the served list %v", onDisk, served)
	}
}

// TestEverySealedColumnAServedModuleDeclaresIsASealedSecretInItsMigrations: a module that declares a sealed column in its manifest has
// it in its migrations as class secret with enc=sealed, or the gate fails.
func TestEverySealedColumnAServedModuleDeclaresIsASealedSecretInItsMigrations(t *testing.T) {
	set, err := module.Load(servedModules()...)
	if err != nil {
		t.Fatal(err)
	}
	sources, err := Discover(testlib.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		t.Fatal(err)
	}
	var declared []SealedDeclared
	for _, m := range set.Manifests() {
		for _, s := range m.Sealed {
			declared = append(declared, SealedDeclared{Module: m.Name, Table: s.Table, Column: s.Column})
		}
	}
	for _, f := range CheckSealedDeclarations(files, declared) {
		t.Errorf("%s: %s: %s", f.Rule, f.Where, f.Message)
	}
	for _, f := range CheckSealedUndeclared(files, declared) {
		t.Errorf("%s: %s: %s", f.Rule, f.Where, f.Message)
	}
	// The same check on the real migrations refuses a column no migration declares as sealed.
	if got := CheckSealedDeclarations(files, []SealedDeclared{{Module: "ping", Table: "ping.echoes", Column: "secret_sealed"}}); len(got) != 1 {
		t.Fatalf("a column no migration declares passed: %v", got)
	}
}

// TestEveryBlindIndexAServedModuleDeclaresIsABlindColumnInItsMigrations: a module that declares a blind index in its manifest has it in
// its migrations as enc=blind over a sealed column it declares, and a blind column no manifest declares fails the gate.
func TestEveryBlindIndexAServedModuleDeclaresIsABlindColumnInItsMigrations(t *testing.T) {
	set, err := module.Load(servedModules()...)
	if err != nil {
		t.Fatal(err)
	}
	sources, err := Discover(testlib.Root(t))
	if err != nil {
		t.Fatal(err)
	}
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		t.Fatal(err)
	}
	var sealed []SealedDeclared
	var blind []BlindDeclared
	for _, m := range set.Manifests() {
		for _, s := range m.Sealed {
			sealed = append(sealed, SealedDeclared{Module: m.Name, Table: s.Table, Column: s.Column})
		}
		for _, b := range m.Blind {
			blind = append(blind, BlindDeclared{Module: m.Name, Table: b.Table, Column: b.Column})
		}
	}
	for _, f := range CheckBlindDeclarations(files, blind, sealed) {
		t.Errorf("%s: %s: %s", f.Rule, f.Where, f.Message)
	}
	for _, f := range CheckBlindUndeclared(files, blind) {
		t.Errorf("%s: %s: %s", f.Rule, f.Where, f.Message)
	}
	// The same check on the real migrations refuses a column no migration declares as blind.
	if got := CheckBlindDeclarations(files, []BlindDeclared{{Module: "ping", Table: "ping.echoes", Column: "secret_bidx"}}, nil); len(got) != 1 {
		t.Fatalf("a column no migration declares passed: %v", got)
	}
}
