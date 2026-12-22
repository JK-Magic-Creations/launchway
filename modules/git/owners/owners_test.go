package owners

import (
	"context"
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
}

func TestAFileOverTheLimitAndAnEmptyFileAreJudgedWhole(t *testing.T) {
	if got := Parse(strings.Repeat("a", maxBytes+1)); len(got.Problems) != 1 || got.Problems[0].Line != 0 {
		t.Errorf("a file over the limit: %+v", got)
	}
	if got := Parse(""); len(got.Problems) != 0 || len(got.Rules) != 0 {
		t.Errorf("an empty file has no rule and no problem: %+v", got)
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

func TestPatternsMatchTheFilesTheyCover(t *testing.T) {
	for _, c := range []struct {
		pat, file string
		want      bool
	}{
		{"*.md", "a/b/c.md", true}, {"*.md", "a/b/c.mdx", false}, {"/cmd/**", "cmd/x/y.go", true}, {"/cmd/**", "other/cmd/x.go", false},
		{"docs/", "docs", false}, {"docs/", "docs/a", true}, {"src/*/gen", "src/a/gen", true}, {"src/*/gen", "src/a/b/gen", false},
		{"**/gen.go", "gen.go", true}, {"a?c", "abc", true}, {"a?c", "a/c", false}, {"!a", "a", false},
	} {
		if got := len(Parse(c.pat+" @x\n").Of(c.file)) > 0; got != c.want {
			t.Errorf("%s vs %s: %v", c.pat, c.file, got)
		}
	}
}

func TestResolveNeverSkipsAFileWhateverTheSizeOfTheChange(t *testing.T) {
	v := resolve(t, "", false, []string{"a"})
	if v.Present || len(v.OfPath) != 0 || len(v.All) != 0 {
		t.Fatalf("no file: %+v", v)
	}
	files := make([]string, 0, 5000)
	for i := 0; i < 5000; i++ {
		files = append(files, "pkg/f"+strings.Repeat("x", i%7)+".go")
	}
	files = append(files, "secret/key.pem")
	v = resolve(t, "* @ada\nsecret/ @bob @group:sec\n", true, files)
	if !v.Present {
		t.Fatalf("the file is present: %+v", v)
	}
	if got := v.OfPath[files[len(files)-1]]; !slices.Equal(got, []string{"bob", "group:sec"}) {
		t.Errorf("the last file of a large change: %v", got)
	}
	if !slices.Equal(v.All, []string{"ada", "bob", "group:sec"}) {
		t.Errorf("All: %v", v.All)
	}
	v = resolve(t, "a @ada\nbad line\n", true, []string{"z"})
	if len(v.Problems) == 0 || len(v.All) != 0 {
		t.Errorf("a broken file is reported and an unowned file has no owner: %+v", v)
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

func resolve(t *testing.T, text string, found bool, files []string) View {
	t.Helper()
	v, err := Resolve(t.Context(), text, found, files)
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// hostile is a valid owners file as large as one may be, of the patterns that cost the most to match, and as many deep paths as a comparison
// lists, none of which any pattern matches: every pattern is tried in full against every path.
func hostile() (text string, files []string) {
	line := strings.Repeat("**/a/", (maxPattern-1)/5) + "z @ada\n"
	for i := range 300 {
		files = append(files, strings.Repeat("a/", 1000)+strings.Repeat("b", i+1))
	}
	return strings.Repeat(line, maxBytes/len(line)), files
}

// A file whose patterns are too much work for the files changed is not matched at all, and the view says so: the budget is counted before any
// file is matched, so a context that has already ended is never asked.
func TestAFileOfPatternsThatAreTooMuchWorkIsNotMatchedAndTheViewSaysSo(t *testing.T) {
	text, files := hostile()
	if doc := Parse(text); len(doc.Problems) != 0 || len(doc.Rules) < 200 {
		t.Fatalf("the file is to be valid: %d rules, problems %+v", len(doc.Rules), doc.Problems)
	}
	ended, cancel := context.WithCancel(t.Context())
	cancel()
	v, err := Resolve(ended, text, true, files)
	if err != nil {
		t.Fatalf("a file was matched before the budget was counted: %v", err)
	}
	if !v.TooMuchWork || !v.Present || len(v.OfPath) != 0 || len(v.All) != 0 {
		t.Errorf("the view of a file that is too much work: present %v, too much %v, %d paths, owners %v", v.Present, v.TooMuchWork, len(v.OfPath), v.All)
	}
}

// An ordinary file is far below the budget for the most files a comparison lists.
func TestAnOrdinaryFileIsWithinTheBudgetForTheMostFilesListed(t *testing.T) {
	files := make([]string, 0, 300)
	for i := range 300 {
		files = append(files, "services/payments/internal/handlers/retry_budget_"+strings.Repeat("x", i%10)+string(rune('a'+i%26))+".go")
	}
	if v := resolve(t, strings.Repeat("/services/payments/internal/ @group:payments\n", 200), true, files); v.TooMuchWork || !slices.Equal(v.All, []string{"group:payments"}) {
		t.Errorf("an ordinary file: too much %v, owners %v", v.TooMuchWork, v.All)
	}
}

// endingContext ends after it was asked a number of times whether it has.
type endingContext struct {
	context.Context
	left  int
	asked int
}

func (c *endingContext) Err() error {
	c.asked++
	if c.asked > c.left {
		return context.DeadlineExceeded
	}
	return nil
}

func TestResolvingStopsAtTheFileTheContextEndsAt(t *testing.T) {
	ctx := &endingContext{Context: t.Context(), left: 2}
	if _, err := Resolve(ctx, "* @ada\n", true, []string{"a", "b", "c", "d", "e"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("a context that ended while the files were matched: %v", err)
	}
	if ctx.asked != 3 {
		t.Errorf("the context was asked %d times, want once for each of the two files matched and once at the file it ended at", ctx.asked)
	}
}

func TestARepeatedPatternOfAnyFoldersIsOne(t *testing.T) {
	for _, c := range []struct{ pat, want string }{
		{strings.Repeat("**/", 90) + "gen.go", "**/gen.go"}, {"/a/**/**/**/b", "/a/**/b"},
	} {
		got, err := compile(c.pat)
		if err != nil {
			t.Fatal(err)
		}
		want, err := compile(c.want)
		if err != nil {
			t.Fatal(err)
		}
		if got.String() != want.String() {
			t.Errorf("%s is matched as %s, want as %s", c.pat, got, want)
		}
	}
	if got := Parse("/a/**/**/b @x\n").Of("a/b"); !slices.Equal(got, []string{"x"}) {
		t.Errorf("no folder is any folders: %v", got)
	}
}
