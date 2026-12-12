package expression

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestCheckProblems(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	cases := []struct {
		name, text string
		line, col  int
		message    string
		suggestion string
	}{
		{"unknown value, nearest name", "brnch == 'x'", 1, 1, "there is no value or function called brnch here", "the closest name is branch"},
		{"unknown value, no near name", "zzzzzz", 1, 1, "there is no value or function called zzzzzz here", "the values here are: branch, build, count, nums, payload, tags"},
		{"unknown function", "sizee(tags) > 1", 1, 6, "there is no value or function called sizee here", "the closest name is size"},
		{"syntax", "1 +", 1, 4, "the expression stops where a value is needed", "the value the operator works on"},
		{"second line", "count ==\n  nope", 2, 3, "there is no value or function called nope here", ""},
		{"wrong kinds", "branch > 1", 1, 8, "cannot be used with", "convert with"},
		{"empty", "  \n ", 1, 1, "the expression is empty", "for example"},
		{"not text", "'\xff'", 1, 1, "not valid text", ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got, ps := Check(s, c.text)
			if got != (Checked{}) {
				t.Fatalf("a refused expression gave a Checked")
			}
			if len(ps) == 0 {
				t.Fatalf("no problem found")
			}
			p := ps[0]
			if p.Line != c.line || p.Column != c.col {
				t.Errorf("position = %d:%d, want %d:%d (%v)", p.Line, p.Column, c.line, c.col, p)
			}
			if !strings.Contains(p.Message, c.message) || !strings.Contains(p.Suggestion, c.suggestion) {
				t.Errorf("problem = %q / %q, want %q / %q", p.Message, p.Suggestion, c.message, c.suggestion)
			}
			if !strings.Contains(p.String(), p.Message) {
				t.Errorf("String() = %q lacks the message", p.String())
			}
		})
	}
}

func TestProblemsErrorListsEachProblem(t *testing.T) {
	pe := &ProblemsError{Problems: []Problem{{Line: 1, Column: 2, Message: "a"}, {Line: 3, Column: 4, Message: "b", Suggestion: "c"}}}
	if got, want := pe.lines(), "line 1, column 2: a\nline 3, column 4: b (c)"; got != want {
		t.Errorf("text = %q, want %q", got, want)
	}
}

func TestResultKinds(t *testing.T) {
	cases := []struct {
		result Result
		text   string
		ok     bool
	}{
		{ResultBool, "count > 1", true}, {ResultBool, "branch", false}, {ResultBool, "payload.ok", true},
		{ResultString, "branch", true}, {ResultString, "count", false},
		{ResultStringList, "tags", true}, {ResultStringList, "nums", false}, {ResultStringList, "payload.names", true},
		{ResultMap, "build", true}, {ResultMap, "tags", false},
		{ResultNumber, "count + 1", true}, {ResultNumber, "1.5", true}, {ResultNumber, "branch", false},
		{ResultAny, "branch", true}, {ResultAny, "tags", true},
	}
	for _, c := range cases {
		t.Run(fmt.Sprintf("%v %s", c.result, c.text), func(t *testing.T) {
			_, ps := Check(newSurface(t, c.result, Limits{}), c.text)
			if (len(ps) == 0) != c.ok {
				t.Fatalf("problems = %v, want ok=%v", ps, c.ok)
			}
			if !c.ok && !strings.Contains(ps[0].Message, c.result.String()) {
				t.Errorf("message %q does not say what is needed (%s)", ps[0].Message, c.result)
			}
		})
	}
}

func TestResultCheckedAgainAtRunTime(t *testing.T) {
	cases := []struct {
		result Result
		text   string
	}{
		{ResultBool, "payload.items[0].name"}, {ResultString, "payload.items[0].size"},
		{ResultStringList, "payload.items"}, {ResultMap, "payload.items[0].name"}, {ResultNumber, "payload.items[0].name"},
	}
	for _, c := range cases {
		_, err := evalText(t, newSurface(t, c.result, Limits{}), c.text)
		var ee *EvalError
		if !errors.As(err, &ee) || !strings.Contains(ee.Message, c.result.String()) {
			t.Errorf("%v %s: err = %v, want a complaint about %s", c.result, c.text, err, c.result)
		}
	}
}

