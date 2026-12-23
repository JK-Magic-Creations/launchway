package pulls

import (
	"path"
	"slices"
	"strconv"
	"strings"
)

// Side says which file of a change a comment's lines are numbered in: the file as the source branch has it, or as it was at the base.
type Side string

// The sides of a change.
const (
	SideNew Side = "new"
	SideOld Side = "old"
)

// MaxAnchorLines is how many lines a comment may cover.
const MaxAnchorLines = 500

// Anchor is what a thread of comments is about: a file, or lines of it. Line is the last line, or the only one, and StartLine the first; both
// are zero for the whole file.
type Anchor struct {
	Path            string
	Side            Side
	StartLine, Line int
}

// WholeFile says whether the anchor names no line.
func (a Anchor) WholeFile() bool { return a.Line == 0 && a.StartLine == 0 }

// Validate checks an anchor on its own and fills in what may be left out: the side is the new one, and a start that is left out is the line.
func (a *Anchor) Validate() error {
	if !insideRepository(a.Path) {
		return invalid("%q is not a path inside the repository", a.Path)
	}
	if a.Side == "" {
		a.Side = SideNew
	}
	if a.Side != SideNew && a.Side != SideOld {
		return invalid("the side of a comment is new or old, not %q", a.Side)
	}
	if a.WholeFile() {
		return nil
	}
	if a.StartLine == 0 {
		a.StartLine = a.Line
	}
	switch {
	case a.StartLine < 1 || a.Line < 1:
		return invalid("lines are counted from 1")
	case a.StartLine > a.Line:
		return invalid("the first line of the comment, %d, is after its last, %d", a.StartLine, a.Line)
	case a.Line-a.StartLine >= MaxAnchorLines:
		return invalid("a comment covers at most %d lines", MaxAnchorLines)
	}
	return nil
}

// Within refuses an anchor whose lines are not in the file, which has the number of lines given.
func (a Anchor) Within(lines int) error {
	if a.Line > lines {
		return invalid("%s has %d lines, so there is no line %d to comment on", a.Path, lines, a.Line)
	}
	return nil
}

func insideRepository(p string) bool {
	return p != "" && len(p) <= 4096 && !strings.ContainsAny(p, "\x00\n\r") && !strings.HasPrefix(p, "/") && p == path.Clean(p) && p != "." && p != ".." && !strings.HasPrefix(p, "../")
}

// Lines cuts a file into its lines, each without its line break. A last line with no break is a line; an empty file has none.
func Lines(text string) []string {
	if text == "" {
		return nil
	}
	return strings.Split(strings.TrimSuffix(text, "\n"), "\n")
}

// Moved is the anchor in the file a patch makes of the one it is numbered in, and false when a line of it was changed or removed, or another
// was put between two of its lines: the comment is then about code that is no longer there. The patch is a unified one of one file. One that
// cannot be read moves nothing: a comment is called outdated before it is shown at a line it is not about.
func (a Anchor) Moved(patch string) (Anchor, bool) {
	if a.WholeFile() {
		return a, true
	}
	changes, ok := readPatch(patch)
	if !ok {
		return a, false
	}
	shift := 0
	for _, c := range changes {
		if c.removed == 0 {
			// Added after the line c.at.
			if c.at >= a.Line {
				break
			}
			if c.at >= a.StartLine {
				return a, false
			}
		} else {
			if c.at > a.Line {
				break
			}
			if c.at+c.removed > a.StartLine {
				return a, false
			}
		}
		shift += c.added - c.removed
	}
	a.StartLine, a.Line = a.StartLine+shift, a.Line+shift
	return a, true
}

// change is a run of lines of the old file that a patch replaces: removed lines from the line at on, or, when it removes none, lines added
// after the line at.
type change struct{ at, removed, added int }

// readPatch reads the changes of a unified patch, in the order of the file; false when it is not one whole patch.
func readPatch(patch string) ([]change, bool) {
	var r patchReader
	for _, l := range Lines(patch) {
		if !r.line(l) {
			return nil, false
		}
	}
	for i := range r.out {
		if r.out[i].removed == 0 {
			r.out[i].at-- // the lines are added after the line before
		}
	}
	return r.out, r.oldLeft == 0 && r.newLeft == 0
}

// patchReader reads a patch a line at a time. It is in a hunk while lines of either file are left of it, and in a change while the lines
// it reads are removed or added.
type patchReader struct {
	out                   []change
	old, oldLeft, newLeft int
	open                  bool
}

// line reads the next line, and says whether it can be one.
func (r *patchReader) line(l string) bool {
	if r.oldLeft == 0 && r.newLeft == 0 {
		return r.head(l)
	}
	if l == "" {
		return false
	}
	switch l[0] {
	case '\\':
		return true
	case ' ':
		r.old, r.oldLeft, r.newLeft, r.open = r.old+1, r.oldLeft-1, r.newLeft-1, false
	case '-':
		r.change().removed++
		r.old, r.oldLeft = r.old+1, r.oldLeft-1
	case '+':
		r.change().added++
		r.newLeft--
	default:
		return false
	}
	return r.oldLeft >= 0 && r.newLeft >= 0
}

// head reads a line between two hunks: the head of the next, or what a patch says of the file.
func (r *patchReader) head(l string) bool {
	r.open = false
	if !strings.HasPrefix(l, "@@ ") {
		return true
	}
	h, ok := readHunk(l)
	r.old, r.oldLeft, r.newLeft = h.start, h.old, h.new
	if h.old == 0 {
		r.old++ // a hunk that takes no line of the old file names the line before it
	}
	return ok
}

// change is the change the next line belongs to.
func (r *patchReader) change() *change {
	if !r.open {
		r.out, r.open = append(r.out, change{at: r.old}), true
	}
	return &r.out[len(r.out)-1]
}

type hunk struct{ start, old, new int }

// readHunk reads the head of a hunk: @@ -start,lines +start,lines @@.
func readHunk(l string) (hunk, bool) {
	f := strings.Fields(l)
	if len(f) < 4 || f[0] != "@@" || f[3] != "@@" {
		return hunk{}, false
	}
	start, old, ok := readRange(f[1], "-")
	_, added, also := readRange(f[2], "+")
	return hunk{start: start, old: old, new: added}, ok && also
}

func readRange(s, sign string) (start, lines int, ok bool) {
	rest, ok := strings.CutPrefix(s, sign)
	if !ok {
		return 0, 0, false
	}
	first, count, counted := strings.Cut(rest, ",")
	start, err := strconv.Atoi(first)
	if err != nil {
		return 0, 0, false
	}
	if !counted {
		return start, 1, true
	}
	lines, err = strconv.Atoi(count)
	return start, lines, err == nil && lines >= 0
}

// FoundIn is the anchor at the lines given in a file, and false when they are not there, or there more than once: nothing then says which of
// them the comment is about.
func (a Anchor) FoundIn(file, lines string) (Anchor, bool) {
	in, want := Lines(file), Lines(lines)
	if len(want) == 0 {
		return a, false
	}
	at := -1
	for i := 0; i+len(want) <= len(in); i++ {
		if !slices.Equal(in[i:i+len(want)], want) {
			continue
		}
		if at >= 0 {
			return a, false
		}
		at = i
	}
	if at < 0 {
		return a, false
	}
	a.StartLine, a.Line = at+1, at+len(want)
	return a, true
}
