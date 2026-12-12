package expression

import (
	"errors"
	"fmt"
	"math"
	"math/bits"
	"sync"

	"cel.dev/cel-go/cel"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/decls"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/common/types/traits"
	"cel.dev/cel-go/interpreter"
	"cel.dev/cel-go/interpreter/functions"
)

// ErrMemory is wrapped by the error of an evaluation that was stopped because the data its calls made, taken
// together, passed the memory limit. It also wraps ErrLimit.
var ErrMemory = errors.New("an expression used more memory than allowed")

// meterName is the hidden value that carries the meter of the run to every call.
const meterName = "@meter"

// meter is the account of one evaluation, or of one template with all its parts: the bytes that the calls of the
// closed table of functions have made (new text, bytes, lists and maps, each counted by its size) and the steps
// that comparing values has taken. Every call is charged as it returns, and a call whose answer would pass
// the limit is replaced by an error, so a run stops after at most one call past the limit and the number the
// caller reads is the memory the evaluation made.
type meter struct {
	mu                 sync.Mutex
	bytes, steps       uint64
	maxBytes, maxSteps uint64
	// failed is the first error of a limit the run went over, kept so that an expression that absorbs the error
	// (a || that is true elsewhere, say) is still stopped.
	failed error
}

func newMeter(l Limits) *meter {
	return &meter{maxBytes: unsigned(l.MemoryBytes), maxSteps: l.RunCost}
}

// left is how many bytes may still be made.
func (m *meter) left() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.bytes >= m.maxBytes {
		return 0
	}
	return m.maxBytes - m.bytes
}

// stepsLeft is how many steps may still be taken.
func (m *meter) stepsLeft() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.steps >= m.maxSteps {
		return 0
	}
	return m.maxSteps - m.steps
}

// charge adds to the account and says whether it is still within the limits.
func (m *meter) charge(bytes, steps uint64) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.bytes = satAdd(m.bytes, bytes)
	m.steps = satAdd(m.steps, steps)
	err := m.over()
	if m.failed == nil {
		m.failed = err
	}
	return err
}

// over is the error for the limit that the account has passed, or nil. The caller holds the lock.
func (m *meter) over() error {
	switch {
	case m.bytes > m.maxBytes:
		return &libraryError{
			msg:   fmt.Sprintf("the expression made more than %d bytes of data in all, and the most allowed is %d", m.bytes, m.maxBytes),
			hint:  "work on less data at a time, and avoid making lists or text inside loops",
			cause: errors.Join(ErrLimit, ErrMemory),
		}
	case m.steps > m.maxSteps:
		return &libraryError{
			msg:   fmt.Sprintf("the expression compared more than %d bytes of data in all", m.maxSteps),
			hint:  "avoid comparing large lists inside loops",
			cause: ErrLimit,
		}
	}
	return nil
}

// exceeded is the first error of a limit the run went over, or nil.
func (m *meter) exceeded() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.failed
}

// used says how many bytes of data the evaluation has made so far.
func (m *meter) used() uint64 {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.bytes
}

// weigh is the size of a value in bytes: its text and bytes, and entryBytes for each entry of a list or map and
// for each text. It stops counting at limit, so a huge value is not walked to its end.
func weigh(v ref.Val, limit uint64) uint64 { return weighKind(v, limit, madeFresh) }

// weighKind is what a call of the kind made of the value: for a call that makes new text, the text too; for a call that
// grows its list by appending, twice the bytes of each entry, since the list the library ends with has up to twice the room
// of what it holds (and the one it grew from is garbage the collector has not yet taken).
func weighKind(v ref.Val, limit uint64, kind made) uint64 {
	slot := uint64(entryBytes)
	if kind == madeGrown {
		slot *= 2
	}
	return weighBy(v, limit, kind == madeFresh, slot)
}

// weighBy is weigh, counting the bytes of text only when texts is true: otherwise a text is entryBytes, as the
// entries of a list that only holds values that already existed.
func weighBy(v ref.Val, limit uint64, texts bool, slot uint64) uint64 {
	var total uint64
	var walk func(ref.Val)
	walk = func(v ref.Val) {
		if total > limit {
			return
		}
		switch x := v.(type) {
		case types.String:
			total = satAdd(total, slot)
			if texts {
				total = satAdd(total, uint64(len(x)))
			}
		case types.Bytes:
			total = satAdd(total, slot)
			if texts {
				total = satAdd(total, uint64(len(x)))
			}
		case traits.Mapper:
			total = satAdd(total, slot)
			for it := x.Iterator(); it.HasNext() == types.True && total <= limit; {
				k := it.Next()
				walk(k)
				if e, ok := x.Find(k); ok {
					walk(e)
				}
			}
		case traits.Lister:
			total = satAdd(total, slot)
			for it := x.Iterator(); it.HasNext() == types.True && total <= limit; {
				walk(it.Next())
			}
		default:
			total = satAdd(total, slot)
		}
	}
	walk(v)
	return total
}

