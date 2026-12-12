package expression

import (
	"math"

	"cel.dev/cel-go/cel"
	celast "cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
	"cel.dev/cel-go/parser"
)

// List and map helpers that the cel-go libraries lack. Minimum, maximum and unique already exist as
// math.least, math.greatest and distinct; first and last as the optional library's first() and last();
// sorting by a key as sortBy.
// listDocs documents one group of functions.
func listDocs() []FuncDoc {
	return []FuncDoc{
		doc("sum", "lists", "The total of a list of numbers; an empty list gives 0. A whole-number total that does not fit is an error, not a wrong number.",
			ex("[1, 2, 3].sum()", "6"), ex("[1.5, 2.5].sum()", "4.0"), ex("[].sum() == 0", "true"), bad("[9223372036854775807, 1].sum()", "overflow")),
		doc("chunk", "lists", "Splits a list into lists of at most n items.", ex("[1, 2, 3, 4, 5].chunk(2)", "[[1, 2], [3, 4], [5]]"), bad("[1].chunk(0)", "at least 1")),
		doc("zip", "lists", "Pairs the items of two lists of the same length.", ex("[1, 2].zip(['a', 'b'])", "[[1, 'a'], [2, 'b']]"), bad("[1].zip([1, 2])", "same length")),
		doc("groupBy", "lists", "A map from each key (which must be text) to the list of items that have it, in their original order.",
			ex("['apple', 'avocado', 'banana'].groupBy(s, s.substring(0, 1))", "{'a': ['apple', 'avocado'], 'b': ['banana']}"),
			bad("[1, 2].groupBy(n, n)", "must be text")).sig("list.groupBy(item, key)"),
		doc("keys", "maps", "The keys of a map, in sorted order.", ex("{'b': 1, 'a': 2}.keys()", "['a', 'b']")),
		doc("values", "maps", "The values of a map, in the sorted order of their keys.", ex("{'b': 1, 'a': 2}.values()", "[2, 1]")),
		doc("merge", "maps", "A map with the entries of both; where both have a key, the second one wins.", ex("{'a': 1, 'b': 2}.merge({'b': 3})", "{'a': 1, 'b': 3}")),
	}
}

const groupKeysName = "@groupByKeys"

// Bytes counted for each item of a list a function builds, and for each list or map it makes, so that the
// limit on what one function may build holds for lists as it does for text.
const (
	itemBytes  = 16
	groupBytes = 64
)

func listFamily(l Limits) []cel.EnvOption {
	t := cel.TypeParamType("T")
	u := cel.TypeParamType("U")
	k, v := cel.TypeParamType("K"), cel.TypeParamType("V")
	listT := cel.ListType(t)
	perItem := func(bytes float64, inputs ...cost.QuantityExpr) price {
		return price{
			cost.EvalCost(cost.Sum(append([]cost.QuantityExpr{cost.Const(cost.CallCost), cost.Scale(cost.Length(cost.Target()), bytes)}, inputs...)...)),
			cost.ResultSize(cost.AtMost(cost.Length(cost.Target()))),
		}
	}
	var out []cel.EnvOption
	for _, group := range [][]cel.EnvOption{
		function("sum",
			overload("list_int_sum", true, ts(cel.ListType(cel.IntType)), cel.IntType, sumInts, reads(cost.Length(cost.Target()))),
			overload("list_uint_sum", true, ts(cel.ListType(cel.UintType)), cel.UintType, sumUints, reads(cost.Length(cost.Target()))),
			overload("list_double_sum", true, ts(cel.ListType(cel.DoubleType)), cel.DoubleType, sumDoubles, reads(cost.Length(cost.Target())))),
		function("chunk", overload("list_chunk_int", true, ts(listT, cel.IntType), cel.ListType(listT), func(a []ref.Val) (any, error) {
			return chunk(a, l.TextBytes)
		}, perItem(itemBytes+groupBytes))),
		function("zip", overload("list_zip_list", true, ts(listT, cel.ListType(u)), cel.ListType(cel.ListType(cel.DynType)), func(a []ref.Val) (any, error) {
			return zip(a, l.TextBytes)
		}, perItem(itemBytes*2+groupBytes))),
		function(groupKeysName, overload("list_group_keys", true, ts(listT, cel.ListType(cel.DynType)), cel.MapType(cel.StringType, listT), func(a []ref.Val) (any, error) {
			return groupByKeys(a, l.TextBytes)
		}, perItem(itemBytes+groupBytes))),
		{cel.Macros(cel.ReceiverMacro("groupBy", 2, groupByMacro))},
		function("keys", overload("map_keys", true, ts(cel.MapType(k, v)), cel.ListType(k), func(a []ref.Val) (any, error) {
			return mapParts("keys", a[0], false, l.TextBytes)
		}, perItem(itemBytes))),
		function("values", overload("map_values", true, ts(cel.MapType(k, v)), cel.ListType(v), func(a []ref.Val) (any, error) {
			return mapParts("values", a[0], true, l.TextBytes)
		}, perItem(itemBytes))),
		function("merge", overload("map_merge_map", true, ts(cel.MapType(k, v), cel.MapType(k, v)), cel.MapType(k, v), func(a []ref.Val) (any, error) {
			return merge(a, l.TextBytes)
		}, price{
			cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Scale(cost.Sum(cost.Length(cost.Target()), cost.Length(cost.Arg(0))), itemBytes+groupBytes))),
			cost.ResultSize(cost.AtMost(cost.Sum(cost.Length(cost.Target()), cost.Length(cost.Arg(0))))),
		})),
	} {
		out = append(out, group...)
	}
	return out
}

