package expression

import (
	"net/url"
	slashpath "path"
	"strings"
	"testing"

	"cel.dev/cel-go/common/types"
)

// shellWord reads text the way a POSIX shell reads one word: a backslash makes the next character plain, single
// quotes keep everything between them, and anything else that is not a plain character is not allowed outside
// quotes. ok is false when the word is not made only of those, which is the case when something would run or expand.
func shellWord(word string) (string, bool) {
	var out strings.Builder
	for i := 0; i < len(word); i++ {
		switch c := word[i]; c {
		case '\\':
			if i+1 >= len(word) {
				return "", false
			}
			i++
			out.WriteByte(word[i])
		case '\'':
			end := strings.IndexByte(word[i+1:], '\'')
			if end < 0 {
				return "", false
			}
			out.WriteString(word[i+1 : i+1+end])
			i += end + 1
		default:
			return "", false
		}
	}
	return out.String(), true
}

// tricky builds every text of up to length characters from characters that a shell or a URL treats specially.
func tricky(length int) []string {
	alphabet := []string{"'", "\\", "$", "`", "\"", " ", "\n", "a", "é", ";", "&", "*", "!", "%", "/", "?", "#", "=", "~"}
	out := []string{""}
	frontier := []string{""}
	for n := 0; n < length; n++ {
		var next []string
		for _, f := range frontier {
			for _, c := range alphabet {
				next = append(next, f+c)
			}
		}
		out = append(out, next...)
		frontier = next
	}
	return out
}

func TestShellQuoteReadsBackAsTheSameWord(t *testing.T) {
	for _, text := range tricky(3) {
		got, err := shellQuote(types.String(text), 1<<20)
		if err != nil {
			t.Fatalf("%q: %v", text, err)
		}
		word, ok := shellWord(got)
		if !ok || word != text {
			t.Fatalf("shell.quote(%q) = %s, read back as %q (clean: %v)", text, got, word, ok)
		}
	}
	if _, err := shellQuote(types.String("a\x00b"), 100); err == nil {
		t.Error("a zero byte was accepted")
	}
}

func TestURLEncodingReadsBackAsTheSameText(t *testing.T) {
	for _, text := range tricky(3) {
		for _, keepSlash := range []bool{false, true} {
			got, err := percentEncode("url.encode", types.String(text), 1<<20, keepSlash)
			if err != nil {
				t.Fatal(err)
			}
			back, derr := url.PathUnescape(got)
			if derr != nil || back != text {
				t.Fatalf("encode(%q, slash %v) = %s, reads back %q, %v", text, keepSlash, got, back, derr)
			}
			if strings.ContainsAny(got, "?&=# +") || !keepSlash && strings.Contains(got, "/") {
				t.Fatalf("encode(%q, slash %v) = %s keeps a character that changes the URL", text, keepSlash, got)
			}
		}
	}
}

func TestPathFunctionsAreThePureSlashPathFunctions(t *testing.T) {
	s := newSurface(t, ResultAny, Limits{TextBytes: 100})
	cases := [][2]string{
		{"path.join(['a', 'b'])", "a/b"}, {"path.join(['a', '', 'b', '.', 'c'])", "a/b/c"}, {"path.join(['a', '..', '..', 'b'])", "!goes up a folder"}, {"path.join(['a', 'x/../b'])", "!goes up a folder"}, {"path.join(['a', '/etc'])", "!starts with /"}, {"path.join(['/a', 'b'])", "/a/b"},
		{"path.inside('/work', 'a/b')", "true"}, {"path.inside('/work', 'a/../..')", "false"}, {"path.inside('/work', '/work/../etc')", "false"}, {"path.inside('/work/', '/work')", "true"}, {"path.inside('/', '/etc')", "true"}, {"path.inside('a', 'a/b')", "true"}, {"path.inside('a', 'ab')", "true"}, {"path.inside('a', '/a/b')", "false"},
		{"url.encodePath('a/./b')", "!folder"}, {"url.encodePath('a//b/')", "a//b/"}, {"url.encodePath('/a/b')", "/a/b"}, {"path.join(['a//b', 'c/'])", "a/b/c"},
		{"path.join([])", ""}, {"path.join(['" + strings.Repeat("a", 60) + "', '" + strings.Repeat("b", 60) + "'])", "!longer than the 100 allowed"},
		{"path.join(dyn(['a', 1]))", "!needs a list of text"},
		{"path.base('/a/b/')", "b"}, {"path.base('/')", "/"}, {"path.dir('/a/b/')", "/a/b"}, {"path.dir('a')", "."}, {"path.ext('.bashrc')", ".bashrc"}, {"path.ext('a.b/c')", ""},
		{"url.parse('mailto:a@b.c').scheme", "mailto"}, {"url.parse('http://[::1]:80/').host", "::1"}, {"url.parse('http://h/%zz')", "!not a URL"},
		{"url.parse('http://h/?a=%41&b').query", `{"a":["A"],"b":[""]}`}, {"url.parse('" + strings.Repeat("a", 150) + "')", "!longer than the 100 allowed"},
		{"url.encode('" + strings.Repeat("é", 40) + "')", "!longer than the 100 allowed"},
	}
	evalCases(t, s, cases)
	for _, in := range []string{"a/b/c.txt", "/", "", "a/", "x.y.z", "./a/../b"} {
		for name, f := range map[string]func(string) string{"base": slashpath.Base, "dir": slashpath.Dir, "ext": slashpath.Ext} {
			v, err := evalText(t, s, "path."+name+"('"+in+"')")
			if err != nil || v.String() != f(in) {
				t.Errorf("path.%s(%q) = %v, %v; want %q", name, in, v, err, f(in))
			}
		}
	}
}

func TestModuleAuthorsAreToldThatTemplateResultsAreData(t *testing.T) {
	raw, err := docRoot(t).ReadFile(docFile)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"## For module authors", "shell.quote(text)", "url.encode(text)", "path.join", "json.encode(value)", "RELEASE_TAG: ${{ tag }}", "never the script line"} {
		if !strings.Contains(string(raw), want) {
			t.Errorf("docs/reference/expressions.md does not say %q", want)
		}
	}
}
