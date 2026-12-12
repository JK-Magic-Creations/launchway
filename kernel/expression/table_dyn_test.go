package expression

import (
	"context"
	"testing"
)

// TestEveryOverloadIsChargedTheSameThroughDyn: each overload of the table that can be called with values written out is
// called twice, with its operands typed and with each wrapped in dyn (which makes the library choose the overload only
// when the call runs), and what the two are charged, in bytes made and steps taken, is the same. A call that goes
// through dyn is therefore not a way round the account.
func TestEveryOverloadIsChargedTheSameThroughDyn(t *testing.T) {
	h, skipped, err := newHarness(Limits{}, sizing{text: 3000, entries: 200})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("%d overloads probed, %d names not (no call can be written for them): %v", len(h.probes), len(skipped), skipped)
	checkEverySkipIsListed(t, h, skipped)
	if len(h.probes) < 200 {
		t.Fatalf("only %d overloads could be probed", len(h.probes))
	}
	compared := 0
	for _, z := range []sizing{smallSizing, {text: 2500, entries: 150}} {
		for _, p := range h.probes {
			typedText, values := h.call(p, false, z)
			dynText, _ := h.call(p, true, z)
			typed, ps1 := Check(h.s, typedText)
			dynamic, ps2 := Check(h.s, dynText)
			if len(ps1) > 0 || len(ps2) > 0 {
				continue // refused when saved, in one form or both: there is nothing to run
			}
			_, u1, e1 := typed.EvalMeasured(context.Background(), values)
			_, u2, e2 := dynamic.EvalMeasured(context.Background(), values)
			if (e1 == nil) != (e2 == nil) {
				t.Errorf("%s: typed gives %v and through dyn gives %v", p.id, e1, e2)
				continue
			}
			compared++
			if !within(u1.MemoryBytes, u2.MemoryBytes, 64) || !within(u1.Steps, u2.Steps, 4) {
				t.Errorf("%s (%s) at %v: typed is charged %d bytes and %d steps, through dyn %d bytes and %d steps", p.id, typedText, z, u1.MemoryBytes, u1.Steps, u2.MemoryBytes, u2.Steps)
			}
		}
	}
	t.Logf("%d overloads compared", compared)
	if compared < 150 {
		t.Errorf("only %d overloads could be compared", compared)
	}
}

// notProbed are the overloads that no call can be written for from their declaration alone, each with why it is not
// compared through dyn by the generated part of the test. An overload that is not probed and not on this list, or on the
// list of the pairs below, fails the test, so a function added to the table cannot be skipped without a reason being written.
var notProbed = map[string]string{
	"logical_and":                      "&&, || and ?: do not choose an overload by the kind of their operands: they have one, and each operand is a bool or an error",
	"logical_or":                       "same as logical_and",
	"conditional":                      "same as logical_and: the condition is a bool and the other two are returned as they are",
	"not_strictly_false":               "an internal form of the macros that walk a list, taking one bool",
	"__not_strictly_false__":           "same as not_strictly_false",
	"cel_block_list":                   "an internal form for the sharing of a value between parts of an expression: never written by an author",
	"keyread_A":                        "added by this package to the key of an index, never written; the index with a key from dyn is compared through index_map and the others",
	"ordered_list":                     "an internal form of the sets macros, not called by an author",
	"ordered_map":                      "same as ordered_list",
	"list_group_keys":                  "reached only through the groupBy macro, which writes the call itself; the macro with its keys from dyn is in the pairs below",
	"list_int_sortByAssociatedKeys":    "reached only through the sortBy macro; see the pairs below",
	"list_uint_sortByAssociatedKeys":   "same as list_int_sortByAssociatedKeys, for keys of another kind",
	"list_double_sortByAssociatedKeys": "same as list_int_sortByAssociatedKeys, for keys of another kind",
	"list_bool_sortByAssociatedKeys":   "same as list_int_sortByAssociatedKeys, for keys of another kind",
	"list_string_sortByAssociatedKeys": "same as list_int_sortByAssociatedKeys, for keys of another kind",
	"list_bytes_sortByAssociatedKeys":  "same as list_int_sortByAssociatedKeys, for keys of another kind",
	"list_google.protobuf.Duration_sortByAssociatedKeys":  "same as list_int_sortByAssociatedKeys, for keys of another kind",
	"list_google.protobuf.Timestamp_sortByAssociatedKeys": "same as list_int_sortByAssociatedKeys, for keys of another kind",
	"optional_none": "optional.none() has no operand to wrap in dyn",
}

