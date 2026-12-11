package migcheck

import (
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

func repoRules(t *testing.T) Rules {
	t.Helper()
	rules, err := LoadRules(filepath.Join(testlib.Root(t), "quality", "rules.json"))
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// fixtureSource is a directory of testdata with a migrations/ directory in it, as the source "probe".
func fixtureSource(dir string) data.Source {
	return data.Source{Name: "probe", FS: os.DirFS(dir)}
}

// checkSources migrates the sources into a fresh database and runs both halves of the check, like the repository check.
func checkSources(t *testing.T, rules Rules, sources ...data.Source) []Finding {
	t.Helper()
	pool := testlib.Database(t, sources...)
	found, err := Check(t.Context(), pool, rules, sources...)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestTheRepositoryMigrationsFollowTheConventions(t *testing.T) {
	root := testlib.Root(t)
	sources, err := Discover(root)
	if err != nil {
		t.Fatal(err)
	}
	rules := repoRules(t)
	for _, f := range checkSources(t, rules, sources...) {
		t.Error(f)
	}
	// The check must have seen something: the ledger is the one table of the kernel today.
	pool := testlib.Database(t, sources...)
	cat, err := loadCatalogue(t.Context(), pool)
	if err != nil || len(cat) == 0 {
		t.Fatalf("the catalogue held %d tables, %v: a check that sees nothing passes nothing", len(cat), err)
	}
}

func TestTheExampleTableFollowsTheConventions(t *testing.T) {
	rules := repoRules(t)
	for _, f := range checkSources(t, rules, fixture.Source()) {
		t.Error(f)
	}
	pool := testlib.Database(t, fixture.Source())
	cat, err := loadCatalogue(t.Context(), pool)
	if err != nil {
		t.Fatal(err)
	}
	seen := false
	for _, tb := range cat {
		seen = seen || tb.key() == "fixture.widgets"
	}
	if !seen {
		t.Fatal("the example table was not in the catalogue")
	}
}

// fixtureDirs lists the variants under testdata/<kind>/<rule>/, or under testdata/<kind>/ when rule is "".
func fixtureDirs(t *testing.T, kind, rule string) []string {
	t.Helper()
	dir := filepath.Join("testdata", kind, rule)
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, filepath.Join(dir, e.Name()))
		}
	}
	return out
}

func rulesOf(found []Finding) []string {
	var out []string
	for _, f := range found {
		out = append(out, f.Rule)
	}
	sort.Strings(out)
	return slices.Compact(out)
}

func fixtureRules(t *testing.T, dir string) Rules {
	t.Helper()
	path := filepath.Join(dir, "rules.json")
	if _, err := os.Stat(path); err != nil {
		return repoRules(t)
	}
	text, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		t.Fatal(err)
	}
	rules, err := ParseRules(path, []byte(`{"migrations": `+string(text)+`}`))
	if err != nil {
		t.Fatal(err)
	}
	return rules
}

// Every rule that reads statements refuses a file that breaks it, and says which rule.
func TestEachStatementRuleRefusesItsFixtures(t *testing.T) {
	for _, rule := range StatementRules {
		dirs := fixtureDirs(t, "refuse", rule)
		if len(dirs) == 0 {
			t.Errorf("rule %s has no fixture that proves it refuses a violation", rule)
		}
		for _, dir := range dirs {
			t.Run(rule+"/"+filepath.Base(dir), func(t *testing.T) {
				files, err := data.Load(fixtureSource(dir))
				if err != nil {
					t.Fatal(err)
				}
				got := rulesOf(CheckStatements(files))
				if !slices.Contains(got, rule) {
					t.Fatalf("the rule %s did not refuse its fixture (rules that did: %v)", rule, got)
				}
			})
		}
	}
}

// Every rule that reads the catalogue refuses a schema that breaks it, in a real database.
func TestEachCatalogueRuleRefusesItsFixtures(t *testing.T) {
	for _, rule := range CatalogueRules {
		dirs := fixtureDirs(t, "refuse-catalogue", rule)
		if len(dirs) == 0 {
			t.Errorf("rule %s has no fixture that proves it refuses a violation", rule)
		}
		for _, dir := range dirs {
			t.Run(rule+"/"+filepath.Base(dir), func(t *testing.T) {
				pool := testlib.Database(t, fixtureSource(dir))
				found, err := CheckCatalogue(t.Context(), pool, fixtureRules(t, dir))
				if err != nil {
					t.Fatal(err)
				}
				if got := rulesOf(found); !slices.Contains(got, rule) {
					t.Fatalf("the rule %s did not refuse its fixture (rules that did: %v)", rule, got)
				}
			})
		}
	}
}

