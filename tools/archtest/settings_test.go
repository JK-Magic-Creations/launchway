package archtest

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// A setting of a session, a transaction or a login (the planner's, a timeout, the Organization's binding) changes how every
// statement after it runs, so it is set in a few named helpers and nowhere else: a set_config call, or a SET, RESET or ALTER ROLE,
// USER, DATABASE or SYSTEM statement, in a string of Go or a .sql file that is not a migration (the migration check refuses
// those statements there), is refused outside the files below. Each entry is a helper that exists, and the test fails when one no
// longer holds a setting, so the list cannot grow stale.
func settingHelpers() map[string]string {
	return map[string]string{
		// The data layer's helpers, the only ones in production code.
		"kernel/data/planned.go":     "the hold of the reads of the trails: the planner held to indexes and a statement timeout",
		"kernel/data/pool.go":        "the limits set at the start of every transaction, and the longest duration",
		"kernel/data/partitioned.go": "the lock timeout lifted around a concurrent build of an index, and put back",
		// The binding of an Organization and housekeeping, in the tenancy part's queries and what sqlc writes from them.
		"kernel/tenancy/queries/organizations.sql":               "the binding of a transaction to an Organization, and the housekeeping flag",
		"kernel/tenancy/internal/tenancydb/organizations.sql.go": "what sqlc writes from the tenancy part's queries",
		// The test helpers: fixtures that bind a transaction, and the explain probes that choose a plan's mode.
		"internal/testlib/fixture/queries/widgets.sql":         "the fixture's binding of a transaction and of a session",
		"internal/testlib/fixture/fixturedb/widgets.sql.go":    "what sqlc writes from the fixture's queries",
		"internal/testlib/ledgerfix/queries/ledger.sql":        "the owner's transaction bound to an Organization, to write entries of the ledger",
		"internal/testlib/ledgerfix/ledgerfixdb/ledger.sql.go": "what sqlc writes from the ledger fixture's queries",
		"internal/testlib/wall/queries/dump.sql":               "the wall suite's binding of a transaction",
		"internal/testlib/wall/walldb/dump.sql.go":             "what sqlc writes from the wall suite's queries",
		"internal/testlib/ddl/owner_delete_all.sql":            "an owner's statement bound to an Organization",
		"internal/testlib/ddl/owner_insert_row.sql":            "an owner's statement bound to an Organization",
		"internal/testlib/ddl/owner_move_row.sql":              "an owner's statement bound to an Organization",
		"internal/testlib/ddl/owner_truncate.sql":              "an owner's statement bound to an Organization",
		"internal/testlib/ddl/owner_update_all.sql":            "an owner's statement bound to an Organization",
		"internal/testlib/ddl/owner_update_id.sql":             "an owner's statement bound to an Organization",
		"internal/testlib/explainsql/bind.sql":                 "the explain probes' binding of a transaction",
		"internal/testlib/explainsql/custom.sql":               "the explain probes' plan mode",
		"internal/testlib/explainsql/generic.sql":              "the explain probes' plan mode",
		"internal/testlib/probe/stored_binding.sql":            "a login made to hold a stored binding, which the login check refuses",
		"internal/testlib/probe/stored_search_path.sql":        "a login made to hold a stored search path, which the login check refuses",
		// The data layer's own tests of these settings.
		"kernel/data/appendonly_test.go": "a transaction bound by hand, to show the guard of the ledger holds",
		"kernel/data/door_test.go":       "a session given a longest duration, to show a transaction keeps it",
		"kernel/data/erase_test.go":      "the ledger written in a transaction bound by hand",
		"kernel/data/logins_test.go":     "the read login turning off its own read-only default, to show it gains nothing",
		"kernel/data/longest_test.go":    "a login given a longest duration, to show the pool's check",
		"kernel/data/migrate_test.go":    "a session that turns row security off, to show the runner refuses it",
		// The rules' own fixtures.
		"tools/archtest/settings_test.go": "this rule's fixtures",
	}
}

var (
	settingCall      = regexp.MustCompile(`(?i)\bset_config\s*\(`)
	settingStatement = regexp.MustCompile(`(?is)^(set\s+((local|session)\s+)?([a-z_][a-z0-9_.]*\s*(=|to\s)|role\s|session\s+authorization\s|time\s+zone\s|transaction\s|constraints\s)` +
		`|reset\s+[a-z_][a-z0-9_.]*\s*$|alter\s+(role|user)\s.*\s(set|reset)\s|alter\s+database\s.*\s(set|reset)\s|alter\s+system\s)`)
	sqlLineComment = regexp.MustCompile(`--[^\n]*`)
)

// settingIn reports whether a text of SQL sets a setting: a set_config call anywhere, or a statement (after its comments) that is
// SET, RESET or ALTER ROLE, USER, DATABASE or SYSTEM. A SET clause of an UPDATE is not a statement of its own.
func settingIn(text string) bool {
	if settingCall.MatchString(text) {
		return true
	}
	for _, stmt := range strings.Split(sqlLineComment.ReplaceAllString(text, ""), ";") {
		if settingStatement.MatchString(strings.TrimSpace(stmt)) {
			return true
		}
	}
	return false
}

