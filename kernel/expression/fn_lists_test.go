package expression

import (
	"errors"
	"strings"
	"testing"
)

// evalCases runs table cases: each text must give want (as Value.String), or an error holding fails.
func evalCases(t *testing.T, s *Surface, cases [][2]string) {
	t.Helper()
	for _, c := range cases {
		v, err := evalText2(s, c[0])
		var ee *EvalError
		switch {
		case strings.HasPrefix(c[1], "!"):
			if !errors.As(err, &ee) || !strings.Contains(ee.Message+" "+ee.Hint, c[1][1:]) {
				t.Errorf("%s: err = %v (value %v), want an error with %q", c[0], err, v, c[1][1:])
			}
		case err != nil:
			t.Errorf("%s: %v", c[0], err)
		case v.String() != c[1]:
			t.Errorf("%s = %s, want %s", c[0], v.String(), c[1])
		}
	}
}

// evalText2 is evalText for table tests: a check failure becomes an error value.
func evalText2(s *Surface, text string) (Value, error) {
	c, ps := Check(s, text)
	if len(ps) > 0 {
		return Value{}, &EvalError{Message: "does not check: " + ps[0].String()}
	}
	return c.Eval(testContext(), testValues())
}

func TestListHelpers(t *testing.T) {
	evalCases(t, newSurface(t, ResultAny, Limits{TextBytes: 500}), [][2]string{
		{"nums.sum()", "6"}, {"[].sum()", "0"}, {"[1u, 2u].sum()", "3"}, {"[0.5, 0.25].sum()", "0.75"}, {"payload.items.map(i, i.size).sum()", "12"},
		{"[-9223372036854775808, -1].sum()", "!overflow"}, {"[18446744073709551615u, 1u].sum()", "!overflow"},
		{"dyn(['a']).sum()", "!cannot use"}, {"dyn([1, 'a']).sum()", "!needs"}, {"dyn([1u, 'a']).sum()", "!needs"}, {"dyn([1.5, 'a']).sum()", "!needs"},
		{"[1, 2, 3].chunk(5)", "[[1,2,3]]"}, {"[].chunk(2)", "[]"}, {"nums.chunk(1)", "[[3],[1],[2]]"}, {"[1].chunk(-1)", "!at least 1"},
		{"[1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11].chunk(2)", "!longer than the 500 bytes allowed"},
		{"[1, 2].zip(tags.slice(0, 2))", `[[1,"b"],[2,"a"]]`}, {"[].zip([])", "[]"}, {"nums.zip(['a'])", "!same length"},
		{"tags.groupBy(t, t == 'a')", "!must be text"}, {"tags.groupBy(t, string(t == 'a'))", `{"false":["b","c"],"true":["a"]}`},
		{"[].groupBy(x, 'k')", "{}"}, {"payload.items.groupBy(i, i.size > 5 ? 'long' : 'short').keys()", `["long","short"]`},
	})
}

func TestMapHelpers(t *testing.T) {
	evalCases(t, newSurface(t, ResultAny, Limits{}), [][2]string{
		{"build.labels.keys()", `["env","team"]`}, {"build.labels.values()", `["prod","core"]`}, {"{}.keys()", "[]"},
		{"{1: 'a', 2: 'b'}.keys()", "[1,2]"}, {"build.labels.merge({'env': 'dev', 'x': 'y'})", `{"env":"dev","team":"core","x":"y"}`},
		{"{'a': 1}.merge({})", `{"a":1}`}, {"{}.merge({})", "{}"},
		{"dyn(1).keys()", "!cannot use"},
	})
}
