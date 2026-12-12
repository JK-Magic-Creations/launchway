package expression

import (
	"math"
	"strconv"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
)

// One rule writes a number as text, wherever it is written: string(x), a ${{ }} segment of a template, and the
// functions of this package. A whole number is written in decimal digits. A decimal number is written with the
// fewest digits that read back as the same number, and never with an exponent: 100000000 and not 1e+08, and
// 0.000001 and not 1e-06. A number that is not finite (not-a-number, infinity) cannot be written as text, and
// asking for it is an error.
func numberFamily(Limits) []cel.EnvOption {
	return function("string", overload("double_to_string", false, ts(cel.DoubleType), cel.StringType, func(a []ref.Val) (any, error) {
		d, ok := a[0].(types.Double)
		if !ok {
			return nil, errf("string", "needs a number, and got %s", kindName(a[0]))
		}
		return doubleText(float64(d))
	}, price{cost.EvalCost(cost.Const(cost.CallCost)), cost.ResultSize(cost.Const(maxDoubleBytes))}))
}

// maxDoubleBytes is the most bytes a decimal number takes written out: 309 digits and a sign and a point.
const maxDoubleBytes = 312

// doubleText writes a decimal number by the one rule above.
func doubleText(x float64) (string, error) {
	if math.IsNaN(x) || math.IsInf(x, 0) {
		return "", hinted(errf("string", "this is not a finite number, so it cannot be written as text"), "test with a comparison first")
	}
	return strconv.FormatFloat(x, 'f', -1, 64), nil
}
