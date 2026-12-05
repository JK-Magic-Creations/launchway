// Command quarantine keeps the list of test packages that do not yet pass on PostgreSQL in template mode
// (quality/sqlite-quarantine.json, docs/development/sqlite-quarantine.md).
//
//	quarantine packages   print, one per line, every package with database tests that is not listed as failing in template mode: the set that runs there
//	quarantine check      check the list and the packages off it (and quality/rls-packages.json, which only grows, in rls.go); with LAUNCHWAY_QUARANTINE_BASE=FILE (an earlier copy of the list), also that it only shrank since
//	quarantine update     run each listed package in template mode and drop the ones that pass and open no SQLite themselves (needs LAUNCHWAY_TEST_POSTGRES)
//
// The list only shrinks. A package off the list must pass in template mode: it runs in the Makefile's test-template, the
// product's pipeline and the hosted workflow, all of which take their packages from `quarantine packages`.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

const (
	listPath   = "quality/sqlite-quarantine.json"
	modulePath = "github.com/jk-magic-creations/launchway"
)

// Entry is one package still on SQLite: its module-relative path (. for the root package), whether its tests pass in template
// mode (Fails or Passes), the cause class, and what fails or what still opens SQLite. A package that Passes but still opens
// SQLite by itself stays on the list until that is gone, and still runs in template mode, so what passes there stays proved.
type Entry struct {
	Package  string `json:"package"`
	Template string `json:"template"`
	Failing  int    `json:"failing"` // tests that fail in template mode when the entry was last set; 0 for a package that passes
	Cause    string `json:"cause"`   // one or more of the causes below, comma separated, the one that blocks most first
	Reason   string `json:"reason"`
}

// causes are the classes a package is kept on the list for.
var causes = map[string]bool{
	"wall-rebuild":  true, // an engine opened for several Organizations rebuilds its tables as the weak application role (a product defect)
	"needs-owner":   true, // a test changes tables or roles and must ask for the owner role
	"sqlite-bypass": true, // its tests open SQLite themselves, so they never reach PostgreSQL
	"statistics":    true, // the weak role cannot refresh planner statistics
	"timing":        true, // a time budget that holds on SQLite and is missed on PostgreSQL
	"other":         true, // the reason names it
}

const (
	fails  = "fails"
	passes = "passes"
)

// List is the file.
type List struct {
	Comment  string  `json:"comment"`
	Packages []Entry `json:"packages"`
}

// Pkg is a package with tests, as `go list -test` sees it.
type Pkg struct {
	Rel      string   // module-relative directory
	Dir      string   // absolute directory
	Database bool     // its test binary links the test database helpers, or its tests open SQLite themselves
	Bypass   []string // test files that import a SQLite driver or name a .db file
}

type listed struct {
	ImportPath string
	ForTest    string
	Dir        string
	Deps       []string
}

// A test names a database file for the engine when a string literal ends in .db and the same file opens or migrates something.
var (
	dbFile  = regexp.MustCompile("\\.db[\"`]")
	opensDB = regexp.MustCompile(`engine\.|store\.|sql\.Open|[a-z]Open\(|Open\(`)
)

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	root, err := moduleRoot()
	if err != nil {
		fail(err)
	}
	if err := os.Chdir(root); err != nil {
		fail(err)
	}
	switch os.Args[1] {
	case "packages":
		l := mustLoad()
		pk, err := packagesWithTests()
		if err != nil {
			fail(err)
		}
		for _, p := range pk {
			if p.Database && l.runsInTemplate(p.Rel) {
				fmt.Println(dotted(p.Rel))
			}
		}
	case "database-packages":
		pk, err := packagesWithTests()
		if err != nil {
			fail(err)
		}
		for _, p := range pk {
			if p.Database {
				fmt.Println(dotted(p.Rel))
			}
		}
	case "check":
		problems, err := check(os.Getenv("LAUNCHWAY_QUARANTINE_BASE"))
		if err != nil {
			fail(err)
		}
		more, err := checkRLS(os.Getenv("LAUNCHWAY_RLS_BASE"))
		if err != nil {
			fail(err)
		}
		problems = append(problems, more...)
		for _, p := range problems {
			fmt.Fprintln(os.Stderr, "quarantine: "+p)
		}
		if len(problems) > 0 {
			os.Exit(1)
		}
		fmt.Println("quarantine: the list is well formed, names real packages, and no package off it is a bypass")
	case "update":
		if err := update(); err != nil {
			fail(err)
		}
	default:
		usage()
	}
}

func usage() {
	fmt.Fprintln(os.Stderr, "usage: quarantine packages|check|update")
	os.Exit(2)
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "quarantine:", err)
	os.Exit(1)
}

func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, "go.mod")); err == nil {
			return d, nil
		}
		if d == filepath.Dir(d) {
			return "", fmt.Errorf("go.mod not found above %s", dir)
		}
	}
}

func dotted(rel string) string {
	if rel == "." {
		return "."
	}
	return "./" + rel
}

