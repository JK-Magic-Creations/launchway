package expression

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"cel.dev/cel-go/cel"
	celast "cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/operators"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
	"cel.dev/cel-go/interpreter"
)

// How the failures of the CEL library become the problems and errors that authors read.
//
// The library reports most failures as text alone, so nothing here reads that text. A failure is told
// apart by where it happened: the phase (reading, checking, running) and the part of the expression it
// points at, which the library gives as the number of a node. What to say is then worked out from that
// part of the expression, its name and what is known of the kinds of its operands.

// nodeIndex finds the parts of an expression by their numbers.
func nodeIndex(a *cel.Ast) map[int64]celast.Expr {
	out := map[int64]celast.Expr{}
	celast.PreOrderVisit(a.NativeRep().Expr(), celast.NewExprVisitor(func(e celast.Expr) { out[e.ID()] = e }))
	return out
}

// loose parses text with a recursion limit far above the surface's, to tell a text that is too deeply nested
// from one that is not written correctly.
func (s *Surface) parsesLoosely(text string) bool {
	env, err := s.env.Extend(cel.ParserRecursionLimit(s.limits.ParseDepth * 100))
	if err != nil {
		return false
	}
	_, issues := env.Parse(text)
	return issues == nil || issues.Err() == nil
}

// macroMisuse is what to say about a loop macro of this package that is written wrongly. Such a macro does not fail
// while the text is read: it gives a call to one of these names, which no function has, and the check says so here,
// in words that are the package's own.
func macroMisuse(name string) (string, bool) {
	switch name {
	case "@misuse_fold_names":
		return "fold is written list.fold(total, start, item, next): the first and third arguments are names", true
	case "@misuse_fold_same":
		return "fold needs two different names, one for the value so far and one for each item", true
	case "@misuse_groupBy_name":
		return "groupBy needs a name for each item as its first argument", true
	}
	return "", false
}

// syntaxProblems explains a text the parser refused.
func (s *Surface) syntaxProblems(text string, issues *cel.Issues, o origin) []Problem {
	if s.parsesLoosely(text) {
		l, c := o.at(1, 1)
		return []Problem{{Line: l, Column: c,
			Message:    fmt.Sprintf("the expression nests more than %d levels deep", s.limits.ParseDepth),
			Suggestion: "flatten it, or compute part of it elsewhere"}}
	}
	var out []Problem
	for _, e := range issues.Errors() {
		l, c := o.at(e.Location.Line(), max(1, e.Location.Column()+1))
		out = append(out, Problem{Line: l, Column: c, Message: "the expression is not written correctly here", Suggestion: "check brackets, quotes and commas"})
	}
	if mistakes := mistakesIn(text, o); len(mistakes) > 0 {
		return mistakes
	}
	sortProblems(out)
	return out
}

// checkProblems explains what the checker refused, one problem for each place it points at.
func (s *Surface) checkProblems(parsed *cel.Ast, issues *cel.Issues, o origin) []Problem {
	nodes := nodeIndex(parsed)
	parent := parentIndex(parsed)
	var out []Problem
	for _, e := range issues.Errors() {
		l, c := o.at(e.Location.Line(), max(1, e.Location.Column()+1))
		if n, ok := nodes[e.ExprID]; ok && n.Kind() == celast.CallKind {
			if msg, misused := macroMisuse(n.AsCall().FunctionName()); misused {
				out = append(out, Problem{Line: l, Column: c, Message: msg})
				continue
			}
		}
		if n, ok := nodes[e.ExprID]; ok && n.Kind() == celast.CallKind && refused(n.AsCall().FunctionName()) {
			out = append(out, Problem{Line: l, Column: c, Message: e.Message})
			continue
		}
		msg, hint := s.describeNode(nodes, s.culprit(parent, nodes[e.ExprID]))
		out = append(out, Problem{Line: l, Column: c, Message: msg, Suggestion: hint})
	}
	sortProblems(out)
	return out
}

// parentIndex finds the call that each part of an expression is an operand of.
func parentIndex(a *cel.Ast) map[int64]celast.Expr {
	out := map[int64]celast.Expr{}
	celast.PreOrderVisit(a.NativeRep().Expr(), celast.NewExprVisitor(func(e celast.Expr) {
		if e.Kind() != celast.CallKind {
			return
		}
		if e.AsCall().IsMemberFunction() {
			out[e.AsCall().Target().ID()] = e
		}
		for _, arg := range e.AsCall().Args() {
			out[arg.ID()] = e
		}
	}))
	return out
}

