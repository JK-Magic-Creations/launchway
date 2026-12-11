package archtest

import (
	"go/ast"
	"go/types"
	"slices"
)

// formatters print their arguments into text. Handing them an error makes text of it.
var formatters = []string{"fmt.Sprint", "fmt.Sprintf", "fmt.Sprintln", "fmt.Fprint", "fmt.Fprintf", "fmt.Fprintln",
	"fmt.Append", "fmt.Appendf", "fmt.Appendln"}

// recorders are the packages whose functions and methods record a message for a person: logging.
var recorders = []string{"log/slog", "log"}

// testRecorders are the methods of testing values that record a message.
var testRecorders = []string{"Log", "Logf", "Error", "Errorf", "Fatal", "Fatalf"}

// errorInterface is the type error.
func errorInterface() *types.Interface {
	iface, ok := types.Universe.Lookup("error").Type().Underlying().(*types.Interface)
	if !ok {
		return nil
	}
	return iface
}

func implementsError(t types.Type) bool {
	iface := errorInterface()
	return t != nil && iface != nil && types.Implements(t, iface)
}

// errorText reports whether the call is x.Error() on a value that is an error.
func errorText(s *source, call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok || sel.Sel.Name != "Error" || len(call.Args) != 0 {
		return false
	}
	obj, isFunc := s.info.Uses[sel.Sel].(*types.Func)
	return isFunc && obj.Signature().Results().Len() == 1 && implementsError(s.info.TypeOf(sel.X))
}

// checkErrText refuses the text of an error used as data. The text may be handed to a logger (or to a testing
// value's Error, Fatal, Log), be returned from the Error method of an error type, or be stored in a field of an
// error type. It is never compared, matched, joined, formatted or returned from anywhere else, and an error is
// never handed to a formatter such as fmt.Sprintf: wrap it with %w or log it with the structured logger.
func checkErrText(s *source, _ rule) []hit {
	var out []hit
	var stack []ast.Node
	ast.Inspect(s.file, func(n ast.Node) bool {
		if n == nil {
			stack = stack[:len(stack)-1]
			return true
		}
		stack = append(stack, n)
		call, ok := n.(*ast.CallExpr)
		if !ok {
			return true
		}
		if errorText(s, call) && !textAllowed(s, stack) {
			out = append(out, hit{call.Pos(), "the text of an error used as data"})
		}
		if slices.Contains(formatters, s.keyOf(calleeObject(s.info, call.Fun))) && slices.ContainsFunc(call.Args, func(a ast.Expr) bool { return implementsError(s.info.TypeOf(a)) }) {
			out = append(out, hit{call.Pos(), "an error handed to a formatter, which flattens it into text"})
		}
		return true
	})
	return out
}

// textAllowed judges where the call on top of the stack sits.
func textAllowed(s *source, stack []ast.Node) bool {
	call := stack[len(stack)-1]
	for i := len(stack) - 2; i >= 0; i-- {
		switch x := stack[i].(type) {
		case *ast.CallExpr:
			if i == len(stack)-2 && isRecorder(s, x) {
				return true
			}
		case *ast.KeyValueExpr:
			if i == len(stack)-2 && x.Value == call && fieldOfError(s, stack, i) {
				return true
			}
		case *ast.AssignStmt:
			if i == len(stack)-2 && assignsErrorField(s, x) {
				return true
			}
		case *ast.ReturnStmt:
			return inErrorMethod(s, stack[:i])
		case *ast.FuncLit, *ast.FuncDecl:
			return false
		}
	}
	return false
}

func isRecorder(s *source, call *ast.CallExpr) bool {
	obj := calleeObject(s.info, call.Fun)
	if obj == nil || obj.Pkg() == nil {
		return false
	}
	pkg := obj.Pkg().Path()
	return slices.Contains(recorders, pkg) || pkg == "testing" && slices.Contains(testRecorders, obj.Name())
}

// fieldOfError reports whether the key-value at stack[i] belongs to a composite literal of an error type.
func fieldOfError(s *source, stack []ast.Node, i int) bool {
	if i == 0 {
		return false
	}
	lit, ok := stack[i-1].(*ast.CompositeLit)
	return ok && implementsError(types.NewPointer(s.info.TypeOf(lit)))
}

// assignsErrorField reports whether the assignment is x.f = ... where x is an error.
func assignsErrorField(s *source, as *ast.AssignStmt) bool {
	for _, lhs := range as.Lhs {
		sel, ok := lhs.(*ast.SelectorExpr)
		if !ok || !implementsError(s.info.TypeOf(sel.X)) && !implementsError(types.NewPointer(s.info.TypeOf(sel.X))) {
			return false
		}
	}
	return len(as.Lhs) > 0
}

// inErrorMethod reports whether the innermost function around is the Error() string method of an error type.
func inErrorMethod(s *source, outer []ast.Node) bool {
	for i := len(outer) - 1; i >= 0; i-- {
		switch fn := outer[i].(type) {
		case *ast.FuncLit:
			return false
		case *ast.FuncDecl:
			if fn.Recv == nil || fn.Name.Name != "Error" || len(fn.Recv.List) == 0 {
				return false
			}
			return implementsError(s.info.TypeOf(fn.Recv.List[0].Type))
		}
	}
	return false
}