// sizeOf is how many items a list or map holds.
func sizeOf(v traits.Sizer) int64 {
	n, ok := v.Size().(types.Int)
	if !ok {
		return 0
	}
	return int64(n)
}

// refuseBigger refuses a result of more than limit bytes, counted as itemBytes for each of items and
// groupBytes for each of groups. It is called before the result is built.
func refuseBigger(fn string, items, groups int64, limit int) error {
	if items*itemBytes+groups*groupBytes > int64(limit) {
		return hinted(errf(fn, "the result would be longer than the %d bytes allowed", limit), "work on less data, or cut the list with slice(start, end) first")
	}
	return nil
}

func sumInts(a []ref.Val) (any, error) {
	l, err := listArg("sum", a[0])
	if err != nil {
		return nil, err
	}
	var total int64
	for _, item := range items(l) {
		n, err := intArg("sum", item)
		if err != nil {
			return nil, err
		}
		if n > 0 && total > math.MaxInt64-n || n < 0 && total < math.MinInt64-n {
			return nil, errf("sum", "the total does not fit in a whole number (overflow)")
		}
		total += n
	}
	return total, nil
}

func sumUints(a []ref.Val) (any, error) {
	l, err := listArg("sum", a[0])
	if err != nil {
		return nil, err
	}
	var total uint64
	for _, item := range items(l) {
		n, ok := item.(types.Uint)
		if !ok {
			return nil, errf("sum", "needs numbers, and got %s", kindName(item))
		}
		if uint64(n) > math.MaxUint64-total {
			return nil, errf("sum", "the total does not fit in an unsigned number (overflow)")
		}
		total += uint64(n)
	}
	return total, nil
}

func sumDoubles(a []ref.Val) (any, error) {
	l, err := listArg("sum", a[0])
	if err != nil {
		return nil, err
	}
	var total float64
	for _, item := range items(l) {
		n, ok := item.(types.Double)
		if !ok {
			return nil, errf("sum", "needs numbers, and got %s", kindName(item))
		}
		total += float64(n)
	}
	return total, nil
}

func chunk(a []ref.Val, limit int) (any, error) {
	l, err := listArg("chunk", a[0])
	if err != nil {
		return nil, err
	}
	size, err := intArg("chunk", a[1])
	if err != nil {
		return nil, err
	}
	if size < 1 {
		return nil, errf("chunk", "the size must be at least 1, and got %d", size)
	}
	n := sizeOf(l)
	if err := refuseBigger("chunk", n, (n+size-1)/size, limit); err != nil {
		return nil, err
	}
	all := items(l)
	out := make([]ref.Val, 0, (n+size-1)/size)
	for start := int64(0); start < n; start += size {
		out = append(out, types.NewRefValList(types.DefaultTypeAdapter, all[start:min(start+size, n)]))
	}
	return types.NewRefValList(types.DefaultTypeAdapter, out), nil
}