// culprit is the part of the expression to explain for a place the checker pointed at: when it points at a value
// that exists, what is wrong is the way it is used, so the call it is an operand of is explained.
func (s *Surface) culprit(parent map[int64]celast.Expr, e celast.Expr) celast.Expr {
	if e == nil || e.Kind() != celast.IdentKind {
		return e
	}
	for _, v := range s.vars {
		if v.Name == e.AsIdent() && parent[e.ID()] != nil {
			return parent[e.ID()]
		}
	}
	return e
}

// describeNode says what is wrong at a part of an expression the checker refused.
func (s *Surface) describeNode(nodes map[int64]celast.Expr, e celast.Expr) (string, string) {
	if e == nil {
		return "the kinds of the values here do not fit together", conversionHint
	}
	switch e.Kind() {
	case celast.IdentKind:
		return s.undeclared(e.AsIdent())
	case celast.SelectKind:
		return s.describeSelect(nodes, e)
	case celast.CallKind:
		return s.describeCall(nodes, e.AsCall())
	}
	return "the kinds of the values here do not fit together", conversionHint
}

const conversionHint = "check the kinds of the values, for example number or text; convert with int(...), string(...) or double(...)"

// undeclared explains a name that is neither a value of the surface nor a function.
func (s *Surface) undeclared(name string) (string, string) {
	if msg, hint, ok := mistakeOfName(name, false); ok {
		return msg, hint
	}
	msg := fmt.Sprintf("there is no value or function called %s here", name)
	if n := nearest(name[strings.LastIndex(name, ".")+1:], s.names); n != "" {
		return msg, "did you mean " + n + "?"
	}
	hint := "the values here are: " + joinNames(s.valueNames())
	if isIdentifier(name) {
		hint += "; if you meant the text " + name + ", write it in quotes: '" + name + "'"
	}
	return msg, hint
}

// qualifiedName writes a function called on a chain of names the way it was written, such as math.foo.
func qualifiedName(call celast.CallExpr) string {
	if !call.IsMemberFunction() {
		return call.FunctionName()
	}
	var parts []string
	for t := call.Target(); t != nil; {
		switch t.Kind() {
		case celast.IdentKind:
			parts = append([]string{t.AsIdent()}, parts...)
			t = nil
		case celast.SelectKind:
			parts = append([]string{t.AsSelect().FieldName()}, parts...)
			t = t.AsSelect().Operand()
		default:
			return call.FunctionName()
		}
	}
	return strings.Join(append(parts, call.FunctionName()), ".")
}

func (s *Surface) knowsFunction(name string) bool {
	_, ok := s.env.Functions()[name]
	if ok {
		return true
	}
	for _, m := range s.env.Macros() {
		if m.Function() == name {
			return true
		}
	}
	return false
}

func (s *Surface) describeCall(nodes map[int64]celast.Expr, call celast.CallExpr) (string, string) {
	name := call.FunctionName()
	if !s.knowsFunction(name) && !strings.HasPrefix(name, "_") {
		if msg, hint, ok := mistakeOfName(name, true); ok {
			return msg, hint
		}
		return s.undeclared(qualifiedName(call))
	}
	args := call.Args()
	if call.IsMemberFunction() {
		args = append([]celast.Expr{call.Target()}, args...)
	}
	kinds := s.kindsOf(nodes, args)
	if s.isIntegerDivision(nodes, name, args, kinds) {
		m := mistakeNamed("integer-division")
		return m.message, m.suggestion
	}
	if msg, hint, ok := s.knownMistake(name, kinds); ok {
		return msg, hint
	}
	return fmt.Sprintf("%s cannot be used with %s", displayName(name), withKinds(kinds)), conversionHint
}

// displayName is how a function or operator is written: + for _+_, size for size.
func displayName(fn string) string {
	if sym, ok := operators.FindReverse(fn); ok {
		return sym
	}
	return fn
}

// withKinds lists the kinds of the operands, where they are known.
func withKinds(kinds []string) string {
	known := make([]string, 0, len(kinds))
	for _, k := range kinds {
		if k == "" {
			return "these values"
		}
		known = append(known, k)
	}
	if len(known) == 0 {
		return "nothing"
	}
	return strings.Join(known, " and ")
}

