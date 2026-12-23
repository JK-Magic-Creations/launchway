// Package archtest holds the architecture tests: the import rules, the banned
// calls, the tolerated-list check and the pipeline check. Each gate runs on
// the repository and on fixtures that prove it refuses a violation.
package archtest

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// rule is one banned thing, read from quality/rules.json.
type rule struct {
	ID      string   `json:"id"`
	Kind    string   `json:"kind"`
	Targets []string `json:"targets"`
	Scope   string   `json:"scope"`
	Home    []string `json:"home"`
	// TestHome lists directories whose test files (and only those) may use what an import or ref rule bans there; their production files
	// stay refused, and, as with Home, a directory under one is not covered.
	TestHome []string `json:"test_home"`
	MainOK   bool     `json:"main_ok"`
	// GeneratedOK exempts the files sqlc writes (the exact output paths listed in sqlc.yaml), and no other file,
	// whatever header a file carries.
	GeneratedOK bool `json:"generated_ok"`
	// Paths lists the exact import paths an "importonly" rule permits in its home files and in the files sqlc writes; any
	// other import from the rule's target families there is refused.
	Paths  []string `json:"paths"`
	Reason string   `json:"reason"`
	Use    string   `json:"use"`
}

// ruleFile is the whole of quality/rules.json.
type ruleFile struct {
	CoverageFloor float64  `json:"coverage_floor"`
	Licenses      []string `json:"licenses"`
	Layers        []string `json:"layers"`
	Protected     []string `json:"protected"`
	Bans          []rule   `json:"bans"`
	// Migrations is read by the migration check (tools/migcheck), which refuses what it does not know.
	Migrations json.RawMessage `json:"migrations"`
}

var knownKinds = map[string]bool{
	"import": true, "ref": true, "errtext": true, "gostmt": true, "comment": true, "dotimport": true,
	"identwords": true, "init": true, "pkgvar": true, "generated": true, "testmain": true, "noassert": true,
	"literal": true, "roundtrip": true, "httpclient": true, "ifacemethod": true, "discard": true, "conversion": true, "emptytable": true,
	"sqltext": true, "embedsql": true, "stmtcall": true, "importonly": true, "reflectcall": true, "unboundopt": true, "kernelimport": true, "walltested": true, "closurectx": true, "everycallback": true, "unitkeep": true, "constarg": true, "surface": true, "scopetype": true, "modulekeep": true, "moduleescape": true,
}

var knownScopes = map[string]bool{"code": true, "tests": true, "all": true}

// loadRuleFile reads and validates the rules file. Unknown fields are refused, so
// a list of tolerated offenders cannot be added to it.
func loadRuleFile(path string) (ruleFile, error) {
	var file ruleFile
	data, err := os.ReadFile(filepath.Clean(path))
	if err != nil {
		return file, fmt.Errorf("read rules: %w", err)
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return file, fmt.Errorf("decode rules: %w", err)
	}
	if file.CoverageFloor <= 0 || file.CoverageFloor > 100 || len(file.Licenses) == 0 || len(file.Layers) == 0 || len(file.Protected) == 0 {
		return file, fmt.Errorf("rules: coverage_floor, licenses, layers and protected are required")
	}
	return file, validateRules(file.Bans)
}

func validateRules(rules []rule) error {
	seen := map[string]bool{}
	for _, r := range rules {
		switch {
		case r.ID == "" || seen[r.ID]:
			return fmt.Errorf("rule id %q is empty or repeated", r.ID)
		case !knownKinds[r.Kind]:
			return fmt.Errorf("rule %s: unknown kind %q", r.ID, r.Kind)
		case !knownScopes[r.Scope]:
			return fmt.Errorf("rule %s: unknown scope %q", r.ID, r.Scope)
		case r.Reason == "" || r.Use == "":
			return fmt.Errorf("rule %s: reason and use are required", r.ID)
		}
		if err := validateTestHome(r); err != nil {
			return err
		}
		seen[r.ID] = true
	}
	return nil
}

