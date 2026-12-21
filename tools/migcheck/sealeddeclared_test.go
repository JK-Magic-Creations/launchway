package migcheck

import (
	"path/filepath"
	"slices"
	"strings"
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

func TestASealedColumnNoManifestDeclaresFailsTheGate(t *testing.T) {
	for _, fixture := range []string{"secret", "personal"} {
		files := sealedMigrations(t, fixture)
		got := CheckSealedUndeclared(files, nil)
		if len(got) != 1 || got[0].Rule != RuleSealedUndeclared {
			t.Errorf("%s: findings %v, want one of %s", fixture, got, RuleSealedUndeclared)
		}
		if got := CheckSealedUndeclared(files, []SealedDeclared{{"probe", "probe.t", "w_sealed"}}); len(got) != 0 {
			t.Errorf("%s: a declared column was refused: %v", fixture, got)
		}
		// A declaration of the same column name in another table does not cover it.
		if got := CheckSealedUndeclared(files, []SealedDeclared{{"probe", "probe.other", "w_sealed"}}); len(got) != 1 {
			t.Errorf("%s: a declaration of another table covered it: %v", fixture, got)
		}
	}
}

func blindMigrations(t *testing.T) []data.Migration {
	t.Helper()
	files, err := data.Load(fixtureSource(t, filepath.Join("testdata", "blind-declared", "indexed")))
	if err != nil {
		t.Fatal(err)
	}
	return files
}

var (
	probeSealed = []SealedDeclared{{"probe", "probe.t", "w_sealed"}}
	probeBlind  = []BlindDeclared{{"probe", "probe.t", "w_bidx"}}
)

func TestADeclaredBlindIndexTheMigrationsHoldAsOneOverADeclaredSealedColumnPasses(t *testing.T) {
	files := blindMigrations(t)
	if got := CheckBlindDeclarations(files, probeBlind, probeSealed); len(got) != 0 {
		t.Fatalf("findings: %v", got)
	}
	if got := CheckBlindUndeclared(files, probeBlind); len(got) != 0 {
		t.Fatalf("a declared index was refused: %v", got)
	}
}

func TestADeclaredBlindIndexTheMigrationsDoNotHoldAsOneFailsTheGate(t *testing.T) {
	files := blindMigrations(t)
	for name, try := range map[string]struct {
		d      BlindDeclared
		reason string
	}{
		"no such table":       {BlindDeclared{"probe", "probe.nothing", "w_bidx"}, "no such table"},
		"no such column":      {BlindDeclared{"probe", "probe.t", "nothing_bidx"}, "no such column"},
		"clear column":        {BlindDeclared{"probe", "probe.t", "note"}, "enc=blind"},
		"a sealed column":     {BlindDeclared{"probe", "probe.t", "w_sealed"}, "enc=blind"},
		"another table's one": {BlindDeclared{"probe", "probe.other", "w_bidx"}, "no such table"},
	} {
		got := CheckBlindDeclarations(files, []BlindDeclared{try.d}, probeSealed)
		if len(got) != 1 || got[0].Rule != RuleBlindDeclared || !strings.Contains(got[0].Message, try.reason) {
			t.Errorf("%s: findings %v, want one of %s that says %q", name, got, RuleBlindDeclared, try.reason)
		}
	}
}

func TestADeclaredBlindIndexOverASealedColumnTheManifestDoesNotDeclareFailsTheGate(t *testing.T) {
	got := CheckBlindDeclarations(blindMigrations(t), probeBlind, nil)
	if len(got) != 1 || got[0].Rule != RuleBlindDeclared {
		t.Fatalf("findings %v, want one of %s", got, RuleBlindDeclared)
	}
	// The declaration of the same column name in another table does not stand for it.
	got = CheckBlindDeclarations(blindMigrations(t), probeBlind, []SealedDeclared{{"probe", "probe.other", "w_sealed"}})
	if len(got) != 1 {
		t.Fatalf("a declaration of another table's column stood for it: %v", got)
	}
}

func TestABlindIndexNoManifestDeclaresFailsTheGate(t *testing.T) {
	files := blindMigrations(t)
	got := CheckBlindUndeclared(files, nil)
	if len(got) != 1 || got[0].Rule != RuleBlindUndeclared {
		t.Fatalf("findings %v, want one of %s", got, RuleBlindUndeclared)
	}
	// A declaration of the same column name in another table does not cover it.
	if got = CheckBlindUndeclared(files, []BlindDeclared{{"probe", "probe.other", "w_bidx"}}); len(got) != 1 {
		t.Fatalf("a declaration of another table covered it: %v", got)
	}
}
