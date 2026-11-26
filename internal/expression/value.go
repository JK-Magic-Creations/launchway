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
	"reduce", "groupBy", "sortBy", "first", "last", "take", "get", "reverse", "sort",
	"type", "abs", "ceil", "floor", "round", "int", "float", "string", "trimPrefix", "trimSuffix", "split",
	"indexOf", "lastIndexOf", "hasPrefix", "hasSuffix", "max", "min", "mean", "median",
}

// reservedName finds the evaluation's own name and the environment of the program, through which an expression could
// reach the context ($env["c"+"tx"]) and read or stop the meter.
var reservedName = regexp.MustCompile(`\bctx\b|\$env`)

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
		return nil, errors.New("the names ctx and $env belong to the evaluation and may not be used")
	}
	// Optimisation is off because expr's optimiser folds "x || true" to true, which would hide a failure of x.
	nest := &rewriter{}
	opts := []expr.Option{expr.Env(env.exprEnv()), expr.AsAny(), expr.MaxNodes(MaxProgramNodes), expr.DisableAllBuiltins(),
		expr.WithContext("ctx"), expr.Patch(nest), expr.Optimize(false)}
	for _, b := range exprBuiltins {
		opts = append(opts, expr.EnableBuiltin(b))
	}
	for _, h := range helpers {
		opts = append(opts, expr.Function(h.name, exprHelper(h), helperTypes(h)...))
	}
	opts = append(opts, expr.Function(passName, meterPass(true), meterType()), expr.Function(tickName, meterPass(false), meterType()))
	prg, err := expr.Compile(text, opts...)
	if err != nil {
		return nil, errors.New(strings.ReplaceAll(err.Error(), "\n", " "))
	}
	if nest.pattern {
		return nil, fmt.Errorf("matches takes a pattern written in the expression, of at most %d bytes, and not one taken from the body", MaxPattern)
	}
	if nest.found {
		return nil, errors.New("a loop (all, map, filter, count...) inside another loop is not allowed: it would work on every pair of items")
	}
	v := &Value{text: text, env: env, prg: prg}
	programs.put(key, v)
	return v, nil
}

// rewriter does two things to the program of an expression after expr has read it.
//
// It refuses a loop inside a loop: expr runs a loop without looking at the clock, so two nested loops over a large
// body would run for a long time, where one loop does work in proportion to the body, which is limited.
//
// It meters what expr does by itself. A helper charges the meter for what it is given, but expr's own operators
// (matches, in, ==, +...) and builtins (uniq, sort, split...) do not, so each of their operands is passed through
// __pass, which charges for its size and gives it back, and the body of every loop is passed through __tick, which
// looks at the clock and charges a unit for each turn. A loop is then stopped within one turn of the limit.
type rewriter struct{ found, pattern bool }

// meterNames are the functions the rewriter adds; an author has no use for them.
const (
	passName = "__pass"
	tickName = "__tick"
)

func (r *rewriter) Visit(node *ast.Node) {
	switch x := (*node).(type) {
	case *ast.BinaryNode:
		if x.Operator == "matches" {
			if s, ok := x.Right.(*ast.StringNode); !ok || len(s.Value) > MaxPattern {
				r.pattern = true
			}
		}
		switch x.Operator {
		case "&&", "||", "??":
		default:
			x.Left, x.Right = wrap(passName, x.Left), wrap(passName, x.Right)
		}
	case *ast.BuiltinNode:
		for i, a := range x.Arguments {
			if p, ok := a.(*ast.PredicateNode); ok {
				if hasLoop(p.Node) {
					r.found = true
				}
				p.Node = wrap(tickName, p.Node)
				continue
			}
			x.Arguments[i] = wrap(passName, a)
		}
	case *ast.CallNode:
		if id, ok := x.Callee.(*ast.IdentifierNode); ok && !isOwnFunction(id.Value) {
			for i, a := range x.Arguments {
				x.Arguments[i] = wrap(passName, a)
			}
		}
	}
}

func isOwnFunction(name string) bool {
	if name == passName || name == tickName {
		return true
	}
	for _, h := range helpers {
		if h.name == name {
			return true // a helper charges the meter itself
		}
	}
	return false
}

// wrap passes a node through a metering function, unless it is a constant, the context or already passed.
func wrap(fn string, n ast.Node) ast.Node {
	switch x := n.(type) {
	case *ast.StringNode, *ast.IntegerNode, *ast.FloatNode, *ast.BoolNode, *ast.NilNode, *ast.ConstantNode:
		return n
	case *ast.IdentifierNode:
		if x.Value == "ctx" {
			return n
		}
	case *ast.CallNode:
		if id, ok := x.Callee.(*ast.IdentifierNode); ok && (id.Value == passName || id.Value == tickName) {
			return n
		}
	}
	return &ast.CallNode{Callee: &ast.IdentifierNode{Value: fn}, Arguments: []ast.Node{&ast.IdentifierNode{Value: "ctx"}, n}}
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

func meterType() any {
	ctxType := reflect.TypeOf((*context.Context)(nil)).Elem()
	anyType := reflect.TypeOf((*any)(nil)).Elem()
	errType := reflect.TypeOf((*error)(nil)).Elem()
	return reflect.Zero(reflect.FuncOf([]reflect.Type{ctxType, anyType}, []reflect.Type{anyType, errType}, false)).Interface()
}

// meterPass is __pass (charge for the size of the value) or __tick (the same, for what a turn of a loop gives, and
// look at the clock).
func meterPass(_ bool) func(...any) (any, error) {
	return func(args ...any) (any, error) {
		ctx, ok := args[0].(context.Context)
		if !ok || len(args) != 2 {
			return nil, errors.New("the evaluation's own functions are not for expressions")
		}
		m := meterOf(ctx)
		// A turn of a loop is charged for what it gives: a loop that makes a large value for every item stops early.
		return args[1], m.charge(args[1])
	}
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
	m := newMeter(ctx)
	defer m.finish()
	env := v.env.activation(vars)
	env["ctx"] = context.WithValue(ctx, meterKey{}, m)
	defer func() {
		if r := recover(); r != nil {
			out, err = nil, fmt.Errorf("the expression failed: %v", r)
		}
	}()
	machine := &vm.VM{MemoryBudget: memoryBudget}
	out, err = machine.Run(v.prg, env)
	if err != nil {
		return nil, evalError(err)
	}
	if ctx.Err() != nil {
		return nil, fmt.Errorf("%w: it took longer than %v", ErrLimit, EvalTimeout)
	}
	// The answer is looked at before anything turns it into text: a list of references to one large value would be
	// small now and gigabytes as JSON.
	if _, ok := sizeUpTo(out, MaxResult); !ok {
		return nil, fmt.Errorf("%w: the answer is larger than %d bytes", ErrLimit, MaxResult)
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
