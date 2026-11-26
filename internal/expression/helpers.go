package expression

import (
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"strconv"
	"strings"
)

// The helper functions are written once, in Go, and offered under the same
// names in both languages, so that an expression reads the same in either:
//
//	at(v, "a.0.b")         the value at a path, or null where the path ends; at(v, ["a.b", 0]) when a name has a dot
//	eq(a, b)  lt  le  gt  ge   comparison as events have always compared: numbers as numbers
//	                        (also numbers written as text), anything else as text, null is only null
//	yesno(x)                x, which must be true or false (for expr, whose && and || pass any value through)
//	oneOf(x, list)          x is one of the list
//	includes(a, b)          text contains text, or a list holds a value
//	begins(a, b) ends(a, b) text starts or ends with text
//	glob(a, "release/*")    the same patterns as branches
//	lower upper trim len text default(x, y) join(list, ",")
//
// The helpers are pure: none reads or writes anything outside its arguments.

type helper struct {
	name     string
	min, max int
	fn       func([]any) (any, error)
	// weigh says which of the arguments the helper looks at in full, for the meter; nil means all of them.
	weigh func([]any) []any
	// makesText is true for a helper whose answer is new text, which may be no longer than MaxText.
	makesText bool
}

var helpers []helper

func init() {
	one := func(name string, f func(any) (any, error)) helper {
		return helper{name: name, min: 1, max: 1, fn: func(a []any) (any, error) { return f(a[0]) }}
	}
	two := func(name string, f func(a, b any) (any, error)) helper {
		return helper{name: name, min: 2, max: 2, fn: func(a []any) (any, error) { return f(a[0], a[1]) }}
	}
	cmp := func(name, op string) helper {
		return two(name, func(a, b any) (any, error) { return order(op, a, b), nil })
	}
	helpers = []helper{
		withWeigh(two("at", pathAt), func(a []any) []any { return a[1:] }),
		two("eq", func(a, b any) (any, error) { return equal(a, b), nil }),
		cmp("lt", "<"), cmp("le", "<="), cmp("gt", ">"), cmp("ge", ">="),
		withWeigh(one("yesno", func(v any) (any, error) {
			if b, ok := v.(bool); ok {
				return b, nil
			}
			return nil, fmt.Errorf("this needs true or false, and got %s", describe(v))
		}), none),
		two("oneOf", oneOf),
		two("includes", includes),
		two("begins", func(a, b any) (any, error) {
			return a != nil && b != nil && strings.HasPrefix(Stringify(a), Stringify(b)), nil
		}),
		two("ends", func(a, b any) (any, error) {
			return a != nil && b != nil && strings.HasSuffix(Stringify(a), Stringify(b)), nil
		}),
		two("glob", globMatch),
		text(one("lower", func(v any) (any, error) { return strings.ToLower(Stringify(v)), nil })),
		text(one("upper", func(v any) (any, error) { return strings.ToUpper(Stringify(v)), nil })),
		text(one("trim", func(v any) (any, error) { return strings.TrimSpace(Stringify(v)), nil })),
		text(one("text", func(v any) (any, error) { return Stringify(v), nil })),
		withWeigh(one("len", length), func(a []any) []any {
			if _, ok := a[0].(string); ok {
				return a
			}
			return nil
		}),
		withWeigh(two("default", func(a, b any) (any, error) {
			if a == nil || a == "" {
				return b, nil
			}
			return a, nil
		}), none),
		text(two("join", joinText)),
	}
}

func none([]any) []any { return nil }

func withWeigh(h helper, w func([]any) []any) helper { h.weigh = w; return h }

func text(h helper) helper { h.makesText = true; return h }

func pathAt(v, p any) (any, error) {
	steps, ok := p.([]any)
	if s, isText := p.(string); isText {
		// The dotted form: "pull_request.head.ref", "commits.0.id".
		for _, part := range strings.Split(s, ".") {
			steps = append(steps, part)
		}
		ok = true
	}
	if !ok {
		return nil, errors.New("at takes a value and a path: text such as \"a.b.0\" or a list of field names and positions")
	}
	if len(steps) > 24 {
		return nil, errors.New("a path of more than 24 fields")
	}
	cur := v
	for _, s := range steps {
		switch c := cur.(type) {
		case map[string]any:
			name, ok := s.(string)
			if !ok {
				name = Stringify(s)
			}
			cur = c[name]
		case []any:
			i := -1
			switch x := s.(type) {
			case float64:
				i = int(x)
			case int:
				i = x
			case int64:
				i = int(x)
			case string:
				n, err := strconv.Atoi(x)
				if err != nil {
					return nil, nil
				}
				i = n
			}
			if i < 0 || i >= len(c) {
				return nil, nil
			}
			cur = c[i]
		default:
			return nil, nil // a field of something that is not there is not there
		}
	}
	return cur, nil
}

