package expression

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"strings"
	"time"
	"unicode/utf8"

	"cel.dev/cel-go/cel"
	celast "cel.dev/cel-go/common/ast"
)

// Checked is an expression that passed Check on a surface. It is safe to evaluate from many goroutines at once.
// The zero Checked is not valid: Eval on it is an error.
type Checked struct{ c *checked }

type checked struct {
	surface *Surface
	lang    *language
	text    string
	ast     *cel.Ast
	program cel.Program
	// want is the kind of answer the expression was checked for.
	want Result
	// estimate is the static worst-case cost found at save time.
	estimate uint64
}

// LibraryVersion is the version of the language and function library the expression was checked under; store
// it with the text. The zero Checked has none.
func (c Checked) LibraryVersion() int {
	if c.c == nil {
		return 0
	}
	return c.c.lang.version
}

// Text is the expression as written.
func (c Checked) Text() string {
	if c.c == nil {
		return ""
	}
	return c.c.text
}

// Estimate is the static worst-case cost found at save time, in the steps the run-time limit counts.
func (c Checked) Estimate() uint64 {
	if c.c == nil {
		return 0
	}
	return c.c.estimate
}

// origin is where the expression text starts inside a larger text; (1, 1) when it is the whole text.
type origin struct{ line, column int }

func (o origin) at(line, column int) (int, int) {
	if line <= 1 {
		return o.line, o.column + column - 1
	}
	return o.line + line - 1, column
}

// Check reads expression text at save time. It returns the checked expression, or every problem found:
// then the Checked is the zero value. Nothing is evaluated.
func Check(s *Surface, text string) (Checked, []Problem) {
	return checkAt(s, s.langs[LibraryVersion], text, origin{1, 1}, s.result)
}

// CheckVersion is Check for an expression that was saved under a version of the language: it is refused, with a
// way out, when this release cannot check and evaluate that version.
func CheckVersion(s *Surface, text string, version int) (Checked, []Problem) {
	lang, ok := s.langs[version]
	if !ok {
		return Checked{}, []Problem{{Line: 1, Column: 1,
			Message:    fmt.Sprintf("this expression was saved under version %d of the language, which this release cannot check", version),
			Suggestion: fmt.Sprintf("the versions this release supports are %v; rewrite the expression for one of them, or run it with the release it was saved under", s.LibraryVersions())}}
	}
	return checkAt(s, lang, text, origin{1, 1}, s.result)
}

// checkAt checks text that starts at o inside a larger text, for an answer of the kind want.
func checkAt(s *Surface, lang *language, text string, o origin, want Result) (Checked, []Problem) {
	fail := func(line, col int, msg, hint string) (Checked, []Problem) {
		l, c := o.at(line, col)
		return Checked{}, []Problem{{Line: l, Column: c, Message: msg, Suggestion: hint}}
	}
	switch {
	case len(text) > s.limits.SourceBytes:
		return fail(1, 1, fmt.Sprintf("the expression is %d bytes long and the longest allowed is %d", len(text), s.limits.SourceBytes),
			"split it into smaller parts, or move the long text into a value")
	case !utf8.ValidString(text):
		return fail(1, 1, "the expression is not valid text (UTF-8)", "")
	case len(trimSpace(text)) == 0:
		return fail(1, 1, "the expression is empty", "write what you want to calculate, for example: build.branch == 'main'")
	}
	parsed, issues := lang.env.Parse(text)
	if issues != nil && issues.Err() != nil {
		return Checked{}, s.syntaxProblems(text, issues, o)
	}
	withKeyReads(parsed)
	typed, issues := lang.env.Check(parsed)
	if issues != nil && issues.Err() != nil {
		return Checked{}, s.checkProblems(parsed, issues, o)
	}
	parsed = typed
	if ps := s.lint(parsed, o); len(ps) > 0 {
		return Checked{}, ps
	}
	if !want.accepts(parsed.OutputType()) {
		return fail(1, 1, fmt.Sprintf("this gives %s, but %s is needed here", describeType(parsed.OutputType()), want), want.hint())
	}
	est, ps := s.estimate(lang, parsed, o)
	if len(ps) > 0 {
		return Checked{}, ps
	}
	prg, err := s.program(lang, parsed, s.limits.RunCost)
	if err != nil {
		return fail(1, 1, "the expression cannot be prepared", "this is a fault in the language and not in the expression: report it with the expression")
	}
	return Checked{&checked{surface: s, lang: lang, text: text, ast: parsed, program: prg, want: want, estimate: est}}, nil
}

