package pulls

import "strings"

// ReplaceLines replaces lines start..end (1-based, inclusive) of content with text (which may be empty: the lines are removed),
// for a suggestion applied as a commit. Lines that are no longer in the file refuse the change in plain words.
func ReplaceLines(content string, start, end int, text string) (string, error) {
	lines := strings.SplitAfter(content, "\n")
	if lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if start < 1 || end > len(lines) || start > end {
		return "", conflict("lines %d to %d are not in the file any more", start, end)
	}
	var rep []string
	if text != "" {
		rep = strings.SplitAfter(text, "\n")
		if rep[len(rep)-1] == "" {
			rep = rep[:len(rep)-1]
		} else {
			rep[len(rep)-1] += "\n"
		}
	}
	out := append(append(append([]string{}, lines[:start-1]...), rep...), lines[end:]...)
	return strings.Join(out, ""), nil
}
