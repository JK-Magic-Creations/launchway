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
		"kernel/data/lend.go":        "the statement timeout of a call a transaction is lent to, put back when the call is done",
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
		"internal/testlib/orgrows/bind.sql":                    "the owner's session bound to an Organization, to fill and read each of its tables",
		"internal/testlib/orgrows/defer.sql":                   "the owner's transaction with its checks at the end, to fill tables that refer to each other",
		"internal/testlib/probe/stored_binding.sql":            "a login made to hold a stored binding, which the login check refuses",
		"internal/testlib/probe/stored_search_path.sql":        "a login made to hold a stored search path, which the login check refuses",
		// The data layer's own tests of these settings.
		"kernel/data/appendonly_test.go": "a transaction bound by hand, to show the guard of the ledger holds",
		"kernel/data/commit_test.go":     "the check at commit's own tests: a unit's transaction bound by hand, and the server-side benchmark that clears the marks and runs the check at once",
		"kernel/data/mark_test.go":       "the mark's own tests: a transaction bound by hand, and a session in replica mode, to show the mark still fires",
		"kernel/data/early_test.go":      "the check at commit's own tests: SET CONSTRAINTS run early, by name and for all, to show a check run before commit cannot be escaped",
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

// A string built at run time, by concatenation or from a format, is read with each part not known (an operand that is not a
// string constant, a verb of the format) standing for a name; such a string that begins with SET or RESET, a word and nothing
// known after it is a setting too, whatever the name.
var (
	unknownPart  = "x"
	formatVerb   = regexp.MustCompile(`%[-+# 0-9.*\[\]]*[a-zA-Z%]`)
	builtSetting = regexp.MustCompile(`(?is)^(set|reset)\s+((local|session)\s+)?` + unknownPart + `\b`)
)

// builtIn reports whether a string built at run time from these parts, as above, sets a setting.
func builtIn(text string) bool {
	text = strings.TrimSpace(sqlLineComment.ReplaceAllString(text, ""))
	return settingIn(text) || builtSetting.MatchString(text)
}

// concatenated is the text of a concatenation, with each operand that is not a string literal standing as an unknown part; ok is
// false when no operand is a string literal.
func concatenated(e ast.Expr) (text string, ok bool) {
	switch x := e.(type) {
	case *ast.BinaryExpr:
		if x.Op != token.ADD {
			return unknownPart, false
		}
		l, lok := concatenated(x.X)
		r, rok := concatenated(x.Y)
		return l + r, lok || rok
	case *ast.ParenExpr:
		return concatenated(x.X)
	case *ast.BasicLit:
		if x.Kind == token.STRING {
			if t, err := strconv.Unquote(x.Value); err == nil {
				return t, true
			}
		}
	}
	return unknownPart, false
}

// formatted is the format of a call of fmt.Sprintf (or another print function of fmt with a format) with its verbs standing as
// unknown parts; ok is false for any other call.
func formatted(call *ast.CallExpr) (string, bool) {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || len(call.Args) == 0 {
		return "", false
	}
	pkg, ok := sel.X.(*ast.Ident)
	if !ok || pkg.Name != "fmt" || !strings.HasSuffix(sel.Sel.Name, "f") {
		return "", false
	}
	format := call.Args[0]
	if strings.HasPrefix(sel.Sel.Name, "F") && len(call.Args) > 1 {
		format = call.Args[1]
	}
	text, ok := concatenated(format)
	return formatVerb.ReplaceAllString(text, unknownPart), ok
}

// settingsIn reports whether a file sets a setting: a .sql file as a whole, a Go file in any of its strings, whether a literal,
// a concatenation or the format of a print function of fmt.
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
		switch x := n.(type) {
		case *ast.BasicLit:
			if x.Kind == token.STRING {
				if text, uerr := strconv.Unquote(x.Value); uerr == nil && settingIn(text) {
					found = true
				}
			}
		case *ast.BinaryExpr:
			if text, ok := concatenated(x); ok && builtIn(text) {
				found = true
			}
		case *ast.CallExpr:
			if text, ok := formatted(x); ok && builtIn(text) {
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
	// The cases are in a file of their own: as strings of Go they would be SQL text in Go, which another rule refuses.
	cases, err := os.ReadFile(filepath.Join("testdata", "settings.txt"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(string(cases), "\n") {
		verdict, text, ok := strings.Cut(line, "\t")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		n++
		text = strings.ReplaceAll(text, `\n`, "\n")
		if got := settingIn(text); got != (verdict == "refused") {
			t.Errorf("%q: refused %v, want %s", text, got, verdict)
		}
	}
	if n < 20 {
		t.Fatalf("read %d cases of testdata/settings.txt", n)
	}
	found, err := settingsIn("kernel/a/a.go", []byte("package a\n\nconst q = `SELECT set_config('jit', 'off', true)`\n"))
	if err != nil || !found {
		t.Errorf("a Go string: %v, %v", found, err)
	}
	found, err = settingsIn("kernel/a/a.go", []byte("package a\n\n// set_config('jit', 'off', true) in a comment\nconst q = \"SELECT 1\"\n"))
	if err != nil || found {
		t.Errorf("a comment: %v, %v", found, err)
	}
	goCases(t)
	for rel, want := range map[string]bool{"kernel/a/queries/a.sql": true, "kernel/data/migrations/0001_a.sql": false, "tools/c/testdata/q.sql": false, "kernel/a/a.go": true, "web/a.ts": false} {
		if got := judgedForSettings(rel); got != want {
			t.Errorf("%s judged %v, want %v", rel, got, want)
		}
	}
}

// goCases reads the cases of strings built in Go (testdata/settings-go.txt): "refused" or "passed", a tab, and an expression of
// Go, judged as the value of a variable of a file where name and value are variables of their own.
func goCases(t *testing.T) {
	t.Helper()
	cases, err := os.ReadFile(filepath.Join("testdata", "settings-go.txt"))
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, line := range strings.Split(string(cases), "\n") {
		verdict, expr, ok := strings.Cut(line, "\t")
		if !ok || strings.HasPrefix(line, "#") {
			continue
		}
		n++
		src := "package a\n\nimport \"fmt\"\n\nvar name, value = \"a\", 1\n\nvar _ = " + expr + "\n"
		if found, perr := settingsIn("kernel/a/a.go", []byte(src)); perr != nil || found != (verdict == "refused") {
			t.Errorf("%s: refused %v, %v; want %s", expr, found, perr, verdict)
		}
	}
	if n < 10 {
		t.Fatalf("read %d cases of testdata/settings-go.txt", n)
	}
}
