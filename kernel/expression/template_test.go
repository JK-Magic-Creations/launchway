package expression

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func renderTemplate(t *testing.T, s *Surface, text string) (string, error) {
	t.Helper()
	c, ps := Template(s, text)
	if len(ps) > 0 {
		t.Fatalf("Template(%q): %v", text, ps)
	}
	return c.Eval(context.Background(), testValues())
}

func TestTemplateRendersSegments(t *testing.T) {
	s := newSurface(t, ResultString, Limits{})
	cases := []struct{ text, want string }{
		{"no segments at all", "no segments at all"},
		{"", ""},
		{"branch: ${{ branch }}", "branch: release/1.2"},
		{"${{branch}}${{ count }}${{ count > 1 }}", "release/1.23true"},
		{"a ${{ 'x' }} b ${{ 1.5 }} c ${{ 2.0 }} d ${{ 7u }}", "a x b 1.5 c 2 d 7"},
		{"é ${{ branch.size() }} ü", "é 11 ü"},
		{"${{ {'a': {'b': 1}}.a.b }}", "1"},
		{"${{ {'a': 1}.a }}${{ {'a': {'b': 2}} == {'a': {'b': 2}} }}", "1true"},
		{"${{ '}}' }}", "}}"},
		{`${{ "}} and" }}`, "}} and"},
		{`${{ 'it\'s }}' }}`, "it's }}"},
		{`${{ r'\' + '}}' }}`, `\}}`},
		{`${{ '''a }} "b" ''' }}`, `a }} "b" `},
		{`${{ """a }} 'b' """ }}`, `a }} 'b' `},
		{"${{ tags.join(',') }}", "b,a,c"},
		{"${{ json.encode(tags) }}", `["b","a","c"]`},
		{"${{\n  branch +\n  '!'\n}}", "release/1.2!"},
		{"$${{ branch }}", "${{ branch }}"},
		{"$${{ ${{ branch }} }}", "${{ release/1.2 }}"},
		{"$$${{ branch }}", "$${{ branch }}"},
		{"$ {{ and }} and $$ and {{ ${{ count }} }}", "$ {{ and }} and $$ and {{ 3 }}"},
		{"}} stray ${{ count }} }}", "}} stray 3 }}"},
	}
	for _, c := range cases {
		got, err := renderTemplate(t, s, c.text)
		if err != nil || got != c.want {
			t.Errorf("%q = %q, %v; want %q", c.text, got, err, c.want)
		}
	}
}

func TestTemplateProblemsPointIntoTheWholeText(t *testing.T) {
	s := newSurface(t, ResultString, Limits{})
	cases := []struct {
		name, text string
		line, col  int
		message    string
	}{
		{"unknown value on the first line", "hello ${{ brnch }}", 1, 11, "there is no value or function called brnch"},
		{"after multibyte text", "héllo ✓ ${{ brnch }}", 1, 13, "there is no value or function called brnch"},
		{"on a later line", "line one\nline two ${{ count + }} end", 2, 22, "the expression stops where a value is needed"},
		{"in a later line of a segment", "x ${{ count +\n  nope }}", 2, 3, "there is no value or function called nope"},
		{"second segment", "${{ branch }} and ${{ nope }}", 1, 23, "there is no value or function called nope"},
		{"unterminated", "ok ${{ branch", 1, 4, "never closed"},
		{"unterminated after text with lines", "a\nbb ${{ 'x }}", 2, 4, "never closed"},
		{"unterminated string", "${{ 'abc }} and more", 1, 1, "never closed"},
		{"empty segment", "x ${{ }}", 1, 6, "the expression is empty"},
		{"wrong kind", "${{ tags }}", 1, 4, "text, a number or true or false is needed"},
		{"regex from data", "${{ branch.matches(branch) }}", 1, 20, "written out between quotes"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ps := Template(s, c.text)
			if got != (CheckedTemplate{}) || len(ps) == 0 {
				t.Fatalf("got a template, problems = %v", ps)
			}
			p := ps[0]
			if p.Line != c.line || p.Column != c.col || !strings.Contains(p.Message, c.message) || c.name == "wrong kind" && !strings.Contains(p.Suggestion, "json.encode") {
				t.Errorf("problem = %d:%d %q, want %d:%d %q", p.Line, p.Column, p.Message, c.line, c.col, c.message)
			}
		})
	}
}

func TestTemplateReportsEveryProblem(t *testing.T) {
	s := newSurface(t, ResultString, Limits{})
	_, ps := Template(s, "${{ aa }} ${{ bb }}\n${{ cc }}")
	if len(ps) != 3 || ps[0].Column != 5 || ps[1].Column != 15 || ps[2].Line != 2 {
		t.Errorf("problems = %v", ps)
	}
}

func TestTemplateRuntimeFailuresSayWhere(t *testing.T) {
	s := newSurface(t, ResultString, Limits{})
	_, err := renderTemplate(t, s, "a\n  ${{ build.nothing }}")
	var ee *EvalError
	if !errors.As(err, &ee) || !strings.HasPrefix(ee.Message, "in the ${{ }} at line 2, column 6: the key \"nothing\" is missing") || !strings.Contains(ee.Hint, "orValue") {
		t.Errorf("err = %v", err)
	}
	for _, text := range []string{"${{ 0.0 / 0.0 }}", "${{ 1.0 / 0.0 }}"} {
		if _, err := renderTemplate(t, s, text); !errors.As(err, &ee) || !strings.Contains(ee.Message, "not a finite number") {
			t.Errorf("%s: err = %v", text, err)
		}
	}
	for _, text := range []string{"${{ dyn(tags) }}", "${{ dyn(build) }}", "${{ dyn(null) }}", "${{ dyn(b'x') }}", "${{ dyn(duration('1s')) }}"} {
		if _, err := renderTemplate(t, s, text); !errors.As(err, &ee) || !strings.Contains(ee.Message, "is needed here") || !strings.Contains(ee.Hint, "json.encode") {
			t.Errorf("%s: err = %v", text, err)
		}
	}
}