func zip(a []ref.Val, limit int) (any, error) {
	l, err := listArg("zip", a[0])
	if err != nil {
		return nil, err
	}
	r, err := listArg("zip", a[1])
	if err != nil {
		return nil, err
	}
	if sizeOf(l) != sizeOf(r) {
		return nil, hinted(errf("zip", "the lists must have the same length, and have %d and %d items", sizeOf(l), sizeOf(r)),
			"cut one with slice(start, end) first")
	}
	if err := refuseBigger("zip", 2*sizeOf(l), sizeOf(l), limit); err != nil {
		return nil, err
	}
	left, right := items(l), items(r)
	out := make([]ref.Val, len(left))
	for i := range left {
		out[i] = types.NewRefValList(types.DefaultTypeAdapter, []ref.Val{left[i], right[i]})
	}
	return types.NewRefValList(types.DefaultTypeAdapter, out), nil
}

// groupByMacro turns list.groupBy(x, key) into list.@groupByKeys(list.map(x, key)), the way sortBy is built.
func groupByMacro(h cel.MacroExprFactory, target celast.Expr, args []celast.Expr) (celast.Expr, *cel.Error) {
	if args[0].Kind() != celast.IdentKind {
		return h.NewCall("@misuse_groupBy_name", args...), nil
	}
	bound := h.NewIdent("@__groupBy_input__")
	keys, err := parser.MakeMap(h, h.Copy(bound), args)
	if err != nil {
		return nil, err
	}
	call := h.NewMemberCall(groupKeysName, h.Copy(bound), keys)
	return h.NewComprehension(h.NewList(), "#unused", bound.AsIdent(), target, h.NewLiteral(types.False), bound, call), nil
}

func groupByKeys(a []ref.Val, limit int) (any, error) {
	l, err := listArg("groupBy", a[0])
	if err != nil {
		return nil, err
	}
	k, err := listArg("groupBy", a[1])
	if err != nil {
		return nil, err
	}
	if err := refuseBigger("groupBy", sizeOf(l), sizeOf(l), limit); err != nil {
		return nil, err
	}
	all, keys := items(l), items(k)
	groups := map[string][]ref.Val{}
	for i, key := range keys {
		name, ok := key.(types.String)
		if !ok {
			return nil, hinted(errf("groupBy", "the key must be text, and got %s", kindName(key)), "use string(...) to make the key text")
		}
		groups[string(name)] = append(groups[string(name)], all[i])
	}
	out := make(map[ref.Val]ref.Val, len(groups))
	for name, members := range groups {
		out[types.String(name)] = types.NewRefValList(types.DefaultTypeAdapter, members)
	}
	return types.NewRefValMap(types.DefaultTypeAdapter, out), nil
}

// mapParts lists the keys, or the values in the order of the keys, of a map.
func mapParts(fn string, v ref.Val, values bool, limit int) (any, error) {
	m, err := mapArg(fn, v)
	if err != nil {
		return nil, err
	}
	if err := refuseBigger(fn, sizeOf(m), 0, limit); err != nil {
		return nil, err
	}
	sorted := sortedMap{m}
	var out []ref.Val
	for _, key := range sorted.sortedKeys() {
		if values {
			out = append(out, m.Get(key))
		} else {
			out = append(out, key)
		}
	}
	return types.NewRefValList(types.DefaultTypeAdapter, out), nil
}

func merge(a []ref.Val, limit int) (any, error) {
	first, err := mapArg("merge", a[0])
	if err != nil {
		return nil, err
	}
	second, err := mapArg("merge", a[1])
	if err != nil {
		return nil, err
	}
	if err := refuseBigger("merge", sizeOf(first)+sizeOf(second), 0, limit); err != nil {
		return nil, err
	}
	out := map[ref.Val]ref.Val{}
	for _, m := range []traits.Mapper{first, second} {
		for it := m.Iterator(); it.HasNext() == types.True; {
			key := it.Next()
			out[key] = m.Get(key)
		}
	}
	return types.NewRefValMap(types.DefaultTypeAdapter, out), nil
}
