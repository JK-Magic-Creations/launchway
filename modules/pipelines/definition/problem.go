package definition

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// Severity says whether a problem stops the definition from being used.
type Severity string

// The two severities. A warning never blocks: the definition is still produced.
const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Code names the kind of a problem, so that a program (the editor, a policy, a test) can treat one kind apart
// from another without reading the words.
type Code string

// The problem codes. The first five are the codes the specification plans for the failure table of the
// definition page; the rest name the other rules of the format.
const (
	CodeSyntax         Code = "syntax"
	CodeUnknownKey     Code = "unknown_key"
	CodeDuplicateKey   Code = "duplicate_key"
	CodeNeedsCycle     Code = "needs_cycle"
	CodeLimitExceeded  Code = "limit_exceeded"
	CodeNotYet         Code = "not_yet_supported"
	CodeType           Code = "wrong_type"
	CodeRequired       Code = "required"
	CodeValue          Code = "invalid_value"
	CodeAnchor         Code = "anchor"
	CodeNeedsUnknown   Code = "needs_unknown"
	CodeNeedsSelf      Code = "needs_self"
	CodeNeedsDuplicate Code = "needs_duplicate"
	CodeImage          Code = "image_invalid"
	CodeInlineSecret   Code = "inline_secret"
	CodeSecretName     Code = "secret_name_literal"
	CodeEnvConflict    Code = "env_conflict"
	CodeExpression     Code = "expression_invalid"
	CodeSubstitution   Code = "no_substitution"
	CodeFloatingTag    Code = "image_floating_tag"
	CodeReserved       Code = "reserved_name"
	CodeInlineLong     Code = "inline_code_long"
	// CodeNotStarted is of a trigger that is read and starts nothing yet.
	CodeNotStarted Code = "trigger_not_started"
)

// Codes lists every problem code, for the reference and for a program that maps codes to its own words.
func Codes() []Code {
	return []Code{CodeSyntax, CodeUnknownKey, CodeDuplicateKey, CodeNotYet, CodeAnchor, CodeType, CodeRequired, CodeValue,
		CodeReserved, CodeNeedsUnknown, CodeNeedsSelf, CodeNeedsDuplicate, CodeNeedsCycle, CodeImage, CodeInlineSecret,
		CodeEnvConflict, CodeExpression, CodeLimitExceeded, CodeFloatingTag, CodeSubstitution, CodeSecretName, CodeInlineLong, CodeNotStarted}
}

// Problem is one thing wrong with a definition file, with where it is. Line and Column start at 1 and count
// characters; they are zero when the problem is about the file as a whole (its size, for example).
type Problem struct {
	Severity Severity `json:"severity"`
	Code     Code     `json:"code"`
	File     string   `json:"file,omitempty"`
	Line     int      `json:"line,omitempty"`
	Column   int      `json:"column,omitempty"`
	// Path is the key path of the value: steps.build.image, steps.build.needs[1].
	Path string `json:"path,omitempty"`
	// Message says in plain words what is wrong.
	Message string `json:"message"`
	// Suggestion says what to write instead, where that is cheap to know.
	Suggestion string `json:"suggestion,omitempty"`
	// Limit names the limit that was exceeded (a field of Limits, in snake case), for CodeLimitExceeded.
	Limit string `json:"limit,omitempty"`
}

// String is the problem as one line: file:line:column: path: message (suggestion).
func (p Problem) String() string {
	var b strings.Builder
	if p.File != "" {
		b.WriteString(p.File)
	}
	if p.Line > 0 {
		if b.Len() > 0 {
			b.WriteByte(':')
		}
		fmt.Fprintf(&b, "%d", p.Line)
		if p.Column > 0 {
			fmt.Fprintf(&b, ":%d", p.Column)
		}
	}
	if b.Len() > 0 {
		b.WriteString(": ")
	}
	if p.Severity == SeverityWarning {
		b.WriteString("warning: ")
	}
	if p.Path != "" {
		b.WriteString(p.Path + ": ")
	}
	b.WriteString(p.Message)
	if p.Suggestion != "" {
		b.WriteString(" (" + p.Suggestion + ")")
	}
	return b.String()
}

// Error makes a Problem an error, so that one can be returned alone.
func (p Problem) Error() string { return p.String() }

