package expression

import (
	"context"
	"testing"
	"time"
)

// fuzzSeeds are expressions that reach the interesting parts of the library; `go test` runs them as
// ordinary tests, and `make fuzz` mutates them for a longer time.
var fuzzSeeds = []string{
	"branch == 'main'", "count > 1 && tags.exists(t, t == 'a')", "nums.map(n, n * 2).sum()", "build.labels.transformList(k, v, k + v)",
	"json.parse('{\"a\": [1, 2]}').a[0]", "json.encode(build)", "build.getPath('labels.team', 'none')", "semver.satisfies('1.2.3', '^1.0.0')",
	"branch.globMatch('release/**')", "branch.matches('^rel')", "timestamp('2024-03-01T10:00:00Z').addMonths(1).formatTime('%F')",
	"tags.groupBy(t, t).keys()", "branch.padStart(20, '-').kebabCase()", "has(build.x) ? build.x : 'd'", "build.?x.orValue('d')",
	"nums.chunk(2).zip(nums.chunk(2))", "'a,b'.split(',').join('+')", "cel.bind(x, 3, x * x)", "[1, 2, 3].all(i, v, v > i)",
	"payload.items.map(i, i.size).sum()", "base64.encodeUrl(b'abc')", "math.greatest(nums)", "((((((1))))))", "'", "${{", "{{{", "1 +", "x.y.z",
}

func fuzzSurface(t testing.TB) *Surface {
	t.Helper()
	return newSurface(t, ResultAny, Limits{RunCost: 200_000, CheckCost: 2_000_000, Timeout: 300 * time.Millisecond, TextBytes: 1 << 14, ResultBytes: 1 << 14})
}

func FuzzCheck(f *testing.F) {
	for _, seed := range fuzzSeeds {
		f.Add(seed)
	}
	s := fuzzSurface(f)
	f.Fuzz(func(t *testing.T, text string) {
		checked, problems := Check(s, text)
		if len(problems) == 0 && checked.c == nil {
			t.Fatalf("no problems and no checked expression for %q", text)
		}
		for _, p := range problems {
			if p.Line < 1 || p.Column < 1 || p.Message == "" {
				t.Fatalf("a problem without a position or a message for %q: %+v", text, p)
			}
		}
		tmpl, tproblems := Template(s, text)
		if (len(tproblems) == 0) != (tmpl.t != nil) {
			t.Fatalf("template of %q: problems %v but template %v", text, tproblems, tmpl.t != nil)
		}
	})
}

func FuzzEval(f *testing.F) {
	for _, seed := range fuzzSeeds {
		f.Add(seed)
	}
	s := fuzzSurface(f)
	f.Fuzz(func(t *testing.T, text string) {
		checked, problems := Check(s, text)
		if len(problems) > 0 {
			return
		}
		first, err1 := checked.Eval(context.Background(), testValues())
		second, err2 := checked.Eval(context.Background(), testValues())
		if (err1 == nil) != (err2 == nil) || err1 == nil && first.String() != second.String() {
			t.Fatalf("%q is not deterministic: %v / %v and %v / %v", text, first, err1, second, err2)
		}
	})
}
