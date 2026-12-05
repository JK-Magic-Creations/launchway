package engine

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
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
	var kind string
	var needs []int
	var steps []lintStep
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
		case "kind":
			kind = v
		case "needs":
			for _, f := range strings.Fields(v) {
				n, _ := strconv.Atoi(f)
				needs = append(needs, n)
			}
		case "step", "backfill":
			// -- step: owner | name | SQL            -- backfill: app | name | batch | SQL (the batch may be empty: no bound declared)
			f := strings.SplitN(v, " | ", 4)
			st := lintStep{RunsAs: f[0], Name: f[1], SQL: f[len(f)-1]}
			if k == "backfill" {
				st.Backfill = true
				st.Batch, _ = strconv.Atoi(f[2])
			}
			steps = append(steps, st)
		}
	}
	var setup strings.Builder
	for _, n := range existing {
		setup.WriteString("CREATE TABLE " + n + " (id TEXT PRIMARY KEY, note TEXT, size INTEGER, at INTEGER, key TEXT, kind TEXT, run_id TEXT, name TEXT);\n")
	}
	ms = []lintMigration{{Number: 1, Compat: breaking, SQL: setup.String()}, {Number: 2, Compat: c, SQL: string(raw), Kind: kind, Needs: needs, Steps: steps}}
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
	ex := readLintExemptions(t)
	for _, problem := range lintProblems(fs, b, ex) {
		t.Error(problem)
	}
	for _, problem := range exemptionProblems(ex, registeredMigrations(), fs) {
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
func lintProblems(fs []lintFinding, b lintBaseline, ex []lintExemption) []string {
	exempt := map[string]bool{}
	for _, e := range ex {
		exempt[lintFinding{Migration: e.Migration, Rule: e.Rule, Table: e.Table}.key()] = true
	}
	listed := map[string]bool{}
	var out []string
	for _, e := range b.Findings {
		if e.Migration > lastShippedMigration {
			out = append(out, fmt.Sprintf("the baseline exempts migration %d, which is newer than the last shipped (%d): fix the migration instead", e.Migration, lastShippedMigration))
		}
		listed[e.key()] = true
	}
	for _, f := range fs {
		if f.Migration > lastShippedMigration && exempt[f.key()] && exemptableRules[f.Rule] {
			continue
		}
		if f.Migration > lastShippedMigration || !listed[f.key()] {
			out = append(out, f.Message())
		}
	}
	return out
}

// A migration after the last shipped one has no exemption, even if someone adds it to the baseline.
func TestANewMigrationGetsNoExemption(t *testing.T) {
	ms := append(registeredMigrations()[:lastShippedMigration:lastShippedMigration], lintMigration{Number: lastShippedMigration + 1, Compat: additive, SQL: "CREATE INDEX events_new_idx ON events(at);\n"})
	fs := lintMigrations(ms, registryGrowth, inRegistry)
	b := readLintBaseline(t)
	if p := lintProblems(fs, b, nil); len(p) != 1 || !strings.Contains(p[0], ruleLargeIndex) {
		t.Fatalf("an index on events in a new migration was not refused once: %v", p)
	}
	b.Findings = append(b.Findings, lintBaselineEntry{Migration: lastShippedMigration + 1, Rule: ruleLargeIndex, Table: "events"})
	if p := lintProblems(fs, b, nil); len(p) != 2 {
		t.Fatalf("baselining a new migration was accepted: %v", p)
	}
}

// refuseNewBaselineEntries returns the findings the committed baseline does not have. The update only ever lowers the baseline:
// it must not be able to add a finding, not even after someone emptied the file first, so it compares with the committed copy.
func refuseNewBaselineEntries(committed []lintBaselineEntry, fs []lintFinding) []string {
	have := map[string]bool{}
	for _, e := range committed {
		have[e.key()] = true
	}
	var out []string
	for _, f := range fs {
		if !have[f.key()] {
			out = append(out, f.Message())
		}
	}
	return out
}

func committedLintBaseline(t *testing.T) []lintBaselineEntry {
	t.Helper()
	cmd := exec.Command("git", "show", "HEAD:quality/migration-lint-baseline.json")
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "GIT_ASKPASS=/bin/false", "SSH_ASKPASS_REQUIRE=never")
	raw, err := cmd.Output()
	if err != nil {
		t.Fatalf("the committed baseline could not be read (git show HEAD:quality/migration-lint-baseline.json): %v", err)
	}
	var b lintBaseline
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	return b.Findings
}

