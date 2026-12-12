package verdict

import (
	"bytes"
	"fmt"
	"io"
	"log"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/tools/protect/check"
)

// Visible makes every byte of a text visible the way `cat -v` does: a control character as ^X, DEL as ^?, a byte
// above 127 as M- and its lower half. Tab and newline are kept.
func Visible(text []byte) string {
	var b strings.Builder
	for _, c := range text {
		if c >= 128 {
			b.WriteString("M-")
			c -= 128
		}
		switch {
		case c == '\t' || c == '\n':
			b.WriteByte(c)
		case c < 32:
			b.WriteByte('^')
			b.WriteByte(c + 64)
		case c == 127:
			b.WriteString("^?")
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

// Safe is one line of text from the change: visible, newlines made spaces.
func Safe(text string) string { return strings.ReplaceAll(Visible([]byte(text)), "\n", " ") }

// Prefixed makes every line of a text from the change visible and prefixes it with "| ", which no line of the judge
// starts with, so that no line of the change can pass for a line of the judge.
func Prefixed(text []byte) string {
	if len(text) == 0 {
		return ""
	}
	lines := strings.Split(strings.TrimSuffix(string(text), "\n"), "\n")
	var b strings.Builder
	for _, l := range lines {
		b.WriteString("| " + Visible([]byte(l)) + "\n")
	}
	return b.String()
}

// PrefixWriter writes what it is given through Prefixed: the writer for anything a run or the change produced.
type PrefixWriter struct{ W io.Writer }

// Write prefixes and writes p.
func (p PrefixWriter) Write(b []byte) (int, error) {
	if _, err := io.WriteString(p.W, Prefixed(b)); err != nil {
		return 0, err
	}
	return len(b), nil
}

// ComparisonText is what the comparison of the protected files said, for the owner.
type ComparisonText struct {
	Status Comparison
	Lines  []string
	// Err is why the comparison could not read the trees.
	Err error
	// BeyondDocs is true when protected files differ beyond docs/gates.md: the comparison then never says that no gate
	// was loosened.
	BeyondDocs bool
}

// Compare runs the comparison of tools/protect/check over two directories that hold fresh exports of the protected
// files of the base and of the head. Its loosenings and recipe lines are information for the owner.
func Compare(baseDir, headDir string) ComparisonText {
	base, err := check.ReadTree(baseDir)
	if err != nil {
		return ComparisonText{Status: CompareFailed, Err: err}
	}
	head, err := check.ReadTree(headDir)
	if err != nil {
		return ComparisonText{Status: CompareFailed, Err: err}
	}
	lines := check.Recipes(base, head)
	findings := check.Compare(base, head)
	lines = append(lines, findings...)
	switch {
	case len(findings) > 0:
		lines = append(lines, fmt.Sprintf("protect: %d loosening(s) of the gates; a change may add rules, targets and gates and make limits stricter, never the reverse", len(findings)))
		return ComparisonText{Status: Loosened, Lines: lines}
	case len(lines) > 0:
		lines = append(lines, fmt.Sprintf("protect: %d gate recipe line(s) changed, shown above verbatim and not judged here", len(lines)))
	default:
		lines = append(lines, fmt.Sprintf("protect: no gate was loosened (%d protected files compared)", len(head)))
	}
	return ComparisonText{Status: NothingLoosened, Lines: lines}
}

func prefixedLines(lines []string) string {
	if len(lines) == 0 {
		return ""
	}
	return Prefixed([]byte(strings.Join(lines, "\n")))
}

// Text is what the owner reads about the comparison.
func (c ComparisonText) Text() string {
	var b strings.Builder
	b.WriteString("judge: what was loosened (information only, never the verdict):\n")
	switch {
	case c.Status == CompareFailed:
		b.WriteString("  the comparison could not read the trees; it makes no claim either way. Its output:\n")
		log.New(PrefixWriter{&b}, "", 0).Print(c.Err)
	case c.Status == NotCompared:
		b.WriteString("  the comparison did not run\n")
	case c.BeyondDocs:
		b.WriteString(prefixedLines(slices.DeleteFunc(slices.Clone(c.Lines), func(l string) bool { return strings.Contains(l, "no gate was loosened") })))
		if c.Status == NothingLoosened {
			b.WriteString("  the comparison found no loosening it knows how to recognise, but protected files differ beyond docs/gates.md: it makes no claim that the gates are unloosened. Read the full diff of the protected paths.\n")
		} else {
			b.WriteString("  the comparison found the loosening listed above\n")
		}
	default:
		b.WriteString(prefixedLines(c.Lines))
	}
	return b.String()
}

// View is everything the owner decides on, computed from Git objects before any code of the change ran.
type View struct {
	// Token delimits the view; no run is given it.
	Token   string
	Changed []string
	// Diff is the full diff of the protected paths, base against head.
	Diff []byte
	// Rules are the lines of quality/rules.json the change removed or added.
	Rules   []string
	Compare ComparisonText
}

// DiffText is the diff as it is shown and written to bin/judge-owner-view.diff: a NUL byte shown as a tilde.
func (v View) DiffText() string {
	return strings.TrimRight(string(bytes.ReplaceAll(v.Diff, []byte{0}, []byte("~"))), "\n")
}

// Render is the owner view, between the two markers.
func (v View) Render() string {
	diff := v.DiffText()
	n := strings.Count(diff, "\n") + 1
	var b strings.Builder
	fmt.Fprintf(&b, "judge: BEGIN OWNER VIEW %s\njudge: every protected path the change touches:\n", v.Token)
	b.WriteString(prefixedLines(v.Changed))
	fmt.Fprintf(&b, "judge: the full content diff of those paths, base against head, %d lines, not truncated (also written to bin/judge-owner-view.diff):\n", n)
	b.WriteString(Prefixed([]byte(diff + "\n")))
	fmt.Fprintf(&b, "judge: end of the full diff (%d lines)\n", n)
	b.WriteString("judge: quality/rules.json, every line removed or added (a new home or an exception is a line here):\n")
	if len(v.Rules) == 0 {
		b.WriteString("  (no line differs)\n")
	} else {
		b.WriteString(prefixedLines(v.Rules))
	}
	b.WriteString(v.Compare.Text())
	fmt.Fprintf(&b, "judge: END OWNER VIEW %s\n", v.Token)
	return b.String()
}

// RulesLines lists every line of quality/rules.json the change removed, then every line it added.
func RulesLines(base, head []byte) []string {
	b, h := strings.Split(string(base), "\n"), strings.Split(string(head), "\n")
	var out []string
	for _, l := range sortedOnly(b, h) {
		out = append(out, "  removed: "+l)
	}
	for _, l := range sortedOnly(h, b) {
		out = append(out, "  added:   "+l)
	}
	return out
}

// sortedOnly is the lines of a that b lacks, sorted, as `comm -23` of the sorted lists gives them.
func sortedOnly(a, b []string) []string {
	a, b = slices.Sorted(slices.Values(a)), slices.Sorted(slices.Values(b))
	var out []string
	j := 0
	for _, l := range a {
		for j < len(b) && b[j] < l {
			j++
		}
		if j < len(b) && b[j] == l {
			j++
			continue
		}
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}
