package migcheck

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// declaredFixture loads a fixture and holds it to the FULL class rules, as well as to the rule of the declarations that is under test:
// a fixture that the class rules refuse proves nothing about a column that a module may declare.
func declaredFixture(t *testing.T, kind, class string) ([]data.Migration, []Finding) {
	t.Helper()
	dir := filepath.Join("testdata", kind, class)
	files, err := data.Load(fixtureSource(t, dir))
	if err != nil {
		t.Fatal(err)
	}
	return files, CheckClassification(files, classRules(t, dir))
}

func sealedMigrations(t *testing.T, class string) []data.Migration {
	t.Helper()
	files, whole := declaredFixture(t, "sealed-declared", class)
	if len(whole) != 0 {
		t.Fatalf("the class rules refuse the fixture of a sealed %s column: %v", class, whole)
	}
	return files
}

func blindMigrations(t *testing.T, class string) []data.Migration {
	t.Helper()
	files, whole := declaredFixture(t, "blind-declared", class)
	if len(whole) != 0 {
		t.Fatalf("the class rules refuse the fixture of a blind index of class %s: %v", class, whole)
	}
	return files
}

var (
	probeSealed = []SealedDeclared{{"probe", "probe.t", "w_sealed"}}
	probeBlind  = []BlindDeclared{{"probe", "probe.t", "w_bidx"}}
)

func TestADeclaredSealedColumnTheMigrationsHoldAsSealedInAClassThatMayBeSealedPassesTheDeclarationAndTheClassRules(t *testing.T) {
	for _, class := range []string{"secret", "personal", "customer-content"} {
		files := sealedMigrations(t, class)
		if got := CheckSealedDeclarations(files, probeSealed); len(got) != 0 {
			t.Errorf("%s: findings: %v", class, got)
		}
		if got := CheckSealedUndeclared(files, probeSealed); len(got) != 0 {
			t.Errorf("%s: a declared column was refused: %v", class, got)
		}
	}
}

func TestADeclaredSealedColumnTheMigrationsDoNotKnowFailsTheGate(t *testing.T) {
	for _, class := range []string{"secret", "personal", "customer-content"} {
		files := sealedMigrations(t, class)
		for name, try := range map[string]struct {
			d       SealedDeclared
			message string
		}{
			"no such table":  {SealedDeclared{"probe", "probe.nothing", "w_sealed"}, "no such table"},
			"no such column": {SealedDeclared{"probe", "probe.t", "nothing_sealed"}, "no such column"},
			"clear column":   {SealedDeclared{"probe", "probe.t", "note"}, "is not declared enc=sealed, in class secret, personal or customer_content"},
		} {
			got := CheckSealedDeclarations(files, []SealedDeclared{try.d})
			if len(got) != 1 || got[0].Rule != RuleSealedDeclared || !strings.Contains(got[0].Message, try.message) {
				t.Errorf("%s, %s: findings %v, want one of %s that says %q", class, name, got, RuleSealedDeclared, try.message)
			}
		}
	}
}

func TestADeclaredBlindColumnIsNoSealedColumnAndAnIndexOfASecretIsRefusedByTheClassRulesToo(t *testing.T) {
	// A blind index declared as sealed is not sealed; and the blind index of a secret is a fixture the class rules refuse by themselves.
	files, whole := declaredFixture(t, "blind-declared", "secret")
	if !slices.ContainsFunc(whole, func(f Finding) bool { return f.Rule == RuleEncryptionRequired }) {
		t.Fatalf("the class rules did not refuse a blind index of a secret: %v", whole)
	}
	if got := CheckSealedDeclarations(files, []SealedDeclared{{"probe", "probe.t", "w_bidx"}}); len(got) != 1 || got[0].Rule != RuleSealedDeclared {
		t.Errorf("a blind index declared as sealed: %v", got)
	}
}

func TestASealedColumnNoManifestDeclaresFailsTheGate(t *testing.T) {
	for _, class := range []string{"secret", "personal", "customer-content"} {
		files := sealedMigrations(t, class)
		got := CheckSealedUndeclared(files, nil)
		if len(got) != 1 || got[0].Rule != RuleSealedUndeclared {
			t.Errorf("%s: findings %v, want one of %s", class, got, RuleSealedUndeclared)
		}
		// A declaration of the same column name in another table does not cover it.
		if got := CheckSealedUndeclared(files, []SealedDeclared{{"probe", "probe.other", "w_sealed"}}); len(got) != 1 {
			t.Errorf("%s: a declaration of another table covered it: %v", class, got)
		}
	}
}

