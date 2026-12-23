package pulls

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const ten = "l1\nl2\nl3\nl4\nl5\nl6\nl7\nl8\nl9\nl10\n"

func TestAnAnchorNamesARealPlace(t *testing.T) {
	for name, a := range map[string]Anchor{
		"line zero": {Path: "a.go", StartLine: 1}, "backwards": {Path: "a.go", StartLine: 5, Line: 2}, "outside": {Path: "../x", Line: 1},
		"absolute": {Path: "/etc/x", Line: 1}, "no path": {Line: 1}, "a side": {Path: "a.go", Line: 1, Side: "left"},
		"too long": {Path: "a.go", StartLine: 1, Line: MaxAnchorLines + 1}, "below zero": {Path: "a.go", Line: -1},
	} {
		if err := a.Validate(); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	a := Anchor{Path: "a.go", Line: 10}
	if err := a.Validate(); err != nil || a.StartLine != 10 || a.Side != SideNew || a.Within(10) != nil || !errors.Is(a.Within(9), ErrInvalid) {
		t.Errorf("%+v %v", a, err)
	}
}

// The patches are Git's own, of files that differ in each way a line can move.
func TestAnAnchorFollowsItsLinesOrIsOutdated(t *testing.T) {
	for _, c := range []struct {
		name, file  string
		start, line int
		first, last int
	}{
		{"two lines above", "n1\nn2\n" + ten, 8, 8, 10, 10},
		{"the line was rewritten", strings.Replace(ten, "l3\n", "x\n", 1), 2, 3, 0, 0},
		{"the line before it was rewritten", strings.Replace(ten, "l3\n", "x\n", 1), 4, 5, 4, 5},
		{"the line after it was rewritten", strings.Replace(ten, "l3\n", "x\n", 1), 1, 2, 1, 2},
		{"a line was put right after it", strings.Replace(ten, "l3\n", "l3\nx\n", 1), 3, 3, 3, 3},
		{"a line was put right before it", strings.Replace(ten, "l3\n", "x\nl3\n", 1), 3, 3, 4, 4},
		{"a line was put inside it", strings.Replace(ten, "l3\n", "l3\nx\n", 1), 3, 4, 0, 0},
		{"lines above were taken out", strings.Replace(ten, "l1\nl2\n", "", 1), 9, 10, 7, 8},
		{"it was taken out", strings.Replace(ten, "l1\nl2\n", "", 1), 2, 2, 0, 0},
		{"changes on both sides", strings.Replace(strings.Replace(ten, "l2\n", "a\nb\nc\n", 1), "l9\n", "", 1), 5, 5, 7, 7},
		{"the last line lost its break", strings.TrimSuffix(ten, "\n"), 9, 9, 9, 9},
		{"nothing changed", ten, 5, 5, 5, 5},
		{"the file is gone", "", 5, 5, 0, 0},
	} {
		for _, bare := range []bool{true, false} {
			got, ok := Anchor{Path: "a", StartLine: c.start, Line: c.line}.Moved(patchOf(t, bare, ten, c.file))
			if want := c.last > 0; ok != want || ok && (got.StartLine != c.first || got.Line != c.last) {
				t.Errorf("%s, with no lines around it %v: %+v %v", c.name, bare, got, ok)
			}
		}
	}
	for _, bad := range []string{"@@ -1,2 +1,2 @@\n l1\n", "@@ nonsense @@", "@@ -1 +1 @@\n?\n?\n"} {
		if _, ok := (Anchor{Path: "a", StartLine: 1, Line: 1}).Moved(bad); ok {
			t.Errorf("a patch that cannot be read moved a comment: %q", bad)
		}
	}
	if _, ok := (Anchor{Path: "a"}).Moved("@@ nonsense @@"); !ok {
		t.Error("a comment on the file is about the file whatever its lines are")
	}
}

func patchOf(t *testing.T, bare bool, before, after string) string {
	t.Helper()
	dir := t.TempDir()
	for name, text := range map[string]string{"before": before, "after": after} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.CommandContext(t.Context(), "git", "diff", "--no-index", "--no-color", "--no-ext-diff", "before", "after")
	if bare {
		cmd = exec.CommandContext(t.Context(), "git", "diff", "--no-index", "--no-color", "--no-ext-diff", "-U0", "before", "after")
	}
	cmd.Dir = dir
	out, err := cmd.Output()
	if exit := (*exec.ExitError)(nil); err != nil && (!errors.As(err, &exit) || exit.ExitCode() != 1) {
		t.Fatal(err)
	}
	return string(out)
}

func TestASuggestionIsTheTextOfItsBlock(t *testing.T) {
	for body, want := range map[string]string{
		"Rename:\n\n```suggestion\nBETTER 4\nBETTER 4b\n```\n": "BETTER 4\nBETTER 4b", "```suggestion\r\nx\r\n```\r\n": "x", "```suggestion\n```": "",
	} {
		if got, ok := Suggestion(body); !ok || got != want {
			t.Errorf("%q: %q %v", body, got, ok)
		}
	}
	for _, body := range []string{"```suggestion\nnever closed", "```go\nx\n```", "text"} {
		if _, ok := Suggestion(body); ok {
			t.Errorf("%q is a suggestion", body)
		}
	}
}

func TestReplaceLines(t *testing.T) {
	for _, c := range []struct {
		in         string
		s, e       int
		with, want string
	}{
		{"a\nb\nc\n", 2, 2, "B", "a\nB\nc\n"}, {"a\nb\nc\n", 2, 3, "X\nY", "a\nX\nY\n"}, {"a\nb\nc\n", 1, 1, "", "b\nc\n"},
		{"a\nb\nc", 3, 3, "C", "a\nb\nC\n"}, {"a\n", 1, 1, "", ""},
	} {
		if got, err := ReplaceLines(c.in, c.s, c.e, c.with); err != nil || got != c.want {
			t.Errorf("%q [%d,%d] %q: got %q %v", c.in, c.s, c.e, c.with, got, err)
		}
	}
	if _, err := ReplaceLines("a\n", 2, 3, "x"); !errors.Is(err, ErrInvalid) {
		t.Error("lines past the end")
	}
}

func TestTheLinesOfACommentAreFoundOnlyWhereTheyAreOnce(t *testing.T) {
	const file = "a\nb\n}\nc\n}\n"
	for name, c := range map[string]struct {
		file, lines string
		start, line int
		ok          bool
	}{
		"one line":        {file, "b\n", 2, 2, true},
		"two lines":       {file, "c\n}\n", 4, 5, true},
		"there twice":     {file, "}\n", 0, 0, false},
		"not there":       {file, "d\n", 0, 0, false},
		"half of a line":  {"abc\n", "b\n", 0, 0, false},
		"no lines at all": {file, "", 0, 0, false},
		"longer":          {"a\n", "a\nb\n", 0, 0, false},
		"an empty file":   {"", "a\n", 0, 0, false},
	} {
		got, ok := Anchor{Path: "f", StartLine: 9, Line: 9}.FoundIn(c.file, c.lines)
		if ok != c.ok || ok && (got.StartLine != c.start || got.Line != c.line) {
			t.Errorf("%s: %+v, %v", name, got, ok)
		}
	}
}

func TestReplacedLinesEndAsTheFileDoesAndTheRestIsLeftAsItWas(t *testing.T) {
	for _, c := range []struct{ in, with, want string }{
		{"a\nb\nc", "B", "a\nB\nc"}, {"a\r\nb\r\nc\r\n", "B\nBB", "a\r\nB\r\nBB\r\nc\r\n"}, {"a\nb\nc", "", "a\nc"},
	} {
		if got, err := ReplaceLines(c.in, 2, 2, c.with); err != nil || got != c.want {
			t.Errorf("%q with %q: %q %v, want %q", c.in, c.with, got, err, c.want)
		}
	}
}

func TestEditsAreMadeTogetherAndTwoOfOneLineAreRefused(t *testing.T) {
	got, err := Apply("a\nb\nc\nd\n", []Edit{{1, 1, 1, "A\nA2"}, {2, 3, 4, "C"}, {3, 2, 2, ""}})
	if err != nil || got != "A\nA2\nC\n" {
		t.Errorf("three edits: %q %v", got, err)
	}
	for name, edits := range map[string][]Edit{"the same line": {{1, 2, 2, "x"}, {2, 2, 2, "y"}}, "one inside the other": {{1, 1, 4, "x"}, {2, 2, 3, "y"}}, "one line in common": {{1, 3, 4, "x"}, {2, 1, 3, "y"}}} {
		if _, err = Apply("a\nb\nc\nd\n", edits); !errors.Is(err, ErrInvalid) || !strings.Contains(Words(err), "suggestions 1 and 2 are about the same lines") {
			t.Errorf("%s: %v", name, err)
		}
	}
	if _, err = Apply("a\n", []Edit{{1, 2, 2, "x"}}); !errors.Is(err, ErrInvalid) {
		t.Errorf("a line past the end: %v", err)
	}
}
