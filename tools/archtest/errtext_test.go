package archtest

import (
	"go/ast"
	"go/token"
	"go/types"
	"slices"
)

// matchPackages are the packages whose functions look inside a string.
var matchPackages = []string{"strings", "regexp", "bytes"}

// textFinder finds the expressions that hold the text of an error: the result of x.Error(), a variable
// that was assigned one, a fmt.Sprint or fmt.Sprintf("%v" or "%s") of an error, or one of these joined to
// another string.
type textFinder struct {
	s       *source
	tainted map[types.Object]bool
}

func (f *textFinder) isError(e ast.Expr) bool {
	t := f.s.info.TypeOf(e)
	iface, ok := types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
	return t != nil && ok && types.Implements(t, iface)
}

func (f *textFinder) isText(e ast.Expr) bool {
	switch x := ast.Unparen(e).(type) {
	case *ast.Ident:
		return f.tainted[f.s.info.ObjectOf(x)]
	case *ast.BinaryExpr:
		return x.Op == token.ADD && (f.isText(x.X) || f.isText(x.Y))
	case *ast.CallExpr:
		return f.isErrorCall(x) || f.isFormatOfError(x) || f.isConversionOfText(x)
	}
	return false
}

// isConversionOfText reports whether the call is a conversion, such as []byte(text), of error text.
func (f *textFinder) isConversionOfText(call *ast.CallExpr) bool {
	tv, ok := f.s.info.Types[call.Fun]
	return ok && tv.IsType() && len(call.Args) == 1 && f.isText(call.Args[0])
}

// isErrorCall reports whether the call is x.Error() on an error.
func (f *textFinder) isErrorCall(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	return ok && sel.Sel.Name == "Error" && len(call.Args) == 0 && f.isError(sel.X)
}

// isFormatOfError reports whether the call is fmt.Sprint, fmt.Sprintln or fmt.Sprintf("%v" or "%s") of an error.
func (f *textFinder) isFormatOfError(call *ast.CallExpr) bool {
	key := objKey(calleeObject(f.s.info, call.Fun))
	if key != "fmt.Sprint" && key != "fmt.Sprintln" && key != "fmt.Sprintf" {
		return false
	}
	return slices.ContainsFunc(call.Args, f.isError)
}

// collect marks the variables assigned error text, again and again until no new variable is found, so that
// a chain of assignments is followed wherever the assignments sit.
func (f *textFinder) collect() {
	for changed := true; changed; {
		before := len(f.tainted)
		ast.Inspect(f.s.file, func(n ast.Node) bool {
			switch x := n.(type) {
			case *ast.AssignStmt:
				f.mark(exprs(x.Lhs), x.Rhs)
			case *ast.ValueSpec:
				f.mark(exprs(x.Names), x.Values)
			}
			return true
		})
		changed = len(f.tainted) > before
	}
}

func exprs[T ast.Expr](list []T) []ast.Expr {
	out := make([]ast.Expr, len(list))
	for i, e := range list {
		out[i] = e
	}
	return out
}

func (f *textFinder) mark(lhs, rhs []ast.Expr) {
	if len(lhs) != len(rhs) {
		return
	}
	for i, r := range rhs {
		if id, ok := lhs[i].(*ast.Ident); ok && f.isText(r) {
			if obj := f.s.info.ObjectOf(id); obj != nil {
				f.tainted[obj] = true
			}
		}
	}
}

// matchesText reports whether a call hands error text to a function of strings, regexp or bytes.
func (f *textFinder) matchesText(call *ast.CallExpr) bool {
	obj := calleeObject(f.s.info, call.Fun)
	if obj == nil || obj.Pkg() == nil || !slices.Contains(matchPackages, obj.Pkg().Path()) {
		return false
	}
	return slices.ContainsFunc(call.Args, f.isText)
}

func checkErrText(s *source, _ rule) []hit {
	f := &textFinder{s: s, tainted: map[types.Object]bool{}}
	f.collect()
	var out []hit
	ast.Inspect(s.file, func(n ast.Node) bool {
		if msg := f.use(n); msg != "" {
			out = append(out, hit{n.Pos(), msg})
		}
		return true
	})
	return out
}

// use says what a node does with the text of an error, or "" when it does nothing of the kind.
func (f *textFinder) use(n ast.Node) string {
	switch x := n.(type) {
	case *ast.CallExpr:
		if f.matchesText(x) {
			return "matching on error text"
		}
	case *ast.BinaryExpr:
		if (x.Op == token.EQL || x.Op == token.NEQ) && (f.isText(x.X) || f.isText(x.Y)) {
			return "comparing error text"
		}
	case *ast.SwitchStmt:
		if x.Tag != nil && f.isText(x.Tag) {
			return "switching on error text"
		}
	}
	return ""
}
