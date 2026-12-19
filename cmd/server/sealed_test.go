package main

import (
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/tools/migcheck"
)

// TestEverySealedColumnAServedModuleDeclaresIsASealedSecretInItsMigrations: a module that declares a sealed column in its manifest
// has it in its migrations as class secret with enc=sealed, or the gate fails.
func TestEverySealedColumnAServedModuleDeclaresIsASealedSecretInItsMigrations(t *testing.T) {
	set, err := module.Load(modules()...)
	if err != nil {
		t.Fatal(err)
	}
	files, err := data.Load(sourcesOf(set)...)
	if err != nil {
		t.Fatal(err)
	}
	var declared []migcheck.SealedDeclared
	for _, m := range set.Manifests() {
		for _, s := range m.Sealed {
			declared = append(declared, migcheck.SealedDeclared{Module: m.Name, Table: s.Table, Column: s.Column})
		}
	}
	for _, f := range migcheck.CheckSealedDeclarations(files, declared) {
		t.Errorf("%s: %s: %s", f.Rule, f.Where, f.Message)
	}
}

// TestADeclarationTheMigrationsDoNotHoldFailsOnTheRealMigrations: the same check, on the real migrations, refuses a column no
// migration declares as sealed.
func TestADeclarationTheMigrationsDoNotHoldFailsOnTheRealMigrations(t *testing.T) {
	set, err := module.Load(modules()...)
	if err != nil {
		t.Fatal(err)
	}
	files, err := data.Load(sourcesOf(set)...)
	if err != nil {
		t.Fatal(err)
	}
	got := migcheck.CheckSealedDeclarations(files, []migcheck.SealedDeclared{{Module: "ping", Table: "ping.echoes", Column: "secret_sealed"}})
	if len(got) != 1 || got[0].Rule != migcheck.RuleSealedDeclared {
		t.Fatalf("findings %v, want one of %s", got, migcheck.RuleSealedDeclared)
	}
}