// validateTestHome refuses a test_home that cannot mean what it says: on a kind that does not take one, on a rule that never looks at
// tests, or naming a directory that is also a home (a directory cannot be allowed everything and tests only).
func validateTestHome(r rule) error {
	if len(r.TestHome) == 0 {
		return nil
	}
	switch {
	case r.Kind != "import" && r.Kind != "ref" && r.Kind != "kernelimport":
		return fmt.Errorf("rule %s: test_home is only for the import, ref and kernelimport kinds", r.ID)
	case r.Scope == "code":
		return fmt.Errorf("rule %s: test_home on a rule whose scope is code means nothing: it never looks at tests", r.ID)
	}
	for _, d := range r.TestHome {
		if slices.Contains(r.Home, d) {
			return fmt.Errorf("rule %s: %s is in both home and test_home", r.ID, d)
		}
	}
	return nil
}

func repoRuleFile(t *testing.T) ruleFile {
	t.Helper()
	file, err := loadRuleFile(filepath.Join(testlib.Root(t), "quality", "rules.json"))
	if err != nil {
		t.Fatal(err)
	}
	return file
}

func repoRules(t *testing.T) []rule {
	t.Helper()
	return repoRuleFile(t).Bans
}

func TestRulesFileIsValid(t *testing.T) {
	if len(repoRules(t)) == 0 {
		t.Fatal("the rules file holds no rules")
	}
}

func TestRulesFileRefusesTolerance(t *testing.T) {
	dir := t.TempDir()
	const head = `{"coverage_floor":80,"licenses":["MIT"],"layers":["kernel"],"protected":["Makefile"],`
	cases := map[string]string{
		"offenders":    head + `"bans":[{"id":"a","kind":"ref","scope":"all","reason":"r","use":"u","offenders":{"x.go":1}}]}`,
		"unknown":      head + `"bans":[{"id":"a","kind":"nothing","scope":"all","reason":"r","use":"u"}]}`,
		"scope":        head + `"bans":[{"id":"a","kind":"ref","scope":"some","reason":"r","use":"u"}]}`,
		"no reason":    head + `"bans":[{"id":"a","kind":"ref","scope":"all"}]}`,
		"repeated":     head + `"bans":[{"id":"a","kind":"ref","scope":"all","reason":"r","use":"u"},{"id":"a","kind":"ref","scope":"all","reason":"r","use":"u"}]}`,
		"not json":     `{`,
		"extra root":   head + `"bans":[],"baseline":{}}`,
		"no floor":     `{"licenses":["MIT"],"layers":["kernel"],"protected":["Makefile"],"bans":[]}`,
		"no protected": `{"coverage_floor":80,"licenses":["MIT"],"layers":["kernel"],"bans":[]}`,
	}
	for name, body := range cases {
		path := filepath.Join(dir, name+".json")
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := loadRuleFile(path); err == nil {
			t.Errorf("%s: the rules file was accepted", name)
		}
	}
	if _, err := loadRuleFile(filepath.Join(dir, "missing.json")); err == nil {
		t.Error("a missing rules file was accepted")
	}
}

// No directory may use reflection (the wall suite runs a generated call table): adding one is a design decision.
func TestTheReflectionHomesArePinned(t *testing.T) {
	var want []string
	seen := 0
	for _, r := range repoRules(t) {
		if r.Kind == "reflectcall" || r.ID == "reflect-methods" {
			seen++
			if len(r.Home) != len(want) {
				t.Errorf("rule %s allows reflection in %v: a change here is a design decision", r.ID, r.Home)
			}
		}
	}
	if seen != 2 {
		t.Errorf("found %d of the 2 reflection rules", seen)
	}
}

