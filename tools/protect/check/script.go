package check

import (
	"slices"
	"strings"
)

func nonComment(text string) []string {
	var out []string
	for _, line := range strings.Split(text, "\n") {
		if t := strings.TrimSpace(line); t != "" && !strings.HasPrefix(t, "#") {
			out = append(out, t)
		}
	}
	return out
}

// compareScript refuses a gate script that loses a flag, a tool or a script it ran, or the set -e line
// it had. The launcher that starts the judge from the base revision may only grow: none of its lines may go.
func compareScript(path, base, head string) []string {
	if base == "" {
		return nil
	}
	var out []string
	b, h := nonComment(base), nonComment(head)
	if gone := lostTokens(b, h); len(gone) > 0 {
		out = append(out, "the script no longer has "+strings.Join(gone, ", "))
	}
	if hasSetE(b) && !hasSetE(h) {
		out = append(out, "the script no longer stops at the first failure (set -e is gone)")
	}
	if path == launcherPath {
		if gone := missing(b, h); len(gone) > 0 {
			out = append(out, "the launcher of the judge may only grow, but these lines are gone: "+strings.Join(gone, " | "))
		}
	}
	return out
}

func hasSetE(lines []string) bool {
	return slices.ContainsFunc(lines, func(l string) bool {
		return strings.HasPrefix(l, "set -") && strings.Contains(strings.Fields(l)[1], "e")
	})
}