// dynPairs are calls that the generator cannot write (they take or give an optional, or are written as macros), each as
// it is written typed and with its operands in dyn, with the overloads they cover.
var dynPairs = []struct {
	covers     []string
	typed, dyn string
}{
	{[]string{"optional_of"}, "optional.of('x')", "optional.of(dyn('x'))"},
	{[]string{"optional_ofNonZeroValue"}, "optional.ofNonZeroValue('x')", "optional.ofNonZeroValue(dyn('x'))"},
	{[]string{"optional_hasValue"}, "optional.of('x').hasValue()", "optional.of(dyn('x')).hasValue()"},
	{[]string{"optional_value"}, "optional.of('x').value()", "dyn(optional.of('x')).value()"},
	{[]string{"optional_orValue_value"}, "optional.none().orValue('x')", "optional.none().orValue(dyn('x'))"},
	{[]string{"optional_or_optional"}, "optional.none().or(optional.of('x'))", "optional.none().or(dyn(optional.of('x')))"},
	{[]string{"optional_unwrap"}, "optional.unwrap([optional.of('x'), optional.none()])", "optional.unwrap(dyn([optional.of('x'), optional.none()]))"},
	{[]string{"optional_unwrapOpt"}, "[optional.of('x'), optional.none()].unwrapOpt()", "dyn([optional.of('x'), optional.none()]).unwrapOpt()"},
	{[]string{"optional_list_index_int"}, "optional.of(['x', 'y'])[1]", "optional.of(dyn(['x', 'y']))[dyn(1)]"},
	{[]string{"optional_map_index_value"}, "optional.of({'a': 'x'})['a']", "optional.of(dyn({'a': 'x'}))[dyn('a')]"},
	{[]string{"optional_list_optindex_optional_int"}, "optional.of(['x', 'y'])[?1]", "optional.of(dyn(['x', 'y']))[?dyn(1)]"},
	{[]string{"optional_map_optindex_optional_value"}, "optional.of({'a': 'x'})[?'a']", "optional.of(dyn({'a': 'x'}))[?dyn('a')]"},
	{[]string{"optional_hasValue_value"}, "{'a': 'x'}.?a.hasValue()", "dyn({'a': 'x'}).?a.hasValue()"},
	{[]string{"select_optional_field"}, "{'a': 'x'}.?a", "dyn({'a': 'x'}).?a"},
	{[]string{"type"}, "type('x')", "type(dyn('x'))"},
	{[]string{"list_group_keys"}, "['a', 'bb', 'c'].groupBy(x, size(x))", "dyn(['a', 'bb', 'c']).groupBy(x, size(x))"},
	{[]string{"list_int_sortByAssociatedKeys"}, "['a', 'bb', 'c'].sortBy(x, size(x))", "dyn(['a', 'bb', 'c']).sortBy(x, dyn(size(x)))"},
}

// checkEverySkipIsListed fails for an overload that the generator could not write a call for and that has no reason or
// pair, and for a reason or pair that is no longer needed.
func checkEverySkipIsListed(t *testing.T, h *harness, skipped []string) {
	t.Helper()
	probed := map[string]bool{}
	for _, p := range h.probes {
		probed[p.id] = true
	}
	covered := map[string]bool{}
	for _, d := range dynPairs {
		for _, id := range d.covers {
			covered[id] = true
		}
	}
	for _, id := range skipped {
		if probed[id] {
			continue // written under another of its names
		}
		if _, ok := notProbed[id]; !ok && !covered[id] {
			t.Errorf("%s is not compared through dyn and has no reason in notProbed and no pair in dynPairs", id)
		}
	}
	for id := range notProbed {
		if probed[id] {
			t.Errorf("%s is compared by the generator, so its reason in notProbed is stale", id)
		}
	}
}

// TestTheCallsTheGeneratorCannotWriteAreChargedTheSameThroughDyn: the pairs of dynPairs, each typed and through dyn.
func TestTheCallsTheGeneratorCannotWriteAreChargedTheSameThroughDyn(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	for _, d := range dynPairs {
		typed, ps1 := Check(s, d.typed)
		dynamic, ps2 := Check(s, d.dyn)
		if len(ps1) > 0 || len(ps2) > 0 {
			t.Errorf("%v: %v %v", d.covers, ps1, ps2)
			continue
		}
		_, u1, e1 := typed.EvalMeasured(context.Background(), nil)
		_, u2, e2 := dynamic.EvalMeasured(context.Background(), nil)
		if (e1 == nil) != (e2 == nil) || !within(u1.MemoryBytes, u2.MemoryBytes, 64) || !within(u1.Steps, u2.Steps, 8) {
			t.Errorf("%v (%s): typed gives %v with %d bytes and %d steps, through dyn %v with %d and %d", d.covers, d.typed, e1, u1.MemoryBytes, u1.Steps, e2, u2.MemoryBytes, u2.Steps)
		}
	}
}

// within says whether two charges are the same within a small difference (the wrapping in dyn is itself a call).
func within(a, b, slack uint64) bool {
	if a > b {
		a, b = b, a
	}
	return b-a <= slack+a/10
}
