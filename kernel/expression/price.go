package expression

import (
	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/cost"
)

// Every function this package adds is priced, both for the check at save time (the worst case the arguments
// allow) and for the run (what the call did, by the size of what it was given and what it made). One unit is
// about one byte looked at or made, so the run-time cost limit also bounds the bytes all calls make together.
//
// A function that makes text, a list or a map says how large the result may be; the check then prices the
// calls that use that result by the same worst case.

// price is how a function is priced.
type price []cost.OverloadModelOption

// fnDef is one overload of a function, with its price.
type fnDef struct {
	opt   cel.FunctionOpt
	model cost.OverloadModel
}

// overload declares one overload of a function. Its arguments include the receiver when member is true.
func overload(id string, member bool, args []*cel.Type, ret *cel.Type, f impl, p price) fnDef {
	opt := bind(id, member, args, ret, f)
	if member {
		return fnDef{opt, cost.MemberOverload(id, p...)}
	}
	return fnDef{opt, cost.Overload(id, p...)}
}

// function declares a function with its overloads and registers their prices.
func function(name string, defs ...fnDef) []cel.EnvOption {
	opts := make([]cel.FunctionOpt, len(defs))
	models := make([]cost.OverloadModel, len(defs))
	for i, d := range defs {
		opts[i], models[i] = d.opt, d.model
	}
	return []cel.EnvOption{cel.Function(name, opts...), cel.CostModel(models...)}
}

// constant prices a call that does a fixed amount of work and makes a value of fixed size.
func constant() price {
	return price{cost.EvalCost(cost.Const(cost.CallCost))}
}

// reads prices a call that looks at its inputs once and makes a value of fixed size.
func reads(inputs ...cost.QuantityExpr) price {
	return price{cost.EvalCost(cost.Sum(append([]cost.QuantityExpr{cost.Const(cost.CallCost)}, inputs...)...))}
}

// builds prices a call that looks at its inputs once and makes a text, list or map of at most the given size.
func builds(most cost.QuantityExpr, inputs ...cost.QuantityExpr) price {
	work := append([]cost.QuantityExpr{cost.Const(cost.CallCost), cost.Result()}, inputs...)
	return price{cost.EvalCost(cost.Sum(work...)), cost.ResultSize(cost.AtMost(most))}
}

// libraryPrices prices the functions of the cel-go libraries that the libraries leave unpriced. text.format
// can make as much text as its format and its values hold; quote at most six bytes for each byte of the text;
// base64 makes about as many bytes as it reads.
func libraryPrices(l Limits) cel.EnvOption {
	limit := cost.Const(unsigned(l.TextBytes))
	formatted := cost.Sum(cost.Target(), cost.Scale(cost.ElemTotal(cost.Arg(0)), formatGrowth), cost.Scale(cost.Length(cost.Arg(0)), formatNumberBytes))
	search := regexSearchPrice(cost.Arg(0), cost.Arg(1))
	// A replacement makes at most one copy of the replacement text for each possible match, and the text is never longer
	// than the surface allows (the call is refused before it runs when it would be); the library's own bound squares the
	// size of the text.
	replaced := cost.AtMost(cost.Min(limit, cost.Sum(cost.Arg(0), cost.Mul(cost.Sum(cost.Length(cost.Arg(0)), cost.Const(1)), cost.Length(cost.Arg(2))))))
	replacing := func(id string) cost.OverloadModel {
		return cost.Overload(id, cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Scale(search, 2), cost.Length(cost.Result()))), cost.ResultSize(replaced))
	}
	extracting := func(id string, size cost.QuantityExpr) cost.OverloadModel {
		return cost.Overload(id, cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Scale(search, 2), cost.Length(cost.Result()))), cost.ResultSize(cost.AtMost(size)))
	}
	keyRead := cost.Scale(cost.Arg(1), 1.0/sizeBytesPerStep)
	return cel.CostModel(
		extracting("regex_extract_string_string", cost.Arg(0)),
		extracting("regex_extractAll_string_string", cost.Scale(cost.Arg(0), 2)),
		replacing("regex_replace_string_string_string"), replacing("regex_replace_string_string_string_int"),
		// Looking up a key reads all of it to find it, and the key may be as long as a text.
		cost.Overload("index_map", cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), keyRead))),
		cost.Overload("in_map", cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Scale(cost.Arg(0), 1.0/sizeBytesPerStep)))),
		cost.MemberOverload("string_format",
			cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), formatted, cost.Result())),
			cost.ResultSize(cost.AtMost(cost.Min(limit, formatted)))),
		cost.Overload("strings_quote",
			cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Arg(0), cost.Result())),
			cost.ResultSize(cost.AtMost(cost.Sum(cost.Scale(cost.Arg(0), quoteGrowth), cost.Const(2))))),
		cost.Overload("base64_decode_string",
			cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Arg(0), cost.Result())),
			cost.ResultSize(cost.AtMost(cost.Arg(0)))),
		cost.Overload("base64_encode_bytes",
			cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Arg(0), cost.Result())),
			cost.ResultSize(cost.AtMost(cost.Scale(cost.Arg(0), 2)))),
		// Counting the characters of a text reads all of it, so it is charged by the text; the library charges it a few steps.
		cost.MemberOverload("string_size", cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Scale(cost.Target(), 1.0/sizeBytesPerStep)))),
		cost.Overload("size_string", cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Scale(cost.Arg(0), 1.0/sizeBytesPerStep)))),
		cost.Overload("add_string", copies()...),
		cost.Overload("add_bytes", copies()...),
		cost.Overload("optional_unwrap",
			cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Length(cost.Arg(0)))),
			cost.ResultSize(cost.AtMost(cost.Length(cost.Arg(0))))),
		cost.MemberOverload("optional_unwrapOpt",
			cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Length(cost.Target()))),
			cost.ResultSize(cost.AtMost(cost.Length(cost.Target())))),
	)
}

// copies prices an operator that joins two texts: it copies both, so it costs a step for each byte of the two,
// and makes a text of their total size. Without this a loop that keeps adding to a text could copy ten bytes
// for each step it is charged.
func copies() []cost.OverloadModelOption {
	both := cost.Sum(cost.Arg(0), cost.Arg(1))
	return []cost.OverloadModelOption{cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), both)), cost.ResultSize(cost.AtMost(both))}
}

// formatGrowth is how many times longer a value can get when text.format writes it (a list of text is written
// with quotes and separators), and formatNumberBytes is the most bytes one number takes.
const (
	// sizeBytesPerStep is how many bytes of text counting characters reads in one step: it takes about five
	// nanoseconds for thirty-two bytes.
	sizeBytesPerStep  = 32
	formatGrowth      = 4
	formatNumberBytes = 512
	quoteGrowth       = 6
)

// regexSearchPrice is what searching a text for a pattern costs: a step for each four bytes of the text for each byte of
// the pattern. The library asks for a fortieth of that, and the search takes time and working space that grow with the
// product of the two, about a hundred nanoseconds and a few dozen bytes for each of these steps.
func regexSearchPrice(text, pattern cost.QuantityExpr) cost.QuantityExpr {
	return cost.Scale(cost.Mul(cost.Sum(cost.Length(text), cost.Const(1)), cost.Sum(cost.Length(pattern), cost.Const(1))), 0.25)
}
