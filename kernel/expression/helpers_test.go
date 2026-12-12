package expression

import (
	"context"
	"testing"

	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
)

// testVars are the values of the test surface that most tests use.
func testVars() []Var {
	return []Var{
		{Name: "branch", Type: StringType(), Doc: "the branch"},
		{Name: "count", Type: IntType()},
		{Name: "tags", Type: ListOf(StringType())},
		{Name: "nums", Type: ListOf(IntType())},
		{Name: "build", Type: MapOf(StringType(), AnyType())},
		{Name: "payload", Type: AnyType()},
	}
}

func testValues() map[string]any {
	return map[string]any{
		"branch":  "release/1.2",
		"count":   int64(3),
		"tags":    []any{"b", "a", "c"},
		"nums":    []any{int64(3), int64(1), int64(2)},
		"build":   map[string]any{"id": "x9", "attempt": int64(2), "labels": map[string]any{"team": "core", "env": "prod"}},
		"payload": map[string]any{"items": []any{map[string]any{"name": "one", "size": int64(5)}, map[string]any{"name": "two", "size": int64(7)}}},
	}
}

func newSurface(t testing.TB, result Result, limits Limits) *Surface {
	t.Helper()
	s, err := NewSurface("test surface", "a surface for tests", result, testVars(), limits)
	if err != nil {
		t.Fatalf("NewSurface: %v", err)
	}
	return s
}

// mustCheck checks text on a surface and fails the test if it has problems.
func mustCheck(t testing.TB, s *Surface, text string) Checked {
	t.Helper()
	c, ps := Check(s, text)
	if len(ps) > 0 {
		t.Fatalf("Check(%q): %v", text, ps)
	}
	return c
}

// evalText checks and runs text on the surface with the standard values.
func evalText(t testing.TB, s *Surface, text string) (Value, error) {
	t.Helper()
	return mustCheck(t, s, text).Eval(context.Background(), testValues())
}

// nil2 is a CEL value of a kind none of the argument helpers accept.
func nil2() ref.Val { return types.NullValue }

func testContext() context.Context { return context.Background() }

type refVal = ref.Val
