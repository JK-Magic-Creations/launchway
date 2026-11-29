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
// testlib.NoPrompt(), called first thing from TestMain, so this test fails for
// every package whose tests can start a Git or ssh client, directly or through
// code that does, and whose TestMain does not call it.
//
// "Can start" is decided from the source, never from a list of packages that
// were once seen to prompt:
//   - a file that imports os/exec and holds a string literal naming Git or an
//     ssh program ("git", "ssh", "scp", "sftp", "ssh-keygen", "git-*")
//     runs one, and so does a file that imports internal/gitexec;
//   - a package with such a non-test file is a Git runner, and so is every
//     package that imports (transitively) a Git runner;
//   - a directory with test files is flagged when its test files run one
//     themselves or its package (non-test code and tests) is a Git runner.

// isGitProgram says whether s names a Git or ssh program.
func isGitProgram(s string) bool {
	switch s {
	case "git", "ssh", "scp", "sftp", "ssh-keygen", "ssh-add", "ssh-agent":
		return true
	}
	return strings.HasPrefix(s, "git-") && !strings.ContainsAny(s, " /.")
}

// gitRunnerPackages are packages that run Git without the signs the scan can
// see (a client reached through a library, say). Each needs a reason.
var gitRunnerPackages = map[string]string{
	"internal/gitexec": "the one place product code starts Git",
}

// noPromptExempt lists directories whose tests are exempt, each with the
// reason. It is empty on purpose: an exemption is a decision, not a default.
var noPromptExempt = map[string]string{}

type npFile struct {
	test     bool
	runsGit  bool
	imports  []string // internal packages, module-relative
	testMain *ast.FuncDecl
	callsNP  bool
	npFirst  bool
}

type npDir struct {
	files []npFile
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
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		nf := npFile{test: strings.HasSuffix(path, "_test.go")}
		alias := map[string]bool{} // local names of internal/testlib
		execImported := false
		for _, imp := range f.Imports {
			p, _ := strconv.Unquote(imp.Path.Value)
			switch {
			case p == "os/exec":
				execImported = true
			case strings.HasPrefix(p, modulePath):
				rp := strings.TrimPrefix(p, modulePath)
				nf.imports = append(nf.imports, rp)
				if rp == "internal/gitexec" {
					nf.runsGit = true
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
		if execImported {
			ast.Inspect(f, func(n ast.Node) bool {
				if bl, ok := n.(*ast.BasicLit); ok && bl.Kind == token.STRING {
					if s, err := strconv.Unquote(bl.Value); err == nil && isGitProgram(s) {
						nf.runsGit = true
					}
				}
				return true
			})
		}
		if nf.test {
			for _, decl := range f.Decls {
				fd, ok := decl.(*ast.FuncDecl)
				if !ok || fd.Recv != nil || fd.Name.Name != "TestMain" || fd.Body == nil {
					continue
				}
				nf.testMain = fd
				for i, st := range fd.Body.List {
					es, ok := st.(*ast.ExprStmt)
					if !ok {
						continue
					}
					call, ok := es.X.(*ast.CallExpr)
					if !ok {
						continue
					}
					switch fn := call.Fun.(type) {
					case *ast.SelectorExpr:
						if id, ok := fn.X.(*ast.Ident); ok && alias[id.Name] && fn.Sel.Name == "NoPrompt" {
							nf.callsNP = true
							nf.npFirst = i == 0
						}
					case *ast.Ident:
						if fn.Name == "NoPrompt" && pkg == "internal/testlib" {
							nf.callsNP = true
							nf.npFirst = i == 0
						}
					}
				}
			}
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

// gitRunners is the set of packages (directories) whose non-test code runs Git
// or ssh, or imports a package that does.
func gitRunners(dirs map[string]*npDir) map[string]bool {
	run := map[string]bool{}
	for p := range gitRunnerPackages {
		run[p] = true
	}
	for p, d := range dirs {
		for _, f := range d.files {
			if !f.test && f.runsGit {
				run[p] = true
			}
		}
	}
	// testlib's Git helper runs Git, but always under GitEnv, which cannot
	// prompt; its importers do not become Git runners by importing it.
	delete(run, "internal/testlib")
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

// whyFlagged says why the tests in dir can start a Git or ssh client, or ""
// when they cannot.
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
		return "the package runs or reaches Git or ssh"
	}
	for _, f := range d.files {
		if !f.test {
			continue
		}
		if f.runsGit {
			return "its tests start a Git or ssh client"
		}
		for _, imp := range f.imports {
			if run[imp] {
				return "its tests use " + imp + ", which runs or reaches Git or ssh"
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
		t.Errorf("%d packages can start a Git or ssh client without NoPrompt: add\n\n\tfunc TestMain(m *testing.M) {\n\t\ttestlib.NoPrompt()\n\t\tos.Exit(m.Run())\n\t}\n\nsee docs/development/quality-gates.md", len(bad))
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
	for p := range gitRunnerPackages {
		if dirs[p] == nil {
			t.Errorf("gitRunnerPackages entry %s does not exist; remove it", p)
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
			case path != root && strings.HasPrefix(d.Name(), "."), d.Name() == "node_modules", d.Name() == "testdata",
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
		if reaches && !(strings.Contains(src, "GIT_ASKPASS") && strings.Contains(src, "SSH_ASKPASS")) {
			bad = append(bad, rel)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(bad)
	for _, b := range bad {
		t.Errorf("%s runs Git or ssh against a server but does not set GIT_ASKPASS and unset SSH_ASKPASS at the top", b)
	}
}
