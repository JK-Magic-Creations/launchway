package expression

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sort"
	"time"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
)

// ErrLimit is wrapped by every error that says a limit was reached (cost, size of the answer, time).
var ErrLimit = errors.New("an expression limit was reached")

// EvalError is a failure while an expression ran. Message says what happened in plain words and Hint
// what the author can do about it; either may be empty.
type EvalError struct {
	Message string
	Hint    string
	cause   error
}

// Error gives the message and the hint on one line.
func (e *EvalError) Error() string {
	if e.Hint == "" {
		return e.Message
	}
	return e.Message + " (" + e.Hint + ")"
}

// Unwrap exposes the cause, such as ErrLimit or a context error, to errors.Is.
func (e *EvalError) Unwrap() error { return e.cause }

// Eval runs the expression with the values given. A value must be given for every name the expression
// uses, and for no name that the surface does not declare. The context's cancellation and deadline
// are honoured, and the surface's time limit applies when the context has no earlier deadline.
func (c Checked) Eval(ctx context.Context, values map[string]any) (Value, error) {
	v, _, err := c.EvalMeasured(ctx, values)
	return v, err
}

// Usage is what one evaluation used: the bytes of data its calls made (the number the memory limit is held to) and
// the steps it took.
type Usage struct {
	// MemoryBytes is the bytes of text, bytes, lists and maps that the calls of the evaluation made in all.
	MemoryBytes uint64
	// Steps is the cost the evaluation was charged, in the steps the run-cost limit counts.
	Steps uint64
}

// EvalMeasured is Eval that also says what the evaluation used, including when it failed. A server that runs many
// evaluations at once can admit them by Limits.MemoryBytes, the most any one of them may make (see Surface.MemoryCeiling).
func (c Checked) EvalMeasured(ctx context.Context, values map[string]any) (Value, Usage, error) {
	if c.c == nil {
		return Value{}, Usage{}, &EvalError{Message: "this expression was never checked", Hint: "make it with Check"}
	}
	s := c.c.surface
	if err := s.beforeRun(ctx, values); err != nil {
		return Value{}, Usage{}, err
	}
	m := newMeter(s.limits)
	native, spent, err := c.c.run(ctx, withMeter(s.forEval(values), m), s.limits.RunCost)
	use := Usage{MemoryBytes: m.used(), Steps: spent}
	if err != nil {
		return Value{}, use, err
	}
	return Value{native}, use, nil
}

// run evaluates the expression on values that were already checked, with at most budget steps left to spend,
// and says how many it spent. A budget below the worst case the expression was found to need gets a program of
// its own with that limit.
func (c *checked) run(ctx context.Context, values map[string]any, budget uint64) (any, uint64, error) {
	s := c.surface
	runCtx, cancel := context.WithTimeout(ctx, s.limits.Timeout)
	defer cancel()
	if runCtx.Err() != nil {
		return nil, 0, c.runtimeError(runCtx, runCtx.Err())
	}
	prg := c.program
	if budget < c.estimate && budget < s.limits.RunCost {
		var err error
		if prg, err = s.program(c.lang, c.ast, budget); err != nil {
			return nil, 0, &EvalError{Message: "the expression cannot be prepared", Hint: "this is a fault in the language and not in the expression: report it with the expression", cause: err}
		}
	}
	out, details, err := prg.ContextEval(runCtx, values)
	if err == nil {
		if m, ok := values[meterName].(*meter); ok {
			err = m.exceeded()
		}
	}
	var spent uint64
	if details != nil && details.ActualCost() != nil {
		spent = *details.ActualCost()
	}
	if err != nil {
		if runCtx.Err() == nil {
			if explained := c.explainIndex(runCtx, err, values); explained != nil {
				return nil, spent, explained
			}
		}
		return nil, spent, c.runtimeError(runCtx, err)
	}
	remaining := s.limits.ResultBytes
	native, err := toNative(out, &remaining, 0)
	if err != nil {
		return nil, spent, err
	}
	if verr := c.want.verify(native); verr != nil {
		return nil, spent, verr
	}
	return native, spent, nil
}

// beforeRun refuses a run that should not start: a value the surface does not declare, or a context already done.
func (s *Surface) beforeRun(ctx context.Context, values map[string]any) error {
	for _, name := range sortedKeys(values) {
		if !s.declares(name) {
			return &EvalError{Message: fmt.Sprintf("a value called %q was given, but this place has none", name), Hint: "the values here are: " + joinNames(s.valueNames())}
		}
	}
	if err := ctx.Err(); err != nil {
		return &EvalError{Message: "stopped before it started: " + contextWords(err), cause: err}
	}
	return s.validateValues(ctx, values)
}

func (s *Surface) declares(name string) bool {
	for _, v := range s.vars {
		if v.Name == name {
			return true
		}
	}
	return false
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// contextWords says in words why a context ended: its time was up, it was cancelled, or another reason.
func contextWords(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "its time was up"
	case errors.Is(err, context.Canceled):
		return "it was cancelled"
	}
	return "its context ended"
}

// runtimeError says in words why an evaluation failed.
func (c *checked) runtimeError(ctx context.Context, err error) error {
	s := c.surface
	if ctxErr := ctx.Err(); ctxErr != nil {
		msg := "stopped: " + contextWords(ctxErr)
		if errors.Is(ctxErr, context.DeadlineExceeded) {
			msg = fmt.Sprintf("it took too long (the limit is %v)", s.limits.Timeout)
			return &EvalError{Message: msg, Hint: "avoid loops over large lists", cause: errors.Join(ErrLimit, ctxErr)}
		}
		return &EvalError{Message: msg, cause: ctxErr}
	}
	return c.runtimeProblem(err)
}