// meterOf is the meter of the run the frame belongs to.
func meterOf(f *interpreter.ExecutionFrame) *meter {
	if v, ok := f.ResolveName(meterName); ok {
		if m, ok := v.(*meter); ok {
			return m
		}
	}
	return nil
}

// meterDecorator charges the meter for every call and every list or map that an expression makes, by the table.
func meterDecorator(env *cel.Env, table map[string]made, bindings map[string]*functions.Overload, patterns map[string]*regexPattern, l Limits) interpreter.InterpretableDecoratorV2 {
	d := &decorating{table: table, bindings: bindings, find: lookupIn(patterns), limits: l, work: workRules(), operators: operatorFunctions(), fns: env.Functions(), pres: preChecks(zoneOverloads(sortedKeys(table))), over: overrides()}
	d.pres = withRegexChecks(d.pres, d)
	return func(i interpreter.InterpretableV2) (interpreter.InterpretableV2, error) {
		switch n := i.(type) {
		case interpreter.InterpretableConstructor:
			return &meteredMake{InterpretableConstructor: n, bytes: entryBytes * uint64(len(n.InitVals())+1)}, nil
		case interpreter.InterpretableCall:
			return d.call(n)
		}
		return i, nil
	}
}

// decorating is what the decorator knows: the table, the implementations, and the rules for the calls that are run by
// the package.
type decorating struct {
	table     map[string]made
	bindings  map[string]*functions.Overload
	find      patternLookup
	limits    Limits
	work      map[string]workRule
	operators map[string]bool
	fns       map[string]*decls.FunctionDecl
	pres      map[string]preCheck
	over      map[string]*functions.Overload
}

// dynamic is how a call whose overload is only known when it runs (an operand is dyn) is charged: the overloads it
// could be, from the declaration of the function, are matched with the values it gets, as the library matches them
// to choose one, and the call is charged as the most expensive of those that match.
type dynamic struct {
	overloads []*decls.OverloadDecl
	table     map[string]made
	work      map[string]workRule
	pres      map[string]preCheck
	over      map[string]*functions.Overload
}

// dynamicFor is the dynamic charge of a function, or nil when the function is not declared.
func (d *decorating) dynamicFor(name string) *dynamic {
	fn, ok := d.fns[name]
	if !ok {
		return nil
	}
	return &dynamic{overloads: fn.OverloadDecls(), table: d.table, work: d.work, pres: d.pres, over: d.over}
}

// kindRank orders what a call makes by how much it costs.
func kindRank(k made) int {
	switch k {
	case madeFresh:
		return 4
	case madeGrown:
		return 3
	case madeEntries:
		return 2
	case madeShared:
		return 1
	}
	return 0
}

// resolve gives, for the values a call got, the work rule and the kind of the most expensive overload that fits
// them. It says false when none fits, which is a call the library refuses.
func (x *dynamic) resolve(args []ref.Val) (workRule, made, string, bool) {
	var kind made
	var rules []workRule
	first := ""
	found := false
	for _, o := range x.overloads {
		if !fitsRuntime(o, args) {
			continue
		}
		if !found {
			first = o.ID() // the library runs the first that fits, and the run is priced as that one
		}
		found = true
		k, known := x.table[o.ID()]
		if !known {
			k = madeFresh // an overload that is not on the table is charged as the most it could make
		}
		if kindRank(k) > kindRank(kind) {
			kind = k
		}
		if r, ok := x.work[o.ID()]; ok {
			rules = append(rules, r)
		}
	}
	if !found {
		return nil, madeFresh, "", false
	}
	switch len(rules) {
	case 0:
		return nil, kind, first, true
	case 1:
		return rules[0], kind, first, true
	}
	return func(a []ref.Val, limit uint64) uint64 {
		var most uint64
		for _, r := range rules {
			most = max(most, r(a, limit))
		}
		return most
	}, kind, first, true
}

// resolvedCall is a call as the cost tracker is told of it: the function, and the overload the values were found to be.
type resolvedCall struct{ function, overload string }

