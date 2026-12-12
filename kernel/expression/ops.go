package expression

import (
	"errors"
	"fmt"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/interpreter"
	"cel.dev/cel-go/interpreter/functions"
)

// The arithmetic and comparison operators fail in three ways that read the same in the library: the two sides are not
// kinds the operator takes (which the check refuses when it knows the kinds, and which a value of the kind dyn, from
// json.parse or getPath, brings to the run), the number is too large, and the divisor is zero. The library gives all
// three as an error with no cause, so telling them apart by what the error says would break with every upgrade.
// Instead each of these operators is run here: its sides are looked at before it runs, and the failure is
// explained from what the sides are.

// operatorFunctions are the operators run by meteredOp.
func operatorFunctions() map[string]bool {
	return map[string]bool{"_+_": true, "_-_": true, "_*_": true, "_/_": true, "_%_": true, "-_": true, "_<_": true, "_<=_": true, "_>_": true, "_>=_": true}
}

// meteredOp runs an arithmetic or comparison operator, explains its failure from its operands, and charges the meter
// for what it made.
type meteredOp struct {
	interpreter.InterpretableCall
	bound *functions.Overload
	kind  made
	known bool
	dyn   *dynamic // set when the overload is only known when the call runs
}

func (c *meteredOp) Eval(a interpreter.Activation) ref.Val {
	return interpreter.EvalActivation(a, c.Exec)
}

func (c *meteredOp) Exec(f *interpreter.ExecutionFrame) ref.Val {
	args, failed := evalArgs(f, c.Args())
	if failed != nil {
		return failed
	}
	out := labelled(c.ID(), invoke(c.bound, args))
	if c.dyn != nil {
		_, _, overload, _ := c.dyn.resolve(args)
		track(f, c.ID(), c.InterpretableCall, overload, args, out)
	} else {
		track(f, c.ID(), c.InterpretableCall, "", args, out)
	}
	if refusal, ok := out.(*types.Err); ok {
		var ours *libraryError
		if errors.As(refusal, &ours) {
			return out
		}
		return types.WrapErr(explainOperator(c.Function(), args))
	}
	return c.charged(f, args, out)
}

// charged charges the meter for what the operator made, and gives the answer or the error for going over.
func (c *meteredOp) charged(f *interpreter.ExecutionFrame, args []ref.Val, out ref.Val) ref.Val {
	m := meterOf(f)
	if m == nil {
		return out
	}
	kind := c.kind
	if c.dyn != nil {
		var fits bool
		if _, kind, _, fits = c.dyn.resolve(args); !fits {
			kind = madeFresh
		}
	}
	if kind == madeFixed || kind == madeShared {
		return out
	}
	var made uint64
	if joined, ok := out.(*appendList); ok {
		made = joined.made
	} else {
		made = weighKind(out, m.left(), kind)
	}
	if err := m.charge(made, 0); err != nil {
		return types.WrapErr(err)
	}
	return out
}

// explainOperator says why an operator failed on these operands.
func explainOperator(fn string, args []ref.Val) error {
	sym := map[string]string{"_+_": "+", "_-_": "-", "_*_": "*", "_/_": "/", "_%_": "%", "-_": "-", "_<_": "<", "_<=_": "<=", "_>_": ">", "_>=_": ">="}[fn]
	if !operandsFit(fn, args) {
		if len(args) == 1 {
			return &libraryError{msg: fmt.Sprintf("a minus sign needs a number, and got %s", kindWords(args[0])),
				hint: "convert the value first with int(...) or double(...)"}
		}
		return &libraryError{msg: fmt.Sprintf("%s cannot be used with %s and %s", sym, kindWords(args[0]), kindWords(args[1])),
			hint: fitHint(fn)}
	}
	if (fn == "_/_" || fn == "_%_") && isZeroWhole(args[1]) {
		return &libraryError{msg: "division by zero", hint: "test the divisor first, for example with a condition before the division"}
	}
	switch args[0].(type) {
	case types.Timestamp, types.Duration:
		return &libraryError{msg: "the result is outside the times that can be written", hint: "check the dates and durations"}
	}
	return &libraryError{msg: "the result is too large for a number", hint: "use double(...) for very large numbers"}
}

