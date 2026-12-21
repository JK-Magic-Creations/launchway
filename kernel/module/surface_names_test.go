package module_test

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"strings"
	"testing"
)

// Every name of this package that the module-surface rule lists is defined: a name listed and not defined passes the rule's check and
// fails nothing until a module uses it. The rules file is read, never written.
func TestEveryNameOfThisPackageOnTheModuleSurfaceIsDefined(t *testing.T) {
	text, err := os.ReadFile("../../quality/rules.json")
	if err != nil {
		t.Fatal(err)
	}
	var rules struct {
		Bans []struct {
			ID      string   `json:"id"`
			Targets []string `json:"targets"`
		} `json:"bans"`
	}
	if err = json.Unmarshal(text, &rules); err != nil {
		t.Fatal(err)
	}
	defined := definedHere(t)
	listed := 0
	for _, r := range rules.Bans {
		if r.ID != "module-surface" {
			continue
		}
		for _, target := range r.Targets {
			name, ok := strings.CutPrefix(target, "//kernel/module.")
			if !ok {
				continue
			}
			listed++
			if !defined[name] {
				t.Errorf("module-surface lists %s, which kernel/module does not define", target)
			}
		}
	}
	if listed < 50 {
		t.Fatalf("only %d names of kernel/module found on the surface: the rules file changed shape", listed)
	}
}

// definedHere returns the top-level names of the package's own files, and Type.Method for each method and field.
func definedHere(t *testing.T) map[string]bool {
	t.Helper()
	files, err := os.ReadDir(".")
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	fset := token.NewFileSet()
	for _, e := range files {
		if !strings.HasSuffix(e.Name(), ".go") || strings.HasSuffix(e.Name(), "_test.go") {
			continue
		}
		f, perr := parser.ParseFile(fset, e.Name(), nil, 0)
		if perr != nil {
			t.Fatal(perr)
		}
		for _, d := range f.Decls {
			switch d := d.(type) {
			case *ast.FuncDecl:
				name := d.Name.Name
				if d.Recv != nil {
					name = receiver(d.Recv.List[0].Type) + "." + name
				}
				out[name] = true
			case *ast.GenDecl:
				for _, s := range d.Specs {
					declared(s, out)
				}
			}
		}
	}
	return out
}

// declared adds the names one type or value spec declares.
func declared(s ast.Spec, out map[string]bool) {
	switch s := s.(type) {
	case *ast.ValueSpec:
		for _, n := range s.Names {
			out[n.Name] = true
		}
	case *ast.TypeSpec:
		out[s.Name.Name] = true
		var members *ast.FieldList
		switch ty := s.Type.(type) {
		case *ast.StructType:
			members = ty.Fields
		case *ast.InterfaceType:
			members = ty.Methods
		}
		if members == nil {
			return
		}
		for _, m := range members.List {
			for _, n := range m.Names {
				out[s.Name.Name+"."+n.Name] = true
			}
		}
	}
}

func receiver(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.StarExpr:
		return receiver(e.X)
	case *ast.Ident:
		return e.Name
	case *ast.IndexExpr:
		return receiver(e.X)
	}
	return ""
}
