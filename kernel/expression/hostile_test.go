package expression

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"testing"
	"time"
)

// allocatedBy runs f and says how many bytes the program allocated while it ran.
func allocatedBy(f func()) uint64 {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	f()
	runtime.ReadMemStats(&after)
	return after.TotalAlloc - before.TotalAlloc
}

// hostileSurface has small limits and values bigger than they allow, so every function that builds
// something can be asked for more than it may make.
func hostileSurface(t *testing.T) *Surface {
	t.Helper()
	s, err := NewSurface("hostile", "", ResultAny, []Var{
		{Name: "s", Type: StringType(), MaxText: 5000},
		{Name: "l", Type: ListOf(IntType()), MaxEntries: 1500},
		{Name: "m", Type: MapOf(StringType(), IntType()), MaxEntries: 1500},
	}, Limits{TextBytes: 1000, CheckCost: MaxLimits().CheckCost})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func hostileValues() map[string]any {
	l := make([]any, 200)
	m := map[string]any{}
	for i := range l {
		l[i] = int64(i)
		m[fmt.Sprintf("k%03d", i)] = int64(i)
	}
	return map[string]any{"s": strings.Repeat("ab", 1000), "l": l, "m": m}
}

// TestFunctionsRefuseToBuildMoreThanTheLimitBeforeBuildingIt asks every function of the library that makes text,
// a list or a map for more than the limit allows, and checks that it says so without having allocated the result.
func TestFunctionsRefuseToBuildMoreThanTheLimitBeforeBuildingIt(t *testing.T) {
	s := hostileSurface(t)
	for _, text := range []string{
		"'x'.padStart(100000, 'ab')", "'x'.padEnd(100000, 'ab')", "'x'.padStart(600, 'éé')", "'x'.padEnd(900, 'abcdefg').padEnd(100000, 'z')",
		"s.lower()", "s.upper()", "s.kebabCase()", "s.snakeCase()", "s.camelCase()",
		"l.chunk(1)", "l.zip(l)", "l.groupBy(i, string(i))", "m.keys()", "m.values()", "m.merge(m)",
		"json.parse(s)", "json.encode(l)", "json.encode(m)",
		"l.median()", "s.parseTime(s)", "shell.quote(s)", "url.encode(s)", "url.encodePath(s)", "url.parse(s)", "path.join([s, s])", "base64.encodeUrl(bytes(s))", "base64.decodeUrl(s)",
		"timestamp(0).formatTime(s)", "semver.compare(s, s)", "semver.satisfies('1.0.0', s)",
	} {
		c := mustCheck(t, s, text)
		var err error
		bytes := allocatedBy(func() { _, err = c.Eval(context.Background(), hostileValues()) })
		var ee *EvalError
		if !errors.As(err, &ee) || !strings.Contains(ee.Message, "longer than") && !strings.Contains(ee.Message, "would be") && !strings.Contains(ee.Message, "bigger than") && !strings.Contains(ee.Message, "too long") {
			t.Errorf("%s: err = %v, want a refusal for size", text, err)
		}
		// The values handed in cost about 20 KB to copy and walk; a result made first would cost far more.
		if bytes > 200<<10 {
			t.Errorf("%s: allocated %d bytes before refusing", text, bytes)
		}
	}
}

// TestPaddingBuildsOnlyWhatIsNeeded is the case that took the process down: 'x'.padStart(1048576, a 1 KB pad).
func TestPaddingBuildsOnlyWhatIsNeeded(t *testing.T) {
	s, err := NewSurface("pad", "", ResultAny, []Var{{Name: "pad", Type: StringType(), MaxText: 1024}}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	c := mustCheck(t, s, "'x'.padStart(262144, pad).size()")
	var v Value
	bytes := allocatedBy(func() { v, err = c.Eval(context.Background(), map[string]any{"pad": strings.Repeat("p", 1024)}) })
	if err != nil {
		t.Fatal(err)
	}
	if n, _ := v.Int(); n != 262144 {
		t.Errorf("size = %v", v)
	}
	if bytes > 16<<20 {
		t.Errorf("padding to one mebibyte allocated %d bytes", bytes)
	}
}

// TestCelFunctionsAreChargedBySize checks that the check at save time prices the functions of the cel-go
// libraries by the size of what they are given: a surface that lets values grow fifty times costs about
// fifty times as much, and for the functions that multiply sizes, more.
func TestCelFunctionsAreChargedBySize(t *testing.T) {
	build := func(size uint64) *Surface {
		s, err := NewSurface("size", "", ResultAny, []Var{
			{Name: "s", Type: StringType(), MaxText: size}, {Name: "l", Type: ListOf(StringType()), MaxEntries: size, MaxText: 40},
			{Name: "ll", Type: ListOf(ListOf(IntType())), MaxEntries: size},
		}, Limits{CheckCost: MaxLimits().CheckCost, VarSize: size})
		if err != nil {
			t.Fatal(err)
		}
		return s
	}
	small, large := build(75), build(1500)
	for _, text := range []string{
		"s.replace('a', s)", "'%s%s'.format([s, s])", "'%s'.format([l])", "l.join(',')", "s.split(',')", "strings.quote(s)",
		"base64.encode(bytes(s))", "base64.decode(s)", "regex.replace(s, 'a', 'b')", "s.reverse()", "ll.flatten()", "s.substring(1)",
		"s.trim()", "l.reverse()", "l.distinct()", "l.sort()",
	} {
		a, ps := Check(small, text)
		if len(ps) > 0 {
			t.Errorf("%s: %v", text, ps)
			continue
		}
		b, ps := Check(large, text)
		est := b.Estimate()
		if len(ps) > 0 {
			est = MaxLimits().CheckCost // refused: the worst case is above the ceiling
		}
		if a.Estimate() == 0 || est < a.Estimate()*7 {
			t.Errorf("%s: estimate %d at size 75 and %d at size 1500: not charged by size", text, a.Estimate(), est)
		}
	}
}

// TestTheReviewersCasesAreRefusedAtSave names the three expressions that were reported to kill or stall the
// process, and checks that each is now refused when it is saved.
func TestTheReviewersCasesAreRefusedAtSave(t *testing.T) {
	s, err := NewSurface("review", "", ResultAny, []Var{{Name: "pad", Type: StringType(), MaxText: 1024}, {Name: "l", Type: ListOf(StringType())}}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	thirty := func(call string) string {
		return "cel.bind(r, lists.range(100000), [" + strings.TrimSuffix(strings.Repeat(call+", ", 30), ", ") + "])"
	}
	for name, text := range map[string]string{
		"padding in a loop": "lists.range(100).map(i, 'a'.padStart(1048576,'a').size()).sum()",
		"format":            "'" + strings.Repeat("%s", 30) + "'.format([" + strings.TrimSuffix(strings.Repeat("pad.padStart(1000000, 'a'), ", 30), ", ") + "]).size()",
		"chunk":             thirty("r.chunk(1).size()"),
		"zip":               thirty("r.zip(r).size()"),
	} {
		c, ps := Check(s, text)
		if len(ps) == 0 {
			t.Errorf("%s: saved, with an estimate of %d", name, c.Estimate())
			continue
		}
		if !strings.Contains(ps[0].Message, "worst case") {
			t.Errorf("%s: refused for %q", name, ps[0].Message)
		}
	}
}

// TestTheRunBudgetStopsWhatTheCheckLetsThrough lifts the check ceiling so the expression is saved, and checks that
// the run budget stops it quickly, having made little: one step is about one byte made.
func TestTheRunBudgetStopsWhatTheCheckLetsThrough(t *testing.T) {
	s, err := NewSurface("run", "", ResultAny, nil, Limits{CheckCost: MaxLimits().CheckCost, RunCost: 5_000_000, TextBytes: 1 << 20})
	if err != nil {
		t.Fatal(err)
	}
	c := mustCheck(t, s, "lists.range(15).map(i, 'a'.padStart(1048576,'a').size()).sum()")
	var err2 error
	start := time.Now()
	bytes := allocatedBy(func() { _, err2 = c.Eval(context.Background(), nil) })
	took := time.Since(start)
	if !errors.Is(err2, ErrLimit) {
		t.Fatalf("err = %v, want ErrLimit", err2)
	}
	t.Logf("stopped after %v, having allocated %d bytes", took, bytes)
	if overBound(took, 10*time.Second) || bytes > 256<<20 {
		t.Errorf("stopped after %v and %d bytes, want under 10s and 256 MiB", took, bytes)
	}
}