// kindWords names the kind of a value for a person.
func kindWords(v ref.Val) string {
	switch v.(type) {
	case types.Int:
		return "a whole number"
	case types.Uint:
		return "a whole number that is never negative (a uint)"
	case types.Double:
		return "a decimal number"
	case types.String:
		return "text"
	case types.Bool:
		return "true or false"
	case types.Bytes:
		return "bytes"
	case types.Timestamp:
		return "a time"
	case types.Duration:
		return "a duration"
	case types.Null:
		return "null"
	}
	switch v.Type().TypeName() {
	case "list":
		return "a list"
	case "map":
		return "a map"
	}
	return v.Type().TypeName()
}

func fitHint(fn string) string {
	switch fn {
	case "_+_":
		return "both sides must be numbers of one kind, both text, both lists, or a time and a duration; convert with int(...), double(...) or string(...)"
	case "_-_":
		return "both sides must be numbers of one kind, or times, or a time and a duration; convert with int(...) or double(...)"
	case "_<_", "_<=_", "_>_", "_>=_":
		return "compare numbers with numbers, text with text, or times with times; convert with int(...), double(...) or string(...)"
	}
	return "both sides must be numbers of one kind; convert with int(...) or double(...)"
}

func isZeroWhole(v ref.Val) bool {
	switch x := v.(type) {
	case types.Int:
		return x == 0
	case types.Uint:
		return x == 0
	}
	return false
}

// operandsFit says whether the operator takes operands of these kinds. A failure with operands that fit is a number
// out of range or a division by zero.
func operandsFit(fn string, args []ref.Val) bool {
	if len(args) == 1 {
		switch args[0].(type) {
		case types.Int, types.Double:
			return true
		}
		return false
	}
	a, b := args[0], args[1]
	switch fn {
	case "_+_":
		return addFits(a, b)
	case "_-_":
		return subtractFits(a, b)
	case "_*_", "_/_":
		switch a.(type) {
		case types.Int, types.Uint, types.Double:
			return a.Type() == b.Type()
		}
		return false
	case "_%_":
		switch a.(type) {
		case types.Int, types.Uint:
			return a.Type() == b.Type()
		}
		return false
	}
	return orderable(a, b)
}

// addFits says whether + takes these kinds: two numbers of a kind, two texts, two bytes, two lists, a time and a
// duration, or two durations.
func addFits(a, b ref.Val) bool {
	switch a.(type) {
	case types.Timestamp:
		_, ok := b.(types.Duration)
		return ok
	case types.Duration:
		switch b.(type) {
		case types.Duration, types.Timestamp:
			return true
		}
		return false
	case types.Int, types.Uint, types.Double, types.String, types.Bytes:
		return a.Type() == b.Type()
	}
	return a.Type().TypeName() == "list" && b.Type().TypeName() == "list"
}

// subtractFits says whether - takes these kinds: two numbers of a kind, two durations, or a time less a time or a duration.
func subtractFits(a, b ref.Val) bool {
	switch a.(type) {
	case types.Timestamp:
		switch b.(type) {
		case types.Timestamp, types.Duration:
			return true
		}
		return false
	case types.Int, types.Uint, types.Double, types.Duration:
		return a.Type() == b.Type()
	}
	return false
}

// orderable says whether two values can be put in order: numbers with numbers of any kind, and two of the same
// other kind that has an order.
func orderable(a, b ref.Val) bool {
	isNumber := func(v ref.Val) bool {
		switch v.(type) {
		case types.Int, types.Uint, types.Double:
			return true
		}
		return false
	}
	if isNumber(a) && isNumber(b) {
		return true
	}
	switch a.(type) {
	case types.String, types.Bytes, types.Bool, types.Timestamp, types.Duration:
		return a.Type() == b.Type()
	}
	return false
}
