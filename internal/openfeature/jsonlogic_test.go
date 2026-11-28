package openfeature

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/toggles"
)

// A small JsonLogic interpreter for the operators Compile writes, with the
// coercions of real JsonLogic (as flagd evaluates it): == and the order
// operators convert types as JavaScript does, === does not, a unary plus makes
// a number and cat makes text. The tests use it to check that the definitions
// flagd would read give the answers Launchway's own evaluator gives, even for a
// context whose attribute has another type than the rule expects (the
// "fractional" operator hashes differently, and is checked separately).

func logic(expr any, data map[string]any) any {
	switch x := expr.(type) {
	case map[string]any:
		for op, args := range x {
			return apply(op, args, data)
		}
		return nil
	}
	return expr
}

func argList(a any) []any {
	if l, ok := a.([]any); ok {
		return l
	}
	return []any{a}
}

func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0
	}
	return true
}

func apply(op string, raw any, data map[string]any) any {
	args := argList(raw)
	ev := func(i int) any { return logic(args[i], data) }
	switch op {
	case "var":
		name, _ := args[0].(string)
		return data[name]
	case "if":
		for i := 0; i+1 < len(args); i += 2 {
			if truthy(ev(i)) {
				return ev(i + 1)
			}
		}
		return ev(len(args) - 1)
	case "and":
		for i := range args {
			if !truthy(ev(i)) {
				return false
			}
		}
		return true
	case "or":
		for i := range args {
			if truthy(ev(i)) {
				return true
			}
		}
		return false
	case "!":
		return !truthy(ev(0))
	case "==":
		return looseEqual(ev(0), ev(1))
	case "!=":
		return !looseEqual(ev(0), ev(1))
	case "in":
		a, b := ev(0), ev(1)
		if l, ok := b.([]any); ok {
			for _, x := range l {
				if strictEqual(a, x) {
					return true
				}
			}
			return false
		}
		bs, ok1 := b.(string)
		as, ok2 := a.(string)
		return ok1 && ok2 && strings.Contains(bs, as)
	case "starts_with":
		a, ok1 := ev(0).(string)
		b, ok2 := ev(1).(string)
		return ok1 && ok2 && strings.HasPrefix(a, b)
	case "ends_with":
		a, ok1 := ev(0).(string)
		b, ok2 := ev(1).(string)
		return ok1 && ok2 && strings.HasSuffix(a, b)
	case "===":
		return strictEqual(ev(0), ev(1))
	case "!==":
		return !strictEqual(ev(0), ev(1))
	case "+":
		return toNumber(ev(0))
	case "<", "<=", ">", ">=":
		x, y := ev(0), ev(1)
		if xs, ok := x.(string); ok {
			if ys, ok := y.(string); ok {
				return map[string]bool{"<": xs < ys, "<=": xs <= ys, ">": xs > ys, ">=": xs >= ys}[op]
			}
		}
		a, b := toNumber(x), toNumber(y)
		return map[string]bool{"<": a < b, "<=": a <= b, ">": a > b, ">=": a >= b}[op]
	case "sem_ver":
		a, ok1 := ev(0).(string)
		b, ok2 := ev(2).(string)
		if !ok1 || !ok2 {
			return false
		}
		cmp, ok := toggles.CompareSemver(a, b)
		if !ok {
			return false
		}
		switch ev(1) {
		case "=":
			return cmp == 0
		case "<":
			return cmp < 0
		case "<=":
			return cmp <= 0
		case ">":
			return cmp > 0
		case ">=":
			return cmp >= 0
		}
	case "cat":
		var b strings.Builder
		for i := range args {
			if x := ev(i); x != nil {
				fmt.Fprint(&b, x)
			}
		}
		return b.String()
	}
	panic("operator not supported by the test interpreter: " + op)
}

// toNumber is JavaScript's conversion for arithmetic: a number stays, text is parsed, true is 1, null is 0, and
// anything else is not a number.
func toNumber(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case bool:
		if x {
			return 1
		}
		return 0
	case nil:
		return 0
	case string:
		t := strings.TrimSpace(x)
		if t == "" {
			return 0
		}
		f, err := strconv.ParseFloat(t, 64)
		if err != nil {
			return math.NaN()
		}
		return f
	}
	return math.NaN()
}

func strictEqual(a, b any) bool {
	switch x := a.(type) {
	case float64:
		y, ok := b.(float64)
		return ok && x == y
	case string:
		y, ok := b.(string)
		return ok && x == y
	case bool:
		y, ok := b.(bool)
		return ok && x == y
	case nil:
		return b == nil
	}
	return false
}

// looseEqual is JavaScript's ==: null equals only null, and otherwise unlike types are compared as numbers.
func looseEqual(a, b any) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if reflect.TypeOf(a) == reflect.TypeOf(b) {
		return strictEqual(a, b)
	}
	return toNumber(a) == toNumber(b)
}

func equal(a, b any) bool {
	return toggles.Canonical(toggles.Normalize(a)) == toggles.Canonical(toggles.Normalize(b))
}
