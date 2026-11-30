package store_test

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// Code outside the store cannot make a Binding send a setting of its own: every field of store.Binding is unexported, so the only
// Bindings there are come from NewBinding, which builds the statement here from an Organization and a timeout.
func TestABindingCannotBeBuiltFromOutsideTheStore(t *testing.T) {
	ty := reflect.TypeOf(store.Binding{})
	for i := 0; i < ty.NumField(); i++ {
		if f := ty.Field(i); f.IsExported() {
			t.Errorf("store.Binding.%s is exported: code outside the store could send any statement with a transaction", f.Name)
		}
	}
}

// And no exported function of the store hands out a statement and its arguments to send (as SetBaseStatement once did): the
// statements that set a transaction's Organization are built inside the store.
func TestNoExportedFunctionHandsOutASettingStatement(t *testing.T) {
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(fi os.FileInfo) bool { return !strings.HasSuffix(fi.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	for _, pkg := range pkgs {
		for name, f := range pkg.Files {
			for _, d := range f.Decls {
				fn, ok := d.(*ast.FuncDecl)
				if !ok || !fn.Name.IsExported() || strings.HasPrefix(fn.Name.Name, "Where") || fn.Recv != nil || fn.Type.Results == nil || len(fn.Type.Results.List) != 2 {
					continue
				}
				a, b := types(fn.Type.Results.List[0].Type), types(fn.Type.Results.List[1].Type)
				if a == "string" && b == "[]any" {
					t.Errorf("%s: exported func %s returns (string, []any): a statement and its arguments for code outside the store to send", name, fn.Name.Name)
				}
			}
		}
	}
}

func types(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.Ident:
		return x.Name
	case *ast.ArrayType:
		return "[]" + types(x.Elt)
	case *ast.InterfaceType:
		return "any"
	}
	return ""
}
