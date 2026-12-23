package archtest

import (
	"go/ast"
	"go/types"
	"slices"
	"testing"

	"golang.org/x/tools/go/packages"
)

// generatedQueries is the package of the tenancy part's generated queries.
const generatedQueries = "github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/internal/tenancydb"

// callersOf lists, for every use of a generated query of the tenancy part named in names, in the code of the packages that pattern
// loads (their tests left out), the function it is in and the query, as "(*Cell).SetModuleSetting uses SetModuleSetting". A use
// outside any function (a value of the package) is listed under "package". A method value counts as a use, called or not.
func callersOf(t *testing.T, pattern string, names ...string) []string {
	t.Helper()
	cfg := &packages.Config{Context: t.Context(), Mode: packages.NeedName | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo}
	pkgs, err := packages.Load(cfg, pattern)
	if err != nil {
		t.Fatal(err)
	}
	if len(pkgs) == 0 {
		t.Fatalf("%s loads no package", pattern)
	}
	var out []string
	for _, p := range pkgs {
		for _, e := range p.Errors {
			t.Fatalf("%s: %v", p.PkgPath, e)
		}
		for _, f := range p.Syntax {
			out = append(out, usesIn(f, p.TypesInfo, names)...)
		}
	}
	slices.Sort(out)
	return out
}

// usesIn is callersOf for one file.
func usesIn(f *ast.File, info *types.Info, names []string) []string {
	var out []string
	where := "package"
	var walk func(n ast.Node) bool
	walk = func(n ast.Node) bool {
		switch n := n.(type) {
		case *ast.FuncDecl:
			outer := where
			where = funcName(n)
			ast.Inspect(n.Body, walk)
			where = outer
			return false
		case *ast.SelectorExpr:
			fn, ok := info.Uses[n.Sel].(*types.Func)
			if ok && fn.Pkg() != nil && fn.Pkg().Path() == generatedQueries && slices.Contains(names, fn.Name()) {
				out = append(out, where+" uses "+fn.Name())
			}
		}
		return true
	}
	ast.Inspect(f, walk)
	return out
}

// funcName is a function's name, with its receiver's type for a method: (*Cell).SetModuleSetting.
func funcName(d *ast.FuncDecl) string {
	if d.Recv == nil || len(d.Recv.List) == 0 {
		return d.Name.Name
	}
	switch r := d.Recv.List[0].Type.(type) {
	case *ast.StarExpr:
		if id, ok := r.X.(*ast.Ident); ok {
			return "(*" + id.Name + ")." + d.Name.Name
		}
	case *ast.Ident:
		return "(" + r.Name + ")." + d.Name.Name
	}
	return "(?)." + d.Name.Name
}

// The statements that change the values the operator gives Organizations for the settings of modules are run by the operator's
// two acts and nowhere else in the kernel's code: each of them writes the entry of the installation's trail in the same
// transaction (TestASettingAndItsEntryCommitTogether), and the migration check lets no other directory of queries write the
// table (rule query-relation), and names the two queries of the tenancy part that may (a third fails it, soleWriters in tools/migcheck). The database refuses an unrecorded change only in a transaction marked as housekeeping; on the
// other doors these two checks are what hold that every change is recorded. Only the tenancy part can reach its generated
// queries (the package is internal), so the whole kernel is the tenancy part's packages.
func TestOnlyTheOperatorsActsRunTheStatementsThatWriteSettings(t *testing.T) {
	got := callersOf(t, "github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/...", "SetModuleSetting", "ClearModuleSetting")
	want := []string{"(*Cell).ClearModuleSetting uses ClearModuleSetting", "(*Cell).SetModuleSetting uses SetModuleSetting"}
	if !slices.Equal(got, want) {
		t.Errorf("the statements that write the settings of modules are used by\n%q\nand only these may use them:\n%q", got, want)
	}
}
