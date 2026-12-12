package expression

import (
	"sort"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
	"cel.dev/cel-go/interpreter/functions"
)

// The library sorts a list by the keys given for its items with a sort that does not keep equal keys in the order the
// items came in, so which of two items with the same key comes first is arbitrary, and changes with the length of
// the list. Here the sort is stable: items with equal keys stay in the order they were in, which is what an author
// expects from list.sortBy(x, x.key) and what makes the same input always give the same output.

// stableSortBinding is the implementation that runs in place of the library's for @sortByAssociatedKeys, which cannot
// be redeclared because the library binds it as a singleton. The call is replaced when the program is planned (see
// meterDecorator), and the library's own is never called.
func stableSortBinding() *functions.Overload {
	return &functions.Overload{Operator: "@sortByAssociatedKeys", Binary: func(list, keys ref.Val) ref.Val {
		items, ok1 := list.(traits.Lister)
		by, ok2 := keys.(traits.Lister)
		if !ok1 || !ok2 {
			return types.NoSuchOverloadErr()
		}
		sorted, err := sortedByKeys(items, by)
		if err != nil {
			return types.WrapErr(err)
		}
		return sorted
	}}
}

// sortedByKeys is the items in the order of their keys, equal keys keeping the order of the items.
func sortedByKeys(items, keys traits.Lister) (ref.Val, error) {
	n, m := sizeOf(items), sizeOf(keys)
	if n != m {
		return nil, errf("sortBy", "the list has %d items and the keys %d", n, m)
	}
	if n == 0 {
		return items, nil
	}
	first := keys.Get(types.IntZero)
	if _, ok := first.(traits.Comparer); !ok {
		return nil, errf("sortBy", "the keys cannot be put in order")
	}
	less := func(a, b ref.Val) bool {
		c, ok := a.(traits.Comparer)
		return ok && c.Compare(b) == types.IntNegOne
	}
	order := make([]int64, n)
	for i := range order {
		order[i] = int64(i)
	}
	var bad error
	sort.SliceStable(order, func(i, j int) bool {
		a, b := keys.Get(types.Int(order[i])), keys.Get(types.Int(order[j]))
		if a.Type() != first.Type() || b.Type() != first.Type() {
			bad = errf("sortBy", "the keys must all be of one kind")
			return false
		}
		return less(a, b)
	})
	if bad != nil {
		return nil, bad
	}
	out := make([]ref.Val, n)
	for i, at := range order {
		out[i] = items.Get(types.Int(at))
	}
	return types.NewRefValList(types.DefaultTypeAdapter, out), nil
}
