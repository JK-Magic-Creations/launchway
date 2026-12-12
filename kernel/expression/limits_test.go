package expression

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"
)

func TestCheckTimeLimitsRefuse(t *testing.T) {
	deep := strings.Repeat("(", 60) + "1" + strings.Repeat(")", 60)
	cases := []struct {
		name    string
		limits  Limits
		text    string
		message string
	}{
		{"source length", Limits{SourceBytes: 20}, "branch == 'aaaaaaaaaaaaaaaaaaaaaaaaaaaa'", "the longest allowed is 20"},
		{"source length default", Limits{}, "'" + strings.Repeat("a", 5000) + "'", "the longest allowed is 4096"},
		{"parse depth", Limits{}, deep, "nests more than 40 levels"},
		{"parse depth raised", Limits{ParseDepth: 5}, "((((((1))))))", "nests more than 5 levels"},
		{"static cost, nested loops", Limits{}, "nums.all(a, nums.all(b, nums.all(c, a + b + c > 0)))", "in the worst case and the most allowed is 5000000"},
		{"static cost, small ceiling", Limits{CheckCost: 10}, "nums.map(a, a * 2).filter(a, a > 1)", "the most allowed is 10"},
		{"regex not written out", Limits{}, "branch.matches(branch)", "written out between quotes"},
		{"regex global form not written out", Limits{}, "matches(branch, branch)", "written out between quotes"},
		{"regex too long", Limits{PatternBytes: 8}, "branch.matches('abcdefghijkl')", "longest allowed is 8"},
		{"regex not RE2", Limits{}, "branch.matches('(?=a)b')", "not a valid pattern"},
		{"regex library not written out", Limits{}, "regex.extract(branch, branch)", "written out between quotes"},
		{"regex library too long", Limits{PatternBytes: 3}, "regex.replace(branch, 'abcdef', 'x')", "longest allowed is 3"},
		{"no clock", Limits{}, "now()", "there is no value or function called now"},
		{"no input output", Limits{}, "readFile('/etc/passwd')", "there is no value or function called readFile"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, ps := Check(newSurface(t, ResultAny, c.limits), c.text)
			if len(ps) == 0 || !strings.Contains(ps[0].Message, c.message) {
				t.Fatalf("problems = %v, want one containing %q", ps, c.message)
			}
		})
	}
}

func TestRegexPatternsWrittenOutAreAccepted(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	for text, want := range map[string]string{
		"branch.matches('^release/[0-9]+')":                  "true",
		"matches(branch, 'x$')":                              "false",
		"regex.extract(branch, '([0-9]+)\\\\.').orValue('')": "1",
		"regex.replace(branch, '[0-9]', '#')":                "release/#.#",
		"regex.extractAll(branch, '[0-9]').size()":           "2",
		"'a\\nb'.matches('a\\\\nb') && branch.matches('.*')": "true",
	} {
		if v, err := evalText(t, s, text); err != nil || v.String() != want {
			t.Errorf("%s = %v, %v; want %s", text, v, err, want)
		}
	}
}