func oneOf(l, r any) (any, error) {
	items, ok := r.([]any)
	if !ok {
		return nil, fmt.Errorf("oneOf needs a list as its second value, and got %s", describe(r))
	}
	for _, it := range items {
		if equal(l, it) {
			return true, nil
		}
	}
	return false, nil
}

func includes(l, r any) (any, error) {
	if items, ok := l.([]any); ok {
		for _, it := range items {
			if equal(it, r) {
				return true, nil
			}
		}
		return false, nil
	}
	return l != nil && r != nil && strings.Contains(Stringify(l), Stringify(r)), nil
}

func globMatch(l, r any) (any, error) {
	if l == nil || r == nil {
		return false, nil
	}
	ok, err := path.Match(Stringify(r), Stringify(l))
	if err != nil {
		return nil, fmt.Errorf("%q is not a pattern: %v", Stringify(r), err)
	}
	return ok, nil
}

func length(v any) (any, error) {
	switch x := v.(type) {
	case nil:
		return float64(0), nil
	case []any:
		return float64(len(x)), nil
	case map[string]any:
		return float64(len(x)), nil
	}
	return float64(len([]rune(Stringify(v)))), nil
}

func joinText(l, sep any) (any, error) {
	items, ok := l.([]any)
	if !ok {
		return Stringify(l), nil
	}
	parts := make([]string, len(items))
	total := 0
	for i, it := range items {
		parts[i] = Stringify(it)
		if total += len(parts[i]); total > MaxText {
			return nil, errors.New("the joined text is too long")
		}
	}
	s := strings.Join(parts, Stringify(sep))
	if len(s) > MaxText {
		return nil, errors.New("the joined text is too long")
	}
	return s, nil
}

// Stringify is how a value becomes the text of an input or a key: null is
// empty, lists and objects are JSON.
func Stringify(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case bool:
		return strconv.FormatBool(x)
	case float64:
		return formatNumber(x)
	case int:
		return strconv.Itoa(x)
	case int64:
		return strconv.FormatInt(x, 10)
	case uint64:
		return strconv.FormatUint(x, 10)
	case json.Number:
		return x.String()
	}
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	return string(b)
}

func formatNumber(f float64) string {
	if f == float64(int64(f)) && f < 1e15 && f > -1e15 {
		return strconv.FormatInt(int64(f), 10)
	}
	return strconv.FormatFloat(f, 'g', -1, 64)
}

func describe(v any) string {
	switch v.(type) {
	case nil:
		return "nothing (the value is missing)"
	case string:
		return "text"
	case float64, int, int64:
		return "a number"
	case []any:
		return "a list"
	case map[string]any:
		return "an object"
	}
	return fmt.Sprintf("%T", v)
}

// order compares two values: as numbers when both are, else as text; null is
// neither smaller nor larger than anything.
func order(op string, l, r any) bool {
	lf, lok := number(l)
	rf, rok := number(r)
	if lok && rok {
		c := 0
		if lf < rf {
			c = -1
		} else if lf > rf {
			c = 1
		}
		return cmpResult(op, c)
	}
	if l == nil || r == nil {
		return false
	}
	return cmpResult(op, strings.Compare(Stringify(l), Stringify(r)))
}

func cmpResult(op string, c int) bool {
	switch op {
	case "<":
		return c < 0
	case "<=":
		return c <= 0
	case ">":
		return c > 0
	}
	return c >= 0
}

func number(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case json.Number:
		f, err := x.Float64()
		return f, err == nil
	case string:
		f, err := strconv.ParseFloat(x, 64)
		return f, err == nil
	}
	return 0, false
}

// numeric reports a value that is a number (not text that reads as one).
func numeric(v any) (float64, bool) {
	switch x := v.(type) {
	case float64:
		return x, true
	case int:
		return float64(x), true
	case int64:
		return float64(x), true
	case uint64:
		return float64(x), true
	}
	return 0, false
}

func equal(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if af, ok := numeric(a); ok {
		if bf, ok := number(b); ok {
			return af == bf
		}
	}
	if bf, ok := numeric(b); ok {
		if af, ok := number(a); ok {
			return af == bf
		}
	}
	as, aok := a.(string)
	bs, bok := b.(string)
	if aok && bok {
		return as == bs
	}
	if ab, ok := a.(bool); ok {
		if bb, ok := b.(bool); ok {
			return ab == bb
		}
		return false
	}
	return Stringify(a) == Stringify(b) && aok == bok
}
