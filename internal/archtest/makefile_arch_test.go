package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// `make arch` is what a person runs before pushing. It must run every test of this package, so that a new architecture test
// cannot be left out of it: either its recipe names no -run filter, or the filter matches every Test function here.
func TestMakeArchRunsEveryArchitectureTest(t *testing.T) {
	root := repoRoot(t)
	mk, err := os.ReadFile(filepath.Join(root, "Makefile"))
	if err != nil {
		t.Fatal(err)
	}
	var recipe string
	lines := strings.Split(string(mk), "\n")
	for i, l := range lines {
		if l == "arch:" {
			for _, r := range lines[i+1:] {
				if !strings.HasPrefix(r, "\t") {
					break
				}
				recipe += r + "\n"
			}
		}
	}
	if !strings.Contains(recipe, "./internal/archtest") {
		t.Fatalf("the arch target of the Makefile does not run ./internal/archtest:\n%s", recipe)
	}
	m := regexp.MustCompile(`-run\s+'([^']*)'|-run\s+(\S+)`).FindStringSubmatch(recipe)
	if m == nil {
		return // no filter: everything runs
	}
	filter := regexp.MustCompile(m[1] + m[2])
	fset := token.NewFileSet()
	files, _ := filepath.Glob(filepath.Join(root, "internal/archtest/*_test.go"))
	for _, f := range files {
		af, err := parser.ParseFile(fset, f, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range af.Decls {
			if fn, ok := d.(*ast.FuncDecl); ok && fn.Recv == nil && strings.HasPrefix(fn.Name.Name, "Test") && !filter.MatchString(fn.Name.Name) {
				t.Errorf("make arch does not run %s (%s): drop the -run filter from the arch target", fn.Name.Name, filepath.Base(f))
			}
		}
	}
}
