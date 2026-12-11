package archtest

import (
	"go/ast"
	"go/constant"
	"go/token"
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

// checkTestMain refuses a TestMain that is anything but `os.Exit(m.Run())`: one that does not run the tests,
// runs something first or exits with another code. A package whose tests ran no test prints no coverage line,
// which the coverage gate refuses too.
func checkTestMain(s *source, _ rule) []hit {
	var out []hit
	for _, decl := range s.file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if ok && fn.Recv == nil && fn.Name.Name == "TestMain" && !sanctionedTestMain(s, fn) {
			out = append(out, hit{fn.Pos(), "TestMain is anything but the one form os.Exit(m.Run())"})
		}
	}
	return out
}

func sanctionedTestMain(s *source, fn *ast.FuncDecl) bool {
	if fn.Body == nil || len(fn.Body.List) != 1 {
		return false
	}
	stmt, ok := fn.Body.List[0].(*ast.ExprStmt)
	if !ok {
		return false
	}
	call, ok := stmt.X.(*ast.CallExpr)
	return ok && objKey(calleeObject(s.info, call.Fun)) == "os.Exit" && exitsWithRun(s, call)
}

// exitsWithRun reports whether the call is os.Exit(m.Run()).
func exitsWithRun(s *source, call *ast.CallExpr) bool {
	if len(call.Args) != 1 {
		return false
	}
	inner, ok := call.Args[0].(*ast.CallExpr)
	return ok && len(inner.Args) == 0 && objKey(calleeObject(s.info, inner.Fun)) == "testing.M.Run"
}

var failureMethods = []string{"Error", "Errorf", "Fatal", "Fatalf", "Fail", "FailNow"}

// checkNoAssertion refuses a Test function that cannot fail. It needs a call of the Error or Fatal family
// on a testing value, or a call of a function of this repository that takes a testing value and whose own body
// reaches such a call, and the call must be reachable: not under a condition that is constant false, not after
// a statement that ends the function. A closure counts when it is called on the spot, deferred, or handed to
// t.Run. Naming a helper without calling it (`_ = testlib.X`) counts for nothing.
func checkNoAssertion(s *source, _ rule) []hit {
	var out []hit
	for _, decl := range s.file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv != nil || fn.Body == nil || !isTestFunc(s, fn) {
			continue
		}
		a := &asserter{visiting: map[string]bool{}}
		if !a.block(s, fn.Body.List) {
			out = append(out, hit{fn.Pos(), "test " + fn.Name.Name + " has no reachable assertion: it can never fail"})
		}
	}
	return out
}

func isTestFunc(s *source, fn *ast.FuncDecl) bool {
	params := fn.Type.Params.List
	return strings.HasPrefix(fn.Name.Name, "Test") && len(params) == 1 && len(params[0].Names) <= 1 && isTestingType(s, params[0].Type, "T")
}

// asserter follows helpers into their bodies once each.
type asserter struct{ visiting map[string]bool }

// block reports whether the statements reach a failure call before something ends them.
func (a *asserter) block(s *source, stmts []ast.Stmt) bool {
	for _, st := range stmts {
		if a.stmt(s, st) {
			return true
		}
		if ends(s, st) {
			return false
		}
	}
	return false
}

func (a *asserter) stmt(s *source, st ast.Stmt) bool {
	switch x := st.(type) {
	case *ast.ExprStmt:
		return a.expr(s, x.X)
	case *ast.AssignStmt:
		return slices.ContainsFunc(x.Rhs, func(e ast.Expr) bool { return a.expr(s, e) })
	case *ast.DeclStmt:
		return false
	case *ast.DeferStmt:
		return a.call(s, x.Call)
	case *ast.BlockStmt:
		return a.block(s, x.List)
	case *ast.LabeledStmt:
		return a.stmt(s, x.Stmt)
	case *ast.IfStmt:
		return a.ifStmt(s, x)
	case *ast.ForStmt:
		if v := constantCondition(s, x.Cond); v != nil && !constant.BoolVal(v) {
			return false
		}
		return a.block(s, x.Body.List)
	case *ast.RangeStmt:
		return a.block(s, x.Body.List)
	case *ast.SwitchStmt:
		return a.clauses(s, x.Body)
	case *ast.TypeSwitchStmt:
		return a.clauses(s, x.Body)
	case *ast.SelectStmt:
		return a.clauses(s, x.Body)
	}
	return false
}

func (a *asserter) ifStmt(s *source, x *ast.IfStmt) bool {
	if x.Init != nil && a.stmt(s, x.Init) {
		return true
	}
	then, other := a.block(s, x.Body.List), x.Else != nil && a.stmt(s, x.Else)
	if v := constantCondition(s, x.Cond); v != nil {
		if constant.BoolVal(v) {
			return then
		}
		return other
	}
	return then || other || a.expr(s, x.Cond)
}

// clauses reports whether a switch or select has an asserting case.
func (a *asserter) clauses(s *source, body *ast.BlockStmt) bool {
	for _, c := range body.List {
		switch x := c.(type) {
		case *ast.CaseClause:
			if a.block(s, x.Body) {
				return true
			}
		case *ast.CommClause:
			if a.block(s, x.Body) {
				return true
			}
		}
	}
	return false
}

