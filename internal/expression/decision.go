package expression

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"cel.dev/cel-go/cel"
	celast "cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/functions"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
	"cel.dev/cel-go/interpreter"
)

// Decision is a compiled CEL expression whose answer is yes or no. It is
// compiled once and may be evaluated by any number of callers at once.
type Decision struct {
	text string
	env  *Env
	ce   *cel.Env
	ast  *cel.Ast
}

// String returns the expression as written.
func (d *Decision) String() string { return d.text }

// CompileDecision compiles CEL text in a context. The same text in the same
// context is compiled once and kept.
func CompileDecision(env *Env, text string) (*Decision, error) {
	key := cacheKey(CEL, env, text)
	if v, ok := programs.get(key); ok {
		return v.(*Decision), nil
	}
	if err := checkText(text); err != nil {
		return nil, err
	}
	ce, err := env.celEnvironment()
	if err != nil {
		return nil, err
	}
	ast, iss := ce.Compile(text)
	if iss.Err() != nil {
		return nil, fmt.Errorf("%s", iss.Err())
	}
	if err := literalPatterns(ast); err != nil {
		return nil, err
	}
	if t := ast.OutputType(); !t.IsAssignableType(cel.BoolType) && t != cel.DynType {
		return nil, fmt.Errorf("it gives %s, and a decision must give true or false", t)
	}
	d := &Decision{text: text, env: env, ce: ce, ast: ast}
	if _, err := d.program(newMeter(context.Background())); err != nil {
		return nil, err
	}
	programs.put(key, d)
	return d, nil
}

// Evaluate answers the decision for the given values. A name of the context
// that the values leave out is null. The answer must be true or false.
func (d *Decision) Evaluate(ctx context.Context, vars map[string]any) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, EvalTimeout)
	defer cancel()
	m := newMeter(ctx)
	defer m.finish()
	prg, err := d.program(m)
	if err != nil {
		return false, err
	}
	out, _, err := prg.ContextEval(ctx, d.env.activation(vars))
	if err != nil {
		return false, evalError(err)
	}
	b, ok := out.Value().(bool)
	if !ok {
		return false, fmt.Errorf("the filter %q gave %s, not true or false", d.text, describe(toNative(out)))
	}
	return b, nil
}

// program plans the checked expression for one evaluation. The helpers are bound to the evaluation's meter, which is
// why planning is done for each evaluation (parsing and checking, the costly part, are done once).
func (d *Decision) program(m *meter) (cel.Program, error) {
	var bound []*functions.Overload
	for _, h := range helpers {
		for n := h.min; n <= h.max; n++ {
			h := h
			bound = append(bound, &functions.Overload{Operator: fmt.Sprintf("%s_%d", h.name, n), Function: func(vals ...ref.Val) ref.Val {
				in := make([]any, len(vals))
				for i, v := range vals {
					in[i] = toNative(v)
				}
				out, err := m.call(h, in)
				if err != nil {
					return types.NewErr("%s: %v", h.name, err)
				}
				return types.DefaultTypeAdapter.NativeToValue(out)
			}})
		}
	}
	return d.ce.Program(d.ast, cel.Functions(bound...), cel.CostLimit(MaxCost), cel.CostTracking(helperCost{}), cel.InterruptCheckFrequency(64))
}

func evalError(err error) error {
	m := err.Error()
	switch {
	case errors.Is(err, context.DeadlineExceeded) || contains(m, "operation interrupted"):
		return fmt.Errorf("%w: it took longer than %v", ErrLimit, EvalTimeout)
	case contains(m, "memory budget exceeded"):
		return fmt.Errorf("%w: it made more values than it may", ErrLimit)
	case contains(m, "actual cost limit exceeded"):
		return fmt.Errorf("%w: more than %d steps", ErrLimit, MaxCost)
	}
	return err
}

type celEnv = cel.Env

