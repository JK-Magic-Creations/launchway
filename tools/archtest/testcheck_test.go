package archtest

import (
	"go/ast"
	"go/types"
	"slices"
	"strings"
)

// isTestingType reports whether a type expression names testing.<name> or *testing.<name>.
func isTestingType(s *source, e ast.Expr, name string) bool {
	if star, ok := e.(*ast.StarExpr); ok {
		e = star.X
	}
	sel, ok := e.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == name && objKey(s.info.Uses[sel.Sel]) == "testing."+name
}

// checkTestMain refuses a TestMain that calls os.Exit with anything but the result of m.Run().
func checkTestMain(s *source, _ rule) []hit {
	var out []hit
	for _, decl := range s.file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Name.Name != "TestMain" || fn.Body == nil {
			continue
		}
		ast.Inspect(fn.Body, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok && objKey(calleeObject(s.info, call.Fun)) == "os.Exit" && !exitsWithRun(s, call) {
				out = append(out, hit{call.Pos(), "os.Exit in TestMain with something other than the result of m.Run()"})
			}
			return true
		})
	}
	return out
}

// exitsWithRun reports whether the call is os.Exit(m.Run()).
func exitsWithRun(s *source, call *ast.CallExpr) bool {
	if len(call.Args) != 1 {
		return false
	}
	inner, ok := ast.Unparen(call.Args[0]).(*ast.CallExpr)
	return ok && objKey(calleeObject(s.info, inner.Fun)) == "testing.M.Run"
}

var failureMethods = []string{"Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow"}

// checkNoAssertion refuses a Test function that cannot fail: one with no call of the Error or Fatal
// family on a testing value, no call of a function that takes a testing.TB or a *testing.T (a helper
// that asserts for it), and no call of anything from the repository's one test helper package. Calls
// inside the closures of subtests count.
func checkNoAssertion(s *source, _ rule) []hit {
	var out []hit
	for _, decl := range s.file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil || !isTestFunc(s, fn) {
			continue
		}
		if !hasAssertion(s, fn.Body) {
			out = append(out, hit{fn.Pos(), "test " + fn.Name.Name + " has no assertion: it can never fail"})
		}
	}
	return out
}

func isTestFunc(s *source, fn *ast.FuncDecl) bool {
	params := fn.Type.Params.List
	return strings.HasPrefix(fn.Name.Name, "Test") && len(params) == 1 && len(params[0].Names) <= 1 && isTestingType(s, params[0].Type, "T")
}

func hasAssertion(s *source, body *ast.BlockStmt) bool {
	found := false
	ast.Inspect(body, func(n ast.Node) bool {
		if call, ok := n.(*ast.CallExpr); ok && !found && callAsserts(s, call) {
			found = true
		}
		return !found
	})
	return found
}

func callAsserts(s *source, call *ast.CallExpr) bool {
	if obj := calleeObject(s.info, call.Fun); obj != nil && obj.Pkg() != nil {
		pkg := obj.Pkg().Path()
		if pkg == "testing" && slices.Contains(failureMethods, obj.Name()) || strings.HasSuffix(pkg, "/internal/testlib") {
			return true
		}
	}
	t := s.info.TypeOf(call.Fun)
	if t == nil {
		return false
	}
	sig, ok := t.Underlying().(*types.Signature)
	if !ok {
		return false
	}
	for param := range sig.Params().Variables() {
		if isTestingValue(param.Type()) {
			return true
		}
	}
	return false
}

// isTestingValue reports whether a type is testing.TB, *testing.T, *testing.B or *testing.F.
func isTestingValue(t types.Type) bool {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := t.(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "testing" && slices.Contains([]string{"TB", "T", "B", "F"}, n.Obj().Name())
}