func (s *Surface) kindsOf(nodes map[int64]celast.Expr, args []celast.Expr) []string {
	out := make([]string, len(args))
	for i, a := range args {
		out[i] = s.kindOfNode(nodes, a)
	}
	return out
}

// kindOfNode names the kind of a part of an expression when it can be told without running: a literal, or a
// value of the surface. It is "" when it cannot.
func (s *Surface) kindOfNode(_ map[int64]celast.Expr, e celast.Expr) string {
	switch e.Kind() {
	case celast.LiteralKind:
		return kindOfLiteral(e.AsLiteral())
	case celast.IdentKind:
		for _, v := range s.vars {
			if v.Name == e.AsIdent() {
				return kindOfType(v.Type.t)
			}
		}
	case celast.ListKind:
		return "a list"
	case celast.MapKind:
		return "a map"
	case celast.CallKind:
		switch e.AsCall().FunctionName() {
		case operators.OptSelect, operators.OptIndex:
			return "an optional value"
		}
	}
	return ""
}

// kindOfLiteral names the kind of a value written in an expression.
func kindOfLiteral(v ref.Val) string {
	switch v.(type) {
	case types.String:
		return "text"
	case types.Int, types.Uint:
		return "a whole number"
	case types.Double:
		return "a decimal number"
	case types.Bool:
		return "true or false"
	case types.Bytes:
		return "bytes"
	case types.Null:
		return "nothing"
	}
	return ""
}

// kindOfType names the kind of a declared type.
func kindOfType(t *cel.Type) string {
	switch t.Kind() {
	case cel.StringKind:
		return "text"
	case cel.IntKind, cel.UintKind:
		return "a whole number"
	case cel.DoubleKind:
		return "a decimal number"
	case cel.BoolKind:
		return "true or false"
	case cel.ListKind:
		return "a list"
	case cel.MapKind:
		return "a map"
	case cel.BytesKind:
		return "bytes"
	case cel.TimestampKind:
		return "a time"
	case cel.DurationKind:
		return "a duration"
	}
	return ""
}

func (s *Surface) describeSelect(nodes map[int64]celast.Expr, e celast.Expr) (string, string) {
	sel := e.AsSelect()
	field := sel.FieldName()
	switch s.kindOfNode(nodes, sel.Operand()) {
	case "text", "a list":
		switch field {
		case "length", "len", "count", "size":
			msg, hint, _ := lengthField(sel)
			return msg, hint
		}
	}
	return fmt.Sprintf("there is no field called %s", field), ""
}

// runtimeProblem explains a failure while running, from the node it points at.
func (c *checked) runtimeProblem(err error) *EvalError {
	var cancelled interpreter.EvalCancelledError
	if errors.As(err, &cancelled) {
		return c.surface.cancelled(cancelled.Cause)
	}
	var own *libraryError
	if errors.As(err, &own) {
		return &EvalError{Message: own.msg, Hint: own.hint, cause: own.cause}
	}
	var failed *types.Err
	if errors.As(err, &failed) {
		if ee := c.failureAt(failed); ee != nil {
			return ee
		}
	}
	return &EvalError{Message: err.Error()}
}

// cancelled explains an evaluation the library stopped for a limit.
func (s *Surface) cancelled(cause interpreter.CancellationCause) *EvalError {
	switch cause {
	case interpreter.CostLimitExceeded:
		return &EvalError{Message: fmt.Sprintf("the expression took more than %d steps", s.limits.RunCost),
			Hint: "avoid loops inside loops, and loops over large lists", cause: ErrLimit}
	case interpreter.MemoryLimitExceeded:
		return &EvalError{Message: "the expression held too much data at once", Hint: "work on less data at a time", cause: ErrLimit}
	case interpreter.ContextCancelled:
		return &EvalError{Message: "stopped before it finished", cause: context.Canceled}
	}
	return &EvalError{Message: "stopped before it finished"}
}

