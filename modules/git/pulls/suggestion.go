package pulls

import (
	"slices"
	"strings"
)

const fence = "```"

// Suggestion finds the first suggestion of a comment: the text of a block opened with ```suggestion, which would take the place of the lines
// the comment is about. A block that is never closed is none.
func Suggestion(body string) (string, bool) {
	var text []string
	open := false
	for _, l := range strings.Split(body, "\n") {
		l = strings.TrimSuffix(l, "\r")
		mark := strings.TrimRight(l, " ")
		switch {
		case !open:
			open = mark == fence+"suggestion"
		case mark == fence:
			return strings.Join(text, "\n"), true
		default:
			text = append(text, l)
		}
	}
	return "", false
}

// Edit is a suggestion that is applied: the text that takes the place of the lines from Start to End, and the number it is spoken of by.
type Edit struct {
	Number, Start, End int
	With               string
}

// Apply makes all the edits to a file at once, each numbered in the file as it is. Two edits of one line are refused: which would hold is a
// question for a person.
func Apply(file string, edits []Edit) (string, error) {
	sorted := slices.Clone(edits)
	slices.SortStableFunc(sorted, func(a, b Edit) int { return b.Start - a.Start }) // from the end, so that no edit moves the lines of the next
	for i := 1; i < len(sorted); i++ {
		if below, above := sorted[i-1], sorted[i]; above.End >= below.Start {
			return "", invalid("suggestions %d and %d are about the same lines; apply one of them, read the result, and then decide on the other",
				min(above.Number, below.Number), max(above.Number, below.Number))
		}
	}
	for _, e := range sorted {
		var err error
		if file, err = ReplaceLines(file, e.Start, e.End, e.With); err != nil {
			return "", err
		}
	}
	return file, nil
}

// ReplaceLines puts a text in the place of the lines from start to end of a file, and takes them out when the text is empty. What it leaves is
// as it was, a last line with no break too, and the lines it puts in end as those it takes out do.
func ReplaceLines(file string, start, end int, with string) (string, error) {
	lines := Lines(file)
	if start < 1 || end < start || end > len(lines) {
		return "", invalid("the file has %d lines, so the lines %d to %d cannot be replaced", len(lines), start, end)
	}
	bare := !strings.HasSuffix(file, "\n") // the last line has no break
	if with != "" {
		with = strings.TrimSuffix(with, "\n")
		if strings.HasSuffix(lines[start-1], "\r") {
			with = strings.ReplaceAll(with, "\n", "\r\n") + "\r"
		}
	}
	out := append([]string{}, lines[:start-1]...)
	if with != "" {
		out = append(out, with)
	}
	out = append(out, lines[end:]...)
	if len(out) == 0 {
		return "", nil
	}
	text := strings.Join(out, "\n")
	if bare && end < len(lines) {
		return text, nil
	}
	return text + "\n", nil
}
