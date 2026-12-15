package definition

import (
	"fmt"
	"slices"
	"strings"
	"sync"
	"unicode"

	"github.com/jk-magic-creations/launchway-kernel/kernel/expression"
)

// A step condition is a CEL expression, checked when the file is read and saved with the version of the
// language it was checked under. The expression language is the kernel's (kernel/expression): this package
// declares the one place the expression is used, which values it may read, and how much it may cost.

// ConditionSurfaceName is the name of the expression surface of a step condition.
const ConditionSurfaceName = "pipeline step condition"

// FlightKeys are the values an expression reads from flight. They are all text, and a value that does not
// apply (the tag of a push to a branch) is the empty text, so an expression never fails for a missing key.
func FlightKeys() []string {
	return []string{"branch", "commit", "event", "ref", "short_commit", "tag"}
}

// conditionLimits keep a condition small: a one-line decision, not a program. Every file may hold up to a step
// limit of them, so the cost of reading a file is bounded by these.
func conditionLimits() expression.Limits {
	return expression.Limits{SourceBytes: 1024, CheckCost: 100_000, RunCost: 100_000}
}

var conditionSurface = sync.OnceValues(func() (*expression.Surface, error) {
	return expression.NewSurface(ConditionSurfaceName,
		"Whether a step runs, decided from the facts of the Flight when the step is ready.",
		expression.ResultBool,
		[]expression.Var{{
			Name: "flight",
			Type: expression.MapOf(expression.StringType(), expression.StringType()),
			Doc: "The Flight: event (what started it), ref, branch, tag, commit and short_commit. " +
				"A key that does not apply is empty text.",
			MaxEntries: uint64(len(FlightKeys())),
			MaxText:    512,
		}}, conditionLimits())
})

// ConditionSurface is the expression surface of a step condition, for the planner that evaluates it and the
// editor that describes it.
func ConditionSurface() (*expression.Surface, error) { return conditionSurface() }

// checkCondition checks the text of a condition. Problems are positioned inside the text, from 1.
func checkCondition(text string) (expression.Checked, []expression.Problem, error) {
	s, err := conditionSurface()
	if err != nil {
		return expression.Checked{}, nil, fmt.Errorf("declaring the step condition surface: %w", err)
	}
	checked, problems := expression.Check(s, text)
	if len(text) > s.Limits().SourceBytes {
		return expression.Checked{}, problems, nil // already refused for its length: nothing more is read of it
	}
	problems = append(problems, flightKeyProblems(text)...)
	if len(problems) > 0 {
		slices.SortStableFunc(problems, func(a, b expression.Problem) int {
			if a.Line != b.Line {
				return a.Line - b.Line
			}
			return a.Column - b.Column
		})
		return expression.Checked{}, problems, nil
	}
	return checked, nil, nil
}

// flightKeyProblems finds a read of a key flight does not have. The expression language checks the type of
// flight as a map of text, which cannot tell a missing key from a present one, and a misspelled key is the
// commonest mistake in a condition: it would only fail when a Flight runs. The scan follows the text without
// reading inside quoted text.
func flightKeyProblems(text string) []expression.Problem {
	var out []expression.Problem
	known := FlightKeys()
	for _, r := range flightReads(text) {
		switch {
		case r.bad:
			out = append(out, expression.Problem{Line: r.line, Column: r.column,
				Message:    "flight can only be read as flight.key or flight['key']",
				Suggestion: "the keys of flight are " + strings.Join(known, ", ")})
		case !containsString(known, r.key):
			p := expression.Problem{Line: r.line, Column: r.column, Message: fmt.Sprintf("flight has no key %q", clip(r.key, 40))}
			if near := closest(r.key, known); near != "" {
				p.Suggestion = fmt.Sprintf("did you mean %q?", near)
			} else {
				p.Suggestion = "the keys of flight are " + strings.Join(known, ", ")
			}
			out = append(out, p)
		}
	}
	return out
}