// constantCondition returns the value of a condition that is a constant, or nil. A local variable written once, by
// its declaration, from a constant condition, and never address-taken, is as constant as what it holds.
func constantCondition(s *source, e ast.Expr) constant.Value {
	return constantConditionAt(s, e, 0)
}

func constantConditionAt(s *source, e ast.Expr, depth int) constant.Value {
	if tv := s.info.Types[e]; tv.Value != nil && tv.Value.Kind() == constant.Bool {
		return tv.Value
	}
	id, ok := ast.Unparen(e).(*ast.Ident)
	if !ok || depth > 4 {
		return nil
	}
	obj, isVar := s.info.ObjectOf(id).(*types.Var)
	if !isVar || obj.Parent() == obj.Pkg().Scope() {
		return nil
	}
	init, writes := initialiser(s, obj)
	if init == nil || writes != 1 || addressTaken(s, obj) {
		return nil
	}
	return constantConditionAt(s, init, depth+1)
}

// addressTaken reports whether the variable's address is taken anywhere in the file.
func addressTaken(s *source, obj types.Object) bool {
	taken := false
	ast.Inspect(s.file, func(n ast.Node) bool {
		if u, ok := n.(*ast.UnaryExpr); ok && u.Op == token.AND {
			if id, isID := ast.Unparen(u.X).(*ast.Ident); isID && s.info.ObjectOf(id) == obj {
				taken = true
			}
		}
		return !taken
	})
	return taken
}

// ends reports whether a statement ends the function, so what follows it never runs.
func ends(s *source, st ast.Stmt) bool {
	switch x := st.(type) {
	case *ast.ReturnStmt:
		return true
	case *ast.BranchStmt:
		return true
	case *ast.ExprStmt:
		call, ok := x.X.(*ast.CallExpr)
		if !ok {
			return false
		}
		key := objKey(calleeObject(s.info, call.Fun))
		return key == "builtin.panic" || key == "os.Exit" || key == "runtime.Goexit"
	}
	return false
}

// expr reports whether an expression calls a failure call, or a closure or helper that reaches one.
func (a *asserter) expr(s *source, e ast.Expr) bool {
	found := false
	ast.Inspect(e, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.FuncLit:
			return false
		case *ast.CallExpr:
			if !found && a.call(s, x) {
				found = true
			}
		}
		return !found
	})
	return found
}

// call reports whether one call is, or reaches, a failure call.
func (a *asserter) call(s *source, call *ast.CallExpr) bool {
	if lit, ok := ast.Unparen(call.Fun).(*ast.FuncLit); ok {
		return a.block(s, lit.Body.List)
	}
	obj := calleeObject(s.info, call.Fun)
	if obj == nil {
		return false
	}
	key := objKey(obj)
	if obj.Pkg() != nil && obj.Pkg().Path() == "testing" {
		if slices.Contains(failureMethods, obj.Name()) {
			return true
		}
		return obj.Name() == "Run" && slices.ContainsFunc(call.Args, func(arg ast.Expr) bool { return a.runArgument(s, arg) })
	}
	return a.helper(s, call, key)
}

// runArgument judges what is handed to t.Run: a closure, or a function of the repository.
func (a *asserter) runArgument(s *source, arg ast.Expr) bool {
	if lit, ok := ast.Unparen(arg).(*ast.FuncLit); ok {
		return a.block(s, lit.Body.List)
	}
	return a.body(s, objKey(calleeObject(s.info, arg)))
}

// helper reports whether a call goes to a function of this repository that takes a testing value and whose body
// reaches a failure call.
func (a *asserter) helper(s *source, call *ast.CallExpr, key string) bool {
	sig, ok := s.info.TypeOf(call.Fun).(*types.Signature)
	if !ok || !slices.ContainsFunc(slices.Collect(sig.Params().Variables()), func(v *types.Var) bool { return isTestingValue(v.Type()) }) {
		return false
	}
	return a.body(s, key)
}

// body reports whether the function with this key, defined in the repository, reaches a failure call.
func (a *asserter) body(s *source, key string) bool {
	if key == "" || a.visiting[key] || s.all == nil {
		return false
	}
	decl, home := s.all.function(key)
	if decl == nil || decl.Body == nil {
		return false
	}
	a.visiting[key] = true
	defer delete(a.visiting, key)
	return a.block(home, decl.Body.List)
}

// function finds the declaration of a function or method by its key in the files that were type-checked.
func (s *scanned) function(key string) (*ast.FuncDecl, *source) {
	for _, src := range s.sources {
		if !src.typed {
			continue
		}
		for _, decl := range src.file.Decls {
			if fn, ok := decl.(*ast.FuncDecl); ok && objKey(src.info.Defs[fn.Name]) == key {
				return fn, src
			}
		}
	}
	return nil, nil
}

// isTestingValue reports whether a type is testing.TB, *testing.T, *testing.B or *testing.F.
func isTestingValue(t types.Type) bool {
	return isNamed(t, "testing", "TB") || isNamed(t, "testing", "T") || isNamed(t, "testing", "B") || isNamed(t, "testing", "F")
}