// The places that may use the doors out of the wall are pinned: a new one is a design decision, and shows here.
func TestTheHomesOfTheDoorsOutOfTheWallArePinned(t *testing.T) {
	want := map[string][]string{
		"wall-tested":                 {"internal/testlib/wall/leaky", "kernel/jobs/operate", "kernel/records", "kernel/api", "kernel/blob", "kernel/access/stations", "kernel/projects"},
		"jobs-operate":                {"kernel/jobs", "kernel/jobs/operate", "cmd/server", "internal/testlib/moduletest"},
		"directory-door":              {"kernel/access", "cmd/server", "internal/testlib/stationsfix"},
		"directory-org":               {"kernel/access"},
		"tenancy-admin":               {"kernel/api", "kernel/api/internal/door", "cmd/server", "kernel/tenancy", "kernel/tenancy/admin", "kernel/jobs/operate", "kernel/orgs", "internal/testlib", "internal/testlib/wall", "internal/testlib/wall/example"},
		"global-work":                 {"kernel/tenancy", "kernel/tenancy/admin", "kernel/jobs/operate", "kernel/api/internal/door", "kernel/orgs", "cmd/server", "internal/testlib", "internal/testlib/wall"},
		"scope-from-context":          {"kernel/tenancy", "internal/testlib"},
		"actor-context":               {"kernel/api/internal/door", "kernel/jobs/operate", "kernel/access/internal/actor", "internal/testlib/actortest"},
		"actor-queued":                {"kernel/access/internal/notice"},
		"cell-caller":                 {"kernel/records/entry"},
		"peer-client":                 {"kernel/cellpeer", "kernel/httpclient"},
		"cell-walk":                   {"kernel/tenancy/internal/core", "cmd/server"},
		"records-kinds":               {"kernel/records"},
		"org-door":                    {"kernel/tenancy", "kernel/api/internal/door", "kernel/jobs/operate", "kernel/work", "kernel/blob", "kernel/crypt", "internal/testlib", "internal/testlib/wall", "internal/testlib/worktest", "internal/testlib/recordtest"},
		"org-read":                    {"kernel/tenancy", "cmd/server"},
		"work-mint":                   {"kernel/api/internal/door", "kernel/jobs/operate", "kernel/work", "internal/testlib/worktest"},
		"unit-kernel":                 {"kernel/work", "kernel/blob", "kernel/crypt/sealer", "kernel/jobs", "kernel/projects", "kernel/access/stations"},
		"call-platform":               {"kernel/api"},
		"part-call":                   {"kernel/api", "kernel/access", "kernel/records/trail", "kernel/projects"},
		"registry-kernel":             {"kernel/api", "kernel/module"},
		"module-escape":               {},
		"unit-keep":                   {"kernel/work", "kernel/api"},
		"entry-tally":                 {"kernel/work"},
		"entry-tallied":               {"kernel/records", "kernel/records/entry", "internal/testlib/recordtest"},
		"ref-scope":                   {"kernel/work", "kernel/blob"},
		"module-surface":              {},
		"scope-type":                  {},
		"module-keeps-no-transaction": {},
	}
	seen := 0
	for _, r := range repoRules(t) {
		if homes, ok := want[r.ID]; ok {
			seen++
			if !slices.Equal(r.Home, homes) {
				t.Errorf("rule %s has homes %v, was %v: a change here is a design decision", r.ID, r.Home, homes)
			}
		}
	}
	if seen != len(want) {
		t.Errorf("found %d of the %d rules this test pins", seen, len(want))
	}
}

// Only one rule names a file as a home, and only this file: the form is for a part of a package that needs what the rest of it
// must not have.
func TestTheOneHomeThatIsAFileIsPinned(t *testing.T) {
	var files []string
	for _, r := range repoRules(t) {
		for _, h := range r.Home {
			if strings.HasSuffix(h, ".go") {
				files = append(files, r.ID+" "+h)
			}
		}
	}
	if !slices.Equal(files, []string{"retry-loop kernel/blob/quota.go"}) {
		t.Errorf("the homes that are files are %v: a change here is a design decision", files)
	}
}