// failureAt explains an error by the part of the expression that gave it.
func (c *checked) failureAt(failed *types.Err) *EvalError {
	nodes := nodeIndex(c.ast)
	e := nodes[failed.NodeID()]
	if e == nil {
		return nil
	}
	switch e.Kind() {
	case celast.SelectKind:
		return &EvalError{Message: fmt.Sprintf("the key %q is missing", e.AsSelect().FieldName()),
			Hint: "test for it first with has(x.key), or read it with x.?key.orValue(default)"}
	case celast.IdentKind:
		return &EvalError{Message: fmt.Sprintf("%s has no value here", e.AsIdent()),
			Hint: "if it may be absent, test with has(...) or read with x.?key.orValue(default); if it should always be there, the caller did not pass it"}
	case celast.CallKind:
		return c.failureOfCall(e.AsCall())
	}
	return nil
}

func (c *checked) failureOfCall(call celast.CallExpr) *EvalError {
	switch call.FunctionName() {
	case operators.Index, operators.OptIndex:
		if t := c.ast.NativeRep().GetType(call.Args()[0].ID()); t == nil || t.Kind() == types.DynKind {
			return unknownKindItem(call)
		}
		return missingItem(call)
	}
	if id := map[string]string{"timestamp": "timestamp-text", "duration": "duration-text"}[call.FunctionName()]; id != "" && len(call.Args()) == 1 && !call.IsMemberFunction() {
		if kind := c.surface.kindOfNode(nil, call.Args()[0]); kind == "text" || kind == "" {
			m := mistakeNamed(id)
			return &EvalError{Message: m.message, Hint: m.suggestion}
		}
	}
	if c.surface.own[call.FunctionName()] {
		// Our functions explain their own failures, so an error with no such explanation is a call that
		// found no overload for the kinds it was given.
		return &EvalError{Message: call.FunctionName() + " was given a kind of value it cannot use",
			Hint: "check the kinds of the values with type(x), and convert with int(...), string(...) or double(...)"}
	}
	return nil
}

// missingItem explains reading a position or key that is not there.
func missingItem(call celast.CallExpr) *EvalError {
	hint := "check size(list) first, or use list[?n].orValue(default); for a map, test with has(x.key)"
	args := call.Args()
	if len(args) == 2 && args[1].Kind() == celast.LiteralKind {
		switch v := args[1].AsLiteral().Value().(type) {
		case int64:
			return &EvalError{Message: "the list has no item at position " + strconv.FormatInt(v, 10), Hint: hint}
		case string:
			return &EvalError{Message: fmt.Sprintf("the key %q is missing", v), Hint: "test for it first with has(x.key), or read it with x.?key.orValue(default)"}
		}
	}
	return &EvalError{Message: "the list has no item at that position, or the map has no such key", Hint: hint}
}

// unknownKindItem explains reading a value of unknown kind (from json.parse or getPath) with [ ]. A list read with
// text, a map read with a number and a position or key that is not there give the same error in the library, so the
// message names the causes it cannot tell apart.
func unknownKindItem(call celast.CallExpr) *EvalError {
	hint := "check what the value is with type(x), size(x) and has(x.key), or read it with x[?key].orValue(default)"
	args := call.Args()
	if len(args) == 2 && args[1].Kind() == celast.LiteralKind {
		switch v := args[1].AsLiteral().Value().(type) {
		case int64:
			return &EvalError{Message: fmt.Sprintf("this value cannot be read with [ ] here: it has no item at position %d, or it is not a list", v), Hint: hint}
		case string:
			return &EvalError{Message: fmt.Sprintf("this value cannot be read with [ ] here: the key %q is missing, or it is not a map", v), Hint: hint}
		}
	}
	return &EvalError{Message: "this value cannot be read with [ ] here: the position or key is not there, or it is not the kind this value takes", Hint: hint}
}

// isIntegerDivision is a comparison of a decimal number with the answer of a division of two whole numbers, which is a
// whole number: the mistake of writing 3 / 2 == 1.5.
func (s *Surface) isIntegerDivision(nodes map[int64]celast.Expr, name string, args []celast.Expr, kinds []string) bool {
	switch name {
	case operators.Equals, operators.NotEquals, operators.Less, operators.LessEquals, operators.Greater, operators.GreaterEquals:
	default:
		return false
	}
	if len(args) != 2 {
		return false
	}
	for i, a := range args {
		if a.Kind() != celast.CallKind || a.AsCall().FunctionName() != operators.Divide || kinds[1-i] != "a decimal number" {
			continue
		}
		parts := s.kindsOf(nodes, a.AsCall().Args())
		if len(parts) == 2 && parts[0] == "a whole number" && parts[1] == "a whole number" {
			return true
		}
	}
	return false
}
