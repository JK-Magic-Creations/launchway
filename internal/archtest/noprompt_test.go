package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// No test may ask a person for a username, a password or a passphrase. Git
// falls back to SSH_ASKPASS when a server answers 401, and ssh does the same
// for passwords; on a desktop session that is a graphical dialog. The cure is
// testlib.NoPrompt(), called first thing from TestMain. It costs nothing, so
// the rule is simple and has no way round it: a directory with tests is
// flagged when
//   - one of its files (tests or not) imports os/exec or internal/executor, so
//     it can start any program, "sh -c 'git ...'" and a built command-line
//     tool included, or
//   - one of its files imports a package of this module that does so,
//     however far down (a helper, a Git wrapper, a step runner).
//
// A flagged directory needs a TestMain whose first statement is
// testlib.NoPrompt(). Nothing is decided from what a program is called.

// noPromptExempt lists directories whose tests are exempt, each with the
// reason. It is empty on purpose: an exemption is a decision, not a default.
var noPromptExempt = map[string]string{}

type npFile struct {
	test    bool
	execs   bool     // imports os/exec or internal/executor
	imports []string // packages of this module, module-relative
	callsNP bool
	npFirst bool
}

type npDir struct {
	files []npFile
}

// scanFile reads one Go file (src nil reads path from disk). pkg is the
// module-relative directory.
func scanFile(fset *token.FileSet, pkg, path string, src any) (npFile, error) {
	f, err := parser.ParseFile(fset, path, src, 0)
	if err != nil {
		return npFile{}, err
	}
	nf := npFile{test: strings.HasSuffix(path, "_test.go")}
	alias := map[string]bool{} // local names of internal/testlib
	for _, imp := range f.Imports {
		p, _ := strconv.Unquote(imp.Path.Value)
		switch {
		case p == "os/exec":
			nf.execs = true
		case strings.HasPrefix(p, modulePath):
			rp := strings.TrimPrefix(p, modulePath)
			nf.imports = append(nf.imports, rp)
			if rp == "internal/executor" {
				nf.execs = true
			}
			if rp == "internal/testlib" {
				name := "testlib"
				if imp.Name != nil {
					name = imp.Name.Name
				}
				alias[name] = true
			}
		}
	}
	if !nf.test {
		return nf, nil
	}
	for _, decl := range f.Decls {
		fd, ok := decl.(*ast.FuncDecl)
		if !ok || fd.Recv != nil || fd.Name.Name != "TestMain" || fd.Body == nil {
			continue
		}
		for i, st := range fd.Body.List {
			// "testlib.NoPrompt()" or "cleanup := testlib.NoPrompt()".
			var x ast.Expr
			switch st := st.(type) {
			case *ast.ExprStmt:
				x = st.X
			case *ast.AssignStmt:
				if len(st.Rhs) == 1 {
					x = st.Rhs[0]
				}
			}
			call, ok := x.(*ast.CallExpr)
			if !ok {
				continue
			}
			switch fn := call.Fun.(type) {
			case *ast.SelectorExpr:
				if id, ok := fn.X.(*ast.Ident); ok && alias[id.Name] && fn.Sel.Name == "NoPrompt" {
					nf.callsNP, nf.npFirst = true, i == 0
				}
			case *ast.Ident:
				if fn.Name == "NoPrompt" && pkg == "internal/testlib" {
					nf.callsNP, nf.npFirst = true, i == 0
				}
			}
		}
	}
	return nf, nil
}

