package definition

import (
	"fmt"
	"strings"
	"testing"
)

// steps writes a pipeline of steps that each run x in the same image; each line is name: needs.
func steps(lines ...string) string {
	var b strings.Builder
	b.WriteString("pipeline: p\nsteps:\n")
	for _, l := range lines {
		name, needs, _ := strings.Cut(l, "=")
		fmt.Fprintf(&b, "  %s: { image: %s, run: x", name, okImage)
		if needs != "" {
			fmt.Fprintf(&b, ", needs: [%s]", needs)
		}
		b.WriteString(" }\n")
	}
	return b.String()
}

func TestNeedsAreChecked(t *testing.T) {
	cases := []struct {
		name string
		src  string
		want []want
	}{
		{"a step that does not exist", "pipeline: p\nsteps:\n  build: { image: " + okImage + ", run: x }\n  test: { image: " + okImage + ", run: x, needs: [‹buid] }\n",
			[]want{{code: CodeNeedsUnknown, path: "steps.test.needs[0]", msg: `did you mean "build"?`}}},
		{"no step near", "pipeline: p\nsteps:\n  build: { image: " + okImage + ", run: x }\n  test: { image: " + okImage + ", run: x, needs: ‹deploy }\n",
			[]want{{code: CodeNeedsUnknown, path: "steps.test.needs", msg: "the steps are build, test"}}},
		{"the step itself", "pipeline: p\nsteps:\n  a: { image: " + okImage + ", run: x, needs: [‹a] }\n",
			[]want{{code: CodeNeedsSelf, path: "steps.a.needs[0]", msg: `the step "a" needs itself`}}},
		{"a need listed twice", "pipeline: p\nsteps:\n  a: { image: " + okImage + ", run: x }\n  b: { image: " + okImage + ", run: x, needs: [a, ‹a] }\n",
			[]want{{code: CodeNeedsDuplicate, path: "steps.b.needs[1]", msg: `"a" is listed twice`}}},
		{"a loop of two", "pipeline: p\nsteps:\n  a: { image: " + okImage + ", run: x, needs: [‹b] }\n  b: { image: " + okImage + ", run: x, needs: [a] }\n",
			[]want{{code: CodeNeedsCycle, path: "steps.a.needs[0]", msg: "a needs b, b needs a"}}},
		{"a loop of three is named in order, once, at its first step", steps("a=‹c", "b=a", "c=b"),
			[]want{{code: CodeNeedsCycle, path: "steps.a.needs[0]", msg: "a needs c, c needs b, b needs a"}}},
		{"the loop starts at the first step of the file that is in it", steps("x", "b=‹c", "a=b", "c=a"),
			[]want{{code: CodeNeedsCycle, path: "steps.b.needs[0]", msg: "b needs c, c needs a, a needs b"}}},
		{"two separate loops are two problems", steps("a=‹b", "b=a", "c=‹d", "d=c"),
			[]want{{code: CodeNeedsCycle, path: "steps.a.needs[0]", msg: "a needs b, b needs a"}, {code: CodeNeedsCycle, path: "steps.c.needs[0]", msg: "c needs d, d needs c"}}},
		{"a loop with a tail", steps("t=a", "a=‹b", "b=a"),
			[]want{{code: CodeNeedsCycle, path: "steps.a.needs[0]", msg: "a needs b, b needs a"}}},
		{"the shortest loop is the one named", steps("a=‹b,c", "b=c,a", "c=a"),
			[]want{{code: CodeNeedsCycle, path: "steps.a.needs[0]", msg: "a needs b, b needs a"}}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) { expect(t, c.src, c.want...) })
	}
}

func TestManyStepsAreListedBriefly(t *testing.T) {
	var lines []string
	for i := 0; i < 12; i++ {
		lines = append(lines, fmt.Sprintf("step%02d", i))
	}
	lines = append(lines, "last=zzzzzzzzzzzzzzzz")
	r := parseText(steps(lines...))
	if len(r.Problems) != 1 || !strings.Contains(r.Problems[0].Suggestion, "and 5 more") {
		t.Fatalf("got %v", r.Problems)
	}
}

func TestAGraphWithoutLoopsIsAccepted(t *testing.T) {
	d := valid(t, steps("a", "b=a", "c=a", "d=b,c", "e=d,a", "f"))
	if len(d.Steps) != 6 || strings.Join(d.Steps[3].Needs, ",") != "b,c" {
		t.Fatalf("got %+v", d.Steps)
	}
}

func TestTheLengthOfAChainIsBounded(t *testing.T) {
	chain := func(n int) string {
		lines := []string{"s0"}
		for i := 1; i < n; i++ {
			lines = append(lines, fmt.Sprintf("s%d=s%d", i, i-1))
		}
		return steps(lines...)
	}
	opt := Options{File: DefaultPath, Limits: Limits{NeedsDepth: 5}}
	if r := Parse([]byte(chain(5)), opt); r.Definition == nil {
		t.Fatalf("a chain at the limit was refused: %v", r.Problems)
	}
	r := Parse([]byte(chain(7)), opt)
	if len(r.Problems) != 1 {
		t.Fatalf("got %v", r.Problems)
	}
	p := r.Problems[0]
	if p.Code != CodeLimitExceeded || p.Limit != "needs_depth" || p.Path != "steps.s5.needs" || !strings.Contains(p.Message, "chain of 6 steps") {
		t.Fatalf("got %+v", p)
	}
}

func TestNeedsAcceptsOneStepOrAList(t *testing.T) {
	d := valid(t, "pipeline: p\nsteps:\n  a: { image: "+okImage+", run: x }\n  b: { image: "+okImage+", run: x, needs: a }\n  c:\n    image: "+okImage+"\n    run: x\n    needs:\n      - a\n      - b\n")
	if strings.Join(d.Steps[1].Needs, ",") != "a" || strings.Join(d.Steps[2].Needs, ",") != "a,b" {
		t.Fatalf("got %+v", d.Steps)
	}
}