// runsInTemplate reports whether rel runs in template mode: every package with tests does, except those listed as failing there.
func (l List) runsInTemplate(rel string) bool {
	for _, e := range l.Packages {
		if e.Package == rel {
			return e.Template != fails
		}
	}
	return true
}

func (l List) find(rel string) (Entry, bool) {
	for _, e := range l.Packages {
		if e.Package == rel {
			return e, true
		}
	}
	return Entry{}, false
}

func (l List) has(rel string) bool {
	for _, e := range l.Packages {
		if e.Package == rel {
			return true
		}
	}
	return false
}

func readList(raw []byte) (List, error) {
	var l List
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&l); err != nil {
		return l, err
	}
	return l, nil
}

func mustLoad() List {
	raw, err := os.ReadFile(listPath)
	if err != nil {
		fail(err)
	}
	l, err := readList(raw)
	if err != nil {
		fail(fmt.Errorf("%s: %w", listPath, err))
	}
	return l
}

// packagesWithTests lists every package of the module that has tests, with whether its tests reach a database.
func packagesWithTests() ([]Pkg, error) {
	cmd := exec.Command("go", "list", "-test", "-deps", "-json=ImportPath,ForTest,Dir,Deps", "./...")
	cmd.Stderr = os.Stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("go list: %w", err)
	}
	// The test binary of P is the entry "P.test"; its Deps hold everything its tests link.
	dec := json.NewDecoder(bytes.NewReader(out))
	byPath := map[string]*Pkg{}
	dirOf := map[string]string{}
	var binaries []listed
	for dec.More() {
		var l listed
		if err := dec.Decode(&l); err != nil {
			return nil, err
		}
		if strings.HasSuffix(l.ImportPath, ".test") && !strings.Contains(l.ImportPath, " ") {
			binaries = append(binaries, l)
		} else if l.ForTest == "" && strings.HasPrefix(l.ImportPath, modulePath) {
			dirOf[l.ImportPath] = l.Dir
		}
	}
	root, _ := os.Getwd()
	for _, b := range binaries {
		path := strings.TrimSuffix(b.ImportPath, ".test")
		if !strings.HasPrefix(path, modulePath) {
			continue
		}
		rel := strings.TrimPrefix(strings.TrimPrefix(path, modulePath), "/")
		if rel == "" {
			rel = "."
		}
		p := &Pkg{Rel: rel, Dir: filepath.Join(root, rel)}
		for _, d := range b.Deps {
			if strings.HasPrefix(d, modulePath+"/internal/testdb") {
				p.Database = true
				break
			}
		}
		byPath[path] = p
	}
	var out2 []Pkg
	for _, p := range byPath {
		files, _ := filepath.Glob(filepath.Join(p.Dir, "*_test.go"))
		for _, f := range files {
			src, err := os.ReadFile(f)
			if err != nil {
				return nil, err
			}
			s := string(src)
			if strings.Contains(s, `"modernc.org/sqlite`) || strings.Contains(s, `go-sqlite3"`) || (dbFile.MatchString(s) && opensDB.MatchString(s)) {
				p.Bypass = append(p.Bypass, filepath.Base(f))
			}
		}
		sort.Strings(p.Bypass)
		p.Database = p.Database || len(p.Bypass) > 0
		out2 = append(out2, *p)
	}
	sort.Slice(out2, func(i, j int) bool { return out2[i].Rel < out2[j].Rel })
	return out2, nil
}

