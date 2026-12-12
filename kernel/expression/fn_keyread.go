package expression

import (
	"cel.dev/cel-go/cel"
	celast "cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/types/ref"
)

// Looking a key up in a map reads all of the key to find it, and the library plans an index written x[k] or x[?k] as a
// path it follows itself, which no function of the environment is called for. So when a key is not written out, the
// parsed expression is changed before it is checked: the key becomes @keyread(k), which gives k back and costs a step for
// each thirty-two bytes of it, at the check and at the run.

const keyReadName = "@keyread"

func keyReadFamily(Limits) []cel.EnvOption {
	a := cel.TypeParamType("A")
	return function(keyReadName, overload("keyread_A", false, ts(a), a, func(args []ref.Val) (any, error) { return args[0], nil },
		price{cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Scale(cost.Arg(0), 1.0/sizeBytesPerStep)))}))
}

// withKeyReads wraps every key of an index that is not written out in @keyread. It changes the parsed expression it is given.
func withKeyReads(a *cel.Ast) {
	native := a.NativeRep()
	next := celast.MaxID(native)
	factory := celast.NewExprFactory()
	celast.PostOrderVisit(native.Expr(), celast.NewExprVisitor(func(e celast.Expr) {
		if e.Kind() != celast.CallKind {
			return
		}
		call := e.AsCall()
		if f := call.FunctionName(); (f != "_[_]" && f != "_[?_]") || len(call.Args()) != 2 {
			return
		}
		key := call.Args()[1]
		if key.Kind() == celast.LiteralKind {
			return
		}
		next++
		wrapped := factory.NewCall(next, keyReadName, key)
		next++
		e.SetKindCase(factory.NewCall(e.ID(), call.FunctionName(), call.Args()[0], wrapped))
	}))
}
