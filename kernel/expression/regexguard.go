package expression

import (
	"regexp"
	"regexp/syntax"

	"cel.dev/cel-go/cel"
	celast "cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/cost"
	"cel.dev/cel-go/common/env"
	"cel.dev/cel-go/common/types"
	"cel.dev/cel-go/common/types/ref"
)

// A regular expression is matched in time that grows with both the text and the size of the compiled pattern, and
// a match that has started cannot be stopped. So the work of one call is bounded before it starts: the bytes of the
// text times the steps of the compiled pattern may be at most maxRegexWork, which keeps one call to a few tens of
// milliseconds on any machine (about 5 nanoseconds a unit at the worst). The pattern is a literal that was
// compiled when the expression was saved, so the author sees the size of what is asked then.
const maxRegexWork = 8_000_000

// regexPattern is a pattern compiled once: how many steps its program has, and the program.
type regexPattern struct {
	steps int
	re    *regexp.Regexp
}

// compilePattern compiles a pattern, and says false when it is not a valid one.
func compilePattern(pattern string) (*regexPattern, bool) {
	tree, err := syntax.Parse(pattern, syntax.Perl)
	if err != nil {
		return nil, false
	}
	prog, err := syntax.Compile(tree.Simplify())
	if err != nil {
		return nil, false
	}
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, false
	}
	return &regexPattern{steps: len(prog.Inst), re: re}, true
}

// patternLookup finds a compiled pattern by its text.
type patternLookup func(pattern string) (*regexPattern, bool)

// patternsIn compiles the patterns written out in an expression, once, when it is checked: the check refuses a
// pattern that is not written out or is not valid, so these are all there are. The map is never changed after,
// which is why many evaluations can read it at once without a lock.
func patternsIn(a *cel.Ast) map[string]*regexPattern {
	out := map[string]*regexPattern{}
	celast.PreOrderVisit(a.NativeRep().Expr(), celast.NewExprVisitor(func(e celast.Expr) {
		if e.Kind() != celast.CallKind || !isPatternFunction(e.AsCall().FunctionName()) {
			return
		}
		arg, found := patternArg(e.AsCall())
		if !found || arg.Kind() != celast.LiteralKind {
			return
		}
		if text, ok := arg.AsLiteral().Value().(string); ok {
			if compiled, ok := compilePattern(text); ok {
				out[text] = compiled
			}
		}
	}))
	return out
}

// lookupIn is the lookup of the patterns an expression was checked with.
func lookupIn(patterns map[string]*regexPattern) patternLookup {
	return func(pattern string) (*regexPattern, bool) {
		p, ok := patterns[pattern]
		return p, ok
	}
}

// regexWork refuses a call that would run too long, or make too much text. Anything that is not text is left to the
// implementation, which says what is wrong with it.
func regexWork(name string, args []ref.Val, find patternLookup, l Limits) error {
	if len(args) < 2 {
		return nil
	}
	text, ok1 := args[0].(types.String)
	pattern, ok2 := args[1].(types.String)
	if !ok1 || !ok2 {
		return nil
	}
	compiled, ok := find(string(pattern))
	if !ok {
		return nil
	}
	n := compiled.steps
	work := unsigned(len(text)) * unsigned(n)
	if name == "regex.extractAll" || name == "regex.replace" {
		work *= 4 // these also make a piece of text for each match, which costs about as much as finding it
	}
	if work > maxRegexWork {
		return hinted(errf(name, "the text is %d bytes long and this pattern takes about %d steps for each byte, which is more than one match may take", len(text), n),
			"match against less text, make the pattern simpler, or use contains, startsWith or endsWith for fixed text")
	}
	if len(args) > 2 {
		if repl, ok := args[2].(types.String); ok && unsigned(len(text))*unsigned(len(repl)) > 16*unsigned(l.TextBytes) {
			return hinted(errf("regex.replace", "the replacement could make far more text than the %d bytes allowed", l.TextBytes), "use a shorter replacement, or match against less text")
		}
	}
	return nil
}

// newBase makes an environment without the standard matches, which this package declares itself so that the work
// of every regular expression is bounded (see regexFamily).
func newBase(opts ...cel.EnvOption) (*cel.Env, error) {
	subset := env.NewLibrarySubset().AddExcludedFunctions(env.NewFunction("matches"), env.NewFunction("_+_"))
	return cel.NewCustomEnv(append([]cel.EnvOption{cel.StdLib(cel.StdLibSubset(subset))}, opts...)...)
}

// regexFamily is matches: true when the text has a match for the pattern anywhere in it, with the work of the match
// bounded first.
func regexFamily(l Limits) []cel.EnvOption {
	// The program of a checked expression runs matches itself, with the pattern it compiled when it was checked (see
	// meteredRegex). This is for a call that has no such program: it compiles the pattern each time.
	run := func(a []ref.Val) (any, error) {
		return matchesWith(a, compileLookup, l)
	}
	// The price is the library's own for a match: the text, scaled, times the pattern, scaled.
	work := price{cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), regexSearchPrice(cost.Arg(0), cost.Arg(1))))}
	member := price{cost.EvalCost(cost.Sum(cost.Const(cost.CallCost), regexSearchPrice(cost.Target(), cost.Arg(0))))}
	return function("matches",
		overload("matches_string_string", false, ts(cel.StringType, cel.StringType), cel.BoolType, run, work),
		overload("string_matches_string", true, ts(cel.StringType, cel.StringType), cel.BoolType, run, member))
}

// compileLookup finds a pattern by compiling it.
func compileLookup(pattern string) (*regexPattern, bool) { return compilePattern(pattern) }

// matchesWith is text.matches(pattern) with the work bounded first, and the pattern found by find.
func matchesWith(a []ref.Val, find patternLookup, l Limits) (bool, error) {
	text, err := textArg("matches", a[0])
	if err != nil {
		return false, err
	}
	pattern, err := textArg("matches", a[1])
	if err != nil {
		return false, err
	}
	if werr := regexWork("matches", a, find, l); werr != nil {
		return false, werr
	}
	compiled, ok := find(pattern)
	if !ok {
		return false, hinted(errf("matches", "this is not a valid pattern"), "patterns are RE2: no look-ahead or back-references")
	}
	return compiled.re.MatchString(text), nil
}