// check returns what is wrong with the list and with the packages off it. base, when set, is a file holding an earlier copy of the list the
// current one may not exceed. It is a file (the Makefile writes `git show REV:quality/sqlite-quarantine.json` to one): this tool never starts Git.
func check(base string) ([]string, error) {
	raw, err := os.ReadFile(listPath)
	if err != nil {
		return nil, err
	}
	l, err := readList(raw)
	if err != nil {
		return []string{fmt.Sprintf("%s does not parse: %v", listPath, err)}, nil
	}
	pk, err := packagesWithTests()
	if err != nil {
		return nil, err
	}
	known := map[string]Pkg{}
	for _, p := range pk {
		known[p.Rel] = p
	}
	var out []string
	seen := map[string]bool{}
	for i, e := range l.Packages {
		if seen[e.Package] {
			out = append(out, fmt.Sprintf("%s names %s twice", listPath, e.Package))
		}
		seen[e.Package] = true
		if i > 0 && l.Packages[i-1].Package >= e.Package {
			out = append(out, fmt.Sprintf("%s is not sorted at %s", listPath, e.Package))
		}
		if _, ok := known[e.Package]; !ok {
			out = append(out, fmt.Sprintf("%s lists %s, which is not a package with tests: remove it (make quarantine-update)", listPath, e.Package))
		}
		if e.Template != fails && e.Template != passes {
			out = append(out, fmt.Sprintf("%s: %s has template %q, want %q or %q", listPath, e.Package, e.Template, fails, passes))
		}
		if e.Template == passes && len(known[e.Package].Bypass) == 0 {
			out = append(out, fmt.Sprintf("%s: %s is marked as passing and opens no SQLite by itself: remove it (make quarantine-update)", listPath, e.Package))
		}
		for _, c := range strings.Split(e.Cause, ",") {
			if !causes[strings.TrimSpace(c)] {
				out = append(out, fmt.Sprintf("%s: %s has the cause %q, which is not one of the known causes (see causes in scripts/quality/quarantine/main.go)", listPath, e.Package, strings.TrimSpace(c)))
			}
		}
		if (e.Template == fails) != (e.Failing > 0) {
			out = append(out, fmt.Sprintf("%s: %s is %q with %d failing tests", listPath, e.Package, e.Template, e.Failing))
		}
		if strings.TrimSpace(e.Cause) == "" || strings.TrimSpace(e.Reason) == "" {
			out = append(out, fmt.Sprintf("%s: %s has no cause or no reason", listPath, e.Package))
		}
	}
	// A package off the list must run in template mode without a bypass: tests that open their own SQLite file or import the
	// driver never reach PostgreSQL, so they would pass there without proving anything.
	for _, p := range pk {
		if !seen[p.Rel] && len(p.Bypass) > 0 {
			out = append(out, fmt.Sprintf("%s is off the list but %s imports a SQLite driver or names a .db file: it would pass in template mode without reaching PostgreSQL; put the package on the list only if it was there, otherwise open the database with internal/testdb", p.Rel, strings.Join(p.Bypass, ", ")))
		}
	}
	if base != "" {
		old, err := os.ReadFile(base)
		if err != nil {
			return nil, fmt.Errorf("the base copy of the list: %w", err)
		}
		ol, err := readList(old)
		if err != nil {
			return nil, fmt.Errorf("the base copy %s does not parse: %w", base, err)
		}
		for _, e := range l.Packages {
			was, ok := ol.find(e.Package)
			if !ok {
				out = append(out, fmt.Sprintf("%s adds %s, which is not on the base copy of the list: the list only shrinks, a package that is not on it passes in template mode from the start", listPath, e.Package))
				continue
			}
			// An entry may only get better: a package that passed does not start to fail (it would drop out of the set run in template
			// mode), its failing count does not rise, and it is not listed for a cause it was not listed for.
			if was.Template == passes && e.Template == fails {
				out = append(out, fmt.Sprintf("%s: %s went from passes to fails: a package that passes in template mode keeps passing; fix what broke", listPath, e.Package))
			}
			if e.Failing > was.Failing {
				out = append(out, fmt.Sprintf("%s: the failing count of %s rose from %d to %d: the list only shrinks", listPath, e.Package, was.Failing, e.Failing))
			}
			had := map[string]bool{}
			for _, c := range strings.Split(was.Cause, ",") {
				had[strings.TrimSpace(c)] = true
			}
			for _, c := range strings.Split(e.Cause, ",") {
				if c = strings.TrimSpace(c); !had[c] {
					out = append(out, fmt.Sprintf("%s: %s gains the cause %q, which it was not listed for: the list only shrinks", listPath, e.Package, c))
				}
			}
		}
	}
	return out, nil
}

// update runs every listed package in template mode and drops the ones that pass.
func update() error {
	if os.Getenv("LAUNCHWAY_TEST_POSTGRES") == "" {
		return fmt.Errorf("LAUNCHWAY_TEST_POSTGRES is not set: start the throwaway server with make test-postgres-up")
	}
	l := mustLoad()
	pk, err := packagesWithTests()
	if err != nil {
		return err
	}
	bypass := map[string]bool{}
	for _, p := range pk {
		bypass[p.Rel] = len(p.Bypass) > 0
	}
	var keep []Entry
	changed := false
	for _, e := range l.Packages {
		cmd := exec.Command("go", "test", "-count=1", "-timeout", "40m", dotted(e.Package))
		cmd.Env = append(os.Environ(), "LAUNCHWAY_TEST_DB=template")
		out, err := cmd.CombinedOutput()
		switch {
		case err != nil:
			fmt.Printf("still failing: %s\n", e.Package)
		case bypass[e.Package]:
			fmt.Printf("passes, but its tests still open SQLite by themselves: %s\n", e.Package)
			if e.Template != passes || e.Failing != 0 {
				e.Template, e.Failing, changed = passes, 0, true
			}
		default:
			fmt.Printf("passes: %s (removed from the list)\n", e.Package)
			changed = true
			continue
		}
		if err != nil {
			n := strings.Count(string(out), "\n--- FAIL:")
			if n == 0 {
				n = 1 // it did not build or it panicked: at least the package fails
			}
			if e.Template != fails || e.Failing != n {
				e.Template, e.Failing, changed = fails, n, true
			}
		}
		keep = append(keep, e)
	}
	if !changed {
		fmt.Println("quarantine: nothing to change")
		return nil
	}
	l.Packages = keep
	raw, err := json.MarshalIndent(l, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(listPath, append(raw, '\n'), 0o644)
}
