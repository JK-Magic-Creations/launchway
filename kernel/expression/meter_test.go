package expression

import (
	"context"
	"errors"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode/utf8"

	"cel.dev/cel-go/cel"
)

// memorySurface has one text of the biggest size the defaults allow, and the default limits.
func memorySurface(t *testing.T) (*Surface, map[string]any) {
	t.Helper()
	s, err := NewSurface("memory", "", ResultAny, []Var{
		{Name: "s", Type: StringType(), MaxText: DefaultStringBytes}, {Name: "w", Type: ListOf(StringType()), MaxEntries: 1000},
	}, Limits{CheckCost: MaxLimits().CheckCost, MemoryBytes: 4 << 20, Timeout: MaxLimits().Timeout})
	if err != nil {
		t.Fatal(err)
	}
	return s, map[string]any{"s": strings.Repeat("ab cd,é", DefaultStringBytes/8), "w": slices.Repeat([]any{"word"}, 1000)}
}

// TestTheMemoryOfARunIsCountedAndLimited: loops that make a lot of new data from calls that cel-go supplies and this
// package does not wrap are stopped by the account of the run, with ErrMemory, having made no more than the limit and
// one call's worth over it.
func TestTheMemoryOfARunIsCountedAndLimited(t *testing.T) {
	s, values := memorySurface(t)
	limit := unsigned(s.Limits().MemoryBytes)
	for _, text := range []string{
		"lists.range(300).map(i, s.split(''))", "lists.range(300).map(i, s.split('a'))",
		"lists.range(300).map(i, s.substring(1)).size()", "lists.range(300).map(i, s.charAt(i) + s).size()", "lists.range(300).map(i, s.upper()).size()",
		"lists.range(300).map(i, s.replace('a', 'b')).size()", "lists.range(300).map(i, s.lower().split(' ')).size()",
		"lists.range(1500).map(i, w.reverse()).size()", "lists.range(900).map(i, w.sort()).size()", "lists.range(900).map(i, w.distinct()).size()",
		"lists.range(300).map(i, s.trim()).size()", "lists.range(300).map(i, s.reverse()).size()", "lists.range(300).map(i, bytes(s)).size()",
	} {
		c, ps := Check(s, text)
		if len(ps) > 0 {
			continue // refused when saved
		}
		_, use, err := c.EvalMeasured(context.Background(), values)
		if err == nil {
			t.Errorf("%s: finished, having made %d MB; want it stopped by the memory limit", text, use.MemoryBytes>>20)
			continue
		}
		if !errors.Is(err, ErrMemory) || !errors.Is(err, ErrLimit) {
			t.Errorf("%s: err = %v, want ErrMemory", text, err)
		}
		if use.MemoryBytes > limit+8*uint64(DefaultTextBytes) {
			t.Errorf("%s: made %d MB, the limit is %d MB", text, use.MemoryBytes>>20, limit>>20)
		}
	}
}

// TestAnEvaluationThatStaysUnderTheMemoryLimitIsNotCounted: scalars, and values that already exist, are not charged.
func TestAnEvaluationThatStaysUnderTheMemoryLimitIsNotCounted(t *testing.T) {
	s, values := memorySurface(t)
	c := mustCheck(t, s, "lists.range(1000).map(i, i * 2).filter(x, x % 3 == 0).size() + w[0].size()")
	v, use, err := c.EvalMeasured(context.Background(), values)
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := v.Int(); n != 338 {
		t.Errorf("answer = %v", v)
	}
	if use.MemoryBytes == 0 || use.MemoryBytes > 1<<20 {
		t.Errorf("a small run made %d bytes", use.MemoryBytes)
	}
}

// TestATemplateSharesOneMemoryAccount: the segments of one template are charged to one account.
func TestATemplateSharesOneMemoryAccount(t *testing.T) {
	s, values := memorySurface(t)
	one := "${{ s.split('').size() }} "
	if c, ps := Template(s, one); len(ps) > 0 {
		t.Fatal(ps)
	} else if _, err := c.Eval(context.Background(), values); err != nil {
		t.Fatalf("one segment: %v", err)
	}
	c, ps := Template(s, strings.Repeat(one, 40))
	if len(ps) > 0 {
		t.Fatalf("refused when saved: %v", ps)
	}
	if _, err := c.Eval(context.Background(), values); !errors.Is(err, ErrMemory) {
		t.Errorf("forty segments: err = %v, want ErrMemory", err)
	}
}

// TestTheTableOfFunctionsIsClosed: every overload of the environment is on the table of its version, and the table
// names no overload that is not there, so a function cannot be added to a library unseen and a name cannot go stale.
func TestTheTableOfFunctionsIsClosed(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	table := languageTable(LibraryVersion)
	have := map[string]bool{}
	for name, f := range s.env.Functions() {
		for _, o := range f.OverloadDecls() {
			have[o.ID()] = true
			if _, ok := table[o.ID()]; !ok {
				t.Errorf("the overload %s of %s is not on the table of version %d", o.ID(), name, LibraryVersion)
			}
		}
	}
	var stale []string
	for id := range table {
		if !have[id] {
			stale = append(stale, id)
		}
	}
	sort.Strings(stale)
	if len(stale) > 0 {
		t.Errorf("the table names overloads that the environment does not have: %v", stale)
	}
	if got, want := len(table), 354; got != want {
		t.Errorf("the table of version %d has %d overloads, want %d; a change to it is a change to the language (see LibraryVersion)", LibraryVersion, got, want)
	}
}

