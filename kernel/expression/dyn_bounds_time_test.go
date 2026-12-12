package expression

import (
	"context"
	"errors"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func boundSurface(t *testing.T) (*Surface, map[string]any) {
	t.Helper()
	m := MaxLimits()
	s, err := NewSurface("dyn", "", ResultAny, []Var{
		{Name: "ls", Type: ListOf(StringType()), MaxEntries: 1000, MaxText: 8},
		{Name: "s", Type: StringType(), MaxText: unsigned(m.StringBytes)},
		{Name: "m", Type: MapOf(StringType(), IntType()), MaxEntries: 10},
	}, Limits{MemoryBytes: 4 << 20, CheckCost: m.CheckCost, RunCost: m.RunCost, Timeout: m.Timeout, StringBytes: m.StringBytes, TextBytes: m.TextBytes})
	if err != nil {
		t.Fatal(err)
	}
	return s, map[string]any{"ls": slices.Repeat([]any{"abc"}, 1000), "s": strings.Repeat("x", 64<<10), "m": map[string]any{"a": int64(1)}}
}

// TestACallThroughDynIsStoppedByTheMeterLikeAnyOther: the loops that held tens of megabytes while the meter counted
// hardly anything, because the call was dispatched when it ran (an operand was dyn), are stopped by the memory limit.
// The values are small enough that, were the meter to fail, the worst case is a few tens of megabytes.
func TestACallThroughDynIsStoppedByTheMeterLikeAnyOther(t *testing.T) {
	if underRace() {
		return // under the race detector the bounds of time and memory do not hold; the plain run of the package holds them
	}
	s, values := boundSurface(t)
	for _, text := range []string{
		"lists.range(2000).map(i, dyn(ls).reverse()).size()",
		"lists.range(2000).map(i, dyn(ls).sort()).size()",
		"lists.range(2000).map(i, dyn(ls).distinct()).size()",
		"lists.range(2000).map(i, bytes(dyn(s))).size()",
		"lists.range(2000).map(i, dyn(s).upper()).size()",
		"lists.range(2000).map(i, dyn(s) + dyn(s)).size()",
		"lists.range(2000).map(i, dyn(ls) + dyn(ls)).size()",
	} {
		c, ps := Check(s, text)
		if len(ps) > 0 {
			continue // refused when saved
		}
		_, u, err := c.EvalMeasured(context.Background(), values)
		if !errors.Is(err, ErrMemory) {
			t.Errorf("%s: err = %v after %d bytes, want ErrMemory", text, err, u.MemoryBytes)
		}
	}
}

// TestAConversionOfLongTextIsCheapWhateverItsLength: int(s) of a megabyte of text, in a loop of two hundred thousand, was
// a copy of the text into each error. It is refused after reading none of it, so the loop ends in milliseconds with no
// allocation to speak of.
func TestAConversionOfLongTextIsCheapWhateverItsLength(t *testing.T) {
	if underRace() {
		return // under the race detector the bounds of time and memory do not hold; the plain run of the package holds them
	}
	m := MaxLimits()
	s, err := NewSurface("long", "", ResultAny, []Var{{Name: "s", Type: StringType(), MaxText: unsigned(m.StringBytes)}}, m)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]any{"s": strings.Repeat("1", m.StringBytes)}
	for _, text := range []string{
		"lists.range(200000).all(i, int(s) == 1 || true)", "lists.range(200000).all(i, double(s) > 1.0 || true)",
		"lists.range(200000).all(i, timestamp(s) == timestamp(0) || true)", "lists.range(200000).all(i, duration(s) == duration('1s') || true)",
		"lists.range(200000).all(i, int(dyn(s)) == 1 || true)", "lists.range(200000).all(i, uint(s) == 1u || true)",
		"lists.range(200000).all(i, bool(s) || true)",
	} {
		c, ps := Check(s, text)
		if len(ps) > 0 {
			continue // refused when saved
		}
		runtime.GC()
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		start := time.Now()
		_, _, err := c.EvalMeasured(context.Background(), values)
		took := time.Since(start)
		runtime.ReadMemStats(&after)
		var limit *EvalError
		if err != nil && !errors.As(err, &limit) {
			t.Errorf("%s: err = %v", text, err)
		}
		if overBound(took, 2*time.Second) || after.TotalAlloc-before.TotalAlloc > 200<<20 {
			t.Errorf("%s: took %v and allocated %d MB", text, took, (after.TotalAlloc-before.TotalAlloc)>>20)
		}
	}
}

// TestAKeyOfAnyLengthIsReadInTheStepsItIsCharged: looking a key up reads all of it, so a loop of lookups with a key of a
// megabyte is charged by the megabyte and stops on steps.
func TestAKeyOfAnyLengthIsReadInTheStepsItIsCharged(t *testing.T) {
	if underRace() {
		return // under the race detector the bounds of time and memory do not hold; the plain run of the package holds them
	}
	m := MaxLimits()
	s, err := NewSurface("keys", "", ResultAny, []Var{
		{Name: "k", Type: StringType(), MaxText: unsigned(m.StringBytes)}, {Name: "m", Type: MapOf(StringType(), IntType()), MaxEntries: 10},
	}, m)
	if err != nil {
		t.Fatal(err)
	}
	values := map[string]any{"k": strings.Repeat("k", m.StringBytes), "m": map[string]any{"a": int64(1)}}
	for _, text := range []string{"lists.range(100000).all(i, k in m || true)", "lists.range(100000).all(i, m[?k].hasValue() || true)", "lists.range(100000).all(i, has(m.a) && m[k] == 1 || true)"} {
		c, ps := Check(s, text)
		if len(ps) > 0 {
			continue // refused when saved: the worst case is over the ceiling
		}
		start := time.Now()
		_, _, err := c.EvalMeasured(context.Background(), values)
		if !errors.Is(err, ErrLimit) {
			t.Errorf("%s: err = %v after %v, want the step limit", text, err, time.Since(start))
		}
	}
}