func TestADeclaredBlindIndexTheMigrationsHoldAsOneOverADeclaredSealedColumnOfItsClassPassesTheDeclarationAndTheClassRules(t *testing.T) {
	for _, class := range []string{"personal", "customer-content"} {
		files := blindMigrations(t, class)
		if got := CheckBlindDeclarations(files, probeBlind, probeSealed); len(got) != 0 {
			t.Errorf("%s: findings: %v", class, got)
		}
		if got := CheckBlindUndeclared(files, probeBlind); len(got) != 0 {
			t.Errorf("%s: a declared index was refused: %v", class, got)
		}
	}
}

func TestADeclaredBlindIndexTheMigrationsDoNotHoldAsOneFailsTheGate(t *testing.T) {
	for _, class := range []string{"personal", "customer-content"} {
		files := blindMigrations(t, class)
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
				t.Errorf("%s, %s: findings %v, want one of %s that says %q", class, name, got, RuleBlindDeclared, try.reason)
			}
		}
	}
}

func TestADeclaredBlindIndexOfASecretIsRefusedByTheDeclarationAndByTheClassRules(t *testing.T) {
	files, whole := declaredFixture(t, "blind-declared", "secret")
	got := CheckBlindDeclarations(files, probeBlind, probeSealed)
	if len(got) != 1 || got[0].Rule != RuleBlindDeclared || !strings.Contains(got[0].Message, "never secret") {
		t.Errorf("findings %v, want one of %s that says a blind index is never of a secret", got, RuleBlindDeclared)
	}
	if !slices.ContainsFunc(whole, func(f Finding) bool { return f.Rule == RuleEncryptionRequired }) {
		t.Errorf("the class rules, run over the same files, did not refuse it: %v", whole)
	}
}

func TestADeclaredBlindIndexOfAnotherClassThanItsSourceIsRefusedByTheDeclarationAndByTheClassRules(t *testing.T) {
	files, whole := declaredFixture(t, "blind-declared", "mismatch")
	got := CheckBlindDeclarations(files, probeBlind, probeSealed)
	if len(got) != 1 || got[0].Rule != RuleBlindDeclared || !strings.Contains(got[0].Message, "is the class of the column it indexes") {
		t.Errorf("findings %v, want one of %s that says the class of the source", got, RuleBlindDeclared)
	}
	if !slices.ContainsFunc(whole, func(f Finding) bool { return f.Rule == RuleBlindShape }) {
		t.Errorf("the class rules, run over the same files, did not refuse it: %v", whole)
	}
}

func TestADeclaredBlindIndexOverASealedColumnTheManifestDoesNotDeclareFailsTheGate(t *testing.T) {
	for _, class := range []string{"personal", "customer-content"} {
		files := blindMigrations(t, class)
		got := CheckBlindDeclarations(files, probeBlind, nil)
		if len(got) != 1 || got[0].Rule != RuleBlindDeclared {
			t.Fatalf("%s: findings %v, want one of %s", class, got, RuleBlindDeclared)
		}
		// The declaration of the same column name in another table does not stand for it.
		if got = CheckBlindDeclarations(files, probeBlind, []SealedDeclared{{"probe", "probe.other", "w_sealed"}}); len(got) != 1 {
			t.Fatalf("%s: a declaration of another table's column stood for it: %v", class, got)
		}
	}
}

func TestABlindIndexNoManifestDeclaresFailsTheGate(t *testing.T) {
	for _, class := range []string{"personal", "customer-content"} {
		files := blindMigrations(t, class)
		got := CheckBlindUndeclared(files, nil)
		if len(got) != 1 || got[0].Rule != RuleBlindUndeclared {
			t.Fatalf("%s: findings %v, want one of %s", class, got, RuleBlindUndeclared)
		}
		// A declaration of the same column name in another table does not cover it.
		if got = CheckBlindUndeclared(files, []BlindDeclared{{"probe", "probe.other", "w_bidx"}}); len(got) != 1 {
			t.Fatalf("%s: a declaration of another table covered it: %v", class, got)
		}
	}
}

func TestADeclaredSealedColumnOfAClassThatIsHeldInTheClearIsRefused(t *testing.T) {
	for _, class := range []string{"public", "operational"} {
		files, whole := declaredFixture(t, "sealed-declared", class)
		if !slices.ContainsFunc(whole, func(f Finding) bool { return f.Rule == RuleClassAttributes }) {
			t.Errorf("%s: the class rules did not refuse a sealed column: %v", class, whole)
		}
		got := CheckSealedDeclarations(files, probeSealed)
		if len(got) != 1 || got[0].Rule != RuleSealedDeclared || !strings.Contains(got[0].Message, "in class secret, personal or customer_content") {
			t.Errorf("%s: findings %v, want one of %s", class, got, RuleSealedDeclared)
		}
	}
}
