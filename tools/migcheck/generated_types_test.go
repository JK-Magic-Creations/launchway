package migcheck

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// The query rule says what a statement does with a protected column; the generated types say what Go code may put into it and get
// out of it. Every field sqlc generates for a sealed or wrapped column of a query is crypt.Sealed or crypt.Wrapped, so plaintext
// does not reach it by accident and a value read back is not mistaken for text. Two shapes are not typed and are held otherwise:
//   - the bulk parameter of an unnest, [][]byte, is filled only by crypt.SealedBytes, which takes []crypt.Sealed;
//   - a table's struct in models.go of a package whose configuration does not type the column is used by none of its queries.
func TestEveryGeneratedFieldOfAProtectedColumnHasItsType(t *testing.T) {
	root := testlib.Root(t)
	files := parseGo(t, root)
	bulk, typed := 0, 0
	for path, f := range files {
		if !strings.HasSuffix(path, ".sql.go") && !strings.HasSuffix(path, "/models.go") {
			continue
		}
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok {
				continue
			}
			for _, spec := range g.Specs {
				ts, ok := spec.(*ast.TypeSpec)
				if !ok {
					continue
				}
				st, ok := ts.Type.(*ast.StructType)
				if !ok {
					continue
				}
				for _, field := range st.Fields.List {
					for _, name := range field.Names {
						kind := protectedField(name.Name)
						if kind == "" {
							continue
						}
						got := exprText(field.Type)
						switch {
						case got == "crypt."+kind:
							typed++
						case strings.HasSuffix(path, ".sql.go") && kind == "Sealed" && got == "[][]byte" && strings.HasSuffix(name.Name, "sSealed"):
							bulk++
							fedOnlyBySealedBytes(t, files, name.Name)
						case strings.HasSuffix(path, "/models.go"):
							unusedByQueries(t, files, filepath.Dir(path), ts.Name.Name)
						default:
							t.Errorf("%s: %s.%s is %s, want crypt.%s", rel(root, path), ts.Name.Name, name.Name, got, kind)
						}
					}
				}
			}
		}
	}
	if typed == 0 || bulk == 0 {
		t.Fatalf("%d typed fields and %d bulk parameters: the walk saw no generated code", typed, bulk)
	}
}

// protectedField says the kind of a generated field named for a sealed or wrapped column, or "".
func protectedField(name string) string {
	for _, kind := range []string{"Sealed", "Wrapped"} {
		if strings.HasSuffix(name, kind) && name != kind {
			return kind
		}
	}
	return ""
}

// fedOnlyBySealedBytes says every value given to the bulk field, in a composite literal or by assignment, anywhere in the repository,
// is a call of crypt.SealedBytes.
func fedOnlyBySealedBytes(t *testing.T, files map[string]*ast.File, field string) {
	t.Helper()
	fed := 0
	check := func(path string, at token.Pos, value ast.Expr) {
		fed++
		call, ok := value.(*ast.CallExpr)
		if !ok || exprText(call.Fun) != "crypt.SealedBytes" {
			t.Errorf("%s: %s is given %s, not crypt.SealedBytes(...)", path, field, exprText(value))
		}
	}
	for path, f := range files {
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.KeyValueExpr:
				if id, ok := n.Key.(*ast.Ident); ok && id.Name == field {
					check(path, n.Pos(), n.Value)
				}
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == field && i < len(n.Rhs) && len(n.Lhs) == len(n.Rhs) {
						check(path, n.Pos(), n.Rhs[i])
					}
				}
			}
			return true
		})
	}
	if fed == 0 {
		t.Errorf("%s is given a value nowhere: the walk missed its writers", field)
	}
}

// unusedByQueries says no query file of the package names the struct of a table whose protected column is not typed there.
func unusedByQueries(t *testing.T, files map[string]*ast.File, dir, typeName string) {
	t.Helper()
	for path, f := range files {
		if filepath.Dir(path) != dir || !strings.HasSuffix(path, ".sql.go") {
			continue
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok && id.Name == typeName {
				t.Errorf("%s: a query uses %s, whose protected column is not typed by crypt", path, typeName)
				return false
			}
			return true
		})
	}
}

func parseGo(t *testing.T, root string) map[string]*ast.File {
	t.Helper()
	files := map[string]*ast.File{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if name := d.Name(); path != root && (strings.HasPrefix(name, ".") || name == "node_modules" || name == "testdata") {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		files[path] = f
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func exprText(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.Ident:
		return e.Name
	case *ast.SelectorExpr:
		return exprText(e.X) + "." + e.Sel.Name
	case *ast.ArrayType:
		return "[]" + exprText(e.Elt)
	case *ast.StarExpr:
		return "*" + exprText(e.X)
	case *ast.CallExpr:
		return exprText(e.Fun) + "(...)"
	case *ast.InterfaceType:
		return "interface{}"
	}
	return "an expression"
}

func rel(root, path string) string {
	if r, err := filepath.Rel(root, path); err == nil {
		return r
	}
	return path
}
