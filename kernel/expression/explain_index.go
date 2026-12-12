package expression

import (
	"context"
	"errors"
	"fmt"

	"cel.dev/cel-go/cel"
	celast "cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
	"cel.dev/cel-go/parser"
)

// Reading x[k] where x is a value of no declared kind (it came from a payload) fails the same way whatever is wrong:
// x is not a list or a map, x is a list and k is not a whole number, or the position or key is not there. The library
// says which in words only, and nothing here reads its words. So when such a read has failed, the two sides of it are
// worked out again, once, and the message says what they were.

// explainIndex explains the failure of an index of a value of unknown kind, from the values the two sides had. It says nil
// when the failure is not one, or the sides cannot be worked out again.
func (c *checked) explainIndex(ctx context.Context, err error, values map[string]any) *EvalError {
	var failed *types.Err
	if !errors.As(err, &failed) {
		return nil
	}
	e := nodeIndex(c.ast)[failed.NodeID()]
	if e == nil || e.Kind() != celast.CallKind || e.AsCall().FunctionName() != operators.Index || len(e.AsCall().Args()) != 2 {
		return nil
	}
	call := e.AsCall()
	if t := c.ast.NativeRep().GetType(call.Args()[0].ID()); t != nil && t.Kind() != cel.DynKind {
		return nil
	}
	target, ok1 := c.valueOf(ctx, call.Args()[0], values)
	key, ok2 := c.valueOf(ctx, withoutKeyRead(call.Args()[1]), values)
	if !ok1 || !ok2 {
		return nil
	}
	return indexProblem(target, key)
}

// withoutKeyRead is the key of an index as the author wrote it.
func withoutKeyRead(key celast.Expr) celast.Expr {
	if key.Kind() == celast.CallKind && key.AsCall().FunctionName() == keyReadName && len(key.AsCall().Args()) == 1 {
		return key.AsCall().Args()[0]
	}
	return key
}

// valueOf works out one part of the expression again.
func (c *checked) valueOf(ctx context.Context, part celast.Expr, values map[string]any) (ref.Val, bool) {
	text, err := parser.Unparse(part, c.ast.NativeRep().SourceInfo())
	if err != nil {
		return nil, false
	}
	ast, issues := c.surface.env.Compile(text)
	if issues != nil && issues.Err() != nil {
		return nil, false
	}
	prg, err := c.surface.env.Program(ast, cel.CostLimit(c.surface.limits.RunCost), cel.InterruptCheckFrequency(1))
	if err != nil {
		return nil, false
	}
	out, _, err := prg.ContextEval(ctx, values)
	return out, err == nil && out != nil
}

// indexProblem says what is wrong with reading key from target.
func indexProblem(target, key ref.Val) *EvalError {
	const hint = "check what the value is with type(x), size(x) and has(x.key), or read it with x[?key].orValue(default)"
	switch t := target.(type) {
	case traits.Lister:
		position, isWhole := key.(types.Int)
		if !isWhole {
			return &EvalError{Message: fmt.Sprintf("this value is a list, and a list is read by a position that is a whole number, not %s", kindWords(key)), Hint: hint}
		}
		return &EvalError{Message: fmt.Sprintf("this value is a list of %v items, and it has no item at position %d", t.Size(), int64(position)), Hint: "check size(list) first, or use list[?n].orValue(default)"}
	case traits.Mapper:
		if text, isText := key.(types.String); isText {
			return &EvalError{Message: fmt.Sprintf("this value is a map, and the key %q is not in it", shown(string(text))), Hint: "test for it first with has(x.key), or read it with x[?key].orValue(default)"}
		}
		return &EvalError{Message: fmt.Sprintf("this value is a map, and its keys are text, not %s", kindWords(key)), Hint: hint}
	}
	return &EvalError{Message: fmt.Sprintf("this value is %s, and only a list or a map can be read with [ ]", kindWords(target)), Hint: hint}
}
