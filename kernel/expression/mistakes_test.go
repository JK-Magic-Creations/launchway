package expression

import (
	"strings"
	"testing"
)

// TestEveryMistakeIsExplainedByItsRow: the wrong text of each row gives exactly one problem, with exactly the
// words of the row, and the right text of the row checks.
func TestEveryMistakeIsExplainedByItsRow(t *testing.T) {
	s := newSurface(t, ResultBool, Limits{})
	rows := mistakeTable()
	if len(rows) < 25 {
		t.Fatalf("the table has %d mistakes, want at least 25", len(rows))
	}
	ids := map[string]bool{}
	for _, m := range rows {
		if ids[m.id] {
			t.Errorf("the id %s is used twice", m.id)
		}
		ids[m.id] = true
		_, ps := Check(s, m.wrong)
		if len(ps) != 1 {
			t.Errorf("%s: %q gave %d problems %v, want 1", m.id, m.wrong, len(ps), ps)
			continue
		}
		if ps[0].Message != m.message || ps[0].Suggestion != m.suggestion {
			t.Errorf("%s: %q\n  said    %q / %q\n  want    %q / %q", m.id, m.wrong, ps[0].Message, ps[0].Suggestion, m.message, m.suggestion)
		}
		if _, ps := Check(s, m.right); len(ps) > 0 {
			t.Errorf("%s: the right text %q does not check: %v", m.id, m.right, ps)
		}
	}
}

// TestATemplateMarkerInsideQuotesIsRefusedInATemplateToo: the marker written between the quotes of an expression that
// is itself inside a template is refused with the same words, and an escaped marker in the text of a template is not.
func TestATemplateMarkerInsideQuotesIsRefusedInATemplateToo(t *testing.T) {
	s := newSurface(t, ResultString, Limits{})
	_, ps := Template(s, "name: $"+"{{ '$"+"{{ branch }}' }}")
	if len(ps) != 1 || ps[0].Message != mistakeNamed("template-in-text").message {
		t.Errorf("problems = %v", ps)
	}
	if _, ps := Template(s, "name: $$"+"{{ branch }}"); len(ps) > 0 {
		t.Errorf("an escaped marker in the text of a template was refused: %v", ps)
	}
}

// TestNoMessageShowsTheParsersOrCheckersOwnWords: nothing a person reads has token lists or internal names.
func TestNoMessageShowsTheParsersOrCheckersOwnWords(t *testing.T) {
	s := newSurface(t, ResultBool, Limits{})
	texts := []string{
		"count >", "(((", "branch ==== 'a'", "1 +* 2", "count > 1 ? 2", "[1, 2", "{'a': }", "branch.", "'a' 'b'", "count @ 2", "== 1",
		"count.size()", "tags + 1", "!branch", "branch ? 1 : 2", "build.zzz.yyy", "count in 5", "'a' in 5", "-branch", "branch * 2", "tags[branch]", "count > 'a'",
	}
	for _, m := range mistakeTable() {
		texts = append(texts, m.wrong)
	}
	forbidden := []string{"_", "@", "token", "mismatched", "expecting", "<EOF>", "ERROR", "extraneous", "no viable", "overload", "found no matching", "recognition"}
	for _, text := range texts {
		_, ps := Check(s, text)
		for _, p := range ps {
			for _, f := range forbidden {
				if strings.Contains(p.Message+" "+p.Suggestion, f) {
					t.Errorf("%q: the problem shows %q: %s", text, f, p)
				}
			}
		}
	}
}

func TestMistakesPointAtThePlaceInAMultiLineText(t *testing.T) {
	s := newSurface(t, ResultBool, Limits{})
	_, ps := Check(s, "count > 1 &&\n  branch = 'a'")
	if len(ps) != 1 || ps[0].Line != 2 || ps[0].Column != 10 {
		t.Errorf("problems = %v, want one at line 2, column 10", ps)
	}
}

func TestWordsInsideTextAreNotMistakes(t *testing.T) {
	s := newSurface(t, ResultBool, Limits{})
	for _, text := range []string{"branch == 'this and that or not = & | ;'", `branch == "it's"`, "branch == r'a\\' && count > 1", "branch == '''x 'y' z'''"} {
		if _, ps := Check(s, text); len(ps) > 0 {
			t.Errorf("%q gave %v", text, ps)
		}
	}
}

const (
	mistakesBegin = "<!-- mistakes:begin -->"
	mistakesEnd   = "<!-- mistakes:end -->"
)

// inlineCode writes text as Markdown code, also when the text has a backtick in it.
func inlineCode(s string) string {
	if strings.Contains(s, "`") {
		return "`` " + s + " ``"
	}
	return "`" + s + "`"
}

// mistakesSection writes the "common mistakes" list of the document from the table.
func mistakesSection() string {
	var out strings.Builder
	for _, m := range mistakeTable() {
		out.WriteString("\n- Written: " + inlineCode(m.wrong) + "\n  - Says: " + m.message + ".")
		if m.suggestion != "" {
			out.WriteString(" " + strings.ToUpper(m.suggestion[:1]) + m.suggestion[1:] + ".")
		}
		out.WriteString("\n  - Write instead: " + inlineCode(m.right) + "\n")
	}
	return out.String()
}

func TestCommonMistakesInTheDocumentComeFromTheTable(t *testing.T) {
	root := docRoot(t)
	raw, err := root.ReadFile(docFile)
	if err != nil {
		t.Fatal(err)
	}
	text := string(raw)
	begin, end := strings.Index(text, mistakesBegin), strings.Index(text, mistakesEnd)
	if begin < 0 || end < begin {
		t.Fatalf("docs/reference/expressions.md needs %s and %s", mistakesBegin, mistakesEnd)
	}
	want := text[:begin+len(mistakesBegin)] + "\n" + mistakesSection() + text[end:]
	if *updateDocs {
		if err := root.WriteFile(docFile, []byte(want), 0o600); err != nil {
			t.Fatal(err)
		}
		return
	}
	if text != want {
		t.Error("the common mistakes in docs/reference/expressions.md are out of date: run `go test ./kernel/expression -run TestCommonMistakes -update-docs`")
	}
}
