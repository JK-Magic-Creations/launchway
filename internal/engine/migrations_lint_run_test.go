package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// lastShippedMigration is the newest migration that had shipped when the lint was introduced. Migrations up to it cannot be
// changed, so their findings are on the baseline; a later one has no baseline entry and must be clean. It never moves.
const lastShippedMigration = 93

const lintBaselinePath = "../../quality/migration-lint-baseline.json"

type lintBaselineEntry struct {
	Migration int    `json:"migration"`
	Rule      string `json:"rule"`
	Table     string `json:"table,omitempty"`
}

type lintBaseline struct {
	Comment     string              `json:"comment"`
	LastShipped int                 `json:"last_shipped_migration"`
	Findings    []lintBaselineEntry `json:"findings"`
}

func (e lintBaselineEntry) key() string {
	return lintFinding{Migration: e.Migration, Rule: e.Rule, Table: e.Table}.key()
}

// sample reads a testdata migration: its header lines say its compatibility, the tables that exist before it, the growth
// class of each table, and the rules it must be refused for (none for a migration the lint must allow).
func readLintSample(t *testing.T, path string) (ms []lintMigration, want []string, registry map[string]store.Growth) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	registry = map[string]store.Growth{}
	c := breaking
	var existing []string
	for _, line := range strings.Split(string(raw), "\n") {
		k, v, ok := strings.Cut(strings.TrimPrefix(line, "-- "), ": ")
		if !strings.HasPrefix(line, "-- ") {
			continue
		}
		if !ok {
			k, v = strings.TrimSuffix(strings.TrimPrefix(line, "-- "), ":"), ""
		}
		switch k {
		case "compat":
			if v == "additive" {
				c = additive
			}
		case "existing":
			existing = strings.Fields(v)
		case "class":
			f := strings.Fields(v)
			registry[f[0]] = store.Growth(f[1])
		case "want":
			want = strings.Fields(v)
		}
	}
	var setup strings.Builder
	for _, n := range existing {
		setup.WriteString("CREATE TABLE " + n + " (id TEXT PRIMARY KEY, note TEXT, size INTEGER, at INTEGER, key TEXT, kind TEXT, run_id TEXT, name TEXT);\n")
	}
	ms = []lintMigration{{Number: 1, Compat: breaking, SQL: setup.String()}, {Number: 2, Compat: c, SQL: string(raw)}}
	return ms, want, registry
}

// Each rule is shown on a sample migration under testdata: the forms the rules forbid are refused with the named rule, and
// the forms they allow (a small table rebuilt by copy, an index on a table created in the same migration, a constant default,
// a foreign key added NOT VALID) are not.
func TestMigrationLintRulesOnSamples(t *testing.T) {
	files, err := filepath.Glob("testdata/migration_lint/*.sql")
	if err != nil || len(files) < 20 {
		t.Fatalf("the lint samples are missing: %v (%d files)", err, len(files))
	}
	for _, f := range files {
		t.Run(strings.TrimSuffix(filepath.Base(f), ".sql"), func(t *testing.T) {
			ms, want, reg := readLintSample(t, f)
			got := map[string]bool{}
			for _, fd := range lintMigrations(ms, func(n string) (store.Growth, bool) { g, ok := reg[n]; return g, ok }, func(n string) bool { _, ok := reg[n]; return ok }) {
				if fd.Migration == 2 {
					got[fd.Rule] = true
				}
			}
			for _, w := range want {
				if !got[w] {
					t.Errorf("rule %s did not refuse the sample", w)
				}
				delete(got, w)
			}
			for r := range got {
				t.Errorf("rule %s refused the sample, which it should allow", r)
			}
		})
	}
}

func TestMigrationLintAllowsSmallTableRebuild(t *testing.T) {
	ms, want, reg := readLintSample(t, "testdata/migration_lint/small_table_rebuild_ok.sql")
	if len(want) != 0 {
		t.Fatal("the sample is meant to be allowed")
	}
	if fs := lintMigrations(ms, func(n string) (store.Growth, bool) { g, ok := reg[n]; return g, ok }, func(n string) bool { _, ok := reg[n]; return ok }); len(fs) != 0 {
		t.Fatalf("a rebuild of a small table was refused: %v", fs)
	}
}

// Every message says what to do instead.
func TestMigrationLintMessagesSayWhatToDo(t *testing.T) {
	for _, r := range []string{ruleAdditiveBreaks, ruleLargeIndex, ruleLargeRewrite, ruleLargeConstraint, ruleNewTableNoClass, ruleDialectRawSQL, ruleConcurrentInMig} {
		msg := lintFinding{Migration: 1, Rule: r, Table: "t", Statement: "s"}.Message()
		if !strings.Contains(msg, "["+r+"]") || len(lintAdvice[r]) < 60 {
			t.Errorf("rule %s has no usable message: %q", r, msg)
		}
	}
}