func TestLintBaselineUpdateCannotAddFindings(t *testing.T) {
	committed := []lintBaselineEntry{{Migration: 5, Rule: ruleLargeIndex, Table: "a"}}
	fs := []lintFinding{{Migration: 5, Rule: ruleLargeIndex, Table: "a"}, {Migration: 6, Rule: ruleLargeIndex, Table: "b"}}
	if p := refuseNewBaselineEntries(committed, fs); len(p) != 1 || !strings.Contains(p[0], "migration 6") {
		t.Fatalf("a finding the committed baseline lacks was not refused: %v", p)
	}
	if p := refuseNewBaselineEntries(nil, fs); len(p) != 2 {
		t.Fatalf("an emptied baseline let findings be added again: %v", p)
	}
}

func writeLintBaseline(t *testing.T, fs []lintFinding) {
	t.Helper()
	if p := refuseNewBaselineEntries(committedLintBaseline(t), fs); len(p) > 0 {
		t.Fatalf("refusing to update: the baseline only shrinks, and the committed one lacks %d of these findings:\n%s", len(p), strings.Join(p, "\n"))
	}
	b := lintBaseline{
		Comment:     "Findings of the migration lint in migrations that had shipped before it existed (internal/engine/migrations_lint_test.go, docs/development/migrations.md). A shipped migration cannot be changed, so these are known; the list may only shrink, and a migration after last_shipped_migration has no entry and must be clean. Lower with `make migration-lint-update`.",
		LastShipped: lastShippedMigration,
	}
	for _, f := range fs {
		if f.Migration > lastShippedMigration {
			t.Fatalf("refusing to baseline a finding of migration %d: %s", f.Migration, f.Message())
		}
		b.Findings = append(b.Findings, lintBaselineEntry{Migration: f.Migration, Rule: f.Rule, Table: f.Table})
	}
	sort.SliceStable(b.Findings, func(i, j int) bool { return b.Findings[i].key() < b.Findings[j].key() })
	raw, _ := json.MarshalIndent(b, "", "  ")
	if err := os.WriteFile(lintBaselinePath, append(raw, '\n'), 0o644); err != nil {
		t.Fatal(err)
	}
}

// ---- exemptions ----

const lintExemptionsPath = "../../quality/migration-lint-exemptions.json"

// exemptableRules are the only rules a migration may carry a declared exemption from: the three that online migration steps
// will make unnecessary. The others (an additive migration that breaks old code, a table with no class, raw dialect SQL) never.
var exemptableRules = map[string]bool{ruleLargeIndex: true, ruleLargeRewrite: true, ruleLargeConstraint: true}

type lintExemption struct {
	Migration int    `json:"migration"`
	Rule      string `json:"rule"`
	Table     string `json:"table"`
	Note      string `json:"note"`
}

type lintExemptionFile struct {
	Comment    string          `json:"comment"`
	Exemptions []lintExemption `json:"exemptions"`
}

func readLintExemptions(t *testing.T) []lintExemption {
	t.Helper()
	raw, err := os.ReadFile(lintExemptionsPath)
	if err != nil {
		t.Fatal(err)
	}
	var f lintExemptionFile
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f.Exemptions
}

// touches says whether any statement of the migration names the table.
func touches(sql, table string) bool {
	re := regexp.MustCompile(`(?i)(^|[^a-z_0-9])` + regexp.QuoteMeta(table) + `($|[^a-z_0-9])`)
	for _, s := range lintStatements(sql) {
		if re.MatchString(s) {
			return true
		}
	}
	return false
}