// TestAnOverloadOffTheTableDoesNotRun: an environment with a function that the table does not name is refused.
func TestAnOverloadOffTheTableDoesNotRun(t *testing.T) {
	env, err := cel.NewEnv(cel.Function("sneaky", cel.Overload("sneaky_int", []*cel.Type{cel.IntType}, cel.IntType, cel.UnaryBinding(nil))))
	if err != nil {
		t.Fatal(err)
	}
	var off *tableError
	if err := checkTable(env, languageTable(LibraryVersion)); !errors.As(err, &off) || !slices.Contains(off.Missing, "sneaky (sneaky_int)") {
		t.Errorf("checkTable = %v, want a refusal naming sneaky_int", err)
	}
}

// TestTwoVersionsOfTheTableCoexist: a later version is a table of its own, selected by number, built from the one
// before it, and the earlier one stays what it was. A dummy overload stands in for what a version 2 would add: an
// environment that has it runs under the later table and is refused under the earlier.
func TestTwoVersionsOfTheTableCoexist(t *testing.T) {
	v1 := languageTable(1)
	if languageTable(99) != nil {
		t.Error("an unknown version has a table")
	}
	size := len(v1)
	v2 := extendTable(v1, map[string]made{"dummy_overload": madeFresh, "string_upper": madeEntries})
	if _, in := v1["dummy_overload"]; in || len(v1) != size || v1["string_upper"] != madeFresh {
		t.Error("building a later table changed the earlier one")
	}
	if len(v2) != size+1 || v2["string_upper"] != madeEntries {
		t.Errorf("v2 has %d overloads (v1 %d) and string_upper is %v", len(v2), size, v2["string_upper"])
	}
	env, err := cel.NewCustomEnv(cel.Function("dummy", cel.Overload("dummy_overload", []*cel.Type{cel.IntType}, cel.IntType)))
	if err != nil {
		t.Fatal(err)
	}
	var off *tableError
	if err := checkTable(env, v1); !errors.As(err, &off) || !slices.Contains(off.Missing, "dummy (dummy_overload)") {
		t.Errorf("under version 1 the dummy overload runs: %v", err)
	}
	if err := checkTable(env, v2); err != nil {
		t.Errorf("under the later table the dummy overload does not run: %v", err)
	}
}

// TestCountingTheCharactersOfTextIsChargedByTheText: size() of a text reads all of it, so a loop of them is charged for
// the bytes it read, not a few steps for each call.
func TestCountingTheCharactersOfTextIsChargedByTheText(t *testing.T) {
	s, values := memorySurface(t)
	c := mustCheck(t, s, "lists.range(100).map(i, s.size()).size()")
	_, use, err := c.EvalMeasured(context.Background(), values)
	if err != nil {
		t.Fatal(err)
	}
	text := asType[string](t, values["s"])
	if want := 100 * unsigned(utf8.RuneCountInString(text)) / sizeBytesPerStep; use.Steps < want {
		t.Errorf("a hundred sizes of a %d-byte text cost %d steps, want at least %d", DefaultStringBytes, use.Steps, want)
	}
}

// TestALimitThatTheExpressionAbsorbsStillStopsTheRun: an error that a || or && drops (as the language says) does not let
// a run that went over a limit finish with an answer.
func TestALimitThatTheExpressionAbsorbsStillStopsTheRun(t *testing.T) {
	s, values := memorySurface(t)
	c := mustCheck(t, s, "lists.range(200).map(i, s.split('')).size() > 0 || true")
	_, _, err := c.EvalMeasured(context.Background(), values)
	if !errors.Is(err, ErrMemory) {
		t.Errorf("err = %v, want ErrMemory", err)
	}
}

// asType is x as a T, and a failure of the test when it is not.
func asType[T any](t *testing.T, x any) T {
	t.Helper()
	v, ok := x.(T)
	if !ok {
		t.Fatalf("%T is not the type the test wants", x)
	}
	return v
}

// laterCancelled is a context that is fine for its first few questions and then says it was cancelled, which is what
// a caller that gives up in the middle of the check looks like.
type laterCancelled struct {
	context.Context
	fine int
}

func (c *laterCancelled) Err() error {
	if c.fine--; c.fine < 0 {
		return context.Canceled
	}
	return nil
}

// TestACancelledContextStopsTheCheckOfAHugeValue: a value of several megabytes takes a while to check against its
// declaration, and a caller that has given up in the middle of it does not wait for the end.
func TestACancelledContextStopsTheCheckOfAHugeValue(t *testing.T) {
	m := MaxLimits()
	s, err := NewSurface("huge", "", ResultAny, []Var{{Name: "rows", Type: ListOf(ListOf(IntType())), MaxEntries: m.VarSize}}, m)
	if err != nil {
		t.Fatal(err)
	}
	row := slices.Repeat([]any{int64(1)}, 200)
	rows := make([]any, 1000)
	for i := range rows {
		rows[i] = row
	}
	c := mustCheck(t, s, "rows.size()")
	ctx := &laterCancelled{Context: context.Background(), fine: 3}
	_, err = c.Eval(ctx, map[string]any{"rows": rows})
	var ee *EvalError
	if !errors.As(err, &ee) || !errors.Is(err, context.Canceled) || !strings.Contains(ee.Message, "while the values were being checked") {
		t.Errorf("err = %v, want it stopped while the values were checked", err)
	}
	if ctx.fine != -1 {
		t.Errorf("the context was asked %d times after the one that said it was cancelled", -ctx.fine-1)
	}
	if _, err := c.Eval(context.Background(), map[string]any{"rows": rows}); err != nil {
		t.Errorf("the same value with a live context: %v", err)
	}
}
