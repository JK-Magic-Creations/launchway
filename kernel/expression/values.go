package expression

import (
	"context"
	"fmt"
	"reflect"
	"time"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/types"
)

// ValueError says that a value the caller handed to Eval does not match what the surface declared for
// it. It is a fault of the program that calls Eval, never of the author of the expression, and it is a
// different type from EvalError so that a caller can tell the two apart.
type ValueError struct {
	// Name is the declared value.
	Name string
	// Path says where inside the value the fault is, such as "[2].labels" ("" at the top).
	Path string
	// Message says what is wrong.
	Message string
	// cancelled is set when the check was stopped by its context, not by a fault in the value.
	cancelled error
}

// Error names the value and says what is wrong with it.
func (e *ValueError) Error() string {
	where := e.Name + e.Path
	return fmt.Sprintf("the program gave the value %s, which does not match its declaration: %s", where, e.Message)
}

// checkEvery is how many items of a value are looked at between two looks at the context: a value of several
// megabytes is a long walk, and a stopped caller should not wait for the end of it.
const checkEvery = 1024

// maxValueDepth is how deeply a caller's value may nest.
const maxValueDepth = 64

// entryBytes is what each entry of a list or map counts against ValueBytes, beyond its own content.
const entryBytes = 16

// valueCheck walks one caller value against its declared type.
type valueCheck struct {
	ctx     context.Context
	walked  int // how many items have been looked at, so that the context is asked now and then
	name    string
	maxSize uint64
	text    uint64 // the most bytes of any one text or bytes
	limit   int
	budget  int
}

func (v *valueCheck) fail(path, format string, args ...any) *ValueError {
	return &ValueError{Name: v.name, Path: path, Message: fmt.Sprintf(format, args...)}
}

// validateValues refuses a value that does not match the declaration of its name: its kind, the kinds of what
// it holds, its sizes at every depth, and nil (which only a value declared with OptionalOf may be).
func (s *Surface) validateValues(ctx context.Context, values map[string]any) error {
	for _, v := range s.vars {
		given, present := values[v.Name]
		if !present {
			continue
		}
		vc := &valueCheck{ctx: ctx, name: v.Name, maxSize: s.varEntries(v.Name), text: s.varText(v.Name), limit: s.limits.ValueBytes, budget: s.limits.ValueBytes}
		if err := vc.check(v.Type.t, given, "", 0); err != nil {
			if err.cancelled != nil {
				return &EvalError{Message: "stopped while the values were being checked: " + contextWords(err.cancelled), cause: err.cancelled}
			}
			return err
		}
	}
	return nil
}

func (v *valueCheck) check(t *cel.Type, x any, path string, depth int) *ValueError {
	if depth > maxValueDepth {
		return v.fail(path, "it nests more than %d levels deep", maxValueDepth)
	}
	if t.Kind() == cel.OpaqueKind && t.TypeName() == "optional_type" {
		if x == nil {
			return nil
		}
		return v.check(t.Parameters()[0], x, path, depth)
	}
	if x == nil {
		if t.Kind() == cel.DynKind && depth > 0 {
			return nil
		}
		return v.fail(path, "it is nil, and nothing was declared to allow that")
	}
	switch t.Kind() {
	case cel.DynKind:
		return v.checkAny(x, path, depth)
	case cel.ListKind:
		return v.checkList(t, x, path, depth)
	case cel.MapKind:
		return v.checkMap(t, x, path, depth)
	}
	return v.checkScalar(t, x, path)
}

// under says that the fault is inside the part of the value at prefix, whose own path was made relative to it.
func (e *ValueError) under(prefix string) *ValueError {
	e.Path = prefix + e.Path
	return e
}