func (r resolvedCall) Function() string   { return r.function }
func (r resolvedCall) OverloadID() string { return r.overload }

// track tells the library's cost tracker what a call cost, as the library does for the calls it runs itself. The nodes
// of this package that run a call themselves must do so, or the call would cost nothing.
func track(f *interpreter.ExecutionFrame, id int64, call interpreter.InterpretableCall, overload string, args []ref.Val, out ref.Val) {
	costs := f.CostTracker()
	if costs == nil {
		return
	}
	var as cost.Call = call
	if call.OverloadID() == "" && overload != "" {
		as = resolvedCall{call.Function(), overload}
	}
	costs.EvalVarArgs(f, id, as, args, out)
}

// fitsRuntime says whether the values are of the kinds an overload takes, as the library asks it.
func fitsRuntime(o *decls.OverloadDecl, args []ref.Val) bool {
	want := o.ArgTypes()
	if len(want) != len(args) {
		return false
	}
	for i, t := range want {
		if !t.IsAssignableRuntimeType(args[i]) {
			return false
		}
	}
	return true
}

// bound is the implementation of a call: by its overload id, or by its name when the function has a single one.
func (d *decorating) bound(n interpreter.InterpretableCall) (*functions.Overload, bool) {
	if b, ok := d.over[n.OverloadID()]; ok {
		return b, true
	}
	if b, ok := d.bindings[n.OverloadID()]; ok {
		return b, true
	}
	b, ok := d.bindings[n.Function()]
	return b, ok
}

// call replaces a call by the one that charges the meter, and runs the package's own checks first where it has them.
func (d *decorating) call(n interpreter.InterpretableCall) (interpreter.InterpretableV2, error) {
	kind, known := d.table[n.OverloadID()]
	if n.OverloadID() == "" && len(n.Args()) > 0 {
		if node, ok := d.dynamicCall(n); ok {
			return node, nil
		}
	}
	if node, ok := d.special(n, kind, known); ok {
		return node, nil
	}
	rule, hasRule := d.work[n.OverloadID()]
	pre, hasPre := d.pres[n.OverloadID()]
	_, overridden := d.over[n.OverloadID()]
	if hasRule || hasPre || overridden {
		if bound, ok := d.bound(n); ok {
			return &meteredWork{InterpretableCall: n, rule: rule, bound: bound, kind: kind, pre: pre}, nil
		}
	}
	if !known {
		if n.OverloadID() != "" {
			return nil, fmt.Errorf("the overload %s is not on the table of functions", n.OverloadID())
		}
		kind = madeFresh // a call that was not matched to an overload is charged as the most it could make
	}
	return &meteredCall{InterpretableCall: n, kind: kind}, nil
}

// special is a call that has a node of its own: equality, a regular expression, a sort by keys, an operator.
func (d *decorating) special(n interpreter.InterpretableCall, kind made, known bool) (interpreter.InterpretableV2, bool) {
	switch {
	case (n.Function() == "_==_" || n.Function() == "_!=_") && len(n.Args()) == 2:
		return &meteredEqual{InterpretableCall: n}, true
	case isPatternFunction(n.Function()):
		if call, ok := d.regex(n, kind); ok {
			return call, true
		}
	case n.Function() == "@sortByAssociatedKeys" && len(n.Args()) == 2:
		return &meteredWork{InterpretableCall: n, rule: d.work["list_int_sort"], bound: stableSortBinding(), kind: madeEntries}, true
	case d.operators[n.Function()]:
		if bound, ok := d.bound(n); ok {
			return &meteredOp{InterpretableCall: n, bound: bound, kind: kind, known: known}, true
		}
	}
	return nil, false
}

// dynamicCall is a call that is dispatched when it runs, charged as what it turns out to be. Equality and the
// operators are run by their own nodes, which resolve the same way.
func (d *decorating) dynamicCall(n interpreter.InterpretableCall) (interpreter.InterpretableV2, bool) {
	name := n.Function()
	if (name == "_==_" || name == "_!=_") && len(n.Args()) == 2 {
		return nil, false
	}
	dyn := d.dynamicFor(name)
	bound, ok := d.bindings[name]
	if dyn == nil || !ok || bound.NonStrict {
		return nil, false
	}
	if d.operators[name] {
		return &meteredOp{InterpretableCall: n, bound: bound, dyn: dyn}, true
	}
	w := &meteredWork{InterpretableCall: n, bound: bound, dyn: dyn}
	if isPatternFunction(name) && name != "matches" {
		w.pre = d.regexCheck(name)
	}
	if name == "matches" {
		w.bound = d.matchesBinding()
	}
	return w, true
}

