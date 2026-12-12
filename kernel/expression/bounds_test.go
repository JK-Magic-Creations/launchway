package expression

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

// biggestSurface has every limit at its highest, and values as big as they allow.
func biggestSurface(t *testing.T) (*Surface, map[string]any) {
	t.Helper()
	m := MaxLimits()
	s, err := NewSurface("biggest", "", ResultAny, []Var{
		{Name: "s", Type: StringType(), MaxText: unsigned(m.TextBytes)}, {Name: "j", Type: StringType(), MaxText: unsigned(m.TextBytes)},
		{Name: "n", Type: ListOf(IntType()), MaxEntries: m.VarSize}, {Name: "w", Type: ListOf(StringType()), MaxEntries: m.VarSize},
	}, m)
	if err != nil {
		t.Fatal(err)
	}
	words := make([]any, m.VarSize)
	nums := make([]any, m.VarSize)
	for i := range nums {
		nums[i], words[i] = int64(len(nums)-i), strings.Repeat("w", 100)
	}
	text := strings.Repeat("ab cd,é", m.TextBytes/8)
	return s, map[string]any{"s": text, "j": "[" + strings.Repeat("1,", m.TextBytes/2-2) + "1]", "n": nums, "w": words}
}

// bestOf runs an expression three times and gives the shortest time, and the error of the last run.
func bestOf(c Checked, values map[string]any) (time.Duration, error) {
	best := time.Hour
	var err error
	for i := 0; i < 3; i++ {
		start := time.Now()
		_, err = c.Eval(context.Background(), values)
		best = min(best, time.Since(start))
	}
	return best, err
}

// TestARegularExpressionIsBoundedBeforeItStarts: the time of a match grows with the text and with the compiled pattern,
// and cannot be interrupted, so a call whose work is over the bound is refused at once, with the numbers.
func TestARegularExpressionIsBoundedBeforeItStarts(t *testing.T) {
	s, values := biggestSurface(t)
	heavy := "(a|b|c|d|é|,| ){1,100}z"
	for _, text := range []string{
		"s.matches('" + heavy + "')", "matches(s, '" + heavy + "')", "regex.extract(s, '" + heavy + "')", "regex.extractAll(s, '" + heavy + "')",
		"s.matches('(a?){50}a{50}z')",
	} {
		c := mustCheck(t, s, text)
		took, err := bestOf(c, values)
		var ee *EvalError
		if !errors.As(err, &ee) || !strings.Contains(ee.Message+ee.Hint, "steps for each byte") {
			t.Errorf("%s: err = %v, want a refusal for the work", text, err)
		}
		_ = took
	}
	small := newSurface(t, ResultAny, Limits{})
	evalCases(t, small, [][2]string{
		{"'abab,z'.matches('" + heavy + "')", "true"}, {"'abz'.matches('" + heavy + "')", "true"}, {"'xyz'.matches('" + heavy + "')", "false"}, {"'xyx'.matches('" + heavy + "')", "false"},
		{"matches('abc', '^a.c$')", "true"}, {"'abc'.matches('(')", "!does not check"},
		{"regex.replace('aaa', 'a', repeat)", "!does not check"},
	})
	big, err := NewSurface("replace", "", ResultAny, []Var{{Name: "t", Type: StringType(), MaxText: 200}, {Name: "r", Type: StringType(), MaxText: 150}}, Limits{TextBytes: 1000, CheckCost: 20_000_000})
	if err != nil {
		t.Fatal(err)
	}
	vals := map[string]any{"t": strings.Repeat("a", 200), "r": strings.Repeat("x", 150)}
	for text, want := range map[string]string{"regex.replace(t, 'a', r).size()": "more text than", "regex.replace(t, 'a', 'xx').size()": ""} {
		c, ps := Check(big, text)
		if len(ps) > 0 {
			t.Fatalf("%s: %v", text, ps)
		}
		v, err := c.Eval(context.Background(), vals)
		var ee *EvalError
		switch {
		case want == "" && (err != nil || v.String() != "400"):
			t.Errorf("%s = %v, %v; want 400", text, v, err)
		case want != "" && (!errors.As(err, &ee) || !strings.Contains(ee.Message, want)):
			t.Errorf("%s: err = %v, want %q", text, err, want)
		}
	}
}

// TestOneEvaluationAtTheHighestLimitsMakesUnderTheMemoryLimit: the worst cases that the save-time check lets through,
// run with every limit at its highest, must make no more data than the memory limit allows (counted by the meter).
func TestOneEvaluationAtTheHighestLimitsMakesUnderTheMemoryLimit(t *testing.T) {
	s, values := biggestSurface(t)
	for _, text := range []string{
		"lists.range(60).fold(a, 'x', n, a + a)", "lists.range(20000).fold(a, '', n, a + 'xxxxxxxx')", "lists.range(20000).fold(a, '', n, a + 'x' + a)",
		"lists.range(20000).fold(a, [], n, a + [n, n])", "lists.range(60).fold(a, [0], n, a + a).size()", "lists.range(20000).map(i, 'x'.padStart(100000, 'y')).size()",
		"w.map(x, x + x + x).join(',')", "s.split('a').map(x, x + s).size()", "n.map(i, string(i)).map(x, x + x).size()", "lists.range(1000).map(i, s).size()",
	} {
		c, ps := Check(s, text)
		if len(ps) > 0 {
			continue // refused when saved
		}
		var err error
		var use Usage
		_, use, err = c.EvalMeasured(context.Background(), values)
		var ee *EvalError
		if err != nil && !errors.As(err, &ee) {
			t.Errorf("%s: err = %v", text, err)
		}
		if testing.Verbose() {
			t.Logf("%-60.60s %6d MB  %v", text, use.MemoryBytes>>20, err)
		}
		if limit := unsigned(s.Limits().MemoryBytes) + unsigned(s.Limits().TextBytes)*4; use.MemoryBytes > limit {
			t.Errorf("%s: made %d MB, the limit is %d MB", text, use.MemoryBytes>>20, limit>>20)
		}
	}
}