func (v *valueCheck) spend(path string, n int) *ValueError {
	if v.walked++; v.walked%checkEvery == 0 {
		if err := v.ctx.Err(); err != nil {
			return &ValueError{Name: v.name, Path: path, Message: "the check was stopped", cancelled: err}
		}
	}
	v.budget -= n
	if v.budget < 0 {
		return v.fail(path, "the whole value is bigger than the %d bytes allowed", v.limit)
	}
	return nil
}

func (v *valueCheck) checkScalar(t *cel.Type, x any, path string) *ValueError {
	ok := false
	size := 0
	switch t.Kind() {
	case cel.BoolKind:
		_, ok = x.(bool)
	case cel.StringKind:
		var s string
		if s, ok = x.(string); ok {
			size = len(s)
		}
	case cel.BytesKind:
		var b []byte
		if b, ok = x.([]byte); ok {
			size = len(b)
		}
	case cel.IntKind:
		ok = isSignedInt(x)
	case cel.UintKind:
		ok = isUnsignedInt(x)
	case cel.DoubleKind:
		ok = isFloat(x)
	case cel.TimestampKind:
		_, ok = x.(time.Time)
	case cel.DurationKind:
		_, ok = x.(time.Duration)
	default:
		return v.fail(path, "a value of the kind %s cannot be given", t.String())
	}
	if !ok {
		return v.fail(path, "it should be %s, and is %s", kindOfType(t), goKind(x))
	}
	if err := v.checkLength(path, size); err != nil {
		return err
	}
	return v.spend(path, size+entryBytes)
}

// checkLength refuses a text or bytes longer than declared, or longer than any single text may be.
func (v *valueCheck) checkLength(path string, size int) *ValueError {
	if unsigned(size) > v.text {
		return v.fail(path, "it is %d bytes long, and the most declared for a text here is %d", size, v.text)
	}
	return nil
}

func isSignedInt(x any) bool {
	switch x.(type) {
	case int, int8, int16, int32, int64:
		return true
	}
	return false
}

func isUnsignedInt(x any) bool {
	switch x.(type) {
	case uint, uint8, uint16, uint32, uint64:
		return true
	}
	return false
}

func isFloat(x any) bool {
	switch x.(type) {
	case float32, float64:
		return true
	}
	return false
}

// goKind says what a Go value is, in the words of the language.
func goKind(x any) string {
	switch {
	case x == nil:
		return "nil"
	case isSignedInt(x), isUnsignedInt(x):
		return "a whole number"
	case isFloat(x):
		return "a decimal number"
	}
	switch x.(type) {
	case string:
		return "text"
	case bool:
		return "true or false"
	case []byte:
		return "bytes"
	case time.Time:
		return "a time"
	case time.Duration:
		return "a duration"
	}
	switch reflect.ValueOf(x).Kind() {
	case reflect.Slice, reflect.Array:
		return "a list"
	case reflect.Map:
		return "a map"
	}
	return fmt.Sprintf("%T", x)
}

func (v *valueCheck) checkList(t *cel.Type, x any, path string, depth int) *ValueError {
	if items, ok := x.([]any); ok {
		return v.eachItem(t.Parameters()[0], len(items), func(i int) any { return items[i] }, path, depth)
	}
	rv := reflect.ValueOf(x)
	if _, isBytes := x.([]byte); isBytes || rv.Kind() != reflect.Slice && rv.Kind() != reflect.Array {
		return v.fail(path, "it should be a list, and is %s", goKind(x))
	}
	return v.eachItem(t.Parameters()[0], rv.Len(), func(i int) any { return rv.Index(i).Interface() }, path, depth)
}

func (v *valueCheck) eachItem(elem *cel.Type, n int, at func(int) any, path string, depth int) *ValueError {
	if unsigned(n) > v.maxSize {
		return v.fail(path, "it has %d entries, and the most declared is %d", n, v.maxSize)
	}
	if err := v.spend(path, n*entryBytes); err != nil {
		return err
	}
	for i := 0; i < n; i++ {
		// The path of an item is made only when it is needed: for a list of thousands it is never needed.
		if err := v.check(elem, at(i), "", depth+1); err != nil {
			return err.under(fmt.Sprintf("%s[%d]", path, i))
		}
	}
	return nil
}

