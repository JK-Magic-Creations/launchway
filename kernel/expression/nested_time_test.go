package expression

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"testing"
	"time"
)

// nestedSurface has two lists of lists, each at the most entries the highest limits allow, whose inner lists are alike
// except in their last item: the worst case for every function that compares each item with each other item, because
// each comparison reads the whole of the shared start before it sees a difference.
func nestedSurface(t *testing.T) (*Surface, map[string]any) {
	t.Helper()
	m := MaxLimits()
	m.VarSize = 350
	s, err := NewSurface("nested", "", ResultAny, []Var{
		{Name: "a", Type: ListOf(ListOf(IntType())), MaxEntries: m.VarSize}, {Name: "b", Type: ListOf(ListOf(IntType())), MaxEntries: m.VarSize},
		{Name: "ja", Type: StringType(), MaxText: unsigned(m.StringBytes)}, {Name: "jb", Type: StringType(), MaxText: unsigned(m.StringBytes)},
	}, m)
	if err != nil {
		t.Fatal(err)
	}
	side := func(shift int64) []any {
		out := make([]any, 350)
		for i := range out {
			inner := make([]any, 350)
			for j := range inner {
				inner[j] = int64(1)
			}
			inner[349] = int64(i) + shift
			out[i] = inner
		}
		return out
	}
	text := func(l []any) string {
		parts := make([]string, len(l))
		for i, row := range l {
			nums := make([]string, 0, 350)
			for _, n := range asType[[]any](t, row) {
				nums = append(nums, strconv.FormatInt(asType[int64](t, n), 10))
			}
			parts[i] = "[" + strings.Join(nums, ",") + "]"
		}
		return "[" + strings.Join(parts, ",") + "]"
	}
	a, b := side(0), side(10_000)
	return s, map[string]any{"a": a, "b": b, "ja": text(a), "jb": text(b)}
}

// TestNestedComparisonsAreBounded: the functions that compare every item with every other, on nested lists, are
// refused before they start or finish within the bound for one call, and the refusal is as quick.
func TestNestedComparisonsAreBounded(t *testing.T) {
	if underRace() {
		return // under the race detector the bounds of time and memory do not hold; the plain run of the package holds them
	}
	s, values := nestedSurface(t)
	for _, text := range []string{
		"sets.equivalent(a, b)", "sets.contains(a, b)", "sets.intersects(a, b)", "a.distinct().size()", "a.hasAll(b)", "a.hasAny(b)",
		"a.hasOnly(b)", "a.hasExactly(b)", "(b[349] in a)", "a == b", "a.indexOf(b[349])", "a.lastIndexOf(b[349])",
		"(a + b).distinct().size()", "sets.equivalent(json.parse(ja), json.parse(jb))", "sets.contains(json.parse(ja), json.parse(jb))",
		"sets.intersects(json.parse(ja), json.parse(jb))", "json.parse(ja).distinct().size()", "(json.parse(ja) + json.parse(jb)).distinct().size()",
		"json.parse(ja).hasAll(json.parse(jb))", "json.parse(ja).hasAny(json.parse(jb))", "json.parse(ja).hasOnly(json.parse(jb))", "json.parse(ja).hasExactly(json.parse(jb))",
		"json.parse(ja) == json.parse(jb)", "json.parse(ja).indexOf(json.parse(jb)[349])", "json.parse(jb)[349] in json.parse(ja)", "dyn(a).distinct().size()", "sets.equivalent(dyn(a), dyn(b))", "a.exists(x, x in b)", "a.sort().size()", "a.flatten().distinct().size()",
	} {
		c, ps := Check(s, text)
		if len(ps) > 0 {
			if testing.Verbose() {
				t.Logf("%-40s refused when saved: %s", text, ps[0].Message)
			}
			continue
		}
		start := time.Now()
		_, err := c.Eval(context.Background(), values)
		took := time.Since(start)
		var ee *EvalError
		if err != nil && !errors.As(err, &ee) {
			t.Errorf("%s: err = %v", text, err)
		}
		if testing.Verbose() {
			t.Logf("%-40s %8.1f ms  %v", text, float64(took.Microseconds())/1000, err)
		}
		if overBound(took, 2*callBound) {
			t.Errorf("%s: took %v (err %v), the bound for one call is %v", text, took, err, callBound)
		}
	}
}