func trimSpace(s string) string {
	start, end := 0, len(s)
	for start < end && isSpace(s[start]) {
		start++
	}
	for end > start && isSpace(s[end-1]) {
		end--
	}
	return s[start:end]
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\n' || b == '\r' }

func describeType(t *cel.Type) string {
	switch t.Kind() {
	case cel.BoolKind:
		return "true or false"
	case cel.StringKind:
		return "text"
	case cel.IntKind, cel.UintKind, cel.DoubleKind:
		return "a number"
	case cel.ListKind:
		return "a list"
	case cel.MapKind:
		return "a map"
	}
	return t.String()
}

// program prepares an expression for running: the run-time cost limit, which every function of the library
// charges by the size of what it reads and makes, and a check for cancellation at every step of a loop.
func (s *Surface) program(l *language, a *cel.Ast, runCost uint64) (cel.Program, error) {
	return l.env.Program(a,
		cel.CostLimit(runCost),
		cel.InterruptCheckFrequency(1),
		cel.CustomDecoratorV2(meterDecorator(l.env, l.table, l.bindings, patternsIn(a), s.limits)),
	)
}

// estimate prices the expression for the worst case the surface allows and refuses one over the ceiling.
func (s *Surface) estimate(l *language, a *cel.Ast, o origin) (uint64, []Problem) {
	est, err := l.env.EstimateCost(a, sizeEstimator{s})
	if err != nil {
		l, c := o.at(1, 1)
		return 0, []Problem{{Line: l, Column: c, Message: "the cost of the expression cannot be worked out", Suggestion: "this is a fault in the language and not in the expression: report it with the expression"}}
	}
	if est.Max > s.limits.CheckCost {
		l, c := o.at(1, 1)
		shown := fmt.Sprintf("about %d steps", est.Max)
		if est.Max == ^uint64(0) {
			shown = "no limit that can be found"
		}
		return 0, []Problem{{Line: l, Column: c,
			Message:    fmt.Sprintf("this could take %s in the worst case and the most allowed is %d", shown, s.limits.CheckCost),
			Suggestion: "avoid loops inside loops, and loops over large lists"}}
	}
	return est.Max, nil
}

func (s *Surface) valueNames() []string {
	out := make([]string, len(s.vars))
	for i, v := range s.vars {
		out[i] = v.Name
	}
	return out
}

func joinNames(names []string) string {
	if len(names) == 0 {
		return "none (this place gives no values)"
	}
	out := names[0]
	for _, n := range names[1:] {
		out += ", " + n
	}
	return out
}

// isPatternFunction says whether a function takes a regular expression as its second value (the first, when
// called on the text).
func isPatternFunction(name string) bool {
	switch name {
	case "matches", "regex.replace", "regex.extract", "regex.extractAll":
		return true
	}
	return false
}

// lint refuses what can be seen without running: a regular expression that is not written out in the
// expression (it could come from data, and be huge), one that is too long, and one that is not valid.
func (s *Surface) lint(a *cel.Ast, o origin) []Problem {
	var out []Problem
	native := a.NativeRep()
	celast.PreOrderVisit(native.Expr(), celast.NewExprVisitor(func(e celast.Expr) {
		out = append(out, literalProblems(native, e, o)...)
		if e.Kind() != celast.CallKind {
			return
		}
		call := e.AsCall()
		if !isPatternFunction(call.FunctionName()) {
			return
		}
		arg, found := patternArg(call)
		if !found {
			return
		}
		loc := native.SourceInfo().GetStartLocation(arg.ID())
		l, c := o.at(loc.Line(), max(1, loc.Column()+1))
		if msg, hint := s.patternProblem(call.FunctionName(), arg); msg != "" {
			out = append(out, Problem{Line: l, Column: c, Message: msg, Suggestion: hint})
		}
	}))
	sortProblems(out)
	return out
}

// patternArg finds the pattern among the arguments of a call: the second value, which is the first argument
// when the call is written on the text (text.matches(pattern)).
func patternArg(call celast.CallExpr) (celast.Expr, bool) {
	idx := 1
	if call.IsMemberFunction() {
		idx = 0
	}
	args := call.Args()
	if idx >= len(args) {
		return nil, false
	}
	return args[idx], true
}

func (s *Surface) patternProblem(fn string, arg celast.Expr) (string, string) {
	if arg.Kind() != celast.LiteralKind {
		return fn + " needs its pattern written out between quotes, not taken from a value",
			"a pattern from data could be huge or made to run for long; write the pattern in the expression"
	}
	text, ok := arg.AsLiteral().Value().(string)
	if !ok {
		return fn + " needs a pattern that is text", ""
	}
	if len(text) > s.limits.PatternBytes {
		return fmt.Sprintf("this pattern is %d bytes long and the longest allowed is %d", len(text), s.limits.PatternBytes), "use a shorter pattern"
	}
	if _, err := regexp.Compile(text); err != nil {
		reason := "it does not parse"
		var syntaxErr *syntax.Error
		if errors.As(err, &syntaxErr) {
			reason = string(syntaxErr.Code) + ": `" + syntaxErr.Expr + "`"
		}
		return "this is not a valid pattern: " + reason, "patterns are RE2: no look-ahead, no back-references"
	}
	return "", ""
}

// literalProblems finds the texts written in an expression that cannot mean what they are there for: a ${{ }} inside
// quotes, and a time or a length of time that cannot be read (which would fail every time it runs).
func literalProblems(native *celast.AST, e celast.Expr, o origin) []Problem {
	id, at := "", e
	switch e.Kind() {
	case celast.LiteralKind:
		if text, ok := e.AsLiteral().Value().(string); ok && strings.Contains(text, "${{") {
			id = "template-in-text"
		}
	case celast.CallKind:
		call := e.AsCall()
		if len(call.Args()) == 1 && call.Args()[0].Kind() == celast.LiteralKind && !call.IsMemberFunction() {
			text, ok := call.Args()[0].AsLiteral().Value().(string)
			switch {
			case !ok:
			case call.FunctionName() == "timestamp" && !readsAsTime(text):
				id, at = "timestamp-text", call.Args()[0]
			case call.FunctionName() == "duration" && !readsAsDuration(text):
				id, at = "duration-text", call.Args()[0]
			}
		}
	}
	if id == "" {
		return nil
	}
	loc := native.SourceInfo().GetStartLocation(at.ID())
	l, c := o.at(loc.Line(), max(1, loc.Column()+1))
	return []Problem{problemAt(id, l, c)}
}

// readsAsTime says whether text is a time in the form the language reads (RFC 3339).
func readsAsTime(text string) bool {
	_, err := time.Parse(time.RFC3339, text)
	return err == nil
}

// readsAsDuration says whether text is a length of time in the form the language reads (90s, 1h30m).
func readsAsDuration(text string) bool {
	_, err := time.ParseDuration(text)
	return err == nil
}