func TestValueForms(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	cases := []struct {
		text string
		want string
	}{
		{"branch", "release/1.2"}, {"count * 2", "6"}, {"tags", `["b","a","c"]`}, {"1.5", "1.5"}, {"null", "null"},
		{"build.labels", `{"env":"prod","team":"core"}`}, {"b'ab'", `"YWI="`}, {"duration('90s')", `"1m30s"`},
		{"timestamp('2024-01-02T03:04:05Z')", `"2024-01-02T03:04:05Z"`}, {"2u", "2"}, {"count > 1", "true"},
	}
	for _, c := range cases {
		v, err := evalText(t, s, c.text)
		if err != nil {
			t.Fatalf("%s: %v", c.text, err)
		}
		if v.String() != c.want {
			t.Errorf("%s = %s, want %s", c.text, v.String(), c.want)
		}
	}
}

func TestValueAccessors(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	cases := []struct {
		text string
		ask  func(Value) bool
		want bool
	}{
		{"count > 1", func(v Value) bool { b, ok := v.Bool(); return ok && b }, true},
		{"branch", func(v Value) bool { x, ok := v.Text(); return ok && x == "release/1.2" }, true},
		{"tags", func(v Value) bool { l, ok := v.Strings(); return ok && len(l) == 3 && l[0] == "b" }, true},
		{"nums", func(v Value) bool { _, ok := v.Strings(); return ok }, false},
		{"branch", func(v Value) bool { _, ok := v.Strings(); return ok }, false},
		{"build.labels", func(v Value) bool { m, ok := v.Map(); return ok && m["team"] == "core" }, true},
		{"count", func(v Value) bool { n, ok := v.Int(); return ok && n == 3 }, true},
		{"3u", func(v Value) bool { n, ok := v.Int(); return ok && n == 3 }, true},
		{"4.0", func(v Value) bool { n, ok := v.Int(); return ok && n == 4 }, true},
		{"4.5", func(v Value) bool { _, ok := v.Int(); return ok }, false},
		{"branch", func(v Value) bool { _, ok := v.Int(); return ok }, false},
		{"count", func(v Value) bool { n, ok := v.Float(); return ok && n == 3 }, true},
		{"3u", func(v Value) bool { n, ok := v.Float(); return ok && n == 3 }, true},
		{"4.5", func(v Value) bool { n, ok := v.Float(); return ok && n == 4.5 }, true},
		{"branch", func(v Value) bool { _, ok := v.Float(); return ok }, false},
		{"branch", func(v Value) bool { _, ok := v.Bool(); return ok }, false},
		{"tags", func(v Value) bool { return v.Native() != nil }, true},
	}
	for _, c := range cases {
		v, err := evalText(t, s, c.text)
		if err != nil {
			t.Fatalf("%s: %v", c.text, err)
		}
		if got := c.ask(v); got != c.want {
			t.Errorf("%s: accessor answered %v, want %v", c.text, got, c.want)
		}
	}
}

func TestMissingDataIsAnErrorThatSaysHow(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	cases := []struct{ text, message string }{
		{"build.nothing", "the key \"nothing\" is missing"},
		{"build.labels.nothing", "the key \"nothing\" is missing"},
		{"payload.items[5]", "no item at position 5"},
		{"tags[9]", "no item at position 9"},
	}
	for _, c := range cases {
		_, err := evalText(t, s, c.text)
		var ee *EvalError
		if !errors.As(err, &ee) {
			t.Fatalf("%s: err = %v", c.text, err)
		}
		if !strings.Contains(ee.Message, c.message) || ee.Hint == "" {
			t.Errorf("%s: %q / %q, want %q and a hint", c.text, ee.Message, ee.Hint, c.message)
		}
		if !strings.Contains(ee.Hint, "orValue") {
			t.Errorf("%s: hint %q does not say how to read a field that may be missing", c.text, ee.Hint)
		}
	}
	for text, want := range map[string]string{
		"has(build.nothing)": "false", "build.?nothing.orValue('d')": "d", "build.?id.orValue('d')": "x9",
		"tags[?9].orValue('d')": "d", "has(build.labels.team)": "true",
	} {
		if v, err := evalText(t, s, text); err != nil || v.String() != want {
			t.Errorf("%s = %v, %v; want %s", text, v, err, want)
		}
	}
}