// matchesBinding is text.matches(pattern) with the bound on its work.
func (d *decorating) matchesBinding() *functions.Overload {
	return &functions.Overload{Binary: func(text, pattern ref.Val) ref.Val {
		matched, err := matchesWith([]ref.Val{text, pattern}, d.find, d.limits)
		if err != nil {
			return types.WrapErr(err)
		}
		return types.Bool(matched)
	}}
}

// meteredCall charges the meter for what one call made.
type meteredCall struct {
	interpreter.InterpretableCall
	kind made
}

func (c *meteredCall) Eval(a interpreter.Activation) ref.Val {
	return interpreter.EvalActivation(a, c.Exec)
}

func (c *meteredCall) Exec(f *interpreter.ExecutionFrame) ref.Val {
	v := c.InterpretableCall.Exec(f)
	if c.kind == madeFixed || c.kind == madeShared || isFailure(v) {
		return v
	}
	m := meterOf(f)
	if m == nil {
		return v
	}
	var made uint64
	if joined, ok := v.(*appendList); ok {
		made = joined.made // a list joined to another: what the join added, not the whole list again
	} else {
		made = weighKind(v, m.left(), c.kind)
	}
	if err := m.charge(made, 0); err != nil {
		return types.WrapErr(err)
	}
	return v
}

// meteredMake charges the meter for the list or map that a literal makes.
type meteredMake struct {
	interpreter.InterpretableConstructor
	bytes uint64
}

func (c *meteredMake) Eval(a interpreter.Activation) ref.Val {
	return interpreter.EvalActivation(a, c.Exec)
}

func (c *meteredMake) Exec(f *interpreter.ExecutionFrame) ref.Val {
	m := meterOf(f)
	if m != nil {
		if err := m.charge(c.bytes, 0); err != nil {
			return types.WrapErr(err)
		}
	}
	out := c.InterpretableConstructor.Exec(f)
	if mapper, ok := out.(traits.Mapper); ok && m != nil && !isFailure(out) {
		// Making a map reads every key to place it, and a key may be as long as a text.
		var read uint64
		for it := mapper.Iterator(); it.HasNext() == types.True; {
			if k, ok := it.Next().(types.String); ok {
				read = satAdd(read, uint64(len(k)))
			}
		}
		if err := m.charge(0, read/sizeBytesPerStep); err != nil {
			return types.WrapErr(err)
		}
	}
	return out
}

// meteredEqual compares two values and charges the meter a step for each byte the comparison may look at.
type meteredEqual struct {
	interpreter.InterpretableCall
}

func (c *meteredEqual) Eval(a interpreter.Activation) ref.Val {
	return interpreter.EvalActivation(a, c.Exec)
}

func (c *meteredEqual) Exec(f *interpreter.ExecutionFrame) ref.Val {
	args := c.Args()
	l := args[0].Exec(f)
	if isFailure(l) {
		return l
	}
	r := args[1].Exec(f)
	if isFailure(r) {
		return r
	}
	if m := meterOf(f); m != nil {
		if err := m.charge(0, compareSteps(l, r, m.stepsLeft())); err != nil {
			return types.WrapErr(err)
		}
	}
	eq := types.Equal(l, r)
	if c.Function() == "_!=_" {
		eq = types.Bool(eq != types.True)
	}
	track(f, c.ID(), c.InterpretableCall, "", []ref.Val{l, r}, eq)
	return eq
}

// isFailure is whether a value is an error or unknown, which a call passes on untouched.
func isFailure(v ref.Val) bool {
	return types.IsError(v) || types.IsUnknown(v)
}

// compareSteps is what comparing two values costs: one step for numbers, flags and times, and the smaller of the two
// sizes for text, bytes, lists and maps, since a comparison stops at the end of the shorter.
func compareSteps(l, r ref.Val, limit uint64) uint64 {
	switch l.(type) {
	case types.String, types.Bytes, traits.Lister, traits.Mapper:
		return max(1, min(weigh(l, limit), weigh(r, limit)))
	}
	return 1
}

// workRule says how many steps (bytes compared) a call that compares values with each other may take, from its
// arguments: the work grows with the size of what is compared, so it is charged before the call runs.
type workRule func(args []ref.Val, limit uint64) uint64

