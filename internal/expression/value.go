package expression

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/expr-lang/expr"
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
	opts := []expr.Option{expr.Env(env.exprEnv()), expr.AsAny(), expr.MaxNodes(MaxProgramNodes)}
	for _, h := range helpers {
		opts = append(opts, expr.Function(h.name, exprHelper(h)))
	}
	prg, err := expr.Compile(text, opts...)
	if err != nil {
		return nil, errors.New(strings.ReplaceAll(err.Error(), "\n", " "))
	}
	v := &Value{text: text, env: env, prg: prg}
	programs.put(key, v)
	return v, nil
}

// exprEnv is the context as expr wants to see it: every name, of any type.
func (e *Env) exprEnv() map[string]any {
	m := make(map[string]any, len(e.names))
	for _, n := range e.names {
		switch {
		case e.plain[n]:
			m[n] = ""
		default:
			m[n] = map[string]any{}
		}
	}
	return m
}

func exprHelper(h helper) func(...any) (any, error) {
	return func(args ...any) (any, error) {
		if len(args) < h.min || len(args) > h.max {
			return nil, fmt.Errorf("%s takes %d values, and got %d", h.name, h.min, len(args))
		}
		return h.fn(args)
	}
}

// Evaluate works out the value for the given values. A name of the context
// that the values leave out is null.
func (v *Value) Evaluate(ctx context.Context, vars map[string]any) (any, error) {
	ctx, cancel := context.WithTimeout(ctx, EvalTimeout)
	defer cancel()
	type result struct {
		v   any
		err error
	}
	done := make(chan result, 1)
	env := v.env.activation(vars)
	go func() {
		defer func() {
			if r := recover(); r != nil {
				done <- result{nil, fmt.Errorf("the expression failed: %v", r)}
			}
		}()
		m := &vm.VM{MemoryBudget: memoryBudget}
		out, err := m.Run(v.prg, env)
		done <- result{out, err}
	}()
	select {
	case r := <-done:
		if r.err != nil {
			return nil, evalError(r.err)
		}
		return r.v, nil
	case <-ctx.Done():
		return nil, fmt.Errorf("%w: it took longer than %v", ErrLimit, EvalTimeout)
	}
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