func readLintBaseline(t *testing.T) lintBaseline {
	t.Helper()
	raw, err := os.ReadFile(lintBaselinePath)
	if err != nil {
		t.Fatalf("%v (create it with `make migration-lint-update`)", err)
	}
	var b lintBaseline
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	return b
}

func currentLintFindings() []lintFinding {
	return lintMigrations(registeredMigrations(), registryGrowth, inRegistry)
}

// The registered migrations are clean except for the findings of the migrations that had shipped, which are a baseline that
// only shrinks. A migration after the last shipped one has no exemption.
func TestRegisteredMigrationsPassTheLint(t *testing.T) {
	fs := currentLintFindings()
	if os.Getenv("UPDATE_LINT_BASELINE") == "1" {
		writeLintBaseline(t, fs)
	}
	b := readLintBaseline(t)
	if b.LastShipped != lastShippedMigration {
		t.Fatalf("last_shipped_migration is %d: it is %d and never moves, so that a new migration cannot be exempted", b.LastShipped, lastShippedMigration)
	}
	for _, problem := range lintProblems(fs, b) {
		t.Error(problem)
	}
	now := map[string]bool{}
	for _, f := range fs {
		now[f.key()] = true
	}
	for _, e := range b.Findings {
		if !now[e.key()] {
			t.Errorf("the baseline lists migration %d, rule %s, table %q, which no longer is a finding: remove it (make migration-lint-update)", e.Migration, e.Rule, e.Table)
		}
	}
	byRule := map[string]int{}
	for _, f := range fs {
		byRule[f.Rule]++
	}
	t.Logf("findings in registered migrations by rule: %v (total %d)", byRule, len(fs))
}

// lintProblems returns the findings that are not allowed: any in a migration after the last shipped one, and any in an earlier
// migration that the baseline does not list.
func lintProblems(fs []lintFinding, b lintBaseline) []string {
	listed := map[string]bool{}
	var out []string
	for _, e := range b.Findings {
		if e.Migration > lastShippedMigration {
			out = append(out, fmt.Sprintf("the baseline exempts migration %d, which is newer than the last shipped (%d): fix the migration instead", e.Migration, lastShippedMigration))
		}
		listed[e.key()] = true
	}
	for _, f := range fs {
		if f.Migration > lastShippedMigration || !listed[f.key()] {
			out = append(out, f.Message())
		}
	}
	return out
}

// A migration after the last shipped one has no exemption, even if someone adds it to the baseline.
func TestANewMigrationGetsNoExemption(t *testing.T) {
	ms := append(registeredMigrations(), lintMigration{Number: lastShippedMigration + 1, Compat: additive, SQL: "CREATE INDEX events_new_idx ON events(at);\n"})
	fs := lintMigrations(ms, registryGrowth, inRegistry)
	b := readLintBaseline(t)
	if p := lintProblems(fs, b); len(p) != 1 || !strings.Contains(p[0], ruleLargeIndex) {
		t.Fatalf("an index on events in a new migration was not refused once: %v", p)
	}
	b.Findings = append(b.Findings, lintBaselineEntry{Migration: lastShippedMigration + 1, Rule: ruleLargeIndex, Table: "events"})
	if p := lintProblems(fs, b); len(p) != 2 {
		t.Fatalf("baselining a new migration was accepted: %v", p)
	}
}

func writeLintBaseline(t *testing.T, fs []lintFinding) {
	t.Helper()
	old := map[string]bool{}
	if raw, err := os.ReadFile(lintBaselinePath); err == nil {
		var b lintBaseline
		if json.Unmarshal(raw, &b) == nil {
			for _, e := range b.Findings {
				old[e.key()] = true
			}
		}
	}
	b := lintBaseline{
		Comment:     "Findings of the migration lint in migrations that had shipped before it existed (internal/engine/migrations_lint_test.go, docs/development/migrations.md). A shipped migration cannot be changed, so these are known; the list may only shrink, and a migration after last_shipped_migration has no entry and must be clean. Lower with `make migration-lint-update`.",
		LastShipped: lastShippedMigration,
	}
	for _, f := range fs {
		if f.Migration > lastShippedMigration {
			t.Fatalf("refusing to baseline a finding of migration %d: %s", f.Migration, f.Message())
		}
		if len(old) > 0 && !old[f.key()] {
			t.Fatalf("refusing to update: a new finding would join the baseline: %s", f.Message())
		}
		b.Findings = append(b.Findings, lintBaselineEntry{Migration: f.Migration, Rule: f.Rule, Table: f.Table})
	}
	sort.SliceStable(b.Findings, func(i, j int) bool { return b.Findings[i].key() < b.Findings[j].key() })
	raw, _ := json.MarshalIndent(b, "", "  ")
	if err := os.WriteFile(lintBaselinePath, append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}
