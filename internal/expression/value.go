package expression

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strings"

	"github.com/expr-lang/expr"
	"github.com/expr-lang/expr/ast"
	"github.com/expr-lang/expr/vm"
)

// Value is a compiled expr expression that makes a value. It is compiled once
// and may be evaluated by any number of callers at once.
type Value struct {
	text string
	env  *Env
	prg  *vm.Program
}

// String returns the expression as written.
func (v *Value) String() string { return v.text }

// exprBuiltins are the builtin functions of expr that expressions may use. Every other builtin is off: those
// that read the clock (now, date, duration, timezone) would make a dedupe key differ between two servers or two
// moments, and those that build large or foreign values (toJSON, fromJSON, toBase64, fromBase64, repeat, and the
// like) are not needed to turn an event into inputs.
var exprBuiltins = []string{
	"all", "none", "any", "one", "filter", "map", "find", "findIndex", "findLast", "findLastIndex", "count", "sum",
	"reduce", "groupBy", "sortBy", "first", "last", "take", "keys", "values", "get", "reverse", "uniq", "sort",
	"type", "abs", "ceil", "floor", "round", "int", "float", "string", "trimPrefix", "trimSuffix", "split",
	"indexOf", "lastIndexOf", "hasPrefix", "hasSuffix", "max", "min", "mean", "median",
}

var reservedName = regexp.MustCompile(`\bctx\b`)

// CompileValue compiles expr text in a context. The same text in the same
// context is compiled once and kept.
func CompileValue(env *Env, text string) (*Value, error) {
	key := cacheKey(Expr, env, text)
	if c, ok := programs.get(key); ok {
		return c.(*Value), nil
	}
	if err := checkText(text); err != nil {
		return nil, err
	}
	if reservedName.MatchString(text) {
		return nil, errors.New("the name ctx is the evaluation's own and may not be used")
	}
	// Optimisation is off because expr's optimiser folds "x || true" to true, which would hide a failure of x.
	nest := &nesting{}
	opts := []expr.Option{expr.Env(env.exprEnv()), expr.AsAny(), expr.MaxNodes(MaxProgramNodes), expr.DisableAllBuiltins(),
		expr.WithContext("ctx"), expr.Patch(nest), expr.Optimize(false)}
	for _, b := range exprBuiltins {
		opts = append(opts, expr.EnableBuiltin(b))
	}
	for _, h := range helpers {
		opts = append(opts, expr.Function(h.name, exprHelper(h), helperTypes(h)...))
	}
	prg, err := expr.Compile(text, opts...)
	if err != nil {
		return nil, errors.New(strings.ReplaceAll(err.Error(), "\n", " "))
	}
	if nest.found {
		return nil, errors.New("a loop (all, map, filter, count...) inside another loop is not allowed: it would work on every pair of items")
	}
	v := &Value{text: text, env: env, prg: prg}
	programs.put(key, v)
	return v, nil
}

// nesting finds a loop inside a loop. expr runs a loop over a list without looking at the clock, so two nested
// loops over a large body would run for a long time; one loop does work in proportion to the body, which is limited.
type nesting struct{ found bool }

func (n *nesting) Visit(node *ast.Node) {
	b, ok := (*node).(*ast.BuiltinNode)
	if !ok {
		return
	}
	for _, a := range b.Arguments {
		if p, ok := a.(*ast.PredicateNode); ok && hasLoop(p.Node) {
			n.found = true
		}
	}
}

func hasLoop(n ast.Node) bool {
	var f loopFinder
	ast.Walk(&n, &f)
	return f.found
}

type loopFinder struct{ found bool }

func (f *loopFinder) Visit(node *ast.Node) {
	if _, ok := (*node).(*ast.PredicateNode); ok {
		f.found = true
	}
}

// exprEnv is the context as expr wants to see it: every name, of any type, and the context of the evaluation.
func (e *Env) exprEnv() map[string]any {
	m := make(map[string]any, len(e.names)+1)
	for _, n := range e.names {
		switch {
		case e.plain[n]:
			m[n] = ""
		default:
			m[n] = map[string]any{}
		}
	}
	m["ctx"] = context.Background()
	return m
}

// helperTypes gives expr the type of a helper for each number of values it takes, which also tells expr to hand it
// the context of the evaluation first (and so its meter).
func helperTypes(h helper) []any {
	ctxType := reflect.TypeOf((*context.Context)(nil)).Elem()
	anyType := reflect.TypeOf((*any)(nil)).Elem()
	errType := reflect.TypeOf((*error)(nil)).Elem()
	var out []any
	for n := h.min; n <= h.max; n++ {
		in := []reflect.Type{ctxType}
		for i := 0; i < n; i++ {
			in = append(in, anyType)
		}
		out = append(out, reflect.Zero(reflect.FuncOf(in, []reflect.Type{anyType, errType}, false)).Interface())
	}
	return out
}

func exprHelper(h helper) func(...any) (any, error) {
	return func(args ...any) (any, error) {
		ctx, ok := args[0].(context.Context)
		if !ok || len(args)-1 < h.min || len(args)-1 > h.max {
			return nil, fmt.Errorf("%s takes %d values, and got %d", h.name, h.min, len(args)-1)
		}
		return meterOf(ctx).call(h, args[1:])
	}
}

// Evaluate works out the value for the given values. A name of the context
// that the values leave out is null.
func (v *Value) Evaluate(ctx context.Context, vars map[string]any) (out any, err error) {
	ctx, cancel := context.WithTimeout(ctx, EvalTimeout)
	defer cancel()
	release, err := acquire(ctx)
	if err != nil {
		return nil, err
	}
	defer release()
	env := v.env.activation(vars)
	env["ctx"] = context.WithValue(ctx, meterKey{}, newMeter(ctx))
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("the expression failed: %v", r)
		}
	}()
	m := &vm.VM{MemoryBudget: memoryBudget}
	out, err = m.Run(v.prg, env)
	if err != nil {
		return nil, evalError(err)
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%w: it took longer than %v", ErrLimit, EvalTimeout)
	}
	return out, nil
}

// Text works out the value and gives it as the text of an input or a key:
// null is empty, lists and objects are JSON.
func (v *Value) Text(ctx context.Context, vars map[string]any) (string, error) {
	out, err := v.Evaluate(ctx, vars)
	if err != nil {
		return "", err
	}
	return Stringify(out), nil
}

func contains(s, sub string) bool { return strings.Contains(s, sub) }