func containsString(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// flightRead is one use of flight in an expression. A use that is not flight.key or flight['key'] is bad: the
// expression language cannot tell the platform which key it reads, so it is refused.
type flightRead struct {
	key          string
	bad          bool
	line, column int
}

// scanner walks the text of an expression, keeping the line and column of the rune it is at.
type scanner struct {
	rs        []rune
	i         int
	line, col int
}

func (sc *scanner) more() bool { return sc.i < len(sc.rs) }

func (sc *scanner) peek(n int) rune {
	if sc.i+n < len(sc.rs) {
		return sc.rs[sc.i+n]
	}
	return 0
}

// next moves past the rune it is at.
func (sc *scanner) next() {
	if sc.rs[sc.i] == '\n' {
		sc.line, sc.col = sc.line+1, 1
	} else {
		sc.col++
	}
	sc.i++
}

func isIdent(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsDigit(r) }

func (sc *scanner) skipSpace() {
	for sc.more() && (sc.rs[sc.i] == ' ' || sc.rs[sc.i] == '\t' || sc.rs[sc.i] == '\n') {
		sc.next()
	}
}

func (sc *scanner) word() string {
	start := sc.i
	for sc.more() && isIdent(sc.rs[sc.i]) {
		sc.next()
	}
	return string(sc.rs[start:sc.i])
}

// skipQuoted moves past the quoted text that starts at the scanner, which may be a triple-quoted text.
func (sc *scanner) skipQuoted() {
	q := sc.rs[sc.i]
	triple := sc.peek(1) == q && sc.peek(2) == q
	n := 1
	if triple {
		n = 3
	}
	for range n {
		sc.next()
	}
	for sc.more() {
		switch {
		case sc.rs[sc.i] == '\\' && sc.i+1 < len(sc.rs):
			sc.next()
			sc.next()
		case sc.rs[sc.i] == q && (!triple || sc.peek(1) == q && sc.peek(2) == q):
			for range n {
				sc.next()
			}
			return
		case sc.rs[sc.i] == '\n' && !triple:
			return
		default:
			sc.next()
		}
	}
}

// flightReads lists every flight.key and flight["key"] in an expression, outside quoted text and comments.
func flightReads(text string) []flightRead {
	var out []flightRead
	sc := &scanner{rs: []rune(text), line: 1, col: 1}
	for sc.more() {
		r := sc.rs[sc.i]
		switch {
		case r == '/' && sc.peek(1) == '/':
			sc.skipLine()
		case r == '\'' || r == '"':
			sc.skipQuoted()
		case isIdent(r):
			if read, ok := sc.identifier(); ok {
				out = append(out, read)
			}
		default:
			sc.next()
		}
	}
	return out
}

func (sc *scanner) skipLine() {
	for sc.more() && sc.rs[sc.i] != '\n' {
		sc.next()
	}
}

// identifier reads a word. It reports a read of flight when the word is flight on its own, and skips the quoted
// text a prefix such as r starts.
func (sc *scanner) identifier() (flightRead, bool) {
	after := sc.i > 0 && sc.rs[sc.i-1] == '.'
	line, col := sc.line, sc.col
	word := sc.word()
	switch {
	case after:
	case isQuotePrefix(word) && (sc.peek(0) == '\'' || sc.peek(0) == '"'):
		sc.skipQuoted()
	case word == "flight":
		read := sc.flightKey()
		if read.bad {
			read.line, read.column = line, col
		}
		return read, true
	}
	return flightRead{}, false
}

func isQuotePrefix(w string) bool { return w == "r" || w == "R" || w == "b" || w == "B" }

// flightKey reads what follows the word flight: .key, .?key or ["key"]. The scanner is left after the word, so
// the text it reads is looked at again. Anything else is a bad read.
func (sc *scanner) flightKey() flightRead {
	look := *sc
	look.skipSpace()
	switch look.peek(0) {
	case '.':
		look.next()
		if look.peek(0) == '?' {
			look.next()
		}
		look.skipSpace()
		line, col := look.line, look.col
		if key := look.word(); key != "" {
			return flightRead{key: key, line: line, column: col}
		}
	case '[':
		look.next()
		look.skipSpace()
		q := look.peek(0)
		if q != '\'' && q != '"' {
			break
		}
		look.next()
		line, col := look.line, look.col
		start := look.i
		for look.more() && look.rs[look.i] != q && look.rs[look.i] != '\\' && look.rs[look.i] != '\n' {
			look.next()
		}
		if !look.more() || look.rs[look.i] != q {
			break
		}
		key := string(look.rs[start:look.i])
		look.next()
		look.skipSpace()
		if look.peek(0) == ']' {
			return flightRead{key: key, line: line, column: col}
		}
	}
	return flightRead{bad: true}
}
