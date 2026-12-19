package migcheck

import (
	"path/filepath"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

func sealedMigrations(t *testing.T, fixture string) []data.Migration {
	t.Helper()
	files, err := data.Load(fixtureSource(t, filepath.Join("testdata", "sealed-declared", fixture)))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func TestADeclaredSealedColumnTheMigrationsHoldAsASealedSecretPasses(t *testing.T) {
	files := sealedMigrations(t, "secret")
	if got := CheckSealedDeclarations(files, []SealedDeclared{{"probe", "probe.t", "w_sealed"}}); len(got) != 0 {
		t.Fatalf("findings: %v", got)
	}
}

func TestADeclaredSealedColumnTheMigrationsDoNotKnowFailsTheGate(t *testing.T) {
	files := sealedMigrations(t, "secret")
	for name, d := range map[string]SealedDeclared{
		"no such table":  {"probe", "probe.nothing", "w_sealed"},
		"no such column": {"probe", "probe.t", "nothing_sealed"},
		"clear column":   {"probe", "probe.t", "note"},
	} {
		got := CheckSealedDeclarations(files, []SealedDeclared{d})
		if len(got) != 1 || got[0].Rule != RuleSealedDeclared {
			t.Errorf("%s: findings %v, want one of %s", name, got, RuleSealedDeclared)
		}
	}
}

func TestADeclaredSealedColumnOfAnotherClassFailsTheGate(t *testing.T) {
	files := sealedMigrations(t, "personal")
	got := CheckSealedDeclarations(files, []SealedDeclared{{"probe", "probe.t", "w_sealed"}})
	if !slices.ContainsFunc(got, func(f Finding) bool { return f.Rule == RuleSealedDeclared }) {
		t.Fatalf("a sealed personal column was accepted as a module's sealed secret: %v", got)
	}
}
