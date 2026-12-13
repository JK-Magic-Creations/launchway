package archtest

import (
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"slices"
	"strconv"
	"strings"
)

// checkLiteral refuses a string constant that contains one of the targets, however it is written
// (a literal, a named constant, a concatenation of constants).
func checkLiteral(s *source, r rule) []hit {
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		e, ok := n.(ast.Expr)
		if !ok {
			return true
		}
		text, isText := constantText(s, e)
		if !isText {
			return true
		}
		for _, target := range r.Targets {
			if literalHas(text, target) {
				out = append(out, hit{e.Pos(), "the text " + strconv.Quote(target)})
				break
			}
		}
		return true
	})
	return out
}

// literalHas reports whether a text holds the target; a target that ends in $ must end the text.
func literalHas(text, target string) bool {
	if suffix, ok := strings.CutSuffix(target, "$"); ok {
		return strings.HasSuffix(text, suffix)
	}
	return strings.Contains(text, target)
}

// constantText returns the value of a string constant expression. A file that was only parsed has no
// types, so its plain literals are read instead.
func constantText(s *source, e ast.Expr) (string, bool) {
	if tv, ok := s.info.Types[e]; ok && tv.Value != nil && tv.Value.Kind() == constant.String {
		return constant.StringVal(tv.Value), true
	}
	if lit, ok := e.(*ast.BasicLit); ok && lit.Kind == token.STRING && !s.typed {
		if text, err := strconv.Unquote(lit.Value); err == nil {
			return text, true
		}
	}
	return "", false
}

// checkRoundTrip refuses a method RoundTrip(*http.Request) (*http.Response, error): a type that is a
// transport sees every request and can send it anywhere.
func checkRoundTrip(s *source, _ rule) []hit {
	var out []hit
	for _, decl := range s.file.Decls {
		fn, ok := decl.(*ast.FuncDecl)
		if !ok || fn.Recv == nil || fn.Name.Name != "RoundTrip" {
			continue
		}
		obj, isFunc := s.info.Defs[fn.Name].(*types.Func)
		if !isFunc {
			continue
		}
		sig := obj.Signature()
		if sig.Params().Len() == 1 && sig.Results().Len() == 2 && isNamed(sig.Params().At(0).Type(), "net/http", "Request") {
			out = append(out, hit{fn.Pos(), "a RoundTrip method: this type is an HTTP transport"})
		}
	}
	return out
}

// isNamed reports whether t is the named type path.name, or a pointer to it.
func isNamed(t types.Type, path, name string) bool {
	if p, ok := t.(*types.Pointer); ok {
		t = p.Elem()
	}
	n, ok := t.(*types.Named)
	return ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == path && n.Obj().Name() == name
}

var clientFields = []string{"Timeout", "Transport", "CheckRedirect", "Jar"}

// checkHTTPClient allows *http.Client as a type (a parameter, a result, a field, a variable that holds the
// client the home handed out) and refuses everything else about the type: a literal, new, a value, an
// embedding, and any use of its Timeout, Transport, CheckRedirect or Jar field.
func checkHTTPClient(s *source, r rule) []hit {
	var out []hit
	var stack []ast.Node
	ast.Inspect(s.file, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		switch x := n.(type) {
		case *ast.Ident:
			if slices.Contains(r.Targets, s.keyOf(s.info.Uses[x])) && !underStar(stack) {
				out = append(out, hit{x.Pos(), "http.Client by value, in a literal or made with new: only *http.Client, as it comes from the home, may be used"})
			}
		case *ast.SelectorExpr:
			if sel := s.info.Selections[x]; sel != nil && isNamed(sel.Recv(), "net/http", "Client") && slices.Contains(clientFields, x.Sel.Name) {
				out = append(out, hit{x.Pos(), "the " + x.Sel.Name + " field of an http.Client"})
			}
		}
		return true
	})
	return out
}

// underStar reports whether the identifier on top of the stack, or the selector it ends, is the operand of a *.
func underStar(stack []ast.Node) bool {
	i := len(stack) - 2
	if _, ok := stack[i].(*ast.SelectorExpr); ok {
		i--
	}
	_, ok := stack[i].(*ast.StarExpr)
	return ok
}

// checkIfaceMethods refuses an interface that declares one of the targets as a method, and a testing value
// or a sync.WaitGroup handed to an interface that has one: a method call through an interface is not
// seen by the rules that ban the method on its concrete type.
func checkIfaceMethods(s *source, r rule) []hit {
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.InterfaceType:
			if t := s.info.TypeOf(x); t != nil && hasMethod(t, r.Targets) {
				out = append(out, hit{x.Pos(), "an interface with a banned method"})
			}
		case *ast.CallExpr:
			out = append(out, convertedCall(s, x, r.Targets)...)
		case *ast.AssignStmt:
			if len(x.Lhs) == len(x.Rhs) {
				for i, rhs := range x.Rhs {
					out = append(out, convertedTo(s, rhs, s.info.TypeOf(x.Lhs[i]), r.Targets)...)
				}
			}
		case *ast.ValueSpec:
			for _, v := range x.Values {
				if x.Type != nil {
					out = append(out, convertedTo(s, v, s.info.TypeOf(x.Type), r.Targets)...)
				}
			}
		}
		return true
	})
	return out
}