func (e *Env) celEnvironment() (*cel.Env, error) {
	e.once.Do(func() {
		opts := []cel.EnvOption{
			cel.OptionalTypes(),
			cel.ParserRecursionLimit(MaxDepth),
			cel.ParserExpressionSizeLimit(MaxLength),
		}
		for _, n := range e.names {
			opts = append(opts, cel.Variable(n, cel.DynType))
		}
		for _, h := range helpers {
			opts = append(opts, celHelper(h))
		}
		e.cel, e.celEr = cel.NewEnv(opts...)
	})
	return e.cel, e.celEr
}

// celHelper declares a helper as a CEL function of every arity it takes; Decision.program binds it.
func celHelper(h helper) cel.EnvOption {
	var overloads []cel.FunctionOpt
	for n := h.min; n <= h.max; n++ {
		args := make([]*cel.Type, n)
		for i := range args {
			args[i] = cel.DynType
		}
		if h.name == "at" {
			args[1] = cel.DynType
		}
		overloads = append(overloads, cel.Overload(fmt.Sprintf("%s_%d", h.name, n), args, cel.DynType))
	}
	return cel.Function(h.name, overloads...)
}

// toNative turns what CEL holds into the plain values the helpers read.
func toNative(v ref.Val) any {
	if v == nil || v == types.NullValue {
		return nil
	}
	switch x := v.Value().(type) {
	case string, bool, float64, []any, map[string]any:
		return x
	case int64:
		return float64(x)
	case uint64:
		return float64(x)
	}
	switch x := v.(type) {
	case traits.Lister:
		var out []any
		for it := x.Iterator(); it.HasNext() == types.True; {
			out = append(out, toNative(it.Next()))
		}
		if out == nil {
			out = []any{}
		}
		return out
	case traits.Mapper:
		out := map[string]any{}
		for it := x.Iterator(); it.HasNext() == types.True; {
			k := it.Next()
			out[Stringify(toNative(k))] = toNative(x.Get(k))
		}
		return out
	}
	if n, err := v.ConvertToNative(reflect.TypeOf((*any)(nil)).Elem()); err == nil {
		return n
	}
	return v.Value()
}

// helperCost makes the helpers cost more for longer text, so that the cost
// limit also bounds work done inside them.
type helperCost struct{}

func (helperCost) CallCost(function, _ string, args []ref.Val, _ ref.Val) *uint64 {
	for _, h := range helpers {
		if h.name != function {
			continue
		}
		c := uint64(1)
		for _, a := range args {
			if s, ok := a.Value().(string); ok {
				c += uint64(len(s)) / 32
			}
			if l, ok := a.Value().([]any); ok && h.name != "at" && h.name != "len" {
				c += uint64(len(l))
			}
		}
		return &c
	}
	return nil
}

var _ interpreter.ActualCostEstimator = helperCost{}

// MaxPattern is the longest regular expression an expression may carry.
const MaxPattern = 1024

// literalPatterns refuses a matches whose pattern is not written in the expression: a pattern that comes from the
// body could be as large and as costly as a sender likes.
func literalPatterns(a *cel.Ast) error {
	var bad error
	celast.PreOrderVisit(a.NativeRep().Expr(), celast.NewExprVisitor(func(e celast.Expr) {
		if bad != nil || e.Kind() != celast.CallKind || e.AsCall().FunctionName() != "matches" {
			return
		}
		c := e.AsCall()
		args := c.Args()
		if c.IsMemberFunction() {
			args = args[:1]
		} else if len(args) == 2 {
			args = args[1:]
		}
		for _, p := range args {
			lit := p.Kind() == celast.LiteralKind
			if !lit {
				bad = errors.New("matches takes a pattern written in the expression, not one taken from the body")
			} else if s, ok := p.AsLiteral().Value().(string); !ok || len(s) > MaxPattern {
				bad = fmt.Errorf("a pattern of matches is text of at most %d bytes", MaxPattern)
			}
		}
	}))
	return bad
}
