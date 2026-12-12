package expression

import (
	"fmt"
	"sort"
	"strings"
)

// Problem is one thing wrong with an expression found at save time. Line and Column start at 1 and
// count characters, not bytes; in a template they point into the whole text.
type Problem struct {
	Line   int `json:"line"`
	Column int `json:"column"`
	// Message says in plain words what is wrong.
	Message string `json:"message"`
	// Suggestion says what to try, where that is cheap to know; it may be empty.
	Suggestion string `json:"suggestion,omitempty"`
}

// String is the problem as one line.
func (p Problem) String() string {
	out := fmt.Sprintf("line %d, column %d: %s", p.Line, p.Column, p.Message)
	if p.Suggestion != "" {
		out += " (" + p.Suggestion + ")"
	}
	return out
}

// ProblemsError turns problems into one error, for callers that report a single message.
type ProblemsError struct{ Problems []Problem }

// Error lists the problems, one to a line.
func (e *ProblemsError) Error() string { return e.lines() }

// lines is the text of Error: one problem to a line.
func (e *ProblemsError) lines() string {
	lines := make([]string, len(e.Problems))
	for i, p := range e.Problems {
		lines[i] = p.String()
	}
	return strings.Join(lines, "\n")
}

// nearest returns the candidate closest to word when it is close enough to be a typing slip, or "".
func nearest(word string, candidates []string) string {
	best, bestDist := "", max(1, len(word)/3)+1
	for _, c := range candidates {
		if d := distance(strings.ToLower(word), strings.ToLower(c)); d < bestDist {
			best, bestDist = c, d
		}
	}
	if best == word {
		return ""
	}
	return best
}

// distance is the edit distance between two words.
func distance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur := make([]int, len(rb)+1)
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			sub := prev[j-1]
			if ra[i-1] != rb[j-1] {
				sub++
			}
			cur[j] = min(sub, prev[j]+1, cur[j-1]+1)
		}
		prev = cur
	}
	return prev[len(rb)]
}

func sortProblems(ps []Problem) {
	sort.SliceStable(ps, func(i, j int) bool {
		if ps[i].Line != ps[j].Line {
			return ps[i].Line < ps[j].Line
		}
		return ps[i].Column < ps[j].Column
	})
}