// exemptionProblems returns what is wrong with the declared exemptions: no cost note (or one that does not say the lock time and
// how it was estimated), a rule that cannot be exempted, a migration that is not a new one, a table the migration does not
// touch, or an exemption that exempts nothing.
func exemptionProblems(ex []lintExemption, ms []lintMigration, fs []lintFinding) []string {
	var out []string
	hit := map[string]bool{}
	for _, f := range fs {
		hit[f.key()] = true
	}
	for _, e := range ex {
		id := fmt.Sprintf("exemption of migration %d, rule %s, table %s", e.Migration, e.Rule, e.Table)
		note := strings.ToLower(e.Note)
		switch {
		case len(strings.TrimSpace(e.Note)) < 80 || !strings.Contains(note, "lock") || !strings.Contains(note, "estimat"):
			out = append(out, id+" has no cost note: say which tables, why it cannot wait for online migration steps, the expected lock time at the largest realistic table size and how it was estimated")
		case !exemptableRules[e.Rule]:
			out = append(out, id+": that rule cannot be exempted (only "+ruleLargeIndex+", "+ruleLargeRewrite+" and "+ruleLargeConstraint+" can)")
		case e.Migration <= lastShippedMigration || e.Migration > len(ms):
			out = append(out, id+": only a migration after the last shipped one ("+fmt.Sprint(lastShippedMigration)+") that this build registers can be exempted")
		case e.Table == "" || !touches(ms[e.Migration-1].SQL, e.Table):
			out = append(out, id+": the migration does not touch that table")
		case !hit[lintFinding{Migration: e.Migration, Rule: e.Rule, Table: e.Table}.key()]:
			out = append(out, id+" is unused: the migration has no such finding; remove it")
		}
	}
	return out
}

func TestLintExemptionsAreRefusedWhenTheyAreNotComplete(t *testing.T) {
	const note = "work_items and work_sprints; online steps do not exist yet; the lock lasts about 3 s at 2 million rows, estimated by building the index on a copy of the XL seed"
	ms := append(registeredMigrations()[:lastShippedMigration:lastShippedMigration], lintMigration{Number: lastShippedMigration + 1, Compat: additive, SQL: "CREATE INDEX events_new_idx ON events(at);\n"})
	fs := lintMigrations(ms, registryGrowth, inRegistry)
	good := lintExemption{Migration: lastShippedMigration + 1, Rule: ruleLargeIndex, Table: "events", Note: note}
	if p := exemptionProblems([]lintExemption{good}, ms, fs); len(p) != 0 {
		t.Fatalf("a complete exemption was refused: %v", p)
	}
	if p := lintProblems(fs, readLintBaseline(t), []lintExemption{good}); len(p) != 0 {
		t.Fatalf("a complete exemption did not exempt: %v", p)
	}
	bad := func(what, want string, mut func(*lintExemption)) {
		e := good
		mut(&e)
		p := exemptionProblems([]lintExemption{e}, ms, fs)
		if len(p) != 1 || !strings.Contains(p[0], want) {
			t.Errorf("%s: want one problem containing %q, got %v", what, want, p)
		}
	}
	bad("no note", "no cost note", func(e *lintExemption) { e.Note = "" })
	bad("a note without a lock time", "no cost note", func(e *lintExemption) { e.Note = strings.Repeat("it is fine and small and quick. ", 4) })
	bad("a rule that cannot be exempted", "cannot be exempted", func(e *lintExemption) { e.Rule = ruleAdditiveBreaks })
	bad("dialect rule", "cannot be exempted", func(e *lintExemption) { e.Rule = ruleDialectRawSQL })
	bad("new table rule", "cannot be exempted", func(e *lintExemption) { e.Rule = ruleNewTableNoClass })
	bad("a shipped migration", "after the last shipped", func(e *lintExemption) { e.Migration = lastShippedMigration })
	bad("a table the migration does not touch", "does not touch", func(e *lintExemption) { e.Table = "logs" })
	bad("unused", "is unused", func(e *lintExemption) { e.Rule = ruleLargeRewrite })
	// An exemption never hides a finding of a rule that cannot be exempted.
	ms2 := append(registeredMigrations()[:lastShippedMigration:lastShippedMigration], lintMigration{Number: lastShippedMigration + 1, Compat: additive, SQL: "ALTER TABLE events DROP COLUMN at;\n"})
	fs2 := lintMigrations(ms2, registryGrowth, inRegistry)
	if p := lintProblems(fs2, readLintBaseline(t), []lintExemption{{Migration: lastShippedMigration + 1, Rule: ruleAdditiveBreaks, Table: "events", Note: note}}); len(p) == 0 {
		t.Fatal("an exemption hid an additive-breaks finding")
	}
}

func TestRegisteredExemptionsAreComplete(t *testing.T) {
	for _, p := range exemptionProblems(readLintExemptions(t), registeredMigrations(), currentLintFindings()) {
		t.Error(p)
	}
}
