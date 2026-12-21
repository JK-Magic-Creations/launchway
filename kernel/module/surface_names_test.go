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

// definedHere returns the top-level names of the package's own files, and Type.Method for each method.
func definedHere(t *testing.T) map[string]bool {
	t.Helper()
	fset := token.NewFileSet()
	pkgs, err := parser.ParseDir(fset, ".", func(i os.FileInfo) bool { return !strings.HasSuffix(i.Name(), "_test.go") }, 0)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for _, pkg := range pkgs {
		for _, f := range pkg.Files {
			for _, d := range f.Decls {
				switch d := d.(type) {
				case *ast.FuncDecl:
					if d.Recv == nil {
						out[d.Name.Name] = true
						continue
					}
					out[receiver(d.Recv.List[0].Type)+"."+d.Name.Name] = true
				case *ast.GenDecl:
					for _, s := range d.Specs {
						switch s := s.(type) {
						case *ast.TypeSpec:
							out[s.Name.Name] = true
							if st, ok := s.Type.(*ast.StructType); ok {
								for _, f := range st.Fields.List {
									for _, n := range f.Names {
										out[s.Name.Name+"."+n.Name] = true
									}
								}
							}
							if it, ok := s.Type.(*ast.InterfaceType); ok {
								for _, m := range it.Methods.List {
									for _, n := range m.Names {
										out[s.Name.Name+"."+n.Name] = true
									}
								}
							}
						case *ast.ValueSpec:
							for _, n := range s.Names {
								out[n.Name] = true
							}
						}
					}
				}
			}
		}
	}
	return out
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
