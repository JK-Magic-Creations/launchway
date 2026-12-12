package expression

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// TestNoInitAndNoPackageVariables holds the package to the rules of the repository's gates: it has no init
// function and no package-level variable other than an error made by one errors.New call.
func TestNoInitAndNoPackageVariables(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") {
			continue
		}
		file, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range file.Decls {
			switch d := decl.(type) {
			case *ast.FuncDecl:
				if d.Recv == nil && d.Name.Name == "init" {
					t.Errorf("%s has an init function", name)
				}
			case *ast.GenDecl:
				if d.Tok == token.VAR && !onlyErrorsNew(d) {
					t.Errorf("%s has a package-level variable at %v", name, fset.Position(d.Pos()))
				}
			}
		}
	}
}

func onlyErrorsNew(d *ast.GenDecl) bool {
	for _, spec := range d.Specs {
		vs, ok := spec.(*ast.ValueSpec)
		if !ok || len(vs.Values) != len(vs.Names) {
			return false
		}
		for _, v := range vs.Values {
			call, ok := v.(*ast.CallExpr)
			if !ok {
				return false
			}
			sel, ok := call.Fun.(*ast.SelectorExpr)
			if !ok || sel.Sel.Name != "New" {
				return false
			}
		}
	}
	return true
}

func TestRuntimeFailuresAreExplainedByWhereTheyHappen(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	cases := []struct{ text, message string }{
		{"count / (count - 3)", "division by zero"},
		{"9223372036854775807 + count", "too large"},
		{"nums[?7].orValue(0) + nums[7]", "no item at position 7"},
		{"build['nothing']", "the key \"nothing\" is missing"},
		{"dyn(1).sum()", "sum was given a kind of value it cannot use"},
	}
	for _, c := range cases {
		_, err := evalText(t, s, c.text)
		var ee *EvalError
		if !errors.As(err, &ee) || !strings.Contains(ee.Message, c.message) {
			t.Errorf("%s: err = %v, want a message with %q", c.text, err, c.message)
		}
	}
}
