package expression

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"

	"cel.dev/cel-go/interpreter"
)

// MaxSegments is the most ${{ }} segments one template may hold.
const MaxSegments = 200

// A template is text with expressions inside ${{ and }}. It is the only templating in the product. Each
// segment must give text, a number or true/false (lists and maps are written out explicitly, for example
// with json.encode). Write $${{ to get a literal ${{ in the result. The }} that ends a segment is the first
// one outside quotes and outside any { } of the expression itself.
const (
	templateOpen   = "${{"
	templateEscape = "$${{"
	templateClose  = "}}"
)

// CheckedTemplate is a template that passed Template on a surface. It is safe to evaluate from many goroutines.
// The zero value is not valid.
type CheckedTemplate struct{ t *checkedTemplate }

type checkedTemplate struct {
	surface *Surface
	text    string
	parts   []templatePart
}

type templatePart struct {
	literal string
	expr    Checked
	isExpr  bool
	line    int
	column  int
}

// LibraryVersion is the version of the language the template was checked under; store it with the text.
func (c CheckedTemplate) LibraryVersion() int {
	if c.t == nil {
		return 0
	}
	return LibraryVersion
}

// Text is the template as written.
func (c CheckedTemplate) Text() string {
	if c.t == nil {
		return ""
	}
	return c.t.text
}

// Template reads text that may contain ${{ expression }} segments. It returns the checked template, or every
// problem found, with positions that point into the whole text.
func Template(s *Surface, text string) (CheckedTemplate, []Problem) {
	if len(text) > s.limits.TextBytes {
		return CheckedTemplate{}, []Problem{{Line: 1, Column: 1, Message: fmt.Sprintf("the text is %d bytes long and the longest allowed is %d", len(text), s.limits.TextBytes)}}
	}
	if !utf8.ValidString(text) {
		return CheckedTemplate{}, []Problem{{Line: 1, Column: 1, Message: "the text is not valid text (UTF-8)"}}
	}
	raw, problems := scanTemplate(text)
	lines := lineStarts(text)
	var parts []templatePart
	for _, r := range raw {
		if !r.isExpr {
			parts = append(parts, templatePart{literal: r.text})
			continue
		}
		line, col := locate(text, lines, r.at)
		checked, ps := checkAt(s, s.langs[LibraryVersion], r.text, origin{line, col}, ResultScalar)
		problems = append(problems, ps...)
		parts = append(parts, templatePart{expr: checked, isExpr: true, line: line, column: col})
	}
	if countExprs(parts) > MaxSegments {
		problems = append(problems, Problem{Line: 1, Column: 1, Message: fmt.Sprintf("the text has more than %d ${{ }} segments", MaxSegments)})
	}
	if total := totalEstimate(parts); len(problems) == 0 && total > s.limits.CheckCost {
		problems = append(problems, Problem{Line: 1, Column: 1,
			Message:    fmt.Sprintf("the segments together could take about %d steps in the worst case and the most allowed for the whole text is %d", total, s.limits.CheckCost),
			Suggestion: "make fewer or lighter segments; the segments of one text share one budget"})
	}
	if len(problems) > 0 {
		sortProblems(problems)
		return CheckedTemplate{}, problems
	}
	return CheckedTemplate{&checkedTemplate{surface: s, text: text, parts: parts}}, nil
}

// totalEstimate is the worst case of all the segments together, which is what the whole text is held to.
func totalEstimate(parts []templatePart) uint64 {
	var total uint64
	for _, p := range parts {
		if p.isExpr {
			total = satAdd(total, p.expr.Estimate())
		}
	}
	return total
}

func satAdd(a, b uint64) uint64 {
	if a > math.MaxUint64-b {
		return math.MaxUint64
	}
	return a + b
}

func countExprs(parts []templatePart) int {
	n := 0
	for _, p := range parts {
		if p.isExpr {
			n++
		}
	}
	return n
}

// rawPart is a piece of template text: literal text, or the text of one expression and where it starts (a byte position).
type rawPart struct {
	text   string
	isExpr bool
	at     int
}

// scanTemplate splits text into literal parts and expression parts.
func scanTemplate(text string) ([]rawPart, []Problem) {
	var parts []rawPart
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			parts = append(parts, rawPart{text: lit.String()})
			lit.Reset()
		}
	}
	for i := 0; i < len(text); {
		switch {
		case strings.HasPrefix(text[i:], templateEscape):
			lit.WriteString(templateOpen)
			i += len(templateEscape)
		case strings.HasPrefix(text[i:], templateOpen):
			start := i + len(templateOpen)
			end := endOfExpression(text, start)
			if end < 0 {
				line, col := locate(text, lineStarts(text), i)
				return parts, []Problem{{Line: line, Column: col, Message: "this ${{ is never closed",
					Suggestion: "end it with }} (a }} inside quotes does not count), or write $${{ for a literal ${{"}}
			}
			flush()
			parts = append(parts, rawPart{text: text[start:end], isExpr: true, at: start})
			i = end + len(templateClose)
		default:
			_, size := utf8.DecodeRuneInString(text[i:])
			lit.WriteString(text[i : i+size])
			i += size
		}
	}
	flush()
	return parts, nil
}