// A fixture directory for a rule that does not exist, or a rule with a misspelt name, is refused: a test that
// looks for nothing proves nothing.
func TestNoFixtureIsForAnUnknownRule(t *testing.T) {
	known := append(slices.Clone(StatementRules), CatalogueRules...)
	for _, kind := range []string{"refuse", "refuse-catalogue"} {
		for _, dir := range fixtureDirs(t, kind, "") {
			if !slices.Contains(known, filepath.Base(dir)) {
				t.Errorf("%s is a fixture for no rule", dir)
			}
		}
	}
	if len(known) < 30 {
		t.Fatalf("only %d rules are known", len(known))
	}
}

// The controls: files that follow the rules pass, so a refusal is not an accident of the harness.
func TestFilesThatFollowTheRulesPass(t *testing.T) {
	for _, dir := range fixtureDirs(t, "accept", "") {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			files, err := data.Load(fixtureSource(dir))
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range CheckStatements(files) {
				t.Error(f)
			}
			// And they are real: the database runs them.
			pool := testlib.Database(t, fixtureSource(dir))
			pool.Close()
		})
	}
}

func TestASchemaThatFollowsTheRulesPasses(t *testing.T) {
	for _, dir := range fixtureDirs(t, "accept-catalogue", "") {
		t.Run(filepath.Base(dir), func(t *testing.T) {
			pool := testlib.Database(t, fixtureSource(dir))
			found, err := CheckCatalogue(t.Context(), pool, fixtureRules(t, dir))
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range found {
				t.Error(f)
			}
		})
	}
}

func TestFindingsSayWhereAndWhy(t *testing.T) {
	files, err := data.Load(fixtureSource("testdata/refuse/drop/column"))
	if err != nil {
		t.Fatal(err)
	}
	got := CheckStatements(files)
	if len(got) != 1 || !strings.HasPrefix(got[0].Where, "probe/0002_change.sql:1") || !strings.Contains(got[0].String(), "[drop]") {
		t.Fatalf("got %v", got)
	}
}

func TestLoadRulesRefusesWhatItCannotUse(t *testing.T) {
	if _, err := LoadRules("testdata/rules/good.json"); err != nil {
		t.Fatalf("a good file: %v", err)
	}
	for _, name := range []string{"no-section", "not-json", "unknown-field", "no-scope-column", "no-reason", "unqualified", "twice"} {
		if _, err := LoadRules("testdata/rules/" + name + ".json"); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if _, err := LoadRules("testdata/rules/missing.json"); err == nil {
		t.Error("a file that is not there was accepted")
	}
}

func TestDiscoverFindsModuleMigrationsAndRefusesStrayKernelOnes(t *testing.T) {
	tree := testlib.WriteTree(t, map[string]string{
		"modules/alpha/migrations/0001_one.sql": "-- one\n",
		"modules/beta/other/file.txt":           "x",
		"kernel/data/migrations/0001_x.sql":     "-- x\n",
	})
	got, err := Discover(tree)
	if err != nil || len(got) != 1 || got[0].Name != "alpha" {
		t.Fatalf("got %v, %v", got, err)
	}
	stray := testlib.WriteTree(t, map[string]string{"kernel/tenancy/migrations/0001_x.sql": "-- x\n"})
	if _, err := Discover(stray); err == nil {
		t.Fatal("a second kernel source was accepted")
	}
}

func TestCheckReportsAFileThatBreaksTheLoadingRules(t *testing.T) {
	pool := testlib.Database(t)
	bad := data.Source{Name: "probe", FS: os.DirFS("testdata/nowhere")}
	if _, err := Check(t.Context(), pool, repoRules(t), bad); err == nil {
		t.Fatal("a source that cannot be read was accepted")
	}
}

func TestCheckReportsADatabaseThatCannotBeRead(t *testing.T) {
	pool := testlib.Database(t)
	pool.Close()
	if _, err := Check(t.Context(), pool, repoRules(t)); err == nil {
		t.Fatal("a closed pool was accepted")
	}
}