// toNative turns a CEL value into plain Go values: bool, int64, uint64, float64, string, []byte,
// time.Time, time.Duration, []any, map[string]any and nil. The budget is how many bytes the answer may still hold.
func toNative(v ref.Val, budget *int, depth int) (any, error) {
	const maxDepth = 64
	if depth > maxDepth {
		return nil, &EvalError{Message: "the answer is nested too deeply", cause: ErrLimit}
	}
	spend := func(n int) error {
		*budget -= n
		if *budget < 0 {
			return &EvalError{Message: "the answer is bigger than the limit", Hint: "return less data", cause: ErrLimit}
		}
		return nil
	}
	if err := spend(8); err != nil {
		return nil, err
	}
	switch x := v.(type) {
	case types.Null:
		return nil, nil
	case types.Bool, types.Int, types.Uint, types.Double, types.Timestamp, types.Duration:
		return x.Value(), nil
	case types.String:
		return string(x), spend(len(x))
	case types.Bytes:
		return []byte(x), spend(len(x))
	case *types.Optional:
		return nil, &EvalError{Message: "the answer is an optional value that was not opened", Hint: "end with .orValue(default) or .value()"}
	case traits.Lister:
		return listNative(x, budget, depth)
	case traits.Mapper:
		return mapNative(x, budget, depth)
	}
	return nil, &EvalError{Message: fmt.Sprintf("the answer is %s, which cannot be returned", v.Type().TypeName())}
}

func listNative(l traits.Lister, budget *int, depth int) (any, error) {
	n, ok := l.Size().(types.Int)
	if !ok {
		return nil, &EvalError{Message: "the size of a list cannot be found"}
	}
	out := make([]any, 0, min(int(n), 1024))
	for i := types.Int(0); i < n; i++ {
		item, err := toNative(l.Get(i), budget, depth+1)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, nil
}

func mapNative(m traits.Mapper, budget *int, depth int) (any, error) {
	out := map[string]any{}
	for it := m.Iterator(); it.HasNext() == types.True; {
		key := it.Next()
		name, ok := key.(types.String)
		if !ok {
			return nil, &EvalError{Message: "an answer that is a map must have text keys", Hint: "use string(key) for the keys"}
		}
		*budget -= len(name)
		item, err := toNative(m.Get(key), budget, depth+1)
		if err != nil {
			return nil, err
		}
		out[string(name)] = item
	}
	if *budget < 0 {
		return nil, &EvalError{Message: "the answer is bigger than the limit", Hint: "return less data", cause: ErrLimit}
	}
	return out, nil
}

// verify checks the answer against the result the surface requires, for answers whose type was only known now.
func (r Result) verify(native any) error {
	ok := true
	switch r {
	case ResultBool:
		_, ok = native.(bool)
	case ResultString:
		_, ok = native.(string)
	case ResultStringList:
		ok = isStringList(native)
	case ResultMap:
		_, ok = native.(map[string]any)
	case ResultNumber:
		ok = isNumber(native)
	case ResultScalar:
		_, isText := native.(string)
		_, isBool := native.(bool)
		ok = isText || isBool || isNumber(native)
	case ResultAny:
	}
	if ok {
		return nil
	}
	return &EvalError{Message: fmt.Sprintf("the answer is %s, but %s is needed here", kindOf(native), r), Hint: r.hint()}
}

func isStringList(v any) bool {
	list, ok := v.([]any)
	if !ok {
		return false
	}
	for _, item := range list {
		if _, isText := item.(string); !isText {
			return false
		}
	}
	return true
}

func isNumber(v any) bool {
	switch v.(type) {
	case int64, uint64, float64:
		return true
	}
	return false
}

func kindOf(v any) string {
	switch v.(type) {
	case nil:
		return "nothing"
	case bool:
		return "true or false"
	case string:
		return "text"
	case int64, uint64, float64:
		return "a number"
	case []any:
		return "a list"
	case map[string]any:
		return "a map"
	case []byte:
		return "bytes"
	case time.Time:
		return "a time"
	case time.Duration:
		return "a duration"
	}
	return fmt.Sprintf("%T", v)
}

// hint says what to do about an answer of the wrong kind, where there is something cheap to say.
func (r Result) hint() string {
	if r == ResultBool {
		return mistakeNamed("answer-not-true-false").suggestion
	}
	if r == ResultScalar {
		return "write a list or map out explicitly, for example json.encode(x) or x.join(', ')"
	}
	return ""
}

// withMeter gives the values together with the meter of the run, in a map of its own so that the caller's is not changed.
func withMeter(values map[string]any, m *meter) map[string]any {
	out := make(map[string]any, len(values)+1)
	for k, v := range values {
		out[k] = wrapped(v)
	}
	out[meterName] = m
	return out
}

// wrapped turns a value the caller handed in (already checked against its declaration) into the library's own values
// all at once. The library would otherwise convert each item of a list or map every time it is read, which makes
// comparing big values several times slower than the work counted for them.
func wrapped(x any) ref.Val {
	if v, ok := x.(ref.Val); ok {
		return v
	}
	rv := reflect.ValueOf(x)
	switch rv.Kind() {
	case reflect.Slice:
		if _, isBytes := x.([]byte); isBytes {
			break
		}
		items := make([]ref.Val, rv.Len())
		for i := range items {
			items[i] = wrapped(rv.Index(i).Interface())
		}
		return types.NewRefValList(types.DefaultTypeAdapter, items)
	case reflect.Map:
		entries := make(map[ref.Val]ref.Val, rv.Len())
		for it := rv.MapRange(); it.Next(); {
			entries[wrapped(it.Key().Interface())] = wrapped(it.Value().Interface())
		}
		return types.NewRefValMap(types.DefaultTypeAdapter, entries)
	}
	return types.DefaultTypeAdapter.NativeToValue(x)
}