// endOfExpression finds the }} that ends the expression starting at start: the first one outside quotes and
// outside any { } of the expression. It returns -1 when there is none.
func endOfExpression(text string, start int) int {
	depth := 0
	for i := start; i < len(text); i++ {
		switch text[i] {
		case '\'', '"':
			end := endOfString(text, i)
			if end < 0 {
				return -1
			}
			i = end - 1
		case '{':
			depth++
		case '}':
			if depth > 0 {
				depth--
			} else if strings.HasPrefix(text[i:], templateClose) {
				return i
			}
		}
	}
	return -1
}

// endOfString returns the position just after the string literal that opens at i, or -1 when it never closes.
// Strings may be 'single', "double" or triple-quoted, and raw (r'...') where a backslash is an ordinary character.
func endOfString(text string, i int) int {
	quote := string(text[i])
	raw := i > 0 && (text[i-1] == 'r' || text[i-1] == 'R')
	closing := quote
	if strings.HasPrefix(text[i:], strings.Repeat(quote, 3)) {
		closing = strings.Repeat(quote, 3)
	}
	for j := i + len(closing); j < len(text); j++ {
		switch {
		case text[j] == '\\' && !raw:
			j++
		case strings.HasPrefix(text[j:], closing):
			return j + len(closing)
		}
	}
	return -1
}

// lineStarts lists the byte position where each line begins.
func lineStarts(text string) []int {
	starts := []int{0}
	for i := 0; i < len(text); i++ {
		if text[i] == '\n' {
			starts = append(starts, i+1)
		}
	}
	return starts
}

// locate turns a byte position into a line and a column, both counted from 1, the column in characters.
func locate(text string, starts []int, at int) (int, int) {
	line := sort.Search(len(starts), func(i int) bool { return starts[i] > at }) - 1
	return line + 1, utf8.RuneCountInString(text[starts[line]:at]) + 1
}

// Eval gives the text with every segment replaced by its value: text as it is, whole numbers in decimal,
// other numbers in their shortest exact form, and true or false. The whole text has one deadline and one
// budget of steps, which its segments share, and one limit on the size of the text made.
func (c CheckedTemplate) Eval(ctx context.Context, values map[string]any) (string, error) {
	if c.t == nil {
		return "", &EvalError{Message: "this template was never checked", Hint: "make it with Template"}
	}
	s := c.t.surface
	if err := s.beforeRun(ctx, values); err != nil {
		return "", err
	}
	runCtx, cancel := context.WithTimeout(ctx, s.limits.Timeout)
	defer cancel()
	prepared := withMeter(s.forEval(values), newMeter(s.limits))
	budget := s.limits.RunCost
	var out strings.Builder
	for _, p := range c.t.parts {
		piece := p.literal
		if p.isExpr {
			var spent uint64
			var err error
			if piece, spent, err = p.render(runCtx, prepared, budget); err != nil {
				return "", err
			}
			budget -= min(budget, spent)
		}
		out.WriteString(piece)
		if out.Len() > s.limits.ResultBytes {
			return "", &EvalError{Message: "the text made is longer than the limit", Hint: "make less text", cause: ErrLimit}
		}
	}
	return out.String(), nil
}

// render runs one segment with what is left of the budget and writes its value as text; a failure says where
// the segment is.
func (p templatePart) render(ctx context.Context, values map[string]any, budget uint64) (string, uint64, error) {
	if budget == 0 {
		return "", 0, atSegment(p.expr.c.surface.cancelled(interpreter.CostLimitExceeded), p)
	}
	native, spent, err := p.expr.c.run(ctx, values, budget)
	if err != nil {
		return "", spent, atSegment(err, p)
	}
	text, err := scalarText(native)
	if err != nil {
		return "", spent, atSegment(err, p)
	}
	return text, spent + uint64(len(text)), nil
}

// atSegment adds the position of the segment to a failure, keeping its cause and hint.
func atSegment(err error, p templatePart) error {
	where := fmt.Sprintf("in the ${{ }} at line %d, column %d: ", p.line, p.column)
	var ee *EvalError
	if errors.As(err, &ee) {
		return &EvalError{Message: where + ee.Message, Hint: ee.Hint, cause: ee.cause}
	}
	return &EvalError{Message: where + "it failed", cause: err}
}

func scalarText(v any) (string, error) {
	switch x := v.(type) {
	case string:
		return x, nil
	case bool:
		return strconv.FormatBool(x), nil
	case int64:
		return strconv.FormatInt(x, 10), nil
	case uint64:
		return strconv.FormatUint(x, 10), nil
	case float64:
		text, err := doubleText(x)
		if err != nil {
			return "", &EvalError{Message: "this is not a finite number, so it cannot be written as text"}
		}
		return text, nil
	}
	return "", &EvalError{Message: fmt.Sprintf("this gave %s, and only text, numbers and true or false can be written into text", kindOf(v)),
		Hint: "write a list or map out explicitly, for example json.encode(x) or x.join(', ')"}
}
