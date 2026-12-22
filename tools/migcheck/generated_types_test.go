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
	var seen fieldCounts
	for path, f := range files {
		if !strings.HasSuffix(path, ".sql.go") && !strings.HasSuffix(path, "/models.go") {
			continue
		}
		for name, st := range structsOf(f) {
			for _, field := range st.Fields.List {
				for _, id := range field.Names {
					seen.add(checkField(t, files, generatedField{root: root, path: path, typeName: name, name: id.Name, typ: field.Type}))
				}
			}
		}
	}
	if seen.typed == 0 || seen.bulk == 0 {
		t.Fatalf("%d typed fields and %d bulk parameters: the walk saw no generated code", seen.typed, seen.bulk)
	}
}

type fieldCounts struct{ typed, bulk int }

func (c *fieldCounts) add(kind string) {
	switch kind {
	case "typed":
		c.typed++
	case "bulk":
		c.bulk++
	}
}

type generatedField struct {
	root, path, typeName, name string
	typ                        ast.Expr
}

// checkField holds one generated field to its rule, and says which it was: typed, bulk, or "" for one of no protected column or
// a table struct no query uses.
func checkField(t *testing.T, files map[string]*ast.File, f generatedField) string {
	t.Helper()
	kind := protectedField(f.name)
	if kind == "" {
		return ""
	}
	got := exprText(f.typ)
	query := strings.HasSuffix(f.path, ".sql.go")
	switch {
	case got == "crypt."+kind:
		return "typed"
	case kind == "Sealed" && got == "module.Sealed" && strings.HasPrefix(rel(f.root, f.path), "modules/"):
		return "typed" // a module's own name for it: the surface alias of crypt.Sealed, never in the kernel's code
	case query && kind == "Sealed" && got == "[][]byte" && strings.HasSuffix(f.name, "sSealed"):
		fedOnlyBySealedBytes(t, files, f.name)
		return "bulk"
	case !query:
		unusedByQueries(t, files, filepath.Dir(f.path), f.typeName)
	default:
		t.Errorf("%s: %s.%s is %s, want crypt.%s", rel(f.root, f.path), f.typeName, f.name, got, kind)
	}
	return ""
}

// structsOf lists the struct types a file declares, by name.
func structsOf(f *ast.File) map[string]*ast.StructType {
	out := map[string]*ast.StructType{}
	for _, d := range f.Decls {
		g, ok := d.(*ast.GenDecl)
		if !ok {
			continue
		}
		for _, spec := range g.Specs {
			if ts, ok := spec.(*ast.TypeSpec); ok {
				if st, ok := ts.Type.(*ast.StructType); ok {
					out[ts.Name.Name] = st
				}
			}
		}
	}
	return out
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
	check := func(path string, value ast.Expr) {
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
					check(path, n.Value)
				}
			case *ast.AssignStmt:
				for i, lhs := range n.Lhs {
					if sel, ok := lhs.(*ast.SelectorExpr); ok && sel.Sel.Name == field && i < len(n.Rhs) && len(n.Lhs) == len(n.Rhs) {
						check(path, n.Rhs[i])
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