func TestTemplateStatesAndLimits(t *testing.T) {
	s := newSurface(t, ResultString, Limits{ResultBytes: 40, TextBytes: 300})
	c, ps := Template(s, "${{ branch }}${{ branch }}${{ branch }}${{ branch }}")
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	if _, err := c.Eval(context.Background(), testValues()); !errors.Is(err, ErrLimit) {
		t.Errorf("a long result: err = %v", err)
	}
	if c.Text() != "${{ branch }}${{ branch }}${{ branch }}${{ branch }}" || (CheckedTemplate{}).Text() != "" {
		t.Error("Text")
	}
	if _, err := (CheckedTemplate{}).Eval(context.Background(), nil); err == nil {
		t.Error("the zero template ran")
	}
	if _, ps := Template(s, strings.Repeat("a", 301)); len(ps) == 0 || !strings.Contains(ps[0].Message, "longest allowed is 300") {
		t.Errorf("a long template: %v", ps)
	}
	if _, ps := Template(s, "\xff"); len(ps) == 0 {
		t.Error("invalid UTF-8 was accepted")
	}
	many := strings.Repeat("${{ 1 }}", MaxSegments+1)
	if _, ps := Template(newSurface(t, ResultString, Limits{}), many); len(ps) == 0 || !strings.Contains(ps[0].Message, "segments") {
		t.Errorf("too many segments: %v", ps)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := c.Eval(ctx, testValues()); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled context: err = %v", err)
	}
	if _, err := c.Eval(context.Background(), map[string]any{"nope": 1}); err == nil {
		t.Error("an undeclared value was accepted")
	}
	long := newSurface(t, ResultString, Limits{SourceBytes: 20})
	if _, ps := Template(long, "${{ 'aaaaaaaaaaaaaaaaaaaaaaaaaaaaa' }}"); len(ps) == 0 {
		t.Error("the expression length limit does not apply inside a template")
	}
}

func TestScalarTextRefusesWhatIsNotScalar(t *testing.T) {
	var ee *EvalError
	if _, err := scalarText([]any{}); !errors.As(err, &ee) || !strings.Contains(ee.Hint, "json.encode") {
		t.Errorf("err = %v", err)
	}
}

func repeatSegment(segment string, n int) string {
	return strings.Repeat("${{ "+segment+" }} ", n)
}

// TestSegmentsShareOneCheckCeiling: a hundred segments that are each cheap enough are refused together.
func TestSegmentsShareOneCheckCeiling(t *testing.T) {
	s := newSurface(t, ResultString, Limits{})
	one := "'a'.padStart(100000, 'a').size()"
	if _, ps := Template(s, repeatSegment(one, 1)); len(ps) > 0 {
		t.Fatalf("one segment: %v", ps)
	}
	_, ps := Template(s, repeatSegment(one, 150))
	if len(ps) != 1 || !strings.Contains(ps[0].Message, "together") {
		t.Errorf("problems = %v, want one about the segments together", ps)
	}
}

// TestSegmentsShareOneRunBudget: the text is saved (the ceiling is lifted), and the run stops when the
// segments together have used the budget, not when one segment alone would.
func TestSegmentsShareOneRunBudget(t *testing.T) {
	s, err := NewSurface("budget", "", ResultString, nil, Limits{CheckCost: MaxLimits().CheckCost, RunCost: 1_000_000})
	if err != nil {
		t.Fatal(err)
	}
	c, ps := Template(s, repeatSegment("'a'.padStart(100000, 'a').size()", 60))
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	var err2 error
	bytes := allocatedBy(func() { _, err2 = c.Eval(context.Background(), nil) })
	var ee *EvalError
	if !errors.Is(err2, ErrLimit) || !errors.As(err2, &ee) || !strings.Contains(ee.Message, "in the ${{ }} at line") {
		t.Fatalf("err = %v, want the limit, said at a segment", err2)
	}
	if bytes > 64<<20 {
		t.Errorf("allocated %d bytes before stopping", bytes)
	}
	one, ps := Template(s, "${{ 'a'.padStart(100000, 'a').size() }}")
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	if _, err := one.Eval(context.Background(), nil); err != nil {
		t.Errorf("one segment alone is within the budget: %v", err)
	}
}

// TestSegmentsShareOneDeadline: a text of slow segments stops at the one timeout, not after each segment
// has had a timeout of its own.
func TestSegmentsShareOneDeadline(t *testing.T) {
	s, err := NewSurface("deadline", "", ResultString, []Var{{Name: "text", Type: StringType(), MaxText: 16000}, {Name: "rows", Type: ListOf(IntType()), MaxEntries: 50}},
		Limits{Timeout: 60 * time.Millisecond, CheckCost: MaxLimits().CheckCost, RunCost: MaxLimits().RunCost})
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]any, 50)
	for i := range rows {
		rows[i] = int64(i)
	}
	values := map[string]any{"text": strings.Repeat("ab", 8000), "rows": rows}
	c, ps := Template(s, repeatSegment("rows.map(i, text.matches('(a|b)*c')).size()", 10))
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	start := time.Now()
	_, err = c.Eval(context.Background(), values)
	took := time.Since(start)
	if !errors.Is(err, ErrLimit) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want the time limit", err)
	}
	if overBound(took, 300*time.Millisecond) {
		t.Errorf("ten slow segments ran for %v, the timeout for all of them is 60ms", took)
	}
}
