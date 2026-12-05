package archtest

// A guard for the change of a key. When a table's primary key or unique constraint changes (the index swap of an online migration
// puts base_id first, say), every statement that names the old key in ON CONFLICT (...) fails at run time with "there is no unique
// or exclusion constraint matching the ON CONFLICT specification". This test reads every ON CONFLICT (columns) of the product SQL
// and asserts that the table it inserts into has a unique key on exactly those columns in the expected catalog of each database
// (internal/engine/catalog_expected_*.txt, which an online migration changes in the same commit). Change a key without the
// statements, or the statements without the key, and it fails, naming the file and the statement. It is a required check before
// any swap (docs/development/migrations.md).

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

var (
	reInsertInto  = regexp.MustCompile(`(?is)INSERT\s+(?:OR\s+\w+\s+)?INTO\s+(\S+)`)
	reOnConflict  = regexp.MustCompile(`(?is)ON\s+CONFLICT\s*\(([^)]*)\)`)
	reIdentTable  = regexp.MustCompile(`^([a-z_][a-z0-9_]*)(?:[(,].*)?$`)
	reKeyLine     = regexp.MustCompile(`^K (?:([a-z_0-9]+)\.[a-z_0-9]+|([a-z_0-9]+)) (?:PRIMARY KEY|UNIQUE) \(([^)]*)\)`)
	reUniqueIndex = regexp.MustCompile(`^I ([a-z_0-9]+)\.[a-z_0-9]+ CREATE UNIQUE INDEX \S+ ON \S+(?: USING \w+)? \(([^)]*)\)`)
)

// conflictTarget is one ON CONFLICT (columns) in product source.
type conflictTarget struct {
	File, Table string
	Columns     []string
	Line        int
}

func colSet(list string) string {
	var cols []string
	for _, c := range strings.Split(list, ",") {
		f := strings.Fields(strings.ToLower(strings.TrimSpace(c)))
		if len(f) > 0 {
			cols = append(cols, strings.Trim(f[0], `"`))
		}
	}
	sort.Strings(cols)
	return strings.Join(cols, ",")
}

