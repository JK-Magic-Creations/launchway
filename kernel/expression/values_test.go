package expression

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func valueSurface(t *testing.T, limits Limits) *Surface {
	t.Helper()
	s, err := NewSurface("values", "", ResultAny, []Var{
		{Name: "text", Type: StringType(), MaxText: 10},
		{Name: "n", Type: IntType()},
		{Name: "u", Type: UintType()},
		{Name: "x", Type: DoubleType()},
		{Name: "ok", Type: BoolType()},
		{Name: "raw", Type: BytesType(), MaxText: 4},
		{Name: "when", Type: TimestampType()},
		{Name: "span", Type: DurationType()},
		{Name: "names", Type: ListOf(StringType()), MaxEntries: 3, MaxText: 10},
		{Name: "grid", Type: ListOf(ListOf(IntType())), MaxEntries: 3},
		{Name: "counts", Type: MapOf(StringType(), IntType()), MaxEntries: 3},
		{Name: "data", Type: AnyType(), MaxEntries: 3},
		{Name: "maybe", Type: OptionalOf(StringType()), MaxText: 10},
	}, limits)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestValuesAreCheckedAgainstTheirDeclarations(t *testing.T) {
	s := valueSurface(t, Limits{})
	c := mustCheck(t, s, "true")
	type cycle map[string]any
	loop := cycle{}
	loop["me"] = loop
	for name, c2 := range map[string]struct {
		values map[string]any
		path   string
		want   string
	}{
		"text given a number":      {map[string]any{"text": 5}, "", "should be text"},
		"double for int":           {map[string]any{"n": 1.5}, "", "should be a whole number, and is a decimal number"},
		"int for double":           {map[string]any{"x": int64(1)}, "", "should be a decimal number"},
		"signed for unsigned":      {map[string]any{"u": int64(1)}, "", "should be a whole number"},
		"text for a list":          {map[string]any{"names": "abc"}, "", "should be a list, and is text"},
		"bytes for a list":         {map[string]any{"names": []byte("ab")}, "", "should be a list"},
		"number in a list of text": {map[string]any{"names": []any{"a", int64(1)}}, "[1]", "should be text"},
		"list in a list of lists":  {map[string]any{"grid": []any{[]any{int64(1)}, "x"}}, "[1]", "should be a list"},
		"wrong map value":          {map[string]any{"counts": map[string]any{"a": "one"}}, ".a", "should be a whole number"},
		"map for a list":           {map[string]any{"names": map[string]any{"a": "b"}}, "", "should be a list"},
		"nil for text":             {map[string]any{"text": nil}, "", "nil"},
		"nil for a list":           {map[string]any{"names": nil}, "", "nil"},
		"nil in a list":            {map[string]any{"names": []any{nil}}, "[0]", "nil"},
		"text too long":            {map[string]any{"text": "12345678901"}, "", "11 bytes long, and the most declared for a text here is 10"},
		"bytes too long":           {map[string]any{"raw": []byte("12345")}, "", "5 bytes long"},
		"list too long":            {map[string]any{"names": []any{"a", "b", "c", "d"}}, "", "4 entries, and the most declared is 3"},
		"map too long":             {map[string]any{"counts": map[string]any{"a": 1, "b": 2, "c": 3, "d": 4}}, "", "4 entries"},
		"text in a list too long":  {map[string]any{"names": []any{"12345678901"}}, "[0]", "11 bytes"},
		"any holds a struct":       {map[string]any{"data": struct{}{}}, "", "cannot be given"},
		"any holds a long list":    {map[string]any{"data": []any{1, 2, 3, 4}}, "", "4 entries"},
		"a cycle":                  {map[string]any{"data": loop}, "*", "nests more than"},
		"time given text":          {map[string]any{"when": "yesterday"}, "", "should be a time"},
		"duration given an int":    {map[string]any{"span": 5}, "", "should be a duration"},
		"bool given text":          {map[string]any{"ok": "true"}, "", "should be true or false"},
		"optional given a number":  {map[string]any{"maybe": 5}, "", "should be text"},
	} {
		_, err := c.Eval(context.Background(), c2.values)
		var ve *ValueError
		var ee *EvalError
		switch {
		case errors.As(err, &ee):
			t.Errorf("%s: the caller's fault was worded as an expression failure: %v", name, err)
		case !errors.As(err, &ve):
			t.Errorf("%s: err = %v, want a ValueError", name, err)
		case !strings.Contains(ve.Message, c2.want) || ve.Path != c2.path && c2.path != "*":
			t.Errorf("%s: path %q message %q, want path %q and %q", name, ve.Path, ve.Message, c2.path, c2.want)
		}
	}
}

func TestValidValuesAreAccepted(t *testing.T) {
	s := valueSurface(t, Limits{})
	c := mustCheck(t, s, "true")
	good := map[string]any{
		"text": "abc", "n": 5, "u": uint8(3), "x": float32(1.5), "ok": true, "raw": []byte("ab"),
		"when": time.Unix(0, 0), "span": time.Second, "names": []string{"a", "b"}, "grid": [][]int{{1}, {2}},
		"counts": map[string]int{"a": 1}, "data": map[string]any{"a": []any{nil, "x", 1}}, "maybe": nil,
	}
	if _, err := c.Eval(context.Background(), good); err != nil {
		t.Fatalf("valid values refused: %v", err)
	}
	for _, text := range []string{"maybe.orValue('none')", "maybe.hasValue()"} {
		if _, err := mustCheck(t, s, text).Eval(context.Background(), map[string]any{"maybe": nil}); err != nil {
			t.Errorf("%s with nil: %v", text, err)
		}
	}
	if v, err := evalWith(t, s, "maybe.orValue('none')", map[string]any{"maybe": "here"}); err != nil || v.String() != "here" {
		t.Errorf("an optional given a value = %v, %v", v, err)
	}
	if v, err := evalWith(t, s, "maybe.orValue('none')", map[string]any{"maybe": nil}); err != nil || v.String() != "none" {
		t.Errorf("an optional given nil = %v, %v", v, err)
	}
}

func evalWith(t *testing.T, s *Surface, text string, values map[string]any) (Value, error) {
	t.Helper()
	return mustCheck(t, s, text).Eval(context.Background(), values)
}

func TestTheWholeValueIsBoundedDeep(t *testing.T) {
	s, err := NewSurface("deep", "", ResultAny, []Var{{Name: "grid", Type: ListOf(ListOf(StringType())), MaxEntries: 100}}, Limits{ValueBytes: 2000})
	if err != nil {
		t.Fatal(err)
	}
	row := make([]any, 50)
	for i := range row {
		row[i] = strings.Repeat("x", 50)
	}
	grid := []any{row, row, row}
	_, err = mustCheck(t, s, "true").Eval(context.Background(), map[string]any{"grid": grid})
	var ve *ValueError
	if !errors.As(err, &ve) || !strings.Contains(ve.Message, "bigger than the 2000 bytes allowed") {
		t.Errorf("err = %v, want a ValueError for the whole size", err)
	}
}

func TestAnUndeclaredNameIsStillTheCallersFaultButNotAValue(t *testing.T) {
	s := valueSurface(t, Limits{})
	_, err := mustCheck(t, s, "true").Eval(context.Background(), map[string]any{"nope": 1})
	var ee *EvalError
	if !errors.As(err, &ee) || !strings.Contains(ee.Message, "nope") {
		t.Errorf("err = %v", err)
	}
}

func TestNoSurfaceCanRaiseALimitPastItsMaximum(t *testing.T) {
	m := MaxLimits()
	for name, l := range map[string]Limits{
		"SourceBytes": {SourceBytes: m.SourceBytes + 1}, "ParseDepth": {ParseDepth: m.ParseDepth + 1},
		"CheckCost": {CheckCost: m.CheckCost + 1}, "RunCost": {RunCost: m.RunCost + 1},
		"PatternBytes": {PatternBytes: m.PatternBytes + 1}, "TextBytes": {TextBytes: m.TextBytes + 1},
		"ResultBytes": {ResultBytes: m.ResultBytes + 1}, "ValueBytes": {ValueBytes: m.ValueBytes + 1},
		"Timeout": {Timeout: time.Hour}, "VarSize": {VarSize: m.VarSize + 1},
	} {
		_, err := NewSurface("s", "", ResultAny, nil, l)
		var de *DeclarationError
		if !errors.As(err, &de) || !strings.Contains(de.Message, "the limit "+name+" is") {
			t.Errorf("%s above its maximum: err = %v", name, err)
		}
	}
	if _, err := NewSurface("s", "", ResultAny, nil, m); err != nil {
		t.Errorf("the maximum limits themselves were refused: %v", err)
	}
	d, top := DefaultLimits(), MaxLimits()
	if d.Timeout > top.Timeout || d.TextBytes > top.TextBytes || d.RunCost > top.RunCost {
		t.Error("a default is above its maximum")
	}
}

// TestLoopsAreStoppedPromptlyAtTheTimeout runs expressions whose single steps are the slowest the library has
// (long text matched against a pattern, case changes, globs) in a loop, with a short timeout, and checks that
// the loop stops within a small margin of the timeout.
func TestLoopsAreStoppedPromptlyAtTheTimeout(t *testing.T) {
	s, err := NewSurface("slow", "", ResultAny, []Var{{Name: "text", Type: StringType(), MaxText: 16000}, {Name: "rows", Type: ListOf(IntType()), MaxEntries: 200}},
		Limits{Timeout: 50 * time.Millisecond, CheckCost: MaxLimits().CheckCost, RunCost: MaxLimits().RunCost})
	if err != nil {
		t.Fatal(err)
	}
	rows := make([]any, 200)
	for i := range rows {
		rows[i] = int64(i)
	}
	values := map[string]any{"text": strings.Repeat("ab", 8000), "rows": rows}
	for _, text := range []string{
		"rows.map(i, text.matches('(a|b)*c'))", "rows.map(i, text.globMatch('*a*b*c'))", "rows.map(i, text.camelCase().size())",
		"rows.map(i, text.replace('a', 'b').size())", "rows.map(i, text.split('a').size())",
	} {
		c, ps := Check(s, text)
		if len(ps) > 0 {
			t.Fatalf("%s: %v", text, ps)
		}
		start := time.Now()
		_, err := c.Eval(context.Background(), values)
		took := time.Since(start)
		if err != nil && !errors.Is(err, ErrLimit) {
			t.Errorf("%s: err = %v, want a limit or an answer", text, err)
		}
		if slow := strings.Contains(text, "matches") || strings.Contains(text, "globMatch"); slow && !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("%s: err = %v, want the time limit", text, err)
		}
		if overBound(took, 400*time.Millisecond) {
			t.Errorf("%s: stopped after %v, the timeout is 50ms", text, took)
		}
	}
}