// workRules are the overloads that compare each item of a list with the items of another, or with every item of
// itself, keyed by overload id. Deep values make one comparison as long as the values are, so the work of each is
// counted in the bytes of the values it goes through.
func workRules() map[string]workRule {
	pairs := func(a []ref.Val, limit uint64) uint64 {
		return satAdd(satMul(listLen(a[0]), weigh(a[1], limit)), satMul(listLen(a[1]), weigh(a[0], limit)))
	}
	oneWay := func(a []ref.Val, limit uint64) uint64 { return satMul(listLen(a[0]), weigh(a[1], limit)) }
	itself := func(a []ref.Val, limit uint64) uint64 { return satMul(listLen(a[0]), weigh(a[0], limit)) }
	scan := func(a []ref.Val, limit uint64) uint64 { return weigh(a[len(a)-1], limit) }
	sorting := func(a []ref.Val, limit uint64) uint64 {
		return satMul(weigh(a[0], limit), unsigned(bits.Len64(listLen(a[0])))+1)
	}
	out := map[string]workRule{
		"list_sets_equivalent_list": pairs, "list_sets_contains_list": oneWay, "list_sets_intersects_list": oneWay,
		"list_distinct": itself, "list_hasAll_list": oneWay, "list_hasAny_list": oneWay, "list_hasOnly_list": oneWay,
		"list_hasExactly_list": pairs, "in_list": scan,
	}
	for _, id := range []string{"list_bool_sort", "list_bytes_sort", "list_double_sort", "list_google.protobuf.Duration_sort",
		"list_google.protobuf.Timestamp_sort", "list_int_sort", "list_string_sort", "list_uint_sort"} {
		out[id] = sorting
	}
	return out
}

// listLen is how many items a list has, or 0 for a value that is not a list.
func listLen(v ref.Val) uint64 {
	if l, ok := v.(traits.Sizer); ok {
		if n, ok := l.Size().(types.Int); ok && n > 0 {
			return uint64(n)
		}
	}
	return 0
}

// satMul multiplies without overflowing.
func satMul(a, b uint64) uint64 {
	hi, lo := bits.Mul64(a, b)
	if hi != 0 {
		return math.MaxUint64
	}
	return lo
}

// meteredWork is a call whose work is charged, from its arguments, before it runs: it evaluates its arguments, charges
// the steps, and then calls the implementation itself.
type meteredWork struct {
	interpreter.InterpretableCall
	rule  workRule
	pre   preCheck // refuses the call before it runs, or nil
	bound *functions.Overload
	kind  made
	dyn   *dynamic // set when the overload is only known when the call runs
}

func (c *meteredWork) Eval(a interpreter.Activation) ref.Val {
	return interpreter.EvalActivation(a, c.Exec)
}

func (c *meteredWork) Exec(f *interpreter.ExecutionFrame) ref.Val {
	args, failed := evalArgs(f, c.Args())
	if failed != nil {
		return failed
	}
	m := meterOf(f)
	rule, kind, overload, bound, pre, fits := c.plan(args)
	if !fits {
		return labelled(c.ID(), invoke(c.bound, args)) // the library says why no overload takes these
	}
	if pre != nil {
		if err := pre(args, m); err != nil {
			return labelled(c.ID(), types.WrapErr(err))
		}
	}
	if m != nil && rule != nil {
		if err := m.charge(0, rule(args, m.stepsLeft())); err != nil {
			return types.WrapErr(err)
		}
	}
	out := labelled(c.ID(), invoke(bound, args))
	track(f, c.ID(), c.InterpretableCall, overload, args, out)
	if m != nil && kind != madeFixed && kind != madeShared && !isFailure(out) {
		if err := m.charge(weighKind(out, m.left(), kind), 0); err != nil {
			return types.WrapErr(err)
		}
	}
	return out
}

// plan is what a call is to be run as, for the values it got: for a call whose overload is only known now, the overload
// the values fit, with its work rule, its kind, its check and its own implementation if it has one.
func (c *meteredWork) plan(args []ref.Val) (rule workRule, kind made, overload string, bound *functions.Overload, pre preCheck, fits bool) {
	rule, kind, bound, pre = c.rule, c.kind, c.bound, c.pre
	if c.dyn == nil {
		return rule, kind, "", bound, pre, true
	}
	rule, kind, overload, fits = c.dyn.resolve(args)
	if !fits {
		return nil, kind, "", bound, nil, false
	}
	if p, ok := c.dyn.pres[overload]; ok && pre == nil {
		pre = p
	}
	if o, ok := c.dyn.over[overload]; ok {
		bound = o
	}
	return rule, kind, overload, bound, pre, true
}

