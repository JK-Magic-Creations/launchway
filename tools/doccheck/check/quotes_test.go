package check

import (
	"strings"
	"testing"
)

const builtPage = "---\ntitle: \"P\"\nstatus: exists\n---\n\n"

func TestQuotes(t *testing.T) {
	code := map[string]string{
		"kernel/part/part.go":            "package part\n\nfunc MadeUpName() {}\n\nfunc TestAMadeUpCaseHolds() {}\n",
		"kernel/part/internal/core/d.go": "package core\n",
	}
	for _, c := range []struct {
		name, page string
		want       string // text expected in a problem; empty means none
	}{
		{"a name that is there", "`MadeUpName()` and `part.MadeUpName`", ""},
		{"a name that has gone", "`MadeUpNameGone`", "p.md:6: `MadeUpNameGone` is quoted"},
		{"a method of a type that has gone", "`part.MadeUpGone(ctx)` `part.MadeUpGone`", "`MadeUpGone`"},
		{"a test that was renamed", "`TestAMadeUpCaseRefuses`", "`TestAMadeUpCaseRefuses`"},
		{"the start of a name", "`TestAMadeUp...`", ""},
		{"a start no name has", "`TestAnInventedStart...`", "`TestAnInventedStart...`"},
		{"a word of one capital is anybody's", "a `Down` line", ""},
		{"a name of another's in lower case", "`rpIdHash`", ""},
		{"a source file", "`kernel/part/part.go`", ""},
		{"the end of a source path", "`internal/core/d.go`", ""},
		{"a source file that has gone", "`kernel/part/gone.go`", "`kernel/part/gone.go`"},
		{"a file a how-to makes", "`kernel/notyet/notes.sql`", ""},
		{"a part the reader chooses", "`kernel/part/NAME.go`", ""},
		{"not a source file", "`tools/list` `kernel/part/out.json`", ""},
		{"a fenced block", "```\n`MadeUpNameGone`\n```", ""},
		{"only another page holds it", "`MadeUpOnlyInProse`", "`MadeUpOnlyInProse`"},
		{"an installed package does not count", "`MadeUpInstalled`", "`MadeUpInstalled`"},
	} {
		t.Run(c.name, func(t *testing.T) {
			files := map[string]string{
				"p.md": builtPage + c.page + "\n", "other.md": "MadeUpOnlyInProse\n",
				"web/node_modules/x/x.js": "MadeUpInstalled\n",
			}
			for name, body := range code {
				files[name] = body
			}
			got, err := Quotes(tree(t, files))
			if err != nil {
				t.Fatal(err)
			}
			all := strings.Join(got, "\n")
			if (c.want == "" && len(got) != 0) || !strings.Contains(all, c.want) {
				t.Fatalf("problems %q, want %q", all, c.want)
			}
		})
	}
}

func TestQuotesHoldsOnlyPagesOfWhatIsBuilt(t *testing.T) {
	const quote = "`MadeUpNameGone`\n"
	for name, page := range map[string]string{
		"no front matter":    quote,
		"in development":     "---\nstatus: in-development\n---\n" + quote,
		"next":               "---\nstatus: next\n---\n" + quote,
		"status in the text": "# P\n\n---\nstatus: exists\n---\n" + quote,
	} {
		got, err := Quotes(tree(t, map[string]string{"p.md": page}))
		if err != nil || len(got) != 0 {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}
