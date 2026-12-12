package expression

import (
	"fmt"
	"sort"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
)

// Maps have no order, and Go ranges over them in a different order every time. An expression that walks
// a map (a loop, a transform) must still give the same answer every time, so every loop macro looks at its
// range through @ordered, which hands out the entries of a map in sorted key order. Lists pass through.

// isRangeMacro says whether a macro loops over the value it is written on.
func isRangeMacro(name string) bool {
	switch name {
	case "all", "exists", "exists_one", "existsOne", "map", "filter",
		"transformList", "transformMap", "transformMapEntry", "sortBy", "groupBy", "fold":
		return true
	}
	return false
}

const orderedName = "@ordered"

// sortFactor is the steps charged for each entry of a map that is sorted: about the work of n log n.
const sortFactor = 8

// orderedMacros returns the macros of the environment with every loop macro reading its range in order.
func orderedMacros(macros []cel.Macro) []cel.Macro {
	out := make([]cel.Macro, 0, len(macros))
	for _, m := range macros {
		if !m.IsReceiverStyle() || !isRangeMacro(m.Function()) {
			out = append(out, m)
			continue
		}
		expand := m.Expander()
		wrapped := func(h cel.MacroExprFactory, target celExpr, args []celExpr) (celExpr, *cel.Error) {
			return expand(h, h.NewCall(orderedName, target), args)
		}
		if m.ArgCount() == 0 {
			out = append(out, cel.ReceiverVarArgMacro(m.Function(), wrapped))
		} else {
			out = append(out, cel.ReceiverMacro(m.Function(), m.ArgCount(), wrapped))
		}
	}
	return out
}

func orderedFamily(Limits) []cel.EnvOption {
	k, v := cel.TypeParamType("K"), cel.TypeParamType("V")
	return function(orderedName,
		overload("ordered_map", false, ts(cel.MapType(k, v)), cel.MapType(k, v), func(a []ref.Val) (any, error) {
			m, ok := a[0].(traits.Mapper)
			if !ok {
				return a[0], nil
			}
			return sortedMap{m}, nil
		}, price{cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Scale(cost.Length(cost.Arg(0)), sortFactor))), cost.ResultSize(cost.Arg(0))}),
		overload("ordered_list", false, ts(cel.ListType(v)), cel.ListType(v), func(a []ref.Val) (any, error) { return a[0], nil },
			price{cost.EvalCost(cost.Const(cost.CallCost)), cost.ResultSize(cost.Arg(0))}),
	)
}

// sortedMap is a map whose entries are walked in the order of their keys.
type sortedMap struct{ traits.Mapper }

func (m sortedMap) sortedKeys() []ref.Val {
	var keys []ref.Val
	for it := m.Mapper.Iterator(); it.HasNext() == types.True; {
		keys = append(keys, it.Next())
	}
	sort.SliceStable(keys, func(i, j int) bool { return keyLess(keys[i], keys[j]) })
	return keys
}

// Iterator walks the keys in order.
func (m sortedMap) Iterator() traits.Iterator {
	return types.NewRefValList(types.DefaultTypeAdapter, m.sortedKeys()).Iterator()
}

// Fold walks the entries in key order.
func (m sortedMap) Fold(f traits.Folder) {
	for _, k := range m.sortedKeys() {
		if !f.FoldEntry(k, m.Get(k)) {
			return
		}
	}
}

// keyLess orders keys of one kind by value and keys of different kinds by the name of the kind.
func keyLess(a, b ref.Val) bool {
	if a.Type() != b.Type() {
		return a.Type().TypeName() < b.Type().TypeName()
	}
	if c, ok := a.(traits.Comparer); ok {
		return c.Compare(b) == types.IntNegOne
	}
	return fmt.Sprint(a.Value()) < fmt.Sprint(b.Value())
}
