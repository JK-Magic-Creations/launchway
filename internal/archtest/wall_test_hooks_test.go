package archtest

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// Two things exist for the tests' sake and must stay out of the product: engine.Options.WallWithoutPolicies, which lets an
// engine open a database whose row-level security is not built (the wall would then be half there, and nothing says so), and
// the variable that turns the policies on or off for a test run. No non-test file sets the option; nothing outside
// internal/testdb reads the variable.

const (
	wallOptionName = "WallWithoutPolicies"
	wallPolicyEnv  = "LAUNCHWAY_TEST_WALL_POLICIES"
	wallPolicyVar  = "WallPoliciesVar"
)

// wallHookViolations scans the Go files under root.
func wallHookViolations(root string) ([]string, error) {
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name := d.Name()
		if d.IsDir() {
			if path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "vendor") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(name, ".go") {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			return nil // a file that does not parse is another test's business
		}
		if rel == "internal/archtest/wall_test_hooks_test.go" {
			return nil // this file names what it looks for
		}
		isTest := strings.HasSuffix(name, "_test.go")
		inTestdb := strings.HasPrefix(rel, "internal/testdb/")
		ast.Inspect(file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.KeyValueExpr:
				if id, ok := x.Key.(*ast.Ident); ok && id.Name == wallOptionName && !isTest {
					out = append(out, rel+": sets "+wallOptionName+" in product code")
				}
			case *ast.AssignStmt:
				for _, l := range x.Lhs {
					if sel, ok := l.(*ast.SelectorExpr); ok && sel.Sel.Name == wallOptionName && !isTest {
						out = append(out, rel+": assigns "+wallOptionName+" in product code")
					}
				}
			case *ast.BasicLit:
				if x.Kind == token.STRING && !inTestdb {
					if s, err := strconv.Unquote(x.Value); err == nil && strings.Contains(s, wallPolicyEnv) {
						out = append(out, rel+": reads "+wallPolicyEnv+" outside internal/testdb")
					}
				}
			case *ast.SelectorExpr:
				if x.Sel.Name == wallPolicyVar && !inTestdb {
					out = append(out, rel+": uses "+wallPolicyVar+" outside internal/testdb")
				}
			}
			return true
		})
		return nil
	})
	return out, err
}

func TestWallTestHooksStayOutOfTheProduct(t *testing.T) {
	got, err := wallHookViolations(repoRoot(t))
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range got {
		t.Error(v)
	}
}

// The scan finds each violation it is written for, and nothing else.
func TestWallTestHooksScanFindsPlantedViolations(t *testing.T) {
	root := t.TempDir()
	write := func(rel, body string) {
		t.Helper()
		p := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write("internal/testdb/ok.go", "package testdb\n\nimport \"os\"\n\nvar _ = os.Getenv(\"LAUNCHWAY_TEST_WALL_POLICIES\")\nconst WallPoliciesVar = \"x\"\n")
	write("internal/engine/ok_test.go", "package engine\n\ntype O struct{ WallWithoutPolicies bool }\n\nvar _ = O{WallWithoutPolicies: true}\n")
	write("internal/engine/engine.go", "package engine\n\ntype Options struct{ WallWithoutPolicies bool }\n")
	if got, err := wallHookViolations(root); err != nil || len(got) != 0 {
		t.Fatalf("allowed uses were flagged: %v %v", got, err)
	}
	write("cmd/x/literal.go", "package main\n\nvar _ = struct{ WallWithoutPolicies bool }{WallWithoutPolicies: true}\n")
	write("cmd/x/assign.go", "package main\n\ntype O struct{ WallWithoutPolicies bool }\n\nfunc f(o *O) { o.WallWithoutPolicies = true }\n")
	write("internal/api/env.go", "package api\n\nimport \"os\"\n\nvar _ = os.Getenv(\"LAUNCHWAY_TEST_WALL_POLICIES\")\n")
	write("internal/api/var.go", "package api\n\nimport \"example.test/testdb\"\n\nvar _ = testdb.WallPoliciesVar\n")
	got, err := wallHookViolations(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"cmd/x/literal.go", "cmd/x/assign.go", "internal/api/env.go", "internal/api/var.go"} {
		found := false
		for _, g := range got {
			if strings.HasPrefix(g, want+":") {
				found = true
			}
		}
		if !found {
			t.Errorf("a planted violation in %s was not found: %v", want, got)
		}
	}
	if len(got) != 4 {
		t.Errorf("want exactly the 4 planted violations, got %d: %v", len(got), got)
	}
}