func TestAHomeThatIsAFileIsHeldToTheFile(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "kernel/a"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "kernel/a/one.go"), []byte("package a\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		r    rule
		want string
	}{
		"a file that exists":          {rule{ID: "x", Kind: "ref", Home: []string{"kernel/a/one.go"}}, ""},
		"a file that does not exist":  {rule{ID: "x", Kind: "ref", Home: []string{"kernel/a/two.go"}}, "is not a file"},
		"a pattern":                   {rule{ID: "x", Kind: "ref", Home: []string{"kernel/a/*.go"}}, "is not a file"},
		"its package is home already": {rule{ID: "x", Kind: "ref", Home: []string{"kernel/a", "kernel/a/one.go"}}, "is home already"},
		"a kind that reads packages":  {rule{ID: "x", Kind: "pkgvar", Home: []string{"kernel/a/one.go"}}, "only for the ref kind"},
		"a test home":                 {rule{ID: "x", Kind: "ref", TestHome: []string{"kernel/a/one.go"}}, "is not a package"},
	} {
		got := strings.Join(missingHomes(root, []rule{c.r}), "\n")
		if (c.want == "") != (got == "") || !strings.Contains(got, c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Every home a rule names is a package or a file that exists: a home that names nothing is a rule that bans without an allowed place, or
// worse, one that will allow whatever is later created there.
func TestEveryHomeNamesAnExistingPackage(t *testing.T) {
	for _, m := range missingHomes(testlib.Root(t), repoRules(t)) {
		t.Error(m)
	}
}

// missingHomes names every home and test_home of the rules that is not a package of the tree under root, and every home that is a
// .go file and is not one that may be named: it exists, its package is not home already, and the rule reads file by file.
func missingHomes(root string, rules []rule) []string {
	var out []string
	for _, r := range rules {
		for kind, list := range map[string][]string{"home": r.Home, "test_home": r.TestHome} {
			for _, h := range list {
				if kind == "home" && strings.HasSuffix(h, ".go") {
					if wrong := wrongFileHome(root, r, h); wrong != "" {
						out = append(out, fmt.Sprintf("rule %q: home %q %s", r.ID, h, wrong))
					}
				} else if !homeHasGo(root, h) {
					out = append(out, fmt.Sprintf("rule %q: %s %q is not a package of this repository", r.ID, kind, h))
				}
			}
		}
	}
	return out
}

func TestATestHomeThatNamesNothingIsRefused(t *testing.T) {
	root := t.TempDir()
	if got := missingHomes(root, []rule{{ID: "x", TestHome: []string{"kernel/none"}}}); len(got) != 1 || !strings.Contains(got[0], "test_home") {
		t.Fatalf("a test_home that names nothing was not refused: %v", got)
	}
	if got := missingHomes(root, []rule{{ID: "x", Home: []string{"kernel/none"}}}); len(got) != 1 {
		t.Fatalf("a home that names nothing was not refused: %v", got)
	}
}

func TestAHomeThatNamesNothingIsRefused(t *testing.T) {
	root := t.TempDir()
	if homeHasGo(root, "kernel/config") {
		t.Fatal("a missing directory was accepted as a home")
	}
	if err := os.MkdirAll(filepath.Join(root, "kernel/config"), 0o750); err != nil {
		t.Fatal(err)
	}
	if homeHasGo(root, "kernel/config") {
		t.Fatal("a directory without Go files was accepted as a home")
	}
	if err := os.WriteFile(filepath.Join(root, "kernel/config/c.go"), []byte("package config\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if !homeHasGo(root, "kernel/config") {
		t.Fatal("a package was refused as a home")
	}
}

// wrongFileHome says what is wrong with a home that names a file, or nothing.
func wrongFileHome(root string, r rule, home string) string {
	info, err := os.Stat(filepath.Join(root, filepath.FromSlash(home)))
	switch {
	case err != nil || !info.Mode().IsRegular():
		return "is not a file of this repository"
	case slices.Contains(r.Home, path.Dir(home)):
		return "names a file whose package is home already"
	case r.Kind != "ref":
		return "names a file, which is only for the ref kind"
	}
	return ""
}

func homeHasGo(root, home string) bool {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(home)))
	if err != nil {
		return false
	}
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".go") {
			return true
		}
	}
	return false
}