// conflictTargets reads the ON CONFLICT targets of the product Go files under root (tests, testdata and vendored trees excluded),
// and counts the statements whose table is built at run time and so cannot be checked here.
func conflictTargets(t *testing.T, root string) (found []conflictTarget, dynamic int) {
	t.Helper()
	for _, top := range []string{"internal", "cmd"} {
		_ = filepath.Walk(filepath.Join(root, top), func(path string, info os.FileInfo, err error) error {
			if err != nil {
				return nil
			}
			if info.IsDir() {
				switch info.Name() {
				case "testdata", "node_modules", ".cache":
					return filepath.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			b, err := os.ReadFile(path)
			if err != nil {
				return nil
			}
			src := string(b)
			inserts := reInsertInto.FindAllStringSubmatchIndex(src, -1)
			for _, m := range reOnConflict.FindAllStringSubmatchIndex(src, -1) {
				var table string
				for _, in := range inserts {
					if in[0] < m[0] {
						table = strings.ToLower(src[in[2]:in[3]])
					}
				}
				rel, _ := filepath.Rel(root, path)
				id := reIdentTable.FindStringSubmatch(table)
				if id == nil {
					dynamic++
					continue
				}
				table = id[1]
				found = append(found, conflictTarget{File: rel, Table: table, Columns: strings.Split(colSet(src[m[2]:m[3]]), ","),
					Line: 1 + strings.Count(src[:m[0]], "\n")})
			}
			return nil
		})
	}
	return found, dynamic
}

// uniqueKeys reads the unique keys (primary keys, unique constraints and unique indexes, as sets of columns) of each table out of an
// expected catalog listing.
func uniqueKeys(listing string) map[string]map[string]bool {
	out := map[string]map[string]bool{}
	add := func(table, cols string) {
		if out[table] == nil {
			out[table] = map[string]bool{}
		}
		out[table][colSet(cols)] = true
	}
	for _, l := range strings.Split(listing, "\n") {
		if m := reKeyLine.FindStringSubmatch(l); m != nil {
			add(m[1]+m[2], m[3])
		} else if m := reUniqueIndex.FindStringSubmatch(l); m != nil {
			add(m[1], m[2])
		}
	}
	return out
}

// conflictSignature names a finding without its line, so that moving code does not change it.
func conflictSignature(c conflictTarget) string { return c.Table + "|" + strings.Join(c.Columns, ",") }

// conflictProblems lists the statements whose ON CONFLICT columns are not a unique key of their table in the listing, as
// "signature: message" pairs.
func conflictProblems(targets []conflictTarget, listing string) []string {
	keys := uniqueKeys(listing)
	var out []string
	for _, c := range targets {
		if keys[c.Table] == nil {
			continue // a table the expected catalog does not hold (created by another path): nothing to compare
		}
		if want := strings.Join(c.Columns, ","); !keys[c.Table][want] {
			var have []string
			for k := range keys[c.Table] {
				have = append(have, "("+k+")")
			}
			sort.Strings(have)
			out = append(out, conflictSignature(c)+"\x00"+fmt.Sprintf("%s:%d: ON CONFLICT (%s) on table %s, whose unique keys in the expected catalog are %s", c.File, c.Line, want, c.Table, strings.Join(have, " ")))
		}
	}
	return out
}

func catalogListing(t *testing.T, root, db string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, "internal", "engine", "catalog_expected_"+db+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// onConflictBaselinePath lists the statements that, today, already name the key a table is to have after the wall's contraction
// (base_id first) while the expected catalog, that of a database not yet contracted, still has the old one. It can only shrink:
// converting a table's key (an online index swap) makes its entries findings that go away, and the migration that converts it
// removes them. A statement that is not on it must match the catalog.
const onConflictBaselinePath = "quality/on-conflict-baseline.json"

type onConflictBaseline struct {
	Comment  string   `json:"comment"`
	Postgres []string `json:"postgres"`
	SQLite   []string `json:"sqlite"`
}

func readOnConflictBaseline(t *testing.T, root string) map[string]map[string]bool {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, onConflictBaselinePath))
	if err != nil {
		t.Fatal(err)
	}
	var f onConflictBaseline
	if err := json.Unmarshal(b, &f); err != nil {
		t.Fatal(err)
	}
	out := map[string]map[string]bool{"postgres": {}, "sqlite": {}}
	for _, s := range f.Postgres {
		out["postgres"][s] = true
	}
	for _, s := range f.SQLite {
		out["sqlite"][s] = true
	}
	return out
}

func TestEveryOnConflictTargetIsAUniqueKeyOfTheExpectedCatalog(t *testing.T) {
	root := repoRoot(t)
	targets, dynamic := conflictTargets(t, root)
	if len(targets) < 100 {
		t.Fatalf("only %d ON CONFLICT targets were read: the extraction is broken", len(targets))
	}
	base := readOnConflictBaseline(t, root)
	if os.Getenv("UPDATE_RATCHET") == "1" {
		next := onConflictBaseline{Comment: "ON CONFLICT targets that already name the contracted key of a wall table while the expected catalog has the uncontracted one (table|columns). Only shrinks: the migration that converts a table's key removes its entries (internal/archtest/on_conflict_test.go)."}
		for _, db := range []string{"postgres", "sqlite"} {
			seen := map[string]bool{}
			for _, p := range conflictProblems(targets, catalogListing(t, root, db)) {
				sig, _, _ := strings.Cut(p, "\x00")
				if len(base[db]) > 0 && !base[db][sig] {
					t.Fatalf("refusing to update: %s is a new finding on %s; the baseline may only shrink", sig, db)
				}
				seen[sig] = true
			}
			var list []string
			for s := range seen {
				list = append(list, s)
			}
			sort.Strings(list)
			if db == "postgres" {
				next.Postgres = list
			} else {
				next.SQLite = list
			}
		}
		data, _ := json.MarshalIndent(next, "", "  ")
		if err := os.WriteFile(filepath.Join(root, onConflictBaselinePath), append(data, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	for _, db := range []string{"postgres", "sqlite"} {
		now := map[string]bool{}
		for _, p := range conflictProblems(targets, catalogListing(t, root, db)) {
			sig, msg, _ := strings.Cut(p, "\x00")
			now[sig] = true
			if !base[db][sig] {
				t.Errorf("%s: %s: a key and the statements that name it disagree; change both together (docs/development/migrations.md, 'Before a key swap')", db, msg)
			}
		}
		for sig := range base[db] {
			if !now[sig] {
				t.Errorf("%s: %s is on %s and is no longer a finding: remove it (UPDATE_RATCHET=1 go test ./internal/archtest/ -run OnConflict)", db, sig, onConflictBaselinePath)
			}
		}
	}
	t.Logf("%d ON CONFLICT targets checked against both catalogs; %d statements build their table at run time and are not read", len(targets), dynamic)
}

// The guard fails when a key in the expected catalog changes and the statements do not: here the primary key of meta gains base_id
// first in a copy of the listing, as a swap would leave it.
func TestOnConflictGuardFailsWhenAKeyChangesWithoutTheStatements(t *testing.T) {
	root := repoRoot(t)
	targets, _ := conflictTargets(t, root)
	for _, db := range []string{"postgres", "sqlite"} {
		listing := catalogListing(t, root, db)
		var changed []string
		for _, l := range strings.Split(listing, "\n") {
			if strings.HasPrefix(l, "K meta.") || strings.HasPrefix(l, "K meta ") || strings.HasPrefix(l, "I meta.meta_pkey") {
				l = strings.Replace(l, "(key)", "(base_id, key)", 1)
			}
			changed = append(changed, l)
		}
		if strings.Join(changed, "\n") == listing {
			t.Fatalf("%s: the listing has no meta key to change", db)
		}
		got := conflictProblems(targets, strings.Join(changed, "\n"))
		if len(got) == 0 || !strings.Contains(strings.Join(got, "\n"), "ON CONFLICT (key) on table meta") ||
			readOnConflictBaseline(t, root)[db]["meta|key"] {
			t.Fatalf("%s: a key changed in the catalog and no statement was named: %v", db, got)
		}
	}
}
