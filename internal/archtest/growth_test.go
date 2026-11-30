package archtest

// Growth classes and bounds (internal/store/tables.go, docs/development/growth-classes.md): every table of the registry
// says how it grows and what limits it, and the tables nothing limits are a list that can only shrink.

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

const growthBaselinePath = "quality/growth-baseline.json"

type growthBaseline struct {
	Comment string   `json:"comment"`
	Tables  []string `json:"tables"`
}

func isNoBound(b string) bool { return strings.HasPrefix(b, store.NoBound) }

// growthProblems returns what is wrong with the growth declarations of a registry, given the tables on the baseline.
func growthProblems(tables []store.Table, baseline []string) []string {
	var out []string
	listed := map[string]bool{}
	for _, n := range baseline {
		listed[n] = true
	}
	seen := map[string]bool{}
	for _, tb := range tables {
		seen[tb.Name] = true
		switch tb.Growth {
		case store.GrowthSmall, store.GrowthGrows, store.GrowthQueue, store.GrowthRollup:
		case "":
			out = append(out, fmt.Sprintf("table %s has no growth class: set Growth (small, grows, queue or rollup) and Bound in internal/store/tables.go (docs/development/growth-classes.md)", tb.Name))
			continue
		default:
			out = append(out, fmt.Sprintf("table %s has the growth class %q, which is not small, grows, queue or rollup", tb.Name, tb.Growth))
			continue
		}
		if strings.TrimSpace(tb.Bound) == "" {
			out = append(out, fmt.Sprintf("table %s has no Bound: say in plain words what limits it, or begin with %q if nothing does", tb.Name, store.NoBound))
		}
		if tb.Growth != store.GrowthSmall && tb.BoundKey == "" {
			out = append(out, fmt.Sprintf("table %s grows (%s) and names no BoundKey: name the column a retention rule or a partition would key on", tb.Name, tb.Growth))
		}
		switch {
		case isNoBound(tb.Bound) && tb.Growth == store.GrowthSmall:
			out = append(out, fmt.Sprintf("table %s is small but its Bound says nothing limits it: a table nothing limits is grows, not small", tb.Name))
		case isNoBound(tb.Bound) && !listed[tb.Name]:
			out = append(out, fmt.Sprintf("table %s grows with nothing to bound it and is not on the shrink-only list: give it a bound (a retention rule, a cap, or removal with a bounded parent); the list only shrinks, it takes no new table (%s)", tb.Name, growthBaselinePath))
		case !isNoBound(tb.Bound) && listed[tb.Name]:
			out = append(out, fmt.Sprintf("table %s is bounded now: remove it from %s (make growth-update)", tb.Name, growthBaselinePath))
		}
	}
	for _, n := range baseline {
		if !seen[n] {
			out = append(out, fmt.Sprintf("%s lists %s, which is not in the registry: remove it (make growth-update)", growthBaselinePath, n))
		}
	}
	sort.Strings(out)
	return out
}

func readGrowthBaseline(t *testing.T) growthBaseline {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join(repoRoot(t), growthBaselinePath))
	if err != nil {
		t.Fatal(err)
	}
	var b growthBaseline
	if err := json.Unmarshal(raw, &b); err != nil {
		t.Fatal(err)
	}
	return b
}

// unboundedTables returns the sorted names of the tables whose Bound says nothing limits them.
func unboundedTables(tables []store.Table) []string {
	var out []string
	for _, tb := range tables {
		if isNoBound(tb.Bound) {
			out = append(out, tb.Name)
		}
	}
	sort.Strings(out)
	return out
}

func TestEveryTableDeclaresGrowth(t *testing.T) {
	b := readGrowthBaseline(t)
	if os.Getenv("UPDATE_GROWTH_BASELINE") == "1" {
		// Lowering only: the list becomes the tables that are on it and still unbounded.
		have := map[string]bool{}
		for _, n := range unboundedTables(store.Tables) {
			have[n] = true
		}
		var keep []string
		for _, n := range b.Tables {
			if have[n] {
				keep = append(keep, n)
			}
		}
		if len(keep) != len(b.Tables) {
			b.Tables = keep
			raw, _ := json.MarshalIndent(b, "", "  ")
			if err := os.WriteFile(filepath.Join(repoRoot(t), growthBaselinePath), append(raw, '\n'), 0o644); err != nil {
				t.Fatal(err)
			}
			t.Logf("%s lowered to %d tables", growthBaselinePath, len(keep))
		}
	}
	for _, p := range growthProblems(store.Tables, b.Tables) {
		t.Error(p)
	}
	counts := map[store.Growth]int{}
	for _, tb := range store.Tables {
		counts[tb.Growth]++
	}
	t.Logf("tables by growth class: small %d, grows %d, queue %d, rollup %d; unbounded %d of %d", counts[store.GrowthSmall],
		counts[store.GrowthGrows], counts[store.GrowthQueue], counts[store.GrowthRollup], len(b.Tables), len(store.Tables))
}

func sample(name string, g store.Growth, bound, key string) store.Table {
	return store.Table{Name: name, Class: store.Pending, Stage: "S2", Growth: g, Bound: bound, BoundKey: key}
}

func TestGrowthCheckRefusesWhatTheRulesForbid(t *testing.T) {
	cases := []struct {
		what     string
		table    store.Table
		baseline []string
		want     string
	}{
		{"no class", store.Table{Name: "t", Class: store.Scoped}, nil, "no growth class"},
		{"unknown class", sample("t", "huge", "x", "at"), nil, "not small, grows, queue or rollup"},
		{"no bound text", sample("t", store.GrowthGrows, "", "at"), nil, "has no Bound"},
		{"grows without a key", sample("t", store.GrowthGrows, "removed with the Flight", ""), nil, "names no BoundKey"},
		{"unbounded and not on the list", sample("t", store.GrowthGrows, store.NoBound+": history", "at"), nil, "not on the shrink-only list"},
		{"small but unbounded", sample("t", store.GrowthSmall, store.NoBound+": x", ""), []string{"t"}, "a table nothing limits is grows"},
		{"bounded but still listed", sample("t", store.GrowthGrows, "removed after 30 days", "at"), []string{"t"}, "is bounded now"},
		{"listed but gone", sample("t", store.GrowthSmall, "one per person", ""), []string{"gone"}, "which is not in the registry"},
	}
	for _, c := range cases {
		got := strings.Join(growthProblems([]store.Table{c.table}, c.baseline), "\n")
		if !strings.Contains(got, c.want) {
			t.Errorf("%s: want a problem containing %q, got %q", c.what, c.want, got)
		}
	}
	ok := []store.Table{sample("a", store.GrowthSmall, "one per person", ""), sample("b", store.GrowthGrows, "removed after 30 days", "at"),
		sample("c", store.GrowthQueue, store.NoBound+": never swept", "at")}
	if p := growthProblems(ok, []string{"c"}); len(p) != 0 {
		t.Errorf("a correct registry has problems: %v", p)
	}
}