func TestRunTimeLimitsStop(t *testing.T) {
	big := make([]any, 150)
	for i := range big {
		big[i] = int64(i)
	}
	values := map[string]any{"nums": big}
	run := func(limits Limits, text string, ctx context.Context) error {
		s, err := NewSurface("s", "", ResultAny, []Var{{Name: "nums", Type: ListOf(IntType()), MaxEntries: 150}}, limits)
		if err != nil {
			t.Fatal(err)
		}
		c, ps := Check(s, text)
		if len(ps) > 0 {
			t.Fatalf("%s: %v", text, ps)
		}
		_, err = c.Eval(ctx, values)
		return err
	}
	loop := "nums.all(a, nums.all(b, a + b >= 0))"
	if err := run(Limits{CheckCost: MaxLimits().CheckCost, RunCost: 100}, "nums.all(a, a >= 0)", context.Background()); !errors.Is(err, ErrLimit) {
		t.Errorf("run-time cost limit: err = %v, want ErrLimit", err)
	}
	// The time limit is the highest a surface may have, so this case proves the default cost limit alone; the time limit has its
	// own case below.
	if err := run(Limits{CheckCost: MaxLimits().CheckCost, Timeout: MaxLimits().Timeout}, loop, context.Background()); err != nil {
		t.Errorf("the same loop under the default run limit: %v", err)
	}
	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	if err := run(Limits{CheckCost: MaxLimits().CheckCost}, loop, cancelled); !errors.Is(err, context.Canceled) {
		t.Errorf("a cancelled context: err = %v", err)
	}
	expired, stop := context.WithDeadline(context.Background(), time.Now().Add(-time.Second))
	defer stop()
	if err := run(Limits{CheckCost: MaxLimits().CheckCost}, loop, expired); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("an expired deadline: err = %v", err)
	}
	if err := run(Limits{CheckCost: MaxLimits().CheckCost, Timeout: time.Nanosecond}, loop, context.Background()); !errors.Is(err, ErrLimit) {
		t.Errorf("the surface time limit: err = %v", err)
	}
}

func TestCancellationDuringALoopIsNoticed(t *testing.T) {
	big := make([]any, 1500)
	for i := range big {
		big[i] = int64(i)
	}
	s, err := NewSurface("s", "", ResultAny, []Var{{Name: "nums", Type: ListOf(IntType()), MaxEntries: 1500}}, Limits{CheckCost: MaxLimits().CheckCost, RunCost: MaxLimits().RunCost, Timeout: MaxLimits().Timeout})
	if err != nil {
		t.Fatal(err)
	}
	c := mustCheck(t, s, "nums.all(a, nums.all(b, a + b >= 0))")
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = c.Eval(ctx, map[string]any{"nums": big})
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err = %v, want the deadline", err)
	}
	if took := time.Since(start); overBound(took, 5*time.Second) {
		t.Errorf("the loop kept running for %v after the deadline", took)
	}
}

func TestResultSizeLimit(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{ResultBytes: 100})
	for _, text := range []string{
		"nums.map(n, 'xxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxxx')", "[nums, nums, nums, nums, nums, nums, nums, nums, nums, nums, nums, nums]",
		"{'a': nums, 'b': nums, 'c': nums, 'd': nums, 'e': nums, 'f': nums, 'g': nums, 'h': nums}",
	} {
		if _, err := evalText(t, s, text); !errors.Is(err, ErrLimit) {
			t.Errorf("%s: err = %v, want ErrLimit", text, err)
		}
	}
	if _, err := evalText(t, s, "branch"); err != nil {
		t.Errorf("a small answer was refused: %v", err)
	}
}

func TestMapOrderNeverLeaks(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	for _, text := range []string{
		"build.labels.map(k, k)", "{'z': 1, 'a': 2, 'm': 3, 'q': 4, 'b': 5}.transformList(k, v, k)",
		"{'z': 1, 'a': 2, 'm': 3, 'q': 4, 'b': 5}.filter(k, true)", "{1: 'x', 3: 'y', 2: 'z'}.transformList(k, v, v)",
	} {
		c := mustCheck(t, s, text)
		want, err := c.Eval(context.Background(), testValues())
		if err != nil {
			t.Fatalf("%s: %v", text, err)
		}
		for i := 0; i < 100; i++ {
			got, err := c.Eval(context.Background(), testValues())
			if err != nil || got.String() != want.String() {
				t.Fatalf("%s: run %d gave %v (%v), first gave %v", text, i, got, err, want)
			}
		}
	}
	if v, err := evalText(t, s, "{'z': 1, 'a': 2, 'm': 3}.transformList(k, v, k)"); err != nil || v.String() != `["a","m","z"]` {
		t.Errorf("order = %v, %v; want keys in sorted order", v, err)
	}
}

func TestLoopMacrosGiveClearErrorsOnWrongKinds(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	_, ps := Check(s, "count.map(x, x)")
	if len(ps) == 0 {
		t.Fatal("a loop over a number was accepted")
	}
}
