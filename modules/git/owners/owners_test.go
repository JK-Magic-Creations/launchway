package owners

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

func TestParsingAndLastMatchWins(t *testing.T) {
	doc := Parse("\xef\xbb\xbf# who owns what\n* @ada\n/docs/ @bob @group:writers  # trailing comment\n*.go\t@cy\t# tab comment\n/internal/**/gen.go\n\n")
	if len(doc.Problems) != 0 {
		t.Fatalf("%+v", doc.Problems)
	}
	for _, c := range []struct {
		file string
		want []string
	}{
		{"README.md", []string{"ada"}},
		{"docs/a/b.md", []string{"bob", "group:writers"}},
		{"sub/docs/a.md", []string{"ada"}}, // /docs/ is anchored to the root
		{"main.go", []string{"cy"}},
		{"deep/er/x.go", []string{"cy"}},
		{"internal/gen.go", nil}, // a pattern with no owners makes it unowned again
		{"internal/a/b/gen.go", nil},
		{"internal/a/b/other.go", []string{"cy"}},
	} {
		if got := doc.Of(c.file); !slices.Equal(got, c.want) {
			t.Errorf("%s: %v, want %v", c.file, got, c.want)
		}
	}
}

func TestAFolderMatchesAtAnyDepthUnlessAnchored(t *testing.T) {
	doc := Parse("docs/ @a\n/docs/private/ @b\nvendor/ @c\n")
	for file, want := range map[string]string{"docs/x.md": "a", "docs/private/x.md": "b", "pkg/docs/x.md": "a", "a/vendor/x/y.go": "c"} {
		got := ""
		if o := doc.Of(file); len(o) > 0 {
			got = o[0]
		}
		if got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}

func TestProblemsAreSaidPlainlyWithTheirLine(t *testing.T) {
	doc := Parse("good.txt @ada\n!neg @ada\nbad[1] @ada\nnoat.txt ada\nempty @\n../x @ada\nspace.txt @a,b\n" + strings.Repeat("x", 301) + " @a\n")
	lines := map[int]bool{}
	for _, p := range doc.Problems {
		lines[p.Line] = true
		if p.Message == "" || strings.Contains(p.Message, "invalid owners file") {
			t.Errorf("message %q", p.Message)
		}
	}
	for _, n := range []int{2, 3, 4, 5, 6, 7, 8} {
		if !lines[n] {
			t.Errorf("line %d was not reported: %+v", n, doc.Problems)
		}
	}
	if lines[1] || len(doc.Rules) != 1 {
		t.Errorf("the good line counts: %+v", doc.Rules)
	}
	err := doc.Valid()
	if !errors.Is(err, ErrInvalid) || !strings.Contains(Words(err), "line 2") || !strings.Contains(Words(err), "and ") || !strings.Contains(Words(err), File) {
		t.Errorf("Valid: %v", err)
	}
}

func TestAFileOverTheLimitAndAnEmptyFileAreJudgedWhole(t *testing.T) {
	if got := Parse(strings.Repeat("a", maxBytes+1)); len(got.Problems) != 1 || got.Problems[0].Line != 0 {
		t.Errorf("a file over the limit: %+v", got)
	}
	if err := Parse("").Valid(); err != nil {
		t.Errorf("an empty file is valid: %v", err)
	}
	if err := Parse(strings.Repeat("a", maxBytes+1)).Valid(); err == nil || strings.Contains(Words(err), "line 0") {
		t.Errorf("a whole-file problem names no line: %v", err)
	}
}

func TestPatternsAreRefusedWhenTheyCannotBeHeld(t *testing.T) {
	for _, p := range []string{"", "/", "a b", "a{b}", "a***", "src/..", ".."} {
		if validPattern(p) == "" {
			t.Errorf("%q was taken", p)
		}
	}
	long := Parse("a @" + strings.Repeat("n", maxName+1) + "\n")
	if len(long.Problems) != 1 {
		t.Errorf("a name too long: %+v", long)
	}
	many := Parse("a" + strings.Repeat(" @x", maxPerRule+1) + "\n")
	if len(many.Problems) != 1 || len(many.Rules) != 0 {
		t.Errorf("too many owners: %+v", many)
	}
	var b strings.Builder
	for i := 0; i < maxRules+2; i++ {
		b.WriteString("f @a\n")
	}
	if got := Parse(b.String()); len(got.Rules) != maxRules || len(got.Problems) != 1 {
		t.Errorf("too many rules: %d rules %d problems", len(got.Rules), len(got.Problems))
	}
	if got := Parse("a @x @x\n"); !slices.Equal(got.Rules[0].Owners, []string{"x"}) {
		t.Errorf("an owner twice is one: %+v", got.Rules)
	}
}

func TestMatchPath(t *testing.T) {
	for _, c := range []struct {
		pat, file string
		want      bool
	}{
		{"*.md", "a/b/c.md", true}, {"*.md", "a/b/c.mdx", false}, {"/cmd/**", "cmd/x/y.go", true}, {"/cmd/**", "other/cmd/x.go", false},
		{"docs/", "docs", false}, {"docs/", "docs/a", true}, {"src/*/gen", "src/a/gen", true}, {"src/*/gen", "src/a/b/gen", false},
		{"**/gen.go", "gen.go", true}, {"a?c", "abc", true}, {"a?c", "a/c", false}, {"!a", "a", false},
	} {
		if got := MatchPath(c.pat, c.file); got != c.want {
			t.Errorf("%s vs %s: %v", c.pat, c.file, got)
		}
	}
}

func TestResolveNeverSkipsAFileWhateverTheSizeOfTheChange(t *testing.T) {
	v, doc := Resolve("", false, []string{"a"})
	if v.Present || len(doc.Rules) != 0 || len(v.Files) != 0 {
		t.Fatalf("no file: %+v", v)
	}
	files := make([]string, 0, 5000)
	for i := 0; i < 5000; i++ {
		files = append(files, "pkg/f"+strings.Repeat("x", i%7)+".go")
	}
	files = append(files, "secret/key.pem")
	v, _ = Resolve("* @ada\nsecret/ @bob @group:sec\n", true, files)
	if !v.Present || len(v.Files) != len(files) {
		t.Fatalf("every file resolved: %d of %d", len(v.Files), len(files))
	}
	if last := v.Files[len(v.Files)-1]; !slices.Equal(last.Owners, []string{"bob", "group:sec"}) {
		t.Errorf("the last file of a large change: %+v", last)
	}
	if !slices.Equal(v.All, []string{"ada", "bob", "group:sec"}) {
		t.Errorf("All: %v", v.All)
	}
	v, _ = Resolve("a @ada\nbad line\n", true, []string{"z"})
	if len(v.Problems) == 0 || v.Files[0].Owners == nil || len(v.Files[0].Owners) != 0 {
		t.Errorf("a broken file is reported and an unowned file has an empty list: %+v", v)
	}
}

func TestChangedPathsHoldBothSidesOfARenameOnce(t *testing.T) {
	got := ChangedPaths([][2]string{{"b.go", "a.go"}, {"c.go", ""}, {"b.go", ""}})
	if !slices.Equal(got, []string{"a.go", "b.go", "c.go"}) {
		t.Errorf("%v", got)
	}
	if got := ChangedPaths(nil); got == nil || len(got) != 0 {
		t.Errorf("empty is an empty list: %v", got)
	}
}