// labelled says which part of the expression an error came from, as the library does for the calls it runs itself.
// The error is copied first: the library keeps one error for a call that no overload takes.
func labelled(id int64, v ref.Val) ref.Val {
	if e, ok := v.(*types.Err); ok && e.NodeID() == 0 {
		return types.LabelErrNode(id, types.WrapErr(e))
	}
	return v
}

// evalArgs runs the operands of a call, and gives the first that failed (an error or unknown), which the call passes on.
func evalArgs(f *interpreter.ExecutionFrame, nodes []interpreter.InterpretableV2) ([]ref.Val, ref.Val) {
	args := make([]ref.Val, len(nodes))
	for i, n := range nodes {
		args[i] = n.Exec(f)
		if isFailure(args[i]) {
			return nil, args[i]
		}
	}
	return args, nil
}

// invoke calls an implementation with its operands.
func invoke(bound *functions.Overload, args []ref.Val) ref.Val {
	switch {
	case bound.OperandTrait != 0 && len(args) > 0 && !args[0].Type().HasTrait(bound.OperandTrait):
		return types.NoSuchOverloadErr() // the implementation would fail on it, not answer
	case len(args) == 1 && bound.Unary != nil:
		return bound.Unary(args[0])
	case len(args) == 2 && bound.Binary != nil:
		return bound.Binary(args[0], args[1])
	case bound.Function != nil:
		return bound.Function(args...)
	}
	return types.NoSuchOverloadErr()
}

// bindingsByID gives the implementation of every overload of the environment, by overload id.
func bindingsByID(env *cel.Env) map[string]*functions.Overload {
	out := map[string]*functions.Overload{}
	for _, fn := range env.Functions() {
		bs, err := fn.Bindings()
		if err != nil {
			continue
		}
		for _, b := range bs {
			out[b.Operator] = b
		}
	}
	return out
}

// regex is a call of a function that runs a regular expression, as a call that refuses the work that is too long, with
// the pattern the expression was checked with, before the match starts.
func (d *decorating) regex(n interpreter.InterpretableCall, kind made) (*meteredWork, bool) {
	name := n.Function()
	if name == "matches" {
		bound := &functions.Overload{Binary: func(text, pattern ref.Val) ref.Val {
			matched, err := matchesWith([]ref.Val{text, pattern}, d.find, d.limits)
			if err != nil {
				return types.WrapErr(err)
			}
			return types.Bool(matched)
		}}
		return &meteredWork{InterpretableCall: n, bound: bound, kind: kind}, true
	}
	bound, ok := d.bound(n)
	if !ok {
		return nil, false
	}
	return &meteredWork{InterpretableCall: n, pre: d.regexCheck(name), bound: bound, kind: kind}, true
}

// regexCheck is the check made before a function that runs a regular expression.
func (d *decorating) regexCheck(name string) preCheck {
	return func(args []ref.Val, m *meter) error {
		if err := regexWork(name, args, d.find, d.limits); err != nil {
			return err
		}
		if name == "regex.extractAll" || name == "regex.replace" {
			return d.chargeMatches(args, m)
		}
		return nil
	}
}

// matchBytes is the working space of the library for each match it makes a piece of text for: the bounds of the match,
// its groups, and the text, as measured.
const matchBytes = 96

// chargeMatches counts the matches of a call that makes a piece for each, as far as the memory left allows, and charges
// their working space before the library makes them, so a text with a million matches is refused before the library
// starts. The count itself makes only the bounds of the matches, about forty bytes for each.
func (d *decorating) chargeMatches(args []ref.Val, m *meter) error {
	if m == nil || len(args) < 2 {
		return nil
	}
	text, ok1 := args[0].(types.String)
	pattern, ok2 := args[1].(types.String)
	if !ok1 || !ok2 {
		return nil
	}
	compiled, ok := d.find(string(pattern))
	if !ok {
		return nil
	}
	found := compiled.re.FindAllStringIndex(string(text), len(text)+1)
	return m.charge(uint64(len(found))*matchBytes, 0)
}

// withRegexChecks adds the regular expression functions, by the ids of their overloads, to the checks.
func withRegexChecks(pres map[string]preCheck, d *decorating) map[string]preCheck {
	for _, fn := range []string{"regex.extract", "regex.extractAll", "regex.replace"} {
		if decl, ok := d.fns[fn]; ok {
			for _, o := range decl.OverloadDecls() {
				pres[o.ID()] = d.regexCheck(fn)
			}
		}
	}
	return pres
}
