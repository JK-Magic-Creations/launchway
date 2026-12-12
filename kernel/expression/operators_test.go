package expression

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// TestAnOperatorOnTheWrongKindsSaysSo: a value of unknown kind (dyn, as json.parse and getPath give) reaches an
// operator at run time with a kind it does not take. Each operator, with each kind of mismatch, says which kinds it was
// given, and never claims an overflow or a division by zero that did not happen.
func TestAnOperatorOnTheWrongKindsSaysSo(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	operands := map[string]string{
		"a whole number": "dyn(1)", "text": "dyn('a')", "true or false": "dyn(true)", "a list": "dyn([1])", "a map": "dyn({'a': 1})",
		"a decimal number": "dyn(1.5)", "bytes": "dyn(b'a')",
	}
	for _, op := range []string{"+", "-", "*", "/", "%", "<", "<=", ">", ">="} {
		for leftKind, left := range operands {
			for rightKind, right := range operands {
				if comparableKinds(op, leftKind, rightKind) {
					continue
				}
				text := fmt.Sprintf("%s %s %s", left, op, right)
				err := evalError(t, s, text)
				want := fmt.Sprintf("%s cannot be used with %s and %s", op, leftKind, rightKind)
				var ee *EvalError
				if !errors.As(err, &ee) || !strings.HasPrefix(ee.Message, want) {
					t.Errorf("%s: err = %v, want a message starting %q", text, err, want)
				}
				if ee != nil && (strings.Contains(ee.Message, "too large") || strings.Contains(ee.Message, "division by zero")) {
					t.Errorf("%s: %q names a failure that did not happen", text, ee.Message)
				}
			}
		}
	}
	for text, want := range map[string]string{
		"-dyn('a')": "a minus sign needs a number, and got text", "-dyn([1])": "needs a number, and got a list", "-dyn(true)": "got true or false",
		"dyn(1) / dyn(0)": "division by zero", "dyn(1) % dyn(0)": "division by zero", "dyn(9223372036854775807) + dyn(1)": "too large for a number",
		"dyn(9223372036854775807) * dyn(2)": "too large for a number", "-dyn(-9223372036854775807 - 1)": "too large for a number",
		"dyn(-9223372036854775807 - 1) - dyn(1)": "too large for a number", "9223372036854775807 + 1": "too large for a number", "1 / 0": "division by zero",
		"dyn(1) / dyn(0u)": "cannot be used with a whole number and a whole number that is never negative",
	} {
		err := evalError(t, s, text)
		var ee *EvalError
		if !errors.As(err, &ee) || !strings.Contains(ee.Message, want) {
			t.Errorf("%s: err = %v, want %q", text, err, want)
		}
	}
	for _, text := range []string{"dyn(1.5) / dyn(0.0)", "dyn(1) + dyn(2) == 3", "dyn('a') + dyn('b') == 'ab'", "dyn([1]) + dyn([2]) == [1, 2]", "dyn(1) < dyn(2.5)", "dyn(-3) % dyn(2) == -1"} {
		c := mustCheck(t, s, text)
		if _, err := c.Eval(context.Background(), nil); err != nil {
			t.Errorf("%s: %v", text, err)
		}
	}
}

// comparableKinds says whether an operator takes two kinds.
func comparableKinds(op, left, right string) bool {
	number := func(k string) bool { return k == "a whole number" || k == "a decimal number" }
	switch op {
	case "<", "<=", ">", ">=":
		return number(left) && number(right) || left == right && left != "a list" && left != "a map"
	case "+":
		return left == right && left != "true or false" && left != "a map"
	case "-", "*", "/":
		return left == right && number(left)
	case "%":
		return left == right && left == "a whole number"
	}
	return false
}

// TestIndexingAValueOfUnknownKindDoesNotGuess: a list read with text, a map read with a number, and a missing position
// all give the same error in the library, so for a value whose kind is not known until it runs the two sides of the read
// are worked out again and the message says what they were (see explain_index_test.go), and for a value whose kind is
// known it says the cause.
func TestIndexingAValueOfUnknownKindDoesNotGuess(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	for _, text := range []string{"dyn([1])['a']", "dyn({'a': 1})[1]", "dyn({'a': 1})['b']", "dyn([1])[5]", "dyn(1)[0]"} {
		err := evalError(t, s, text)
		var ee *EvalError
		if !errors.As(err, &ee) || !strings.Contains(ee.Message, "this value is ") {
			t.Errorf("%s: err = %v", text, err)
		}
	}
	known := newSurface(t, ResultAny, Limits{})
	for text, want := range map[string]string{"[1, 2][5]": "the list has no item at position 5", "{'a': 1}['b']": "the key \"b\" is missing"} {
		err := evalError(t, known, text)
		var ee *EvalError
		if !errors.As(err, &ee) || !strings.Contains(ee.Message, want) {
			t.Errorf("%s: err = %v, want %q", text, err, want)
		}
	}
}

// evalError checks an expression and runs it, and gives the error of the run (the test fails if it does not check).
func evalError(t *testing.T, s *Surface, text string) error {
	t.Helper()
	c := mustCheck(t, s, text)
	_, err := c.Eval(context.Background(), nil)
	return err
}