// settingsIn reports whether a file sets a setting: a .sql file as a whole, a Go file in any of its strings.
func settingsIn(rel string, data []byte) (bool, error) {
	if strings.HasSuffix(rel, ".sql") {
		return settingIn(string(data)), nil
	}
	f, err := parser.ParseFile(token.NewFileSet(), rel, data, parser.SkipObjectResolution)
	if err != nil {
		return false, err
	}
	found := false
	ast.Inspect(f, func(n ast.Node) bool {
		if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING {
			if text, uerr := strconv.Unquote(lit.Value); uerr == nil && settingIn(text) {
				found = true
			}
		}
		return !found
	})
	return found, nil
}

// judgedForSettings says whether a file is read by the rule: Go and SQL, but not a migration, which the migration check holds,
// nor the fixtures of a check (testdata), which are wrong on purpose and never run.
func judgedForSettings(rel string) bool {
	if !strings.HasSuffix(rel, ".go") && !strings.HasSuffix(rel, ".sql") {
		return false
	}
	parts := strings.Split(filepath.ToSlash(rel), "/")
	return !slices.Contains(parts, "migrations") && !slices.Contains(parts, "testdata")
}

func TestSettingsAreChangedOnlyByTheNamedHelpers(t *testing.T) {
	root := testlib.Root(t)
	files, err := trackedFiles(root)
	if err != nil {
		t.Fatal(err)
	}
	helpers := settingHelpers()
	seen := map[string]bool{}
	for _, rel := range files {
		if !judgedForSettings(rel) {
			continue
		}
		data, rerr := os.ReadFile(filepath.Clean(filepath.Join(root, filepath.FromSlash(rel))))
		if errors.Is(rerr, fs.ErrNotExist) {
			continue // a file the change adds under a protected directory, judged where the change's own gates run it
		}
		if rerr != nil {
			t.Fatal(rerr)
		}
		found, perr := settingsIn(rel, data)
		if perr != nil {
			t.Errorf("%s: %v", rel, perr)
			continue
		}
		if !found {
			continue
		}
		seen[rel] = true
		if _, ok := helpers[rel]; !ok {
			t.Errorf("%s changes a setting (set_config, SET, RESET or ALTER ROLE ... SET) outside the named helpers: use the hold (data.HoldToIndexes), the limits of InTx or the binding of the tenancy part", rel)
		}
	}
	for rel := range helpers {
		if !seen[rel] && slices.Contains(files, rel) {
			t.Errorf("%s is named as a helper that changes a setting and no longer changes one: take it off the list", rel)
		}
	}
}

func TestTheSettingRuleRefusesEachFormAndPassesTheRest(t *testing.T) {
	for text, want := range map[string]bool{
		"SELECT set_config('enable_seqscan', 'off', true)":                 true,
		"select SET_CONFIG ('jit', 'off', false)":                          true,
		"SET LOCAL statement_timeout = 0":                                  true,
		"set session transaction_timeout to 0":                             true,
		"RESET ALL":                                                        true,
		"ALTER ROLE app SET transaction_timeout = 0":                       true,
		"alter database db set enable_seqscan = off":                       true,
		"ALTER SYSTEM SET jit = off":                                       true,
		"-- name: Plan :exec\nSET plan_cache_mode = force_custom":          true,
		"SELECT 1; SET LOCAL lock_timeout = 0":                             true,
		"UPDATE things\nSET name = 'x'":                                    false,
		"INSERT INTO t (a) VALUES (1) ON CONFLICT (a) DO UPDATE SET a = 2": false,
		"SELECT current_setting('statement_timeout')":                      false,
		"ALTER TABLE t SET (fillfactor = 70)":                              false,
		"a setting of the planner":                                         false,
	} {
		if got := settingIn(text); got != want {
			t.Errorf("%q: %v, want %v", text, got, want)
		}
	}
	found, err := settingsIn("kernel/a/a.go", []byte("package a\n\nconst q = `SELECT set_config('jit', 'off', true)`\n"))
	if err != nil || !found {
		t.Errorf("a Go string: %v, %v", found, err)
	}
	found, err = settingsIn("kernel/a/a.go", []byte("package a\n\n// set_config('jit', 'off', true) in a comment\nconst q = \"SELECT 1\"\n"))
	if err != nil || found {
		t.Errorf("a comment: %v, %v", found, err)
	}
	for rel, want := range map[string]bool{"kernel/a/queries/a.sql": true, "kernel/data/migrations/0001_a.sql": false, "tools/c/testdata/q.sql": false, "kernel/a/a.go": true, "web/a.ts": false} {
		if got := judgedForSettings(rel); got != want {
			t.Errorf("%s judged %v, want %v", rel, got, want)
		}
	}
}