func hasMethod(t types.Type, names []string) bool {
	iface, ok := t.Underlying().(*types.Interface)
	if !ok {
		return false
	}
	for m := range iface.Methods() {
		if slices.Contains(names, m.Name()) {
			return true
		}
	}
	return false
}

// convertedCall checks the arguments of a call (or the operand of a conversion) against the types they go to.
func convertedCall(s *source, call *ast.CallExpr, names []string) []hit {
	if tv, ok := s.info.Types[call.Fun]; ok && tv.IsType() && len(call.Args) == 1 {
		return convertedTo(s, call.Args[0], tv.Type, names)
	}
	sig, ok := s.info.TypeOf(call.Fun).(*types.Signature)
	if !ok {
		return nil
	}
	var out []hit
	for i, arg := range call.Args {
		out = append(out, convertedTo(s, arg, paramType(sig, i), names)...)
	}
	return out
}

func paramType(sig *types.Signature, i int) types.Type {
	n := sig.Params().Len()
	switch {
	case n == 0:
		return nil
	case i < n-1 || !sig.Variadic() && i < n:
		return sig.Params().At(i).Type()
	case sig.Variadic():
		if slice, ok := sig.Params().At(n - 1).Type().(*types.Slice); ok {
			return slice.Elem()
		}
	}
	return nil
}

// convertedTo reports a testing value or a wait group that is handed to an interface other than testing's own
// that has one of the banned methods.
func convertedTo(s *source, value ast.Expr, to types.Type, names []string) []hit {
	from := s.info.TypeOf(value)
	if from == nil || to == nil || !hasMethod(to, names) {
		return nil
	}
	if n, ok := to.(*types.Named); ok && n.Obj().Pkg() != nil && n.Obj().Pkg().Path() == "testing" {
		return nil
	}
	if isNamed(from, "sync", "WaitGroup") || isNamed(from, "testing", "T") || isNamed(from, "testing", "B") ||
		isNamed(from, "testing", "F") || isNamed(from, "testing", "TB") {
		return []hit{{value.Pos(), "a testing value or a wait group passed to an interface that has a banned method"}}
	}
	return nil
}

// checkDiscard refuses a call of a target whose result is dropped: a call statement, go, defer or a blank.
func checkDiscard(s *source, r rule) []hit {
	isTarget := func(e ast.Expr) bool {
		call, ok := ast.Unparen(e).(*ast.CallExpr)
		return ok && slices.Contains(r.Targets, s.keyOf(calleeObject(s.info, call.Fun)))
	}
	held := heldResults(s, isTarget)
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		if dropped(n, isTarget) || blankedHeld(s, n, held) {
			out = append(out, hit{n.Pos(), "the result of the call is dropped; keep it and wait for it"})
		}
		return true
	})
	return out
}

// heldResults are the variables that hold the result of a target call.
func heldResults(s *source, isTarget func(ast.Expr) bool) map[types.Object]bool {
	held := map[types.Object]bool{}
	ast.Inspect(s.file, func(n ast.Node) bool {
		if x, ok := n.(*ast.AssignStmt); ok && len(x.Lhs) == len(x.Rhs) {
			for i, rhs := range x.Rhs {
				if id, isID := x.Lhs[i].(*ast.Ident); isID && isTarget(rhs) && id.Name != "_" {
					held[s.info.ObjectOf(id)] = true
				}
			}
		}
		return true
	})
	return held
}

// blankedHeld reports whether a statement assigns something that mentions a held result to the blank identifier,
// by any route: the value itself, a conversion of it, a slice or a call that carries it.
func blankedHeld(s *source, n ast.Node, held map[types.Object]bool) bool {
	x, ok := n.(*ast.AssignStmt)
	if !ok || len(x.Lhs) != len(x.Rhs) {
		return false
	}
	for i, lhs := range x.Lhs {
		if id, isID := lhs.(*ast.Ident); !isID || id.Name != "_" {
			continue
		}
		mentions := false
		ast.Inspect(x.Rhs[i], func(m ast.Node) bool {
			if _, isSel := m.(*ast.SelectorExpr); isSel {
				return false // t.Wait() is a use of the task, not the task thrown away
			}
			if id, isID := m.(*ast.Ident); isID && held[s.info.ObjectOf(id)] {
				mentions = true
			}
			return !mentions
		})
		if mentions {
			return true
		}
	}
	return false
}

// dropped reports whether a statement calls a target and drops what it returns.
func dropped(n ast.Node, isTarget func(ast.Expr) bool) bool {
	switch x := n.(type) {
	case *ast.ExprStmt:
		return isTarget(x.X)
	case *ast.GoStmt:
		return isTarget(x.Call)
	case *ast.DeferStmt:
		return isTarget(x.Call)
	case *ast.AssignStmt:
		return len(x.Lhs) == len(x.Rhs) && blankAt(x, isTarget)
	case *ast.ValueSpec:
		for i, v := range x.Values {
			if i < len(x.Names) && x.Names[i].Name == "_" && isTarget(v) {
				return true
			}
		}
	}
	return false
}

