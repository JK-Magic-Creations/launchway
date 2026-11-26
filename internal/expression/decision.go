package expression

import (
	"context"
	"errors"
	"fmt"
	"reflect"

	"cel.dev/cel-go/cel"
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
	prg  cel.Program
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
	if t := ast.OutputType(); !t.IsAssignableType(cel.BoolType) && t != cel.DynType {
		return nil, fmt.Errorf("it gives %s, and a decision must give true or false", t)
	}
	prg, err := ce.Program(ast, cel.CostLimit(MaxCost), cel.CostTracking(helperCost{}), cel.InterruptCheckFrequency(64))
	if err != nil {
		return nil, err
	}
	d := &Decision{text: text, env: env, prg: prg}
	programs.put(key, d)
	return d, nil
}

// Evaluate answers the decision for the given values. A name of the context
// that the values leave out is null. The answer must be true or false.
func (d *Decision) Evaluate(ctx context.Context, vars map[string]any) (bool, error) {
	ctx, cancel := context.WithTimeout(ctx, EvalTimeout)
	defer cancel()
	out, _, err := d.prg.ContextEval(ctx, d.env.activation(vars))
	if err != nil {
		return false, evalError(err)
	}
	b, ok := out.Value().(bool)
	if !ok {
		return false, fmt.Errorf("the filter %q gave %s, not true or false", d.text, describe(toNative(out)))
	}
	return b, nil
}

// ErrLimit marks an evaluation that did more work than it may or took too long.
var ErrLimit = errors.New("the expression did more work than it may")

func evalError(err error) error {
	m := err.Error()
	switch {
	case errors.Is(err, context.DeadlineExceeded) || contains(m, "operation interrupted"):
		return fmt.Errorf("%w: it took longer than %v", ErrLimit, EvalTimeout)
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

// celHelper offers a helper as a CEL function of every arity it takes.
func celHelper(h helper) cel.EnvOption {
	var overloads []cel.FunctionOpt
	for n := h.min; n <= h.max; n++ {
		args := make([]*cel.Type, n)
		for i := range args {
			args[i] = cel.DynType
		}
		if h.name == "at" {
			args[1] = cel.ListType(cel.DynType)
		}
		overloads = append(overloads, cel.Overload(fmt.Sprintf("%s_%d", h.name, n), args, cel.DynType,
			cel.FunctionBinding(func(vals ...ref.Val) ref.Val {
				in := make([]any, len(vals))
				for i, v := range vals {
					in[i] = toNative(v)
				}
				out, err := h.fn(in)
				if err != nil {
					return types.NewErr("%s: %v", h.name, err)
				}
				return types.DefaultTypeAdapter.NativeToValue(out)
			})))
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