func (v *valueCheck) checkMap(t *cel.Type, x any, path string, depth int) *ValueError {
	params := t.Parameters()
	if m, ok := x.(map[string]any); ok {
		if params[0].Kind() != cel.StringKind && params[0].Kind() != cel.DynKind {
			return v.fail(path, "its keys should be %s, and are text", kindOfType(params[0]))
		}
		return v.eachEntry(len(m), path, func(visit func(key any, val any) *ValueError) *ValueError {
			for k, val := range m {
				if err := visit(k, val); err != nil {
					return err
				}
			}
			return nil
		}, params, depth)
	}
	rv := reflect.ValueOf(x)
	if rv.Kind() != reflect.Map {
		return v.fail(path, "it should be a map, and is %s", goKind(x))
	}
	return v.eachEntry(rv.Len(), path, func(visit func(key any, val any) *ValueError) *ValueError {
		for it := rv.MapRange(); it.Next(); {
			if err := visit(it.Key().Interface(), it.Value().Interface()); err != nil {
				return err
			}
		}
		return nil
	}, params, depth)
}

func (v *valueCheck) eachEntry(n int, path string, walk func(func(key, val any) *ValueError) *ValueError, params []*cel.Type, depth int) *ValueError {
	if unsigned(n) > v.maxSize {
		return v.fail(path, "it has %d entries, and the most declared is %d", n, v.maxSize)
	}
	if err := v.spend(path, n*entryBytes); err != nil {
		return err
	}
	return walk(func(key, val any) *ValueError {
		if err := v.check(params[0], key, "", depth+1); err != nil {
			return err.under(path + "{key}")
		}
		if err := v.check(params[1], val, "", depth+1); err != nil {
			return err.under(fmt.Sprintf("%s.%v", path, key))
		}
		return nil
	})
}

// checkAny reads a value whose shape was not declared: it may hold only what JSON can: text, numbers, true or
// false, nil, bytes, times, durations, and lists and maps of those.
func (v *valueCheck) checkAny(x any, path string, depth int) *ValueError {
	switch x.(type) {
	case string, bool, []byte, time.Time, time.Duration:
		return v.checkScalar(scalarTypeOf(x), x, path)
	}
	switch {
	case isSignedInt(x), isUnsignedInt(x), isFloat(x):
		return v.spend(path, entryBytes)
	}
	switch reflect.ValueOf(x).Kind() {
	case reflect.Slice, reflect.Array:
		return v.checkList(cel.ListType(cel.DynType), x, path, depth)
	case reflect.Map:
		return v.checkMap(cel.MapType(cel.StringType, cel.DynType), x, path, depth)
	}
	return v.fail(path, "a value of the kind %T cannot be given", x)
}

func scalarTypeOf(x any) *cel.Type {
	switch x.(type) {
	case string:
		return cel.StringType
	case bool:
		return cel.BoolType
	case []byte:
		return cel.BytesType
	case time.Time:
		return cel.TimestampType
	}
	return cel.DurationType
}

// forEval gives the values the way the library takes them: a value declared with OptionalOf is wrapped.
func (s *Surface) forEval(values map[string]any) map[string]any {
	if !s.hasOptional {
		return values
	}
	out := make(map[string]any, len(values))
	for k, x := range values {
		out[k] = x
	}
	for _, v := range s.vars {
		if v.Type.t.Kind() != cel.OpaqueKind || v.Type.t.TypeName() != "optional_type" {
			continue
		}
		if x, given := values[v.Name]; given {
			if x == nil {
				out[v.Name] = types.OptionalNone
			} else {
				out[v.Name] = types.OptionalOf(types.DefaultTypeAdapter.NativeToValue(x))
			}
		}
	}
	return out
}
