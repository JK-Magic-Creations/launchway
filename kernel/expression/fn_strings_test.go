package expression

import (
	"errors"
	"strings"
	"testing"
)

func TestStringHelpers(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{})
	cases := []struct{ text, want string }{
		{"'a/b'.trimPrefix('a/')", "b"}, {"'a/b'.trimPrefix('')", "a/b"}, {"''.trimSuffix('x')", ""}, {"'a.go'.trimSuffix('.go')", "a"},
		{"'é'.padStart(3, 'ab')", "abé"}, {"'x'.padEnd(4, 'ab')", "xaba"}, {"'x'.padStart(0, '-')", "x"},
		{"'ÀB'.lower()", "àb"}, {"'àb'.upper()", "ÀB"},
		{"'fooBar'.kebabCase()", "foo-bar"}, {"'  --a__b  '.kebabCase()", "a-b"}, {"'v2Beta1'.snakeCase()", "v2_beta1"},
		{"'ABC'.snakeCase()", "abc"}, {"''.kebabCase()", ""}, {"'Foo Bar'.camelCase()", "fooBar"}, {"'one'.camelCase()", "one"},
	}
	for _, c := range cases {
		if v, err := evalText(t, s, c.text); err != nil || v.String() != c.want {
			t.Errorf("%s = %q, %v; want %q", c.text, v.String(), err, c.want)
		}
	}
}

func TestStringHelpersRefuseBadInput(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{TextBytes: 50})
	cases := []struct{ text, want string }{
		{"'x'.padStart(5, '')", "padding must not be empty"}, {"'x'.padEnd(-1, 'a')", "longer than the 50 allowed"},
		{"'x'.padEnd(51, 'a')", "longer than the 50 allowed"}, {"'x'.padEnd(50, 'a').size() == 50 ? 'x'.padStart(99, 'a') : ''", "padStart"},
	}
	for _, c := range cases {
		_, err := evalText(t, s, c.text)
		var ee *EvalError
		if !errors.As(err, &ee) || !strings.Contains(ee.Message, c.want) {
			t.Errorf("%s: err = %v, want %q", c.text, err, c.want)
		}
	}
}

func TestStringHelpersRefuseWrongKinds(t *testing.T) {
	for _, err := range []error{
		func() error { _, e := textArg("f", nil2()); return e }(),
		func() error { _, e := intArg("f", nil2()); return e }(),
		func() error { _, e := listArg("f", nil2()); return e }(),
		func() error { _, e := mapArg("f", nil2()); return e }(),
	} {
		var le *libraryError
		if !errors.As(err, &le) || !strings.HasPrefix(le.msg, "f: needs") {
			t.Errorf("err = %v", err)
		}
	}
}
