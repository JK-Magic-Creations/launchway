package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strings"
	"testing"
)

// TestTheEnvironmentIsReadInExactlyOneFunction: the Station program reads its own environment in lookupEnv and nowhere else, so the
// readers that take it (secret stores of kind env, a Vault token variable) are the only things that can see it.
func TestTheEnvironmentIsReadInExactlyOneFunction(t *testing.T) {
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	var where []string
	fset := token.NewFileSet()
	for _, f := range files {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		tree, perr := parser.ParseFile(fset, f, nil, 0)
		if perr != nil {
			t.Fatal(perr)
		}
		for _, decl := range tree.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				if sel, isSel := n.(*ast.SelectorExpr); isSel {
					if id, isID := sel.X.(*ast.Ident); isID && id.Name == "os" && strings.Contains(sel.Sel.Name, "Env") {
						where = append(where, fn.Name.Name+" uses os."+sel.Sel.Name)
					}
				}
				return true
			})
		}
	}
	if len(where) != 1 || where[0] != "lookupEnv uses os.LookupEnv" {
		t.Fatalf("the environment is read in %v, want only lookupEnv", where)
	}
}