// Problems is a list of problems sorted by position.
type Problems []Problem

// Error lists the errors, one to a line. Warnings are not part of it.
func (ps Problems) Error() string {
	var lines []string
	for _, p := range ps {
		if p.Severity != SeverityWarning {
			lines = append(lines, p.String())
		}
	}
	return strings.Join(lines, "\n")
}

// Errors returns the problems that block the definition.
func (ps Problems) Errors() Problems {
	return slices.DeleteFunc(slices.Clone(ps), func(p Problem) bool { return p.Severity == SeverityWarning })
}

// Warnings returns the problems that do not block it.
func (ps Problems) Warnings() Problems {
	return slices.DeleteFunc(slices.Clone(ps), func(p Problem) bool { return p.Severity != SeverityWarning })
}

// What Format prints is bounded, whatever the problems and the source are: the most problems, the most bytes,
// and the widest excerpt of a line.
const (
	formatMaxProblems = 50
	formatMaxBytes    = 64 << 10
	excerptRunes      = 120
)

// Format writes the problems with the line of the file each one points at and a mark under the place, so that
// a person sees what to change without counting lines:
//
//	.launchway/pipeline.yaml:6:5: steps.build.colour: unknown key "colour" ...
//	    6 |     colour: blue
//	      |     ^^^^^^
//
// A line that holds what looks like a credential is not shown, whatever the problem is: the printed problems
// may go to a log. A long line is shown as a window around the place.
func (ps Problems) Format(source []byte) string {
	lines := splitLines(string(source))
	var b strings.Builder
	for i, p := range ps {
		if i >= formatMaxProblems || b.Len() >= formatMaxBytes {
			fmt.Fprintf(&b, "and %d more problems\n", len(ps)-i)
			break
		}
		b.WriteString(p.String())
		b.WriteByte('\n')
		if p.Line >= 1 && p.Line <= len(lines) {
			writeExcerpt(&b, p, lines[p.Line-1])
		}
	}
	return b.String()
}

func writeExcerpt(b *strings.Builder, p Problem, line string) {
	gutter := fmt.Sprintf("%d", p.Line)
	pad := strings.Repeat(" ", len(gutter))
	holdsValue := p.Code == CodeInlineSecret || p.Code == CodeSecretName || p.Code == CodeUnknownKey && strings.Contains(p.Path, ".secrets.")
	if kind, _ := findSecret(line); kind != "" || holdsValue {
		fmt.Fprintf(b, "  %s | (the line is not shown: it holds what looks like a credential)\n", gutter)
		return
	}
	runes := []rune(line)
	col := min(max(p.Column, 1), len(runes)+1)
	start := max(0, col-1-excerptRunes/2)
	end := min(len(runes), start+excerptRunes)
	shown := strings.ReplaceAll(string(runes[start:end]), "\t", " ")
	lead, tail := "", ""
	if start > 0 {
		lead = "…"
	}
	if end < len(runes) {
		tail = "…"
	}
	width := min(tokenWidth(runes[col-1:]), max(end-(col-1), 1))
	fmt.Fprintf(b, "  %s | %s%s%s\n", gutter, lead, shown, tail)
	fmt.Fprintf(b, "  %s | %s%s\n", pad, strings.Repeat(" ", col-1-start+len([]rune(lead))), strings.Repeat("^", width))
}

// sortProblems orders problems by position, then severity (errors first), keeping the order they were found in.
func sortProblems(ps []Problem) {
	slices.SortStableFunc(ps, func(a, b Problem) int {
		if a.Line != b.Line {
			return a.Line - b.Line
		}
		if a.Column != b.Column {
			return a.Column - b.Column
		}
		return strings.Compare(string(a.Severity), string(b.Severity))
	})
}

// runeLen counts characters, which is what a line and a column count.
func runeLen(s string) int { return utf8.RuneCountInString(s) }

// tokenWidth is the width of the value that starts at the front of rest: up to a space or a delimiter.
func tokenWidth(rest []rune) int {
	n := 0
	for _, r := range rest {
		if r == ' ' || r == '\t' || r == ',' || r == ']' || r == '}' || (r == ':' && n > 0) {
			break
		}
		n++
	}
	return max(n, 1)
}