func TestValuesGivenAtRunTime(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	c := mustCheck(t, s, "count + 1")
	var ee *EvalError
	if _, err := c.Eval(context.Background(), map[string]any{"count": int64(1), "extra": 1}); !errors.As(err, &ee) || !strings.Contains(ee.Message, `"extra"`) {
		t.Errorf("an undeclared value was accepted: %v", err)
	}
	if _, err := c.Eval(context.Background(), nil); !errors.As(err, &ee) || !strings.Contains(ee.Message, "count") {
		t.Errorf("a missing value gave %v", err)
	}
	if _, err := (Checked{}).Eval(context.Background(), nil); err == nil {
		t.Error("the zero Checked ran")
	}
	if (Checked{}).Text() != "" || (Checked{}).Estimate() != 0 || c.Text() != "count + 1" || c.Estimate() == 0 {
		t.Error("Text and Estimate")
	}
}

func TestEvalIsRepeatableAcrossCalls(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	texts := []string{
		"build.labels.transformList(k, v, k + '=' + v)", "build.labels.map(k, k)", "{'z': 1, 'a': 2, 'm': 3}.transformList(k, v, k)",
		"build.labels.filter(k, true)", "build.labels.exists(k, k == 'zzz')", "{'b': 1, 'a': 2}.transformMap(k, v, v + 1)",
		"build.all(k, v, true)", "build.transformList(k, v, k)",
	}
	for _, text := range texts {
		c := mustCheck(t, s, text)
		first, err := c.Eval(context.Background(), testValues())
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		for i := 0; i < 50; i++ {
			got, err := c.Eval(context.Background(), testValues())
			if err != nil || got.String() != first.String() {
				t.Fatalf("%s: run %d gave %v (%v), first gave %v", text, i, got, err, first)
			}
		}
	}
}

func TestSurfaceDeclarationsAreRefused(t *testing.T) {
	cases := []struct {
		name string
		vars []Var
		want string
	}{
		{"bad name", []Var{{Name: "a-b", Type: IntType()}}, "not a usable name"},
		{"underscore", []Var{{Name: "_x", Type: IntType()}}, "not a usable name"},
		{"word of the language", []Var{{Name: "in", Type: IntType()}}, "word of the language"},
		{"duplicate", []Var{{Name: "a", Type: IntType()}, {Name: "a", Type: IntType()}}, "two values"},
		{"no type", []Var{{Name: "a"}}, "no type"},
	}
	for _, c := range cases {
		_, err := NewSurface("s", "", ResultAny, c.vars, Limits{})
		var de *DeclarationError
		if !errors.As(err, &de) || !strings.Contains(de.Message, c.want) {
			t.Errorf("%s: err = %v, want %q", c.name, err, c.want)
		}
	}
	if _, err := NewSurface(" ", "", ResultAny, nil, Limits{}); err == nil {
		t.Error("a surface without a name was made")
	}
	s := newSurface(t, ResultAny, Limits{})
	if s.Name() != "test surface" || s.Limits() != DefaultLimits() {
		t.Error("Name and Limits")
	}
	if (Type{}).String() != "dyn" || ListOf(IntType()).String() != "list(int)" || MapOf(StringType(), AnyType()).String() != "map(string, dyn)" {
		t.Error("Type.String")
	}
}

func TestTimeoutAppliesWhenTheCallerHasNone(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{Timeout: time.Nanosecond, CheckCost: MaxLimits().CheckCost})
	c := mustCheck(t, s, "nums.all(a, nums.all(b, a + b > 0))")
	_, err := c.Eval(context.Background(), testValues())
	if !errors.Is(err, ErrLimit) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("err = %v, want ErrLimit and DeadlineExceeded", err)
	}
}
