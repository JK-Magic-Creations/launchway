package engine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"testing"
)

// guardedOpeners are the only test helpers that may set Options.schema, because each applies guardFirstOpen first: a test
// that opened an older build any other way, on a database from testdb.New (already at the newest schema), would never run
// the upgrade it is written to test and would pass anyway.
var guardedOpeners = map[string]bool{"openAs": true, "openOlder": true, "openWith": true}

// No test sets the schema limit of an engine itself: it goes through openAs, openOlder or openWith.
func TestNoTestSetsTheSchemaLimitItself(t *testing.T) {
	files, err := filepath.Glob("*_test.go")
	if err != nil || len(files) == 0 {
		t.Fatalf("no test files: %v", err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range f.Decls {
			fn, ok := d.(*ast.FuncDecl)
			if !ok || guardedOpeners[fn.Name.Name] {
				continue
			}
			ast.Inspect(fn, func(n ast.Node) bool {
				switch x := n.(type) {
				case *ast.CompositeLit: // Options{..., schema: N}
					if id, ok := x.Type.(*ast.Ident); !ok || id.Name != "Options" {
						return true
					}
					for _, el := range x.Elts {
						if kv, ok := el.(*ast.KeyValueExpr); ok {
							if k, ok := kv.Key.(*ast.Ident); ok && k.Name == "schema" {
								t.Errorf("%s: %s sets schema in an Options literal: open an older build with openAs, openOlder or openWith, which refuse a database that is already newer (start it from testdb.Empty)", fset.Position(kv.Pos()), fn.Name.Name)
							}
						}
					}
				case *ast.AssignStmt: // o.schema = N
					for _, l := range x.Lhs {
						if sel, ok := l.(*ast.SelectorExpr); ok && sel.Sel.Name == "schema" {
							t.Errorf("%s: %s assigns .schema: open an older build with openAs, openOlder or openWith, which refuse a database that is already newer (start it from testdb.Empty)", fset.Position(x.Pos()), fn.Name.Name)
						}
					}
				}
				return true
			})
		}
	}
}
