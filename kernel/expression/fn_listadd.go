package expression

import (
	"sync"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
)

// Joining two lists. The library joins them lazily, which makes a list that a loop builds a chain as deep as the
// loop is long, and then every read of one item walks the whole chain: a call that goes over such a list takes the
// square of its length and cannot be interrupted. Here the two lists are joined into one flat list instead. Adding
// to the list a loop is building writes after its items (see appendList) and so costs what it adds; adding to any
// other list copies it, which the memory account of the run charges by the entries copied.
// listItemSteps is the steps charged for each item added: an item is a 16-byte value, so a step is about 4 bytes.
const listItemSteps = 4

func listAddFamily(l Limits) []cel.EnvOption {
	std, err := cel.NewEnv()
	if err != nil {
		return nil
	}
	var opts []cel.FunctionOpt
	for _, o := range std.Functions()["_+_"].OverloadDecls() {
		opts = append(opts, cel.Overload(o.ID(), o.ArgTypes(), o.ResultType()))
	}
	opts = append(opts, cel.SingletonBinaryBinding(func(lhs, rhs ref.Val) ref.Val {
		if _, ok := lhs.(traits.Lister); ok {
			if _, ok := rhs.(traits.Lister); ok {
				out, err := joinLists([]ref.Val{lhs, rhs}, l.TextBytes)
				if err != nil {
					return types.WrapErr(err)
				}
				return out
			}
		}
		if adder, ok := lhs.(traits.Adder); ok {
			return adder.Add(rhs)
		}
		return types.NoSuchOverloadErr()
	}, traits.AdderType))
	listCost := price{cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), cost.Scale(cost.Arg(1), listItemSteps))), cost.ResultSize(cost.Sum(cost.Arg(0), cost.Arg(1)))}
	return []cel.EnvOption{cel.Function("_+_", opts...), cel.CostModel(cost.Overload("add_list", listCost...))}
}

// appendList is a list made by joining two lists. Its items are the first n of a buffer that other lists made by
// joining may share: adding to the list that ends at the end of the items in use writes after them, so a loop that
// builds a list one item at a time takes time and space in proportion to the list, and the lists made earlier,
// which see only their own first items, do not change. Adding to any other list copies.
type appendList struct {
	traits.Lister
	buf *listBuffer
	n   int
	// made is the bytes this join made: the entries it wrote or copied.
	made uint64
}

// listBuffer is the items that lists made by joining share.
type listBuffer struct {
	mu    sync.Mutex
	items []ref.Val
}

func joinLists(args []ref.Val, limit int) (ref.Val, error) {
	left, err := listArg("+", args[0])
	if err != nil {
		return nil, err
	}
	right, err := listArg("+", args[1])
	if err != nil {
		return nil, err
	}
	n, m := int(sizeOf(left)), int(sizeOf(right))
	if err := refuseBigger("+", int64(n+m), 0, limit); err != nil {
		return nil, err
	}
	add := make([]ref.Val, m)
	for i := range add {
		add[i] = right.Get(types.Int(i))
	}
	if prev, ok := left.(*appendList); ok {
		prev.buf.mu.Lock()
		defer prev.buf.mu.Unlock()
		if len(prev.buf.items) == prev.n {
			prev.buf.items = append(prev.buf.items, add...)
			return newAppendList(prev.buf, n+m, entryBytes*unsigned(m)), nil
		}
	}
	items := make([]ref.Val, 0, n+m)
	for i := 0; i < n; i++ {
		items = append(items, left.Get(types.Int(i)))
	}
	items = append(items, add...)
	return newAppendList(&listBuffer{items: items}, n+m, entryBytes*unsigned(n+m)), nil
}

func newAppendList(buf *listBuffer, n int, made uint64) *appendList {
	return &appendList{Lister: types.NewRefValList(types.DefaultTypeAdapter, buf.items[:n:n]), buf: buf, n: n, made: made}
}
