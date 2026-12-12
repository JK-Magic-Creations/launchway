package expression

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func TestGlobMatch(t *testing.T) {
	cases := []struct {
		text, pattern string
		want          bool
	}{
		{"main", "main", true}, {"main", "mai", false}, {"main", "main*", true}, {"", "", true}, {"", "*", true}, {"", "?", false}, {"a", "?", true},
		{"release/1.2", "release/*", true}, {"release/1/2", "release/*", false}, {"release/1/2", "release/**", true}, {"release/", "release/*", true},
		{"a/b/c.go", "**/*.go", true}, {"c.go", "**/*.go", true}, {"a/b/c.go", "a/**/c.go", true}, {"a/c.go", "a/**/c.go", true}, {"a/c.go", "a/**c.go", true}, {"a/x/y/c.go", "a/**/c.go", true}, {"ac.go", "a/**/c.go", false}, {"a/xc.go", "a/**/c.go", false}, {"c.go", "**/c.go", true}, {"/c.go", "**/c.go", true}, {"x/c.go", "**/*.go", true},
		{"feature-x", "feature-?", true}, {"feature/x", "feature?x", false}, {"v7", "v[0-9]", true}, {"va", "v[0-9]", false}, {"vb", "v[!0-9]", true},
		{"v1", "v[^0-9]", false}, {"v/", "v[!a]", false}, {"x-", "x[a\\-]", true}, {"a]", "a[]]", true}, {"a*b", "a\\*b", true}, {"axb", "a\\*b", false},
		{"é", "?", true}, {"日本", "日*", true}, {"ab", "a[a-c]", true}, {"ad", "a[a-c]", false}, {"abc", "*b*", true}, {"abc", "*d*", false}, {"abab", "*ab", true},
		{"aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaab", "*a*a*a*a*a*a*a*a*a*a*c", false},
	}
	s := newSurface(t, ResultAny, Limits{})
	for _, c := range cases {
		v, err := evalText(t, s, "'"+c.text+"'.globMatch('"+strings.ReplaceAll(c.pattern, `\`, `\\`)+"')")
		if err != nil {
			t.Errorf("%q ~ %q: %v", c.text, c.pattern, err)
			continue
		}
		if got, _ := v.Bool(); got != c.want {
			t.Errorf("%q ~ %q = %v, want %v", c.text, c.pattern, got, c.want)
		}
	}
}

func TestGlobRefusals(t *testing.T) {
	evalCases(t, newSurface(t, ResultAny, Limits{PatternBytes: 12}), [][2]string{
		{"'a'.globMatch('[a')", "!no closing"}, {"'a'.globMatch('[')", "!no closing"}, {"'a'.globMatch('a\\\\')", "!ends with a"}, {"'a'.globMatch('[z-a]')", "!runs backwards"},
		{"'a'.globMatch('[!')", "!no closing"}, {"'a'.globMatch('" + repeat("a", 13) + "')", "!longer than the 12 allowed"},
		{"dyn(1).globMatch('a')", "!cannot use"},
	})
	s, err := NewSurface("s", "", ResultAny, []Var{{Name: "branch", Type: StringType(), MaxText: 20000}}, Limits{})
	if err != nil {
		t.Fatal(err)
	}
	c := mustCheck(t, s, "branch.globMatch('*')")
	_, err = c.Eval(context.Background(), map[string]any{"branch": repeat("a", 17000)})
	var ee *EvalError
	if !errors.As(err, &ee) || !strings.Contains(ee.Message, "the text is longer than the 16384 allowed") {
		t.Errorf("a long text: err = %v", err)
	}
}