// blankAt reports whether an assignment of calls puts one of them into a blank.
func blankAt(x *ast.AssignStmt, isTarget func(ast.Expr) bool) bool {
	for i, rhs := range x.Rhs {
		if id, ok := x.Lhs[i].(*ast.Ident); ok && id.Name == "_" && isTarget(rhs) {
			return true
		}
	}
	return false
}

// checkConversion refuses a conversion to one of the target types unless its operand is a constant: the type
// can then only hold text that is written in the source.
func checkConversion(s *source, r rule) []hit {
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.CallExpr:
			if h, ok := conversionHit(s, r, x); ok {
				out = append(out, h)
			}
		case *ast.Ident:
			if h, ok := genericHit(s, r, x); ok {
				out = append(out, h)
			}
		}
		return true
	})
	return out
}

// conversionTarget is the target type t names, seen through any alias, or "" when t is not one of the rule's targets.
func conversionTarget(s *source, r rule, t types.Type) string {
	named, ok := types.Unalias(t).(*types.Named)
	if !ok || !slices.Contains(r.Targets, s.keyOf(named.Obj())) {
		return ""
	}
	return named.Obj().Name()
}

// conversionHit is a conversion to a target type, named directly or through an alias, of a value that is not a constant.
func conversionHit(s *source, r rule, call *ast.CallExpr) (hit, bool) {
	if len(call.Args) != 1 {
		return hit{}, false
	}
	tv := s.info.Types[call.Fun]
	if !tv.IsType() {
		return hit{}, false
	}
	name := conversionTarget(s, r, tv.Type)
	if name == "" {
		return hit{}, false
	}
	if arg, has := s.info.Types[call.Args[0]]; has && arg.Value != nil {
		return hit{}, false
	}
	return hit{call.Pos(), "a conversion of text that is not a constant to " + name}, true
}

// genericHit is a generic function or type instantiated, explicitly or by inference, with a target type for a type parameter that
// text converts to: the generic code can make a value of the target from any text, out of sight of the conversion check. A type
// parameter text cannot convert to (comparable, any) is not one.
func genericHit(s *source, r rule, id *ast.Ident) (hit, bool) {
	inst, ok := s.info.Instances[id]
	if !ok {
		return hit{}, false
	}
	params := typeParamsOf(s.info.Uses[id])
	for i := 0; i < inst.TypeArgs.Len() && params != nil && i < params.Len(); i++ {
		name := conversionTarget(s, r, inst.TypeArgs.At(i))
		if name != "" && types.ConvertibleTo(types.Typ[types.String], params.At(i)) {
			return hit{id.Pos(), "a generic that converts text, given " + name}, true
		}
	}
	return hit{}, false
}

// typeParamsOf are the type parameters of a generic function or type.
func typeParamsOf(obj types.Object) *types.TypeParamList {
	if obj == nil {
		return nil
	}
	switch t := types.Unalias(obj.Type()).(type) {
	case *types.Signature:
		return t.TypeParams()
	case *types.Named:
		return t.TypeParams()
	}
	return nil
}

// checkEmptyTable refuses a loop over a table with no cases: a literal with no elements, or a variable that
// holds one and is never changed. Such a test loop runs nothing and passes.
func checkEmptyTable(s *source, _ rule) []hit {
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		if loop, ok := n.(*ast.RangeStmt); ok && emptyLiteral(s, loop.X, 0) {
			out = append(out, hit{loop.Pos(), "a loop over a table with no cases runs nothing"})
		}
		return true
	})
	return out
}

func emptyLiteral(s *source, e ast.Expr, depth int) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.CompositeLit:
		return len(x.Elts) == 0
	case *ast.Ident:
		if depth > 0 {
			return false
		}
		obj := s.info.ObjectOf(x)
		init, writes := initialiser(s, obj)
		return obj != nil && writes == 1 && init != nil && emptyLiteral(s, init, depth+1)
	}
	return false
}

// initialiser finds the expression a variable was declared with, and counts how many times it is written.
func initialiser(s *source, obj types.Object) (init ast.Expr, writes int) {
	if obj == nil {
		return nil, 0
	}
	for _, other := range s.all.sources {
		if other.info != s.info {
			continue
		}
		ast.Inspect(other.file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.ValueSpec:
				for i, name := range x.Names {
					if s.info.Defs[name] == obj {
						writes++
						if i < len(x.Values) {
							init = x.Values[i]
						}
					}
				}
			case *ast.AssignStmt:
				for i, lhs := range x.Lhs {
					id, ok := lhs.(*ast.Ident)
					if !ok || s.info.ObjectOf(id) != obj {
						continue
					}
					writes++
					if len(x.Lhs) == len(x.Rhs) {
						init = x.Rhs[i]
					}
				}
			}
			return true
		})
	}
	return init, writes
}
