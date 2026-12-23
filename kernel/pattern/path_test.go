package pattern

import (
	"strings"
	"testing"
	"time"
)

// longestPattern is the longest pattern a definition may hold.
const longestPattern = 256

// What a pattern of a trigger covers and what it does not: the table of docs/architecture/pipelines/definition.md, and the edges beside it.
func TestAPatternOfATriggerCoversWhatTheTableSays(t *testing.T) {
	for pattern, c := range map[string]struct{ covers, not []string }{
		"main":        {[]string{"main"}, []string{"main2", "a/main", "", "Main"}},
		"release/*":   {[]string{"release/1.2", "release/"}, []string{"release", "release/1/2", "x/release/1"}},
		"release/**":  {[]string{"release/1.2", "release/1/2", "release/a/b/c"}, []string{"release", "releases/1", "x/release/1"}},
		"src/**":      {[]string{"src/a.go", "src/a/b/c.go"}, []string{"src", "srcs/a.go", "lib/src/a.go"}},
		"**/go.mod":   {[]string{"go.mod", "a/go.mod", "a/b/go.mod"}, []string{"xgo.mod", "a/xgo.mod", "go.mod/a"}},
		"src/**/a.go": {[]string{"src/a.go", "src/x/a.go", "src/x/y/a.go"}, []string{"src/xa.go", "src/x/ba.go", "a.go"}},
		"**/test/**":  {[]string{"test/a", "x/test/a/b"}, []string{"test", "x/tests/a", "xtest/a"}},
		"**":          {[]string{"", "a", "a/b/c"}, nil},
		"*":           {[]string{"", "main"}, []string{"a/b"}},
		"**.md":       {[]string{"a.md", "docs/x/a.md", ".md"}, []string{"a.mdx"}},
		"v**":         {[]string{"v1", "v1/2"}, []string{"w1"}},
		"a**/b":       {[]string{"a/b", "ax/b", "ax/y/b"}, []string{"ab", "b"}},
		"*/x":         {[]string{"a/x", "/x"}, []string{"x", "a/b/x"}},
		"v[0-9]*":     {[]string{"v1", "v1.2.3"}, []string{"v", "vx", "v1/2"}},
		"v[^0-9]":     {[]string{"vx", "vö"}, []string{"v1", "v/", "v"}},
		"fix-?":       {[]string{"fix-1", "fix-ö"}, []string{"fix-", "fix-12", "fix-/"}},
		"a{b}|(c)":    {[]string{"a{b}|(c)"}, []string{"ab", "c"}},
		"größe/*":     {[]string{"größe/1"}, []string{"grösse/1"}},
		"docs/*/*.md": {[]string{"docs/a/b.md"}, []string{"docs/b.md", "docs/a/c/b.md"}},
		"a/**/b/**/c": {[]string{"a/b/c", "a/x/b/y/z/c"}, []string{"a/c", "a/b", "a/xb/c"}},
		"[a":          {nil, []string{"[a", "a", ""}},
	} {
		for _, name := range c.covers {
			if !Path(pattern, name) {
				t.Errorf("%q does not cover %q", pattern, name)
			}
		}
		for _, name := range c.not {
			if Path(pattern, name) {
				t.Errorf("%q covers %q", pattern, name)
			}
		}
	}
}

// A pattern as long as one may be, made to be slow, is matched against a long name in the time of the one times the other.
func TestNoPatternOfATriggerIsSlow(t *testing.T) {
	name := strings.Repeat("a", 4096)
	for _, unit := range []string{"**a", "*a", "**/", "**[a-b]", "*"} {
		pattern := strings.Repeat(unit, longestPattern/len(unit)-1) + "x"
		began := time.Now()
		if Path(pattern, name) {
			t.Errorf("%q covers a name with no x", unit)
		}
		if took := time.Since(began); took > 2*time.Second {
			t.Errorf("a pattern of %q took %v", unit, took)
		}
	}
}

func BenchmarkPathWorst(b *testing.B) {
	name, pattern := strings.Repeat("a", 32<<10), strings.Repeat("**a", 85)
	for b.Loop() {
		Path(pattern, name)
	}
}
