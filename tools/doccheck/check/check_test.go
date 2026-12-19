package check

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tree(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

var cases = []struct {
	name  string
	files map[string]string
	want  string // text expected in a problem; empty means none
}{
	{"good link", map[string]string{"a.md": "[b](b.md)\n", "b.md": "# B\n"}, ""},
	{"missing file", map[string]string{"a.md": "see [b](nope.md)\n"}, "a.md:1: link to a file that does not exist: nope.md"},
	{"good anchor", map[string]string{"a.md": "[x](b.md#the-rules)\n", "b.md": "## The rules\n"}, ""},
	{"missing anchor", map[string]string{"a.md": "[x](b.md#other)\n", "b.md": "## The rules\n"}, "link to a heading that does not exist: b.md#other"},
	{"anchor in the same file", map[string]string{"a.md": "# Top `code`\n\n[up](#top-code)\n"}, ""},
	{"missing anchor in the same file", map[string]string{"a.md": "[up](#nowhere)\n"}, "#nowhere"},
	{"link in a subdirectory", map[string]string{"d/a.md": "[x](../b.md)\n", "b.md": "# B\n"}, ""},
	{"image", map[string]string{"a.md": "![pic](pic.png)\n"}, "pic.png"},
	{"other site", map[string]string{"a.md": "[x](https://example.com/x) [m](mailto:a@example.com)\n"}, ""},
	{"fenced code is ignored", map[string]string{"a.md": "```\n[x](nope.md)\n```\n"}, ""},
	{"link to a directory", map[string]string{"a.md": "[d](d/)\n", "d/x.md": "# X\n"}, ""},
	{"link with a title", map[string]string{"a.md": "[b](b.md \"title\")\n", "b.md": "# B\n"}, ""},
	{"a bin directory that is not the root's is read", map[string]string{"d/bin/a.md": "[x](nope.md)\n"}, "nope.md"},
	{"node_modules is read", map[string]string{"node_modules/a.md": "[x](nope.md)\n"}, "nope.md"},
	{"the installed packages of the documentation site are not read", map[string]string{"docs/node_modules/p/README.md": "[x](nope.md)\n", "docs/a.md": "# A\n"}, ""},
	{"the installed packages of the web application are not read", map[string]string{"web/node_modules/p/README.md": "[x](nope.md)\n", "b.md": "# B\n"}, ""},
	{"a dead link in docs still fails", map[string]string{"docs/node_modules/p/README.md": "[x](nope.md)\n", "docs/a.md": "[x](gone.md)\n"}, "docs/a.md:1: link to a file that does not exist: gone.md"},
	{"a node_modules below docs/ in a subdirectory is read", map[string]string{"docs/d/node_modules/a.md": "[x](nope.md)\n"}, "nope.md"},
	{"vendor is read", map[string]string{"vendor/a.md": "[x](nope.md)\n"}, "nope.md"},
	{"the root's bin is not", map[string]string{"bin/a.md": "[x](nope.md)\n", "b.md": "# B\n"}, ""},
	{"an unwritten page", map[string]string{"a.md": "# A\n\n> Not written. <!-- lw:unwritten -->\n"}, "a.md: the page is not written"},
	{"the marker in a nested page", map[string]string{"d/e/a.md": "<!-- lw:unwritten -->\n"}, "d/e/a.md: the page is not written"},
	{"no Markdown at all", map[string]string{"a.txt": "x"}, "no Markdown files found"},
}

func TestLinks(t *testing.T) {
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			problems, err := Links(tree(t, c.files))
			if err != nil {
				t.Fatal(err)
			}
			joined := strings.Join(problems, "\n")
			if c.want == "" && joined != "" {
				t.Fatalf("unexpected problems: %s", joined)
			}
			if !strings.Contains(joined, c.want) {
				t.Fatalf("problems %q lack %q", joined, c.want)
			}
		})
	}
}

func TestLinksFailsOnAMissingDirectory(t *testing.T) {
	if _, err := Links(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("expected an error")
	}
}

func TestSlug(t *testing.T) {
	if got := slug("What is a `module`? (in 3 words)"); got != "what-is-a-module-in-3-words" {
		t.Fatalf("got %q", got)
	}
}
