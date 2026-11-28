package openfeature

import (
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/toggles"
)

// A small JsonLogic interpreter for the operators Compile writes, so that the
// tests can check the definitions flagd would read give the answers Launchway's
// own evaluator gives (the "fractional" operator hashes differently, and is
// checked separately).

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
		return equal(ev(0), ev(1))
	case "!=":
		return !equal(ev(0), ev(1))
	case "in":
		a, b := ev(0), ev(1)
		if l, ok := b.([]any); ok {
			for _, x := range l {
				if equal(a, x) {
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
	case "<", "<=", ">", ">=":
		a, ok1 := ev(0).(float64)
		b, ok2 := ev(1).(float64)
		if !ok1 || !ok2 {
			return false
		}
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
			fmt.Fprint(&b, ev(i))
		}
		return b.String()
	}
	panic("operator not supported by the test interpreter: " + op)
}

func equal(a, b any) bool {
	return toggles.Canonical(toggles.Normalize(a)) == toggles.Canonical(toggles.Normalize(b))
}