func scanNoPrompt(t *testing.T) map[string]*npDir {
	t.Helper()
	root := repoRoot(t)
	dirs := map[string]*npDir{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			n := d.Name()
			if path != root && (strings.HasPrefix(n, ".") || n == "node_modules" || n == "vendor" || n == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		rel, _ := filepath.Rel(root, filepath.Dir(path))
		pkg := filepath.ToSlash(rel)
		nf, err := scanFile(fset, pkg, path, nil)
		if err != nil {
			return err
		}
		if dirs[pkg] == nil {
			dirs[pkg] = &npDir{}
		}
		dirs[pkg].files = append(dirs[pkg].files, nf)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return dirs
}

// gitRunners is the set of packages (directories) whose non-test code can
// start a program, or imports a package that can. (The name is kept for the
// rule's history: Git is the program that prompts.)
func gitRunners(dirs map[string]*npDir) map[string]bool {
	run := map[string]bool{}
	for p, d := range dirs {
		for _, f := range d.files {
			if !f.test && f.execs {
				run[p] = true
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for p, d := range dirs {
			if run[p] {
				continue
			}
			for _, f := range d.files {
				if f.test {
					continue
				}
				for _, imp := range f.imports {
					if run[imp] {
						run[p], changed = true, true
					}
				}
			}
		}
	}
	return run
}

// whyFlagged says why the tests in dir can start a program, or "" when they
// cannot.
func whyFlagged(p string, d *npDir, run map[string]bool) string {
	hasTests := false
	for _, f := range d.files {
		if f.test {
			hasTests = true
		}
	}
	if !hasTests {
		return ""
	}
	if run[p] {
		return "the package can start programs"
	}
	for _, f := range d.files {
		if f.test && f.execs {
			return "its tests import os/exec or internal/executor"
		}
		for _, imp := range f.imports {
			if f.test && run[imp] {
				return "its tests use " + imp + ", which can start programs"
			}
		}
	}
	return ""
}

func TestEveryPackageThatCanRunGitCallsNoPrompt(t *testing.T) {
	dirs := scanNoPrompt(t)
	run := gitRunners(dirs)
	var bad []string
	for p, d := range dirs {
		why := whyFlagged(p, d, run)
		if why == "" {
			continue
		}
		if reason, ok := noPromptExempt[p]; ok {
			if reason == "" {
				bad = append(bad, p+": exempt without a reason")
			}
			continue
		}
		ok, first := false, true
		for _, f := range d.files {
			if f.callsNP {
				ok = true
				first = first && f.npFirst
			}
		}
		switch {
		case !ok:
			bad = append(bad, p+": "+why+", but no TestMain calls testlib.NoPrompt()")
		case !first:
			bad = append(bad, p+": testlib.NoPrompt() must be the first statement of TestMain")
		}
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Error(b)
	}
	if len(bad) > 0 {
		t.Errorf("%d packages can start a Git or ssh client without NoPrompt: add\n\n\tfunc TestMain(m *testing.M) {\n\t\tcleanup := testlib.NoPrompt()\n\t\tcode := m.Run()\n\t\tcleanup()\n\t\tos.Exit(code)\n\t}\n\nsee docs/development/quality-gates.md", len(bad))
	}
}

// An exemption that no longer applies, or a runner entry nothing needs, is
// removed rather than left to rot.
func TestNoPromptTablesHaveNoStaleEntries(t *testing.T) {
	dirs := scanNoPrompt(t)
	run := gitRunners(dirs)
	for p := range noPromptExempt {
		if d := dirs[p]; d == nil || whyFlagged(p, d, run) == "" {
			t.Errorf("exempt entry %s is not flagged any more; remove it", p)
		}
	}
}

// networkGit matches a shell line that starts a Git command that can reach a
// server, or an ssh program.
var networkGit = regexp.MustCompile(`(^|[;&|(\x60]|\$\(|&&|\s)(git(\s+-[-\w]+(\s+\S+)?)*\s+(clone|fetch|pull|push|ls-remote|submodule)|ssh|scp|sftp)\s`)

// The same rule for the scripts a developer or a pipeline runs: one that can
// reach a Git server or ssh sets GIT_ASKPASS (and unsets SSH_ASKPASS) before it
// does. Scripts under examples/ and internal/starters/library/ are product
// content that runs inside a customer's pipeline, not this repository's own.
func TestShellScriptsThatReachGitNeverPrompt(t *testing.T) {
	root := repoRoot(t)
	var bad []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			switch {
			case path != root && strings.HasPrefix(d.Name(), "."), d.Name() == "node_modules", d.Name() == "vendor", d.Name() == "testdata",
				rel == "examples", rel == "internal/starters/library", rel == "web":
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".sh") {
			return nil
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		src := string(b)
		reaches := false
		for _, line := range strings.Split(src, "\n") {
			if l := strings.TrimSpace(line); !strings.HasPrefix(l, "#") && networkGit.MatchString(" "+l+" ") {
				reaches = true
			}
		}
		// Test and seed scripts, and the security scans, also never read or
		// write a developer's own Git configuration: a test login must not
		// end up in their credential file.
		strict := strings.HasPrefix(rel, "deploy/test/") || strings.HasPrefix(rel, "scripts/security/") ||
			rel == "scripts/ci/check-pins.sh" || strings.Contains(rel, "seed") || strings.Contains(rel, "demo")
		if (reaches || strict) && !(strings.Contains(src, "GIT_ASKPASS") && strings.Contains(src, "SSH_ASKPASS")) {
			bad = append(bad, rel+": GIT_ASKPASS and SSH_ASKPASS")
		}
		if strict && !(strings.Contains(src, "GIT_CONFIG_GLOBAL=/dev/null") && strings.Contains(src, "GIT_CONFIG_NOSYSTEM=1")) {
			bad = append(bad, rel+": GIT_CONFIG_GLOBAL=/dev/null and GIT_CONFIG_NOSYSTEM=1")
		}
		// Hiding the global configuration also hides the .gitconfig that marks a
		// workspace owned by another user (a Runner step's) as safe, and Git
		// then refuses it, go build cannot stamp version control information,
		// and archives of it fail. So whoever hides it supplies safe.directory
		// through the environment.
		if strings.Contains(src, "GIT_CONFIG_GLOBAL=/dev/null") &&
			!(strings.Contains(src, "GIT_CONFIG_COUNT=") && strings.Contains(src, "=safe.directory")) {
			bad = append(bad, rel+": hides the global Git configuration without supplying safe.directory (GIT_CONFIG_COUNT, GIT_CONFIG_KEY_0=safe.directory)")
		}
		// internal/gitexec lets a server's own Git settings (GIT_CONFIG_COUNT and
		// friends: an operator's credentials, the egress pins) through to its
		// remote Git calls, so a script that starts a Launchway server must not
		// hand it the safe.directory this header exports.
		if strings.Contains(src, "GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=safe.directory") {
			for _, line := range strings.Split(src, "\n") {
				l := strings.TrimSpace(line)
				if strings.Contains(l, " server --config ") && !strings.HasPrefix(l, "#") && !strings.Contains(l, "env -u GIT_CONFIG_COUNT") && !strings.Contains(l, "sh -c '") { // a container's own shell does not inherit it
					bad = append(bad, rel+": starts a server with the safe.directory variables in its environment (use env -u GIT_CONFIG_COUNT -u GIT_CONFIG_KEY_0 -u GIT_CONFIG_VALUE_0)")
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Errorf("%s is not set at the top of a script that runs Git or ssh, or is a test, seed or scan script", b)
	}
}

// The rule must catch the ways round a check on program names. Each case is a
// package parsed from memory; every one must be flagged, and one that starts
// nothing must not be.
func TestNoPromptRuleCannotBeBypassed(t *testing.T) {
	const m = modulePath
	for _, c := range []struct {
		name  string
		files map[string]string // path -> source, in package x/y
		flag  bool
	}{
		{"a shell line that runs git", map[string]string{"y_test.go": `package y
import ("os/exec";"testing")
func TestX(t *testing.T) { exec.Command("sh", "-c", "git ls-remote https://example.invalid/r.git").Run() }`}, true},
		{"a program named in a variable", map[string]string{"y_test.go": `package y
import ("os/exec";"testing")
var tool = "g" + "it"
func TestX(t *testing.T) { exec.Command(tool).Run() }`}, true},
		{"a step script run through the executor", map[string]string{"y_test.go": `package y
import ("testing"; _ "` + m + `internal/executor")
func TestX(t *testing.T) {}`}, true},
		{"the project's own tool built and run", map[string]string{"y_test.go": `package y
import ("os/exec";"testing")
func TestX(t *testing.T) { exec.Command("go", "build", "./cmd/launchway").Run() }`}, true},
		{"a helper package that starts programs", map[string]string{"y_test.go": `package y
import ("testing"; _ "` + m + `internal/helper")
func TestX(t *testing.T) {}`}, true},
		{"nothing that starts a program", map[string]string{"y_test.go": `package y
import "testing"
func TestX(t *testing.T) {}`}, false},
	} {
		fset := token.NewFileSet()
		dirs := map[string]*npDir{
			"x/y": {}, "internal/helper": {}, "internal/executor": {},
		}
		for name, src := range c.files {
			nf, err := scanFile(fset, "x/y", "x/y/"+name, src)
			if err != nil {
				t.Fatal(err)
			}
			dirs["x/y"].files = append(dirs["x/y"].files, nf)
		}
		helper, err := scanFile(fset, "internal/helper", "internal/helper/h.go", `package helper
import "os/exec"
var _ = exec.Command`)
		if err != nil {
			t.Fatal(err)
		}
		dirs["internal/helper"].files = append(dirs["internal/helper"].files, helper)
		dirs["internal/executor"].files = append(dirs["internal/executor"].files, helper)
		got := whyFlagged("x/y", dirs["x/y"], gitRunners(dirs)) != ""
		if got != c.flag {
			t.Errorf("%s: flagged = %v, want %v", c.name, got, c.flag)
		}
	}
}

// NoPrompt and GitEnv hide the user's Git configuration for the same reason
// the scripts do, and must give safe.directory back the same way, or a checkout
// owned by another user (a Runner step's workspace) stops working in every
// package that calls them. testlib's own test makes the real condition; this
// one stops the call being removed from either function.
func TestTestlibHidesConfigurationOnlyWithSafeDirectory(t *testing.T) {
	src, err := os.ReadFile(filepath.Join(repoRoot(t), "internal", "testlib", "gitenv.go"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := parser.ParseFile(token.NewFileSet(), "gitenv.go", src, 0)
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, d := range f.Decls {
		fd, ok := d.(*ast.FuncDecl)
		if !ok || (fd.Name.Name != "NoPrompt" && fd.Name.Name != "GitEnv") {
			continue
		}
		seen++
		body := string(src[fd.Body.Pos()-1 : fd.Body.End()-1])
		if strings.Contains(body, "GIT_CONFIG_GLOBAL") && !strings.Contains(body, "safeConfigFile()") {
			t.Errorf("testlib.%s hides the global Git configuration without the file that supplies safe.directory", fd.Name.Name)
		}
	}
	if !strings.Contains(string(src), "[safe]\\n\\tdirectory = *") {
		t.Error("testlib's replacement Git configuration does not hold safe.directory = *")
	}
	if seen != 2 {
		t.Errorf("found %d of NoPrompt and GitEnv in testlib/gitenv.go, want 2", seen)
	}
}
