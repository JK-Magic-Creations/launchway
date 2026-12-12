package expression

import (
	"fmt"
	"sort"
	"strings"

	"cel.dev/cel-go/cel"
	celast "cel.dev/cel-go/common/ast"
	"cel.dev/cel-go/common/cost"
)

// reservedWord says whether a word of the language, which cannot be the name of a value.
func reservedWord(name string) bool {
	switch name {
	case "true", "false", "null", "in", "as", "break", "const", "continue", "else", "for", "function",
		"if", "import", "let", "loop", "package", "namespace", "return", "var", "void", "while":
		return true
	}
	return false
}

// newEnv builds the CEL environment of a surface: the language options and limits, the extension
// libraries, our own functions, and the surface's variables.
func newEnv(s *Surface, validate bool) (*cel.Env, error) {
	opts := []cel.EnvOption{
		cel.ParserRecursionLimit(s.limits.ParseDepth),
		cel.ParserExpressionSizeLimit(s.limits.SourceBytes),
		cel.CrossTypeNumericComparisons(true),
		cel.EagerlyValidateDeclarations(true),
	}
	opts = append(opts, extensions(validate)...)
	opts = append(opts, library(s.limits)...)
	if validate {
		opts = append(opts, cel.ASTValidators(disabledFunctions{}))
	}
	base, err := newBase(opts...)
	if err != nil {
		return nil, err
	}
	spaces := namespaces(base)
	decls := []cel.EnvOption{cel.ClearMacros(), cel.Macros(orderedMacros(base.Macros())...)}
	seen := map[string]bool{}
	for _, v := range s.vars {
		switch {
		case !isIdentifier(v.Name) || strings.HasPrefix(v.Name, "_"):
			return nil, fmt.Errorf("%q is not a usable name for a value (letters, digits and _, not starting with a digit or _)", v.Name)
		case reservedWord(v.Name):
			return nil, fmt.Errorf("%q is a word of the language and cannot name a value", v.Name)
		case spaces[v.Name]:
			return nil, fmt.Errorf("%q is the name of a group of functions and cannot name a value", v.Name)
		case seen[v.Name]:
			return nil, fmt.Errorf("two values are called %q", v.Name)
		case v.Type.t == nil:
			return nil, fmt.Errorf("the value %q has no type", v.Name)
		}
		seen[v.Name] = true
		decls = append(decls, cel.Variable(v.Name, v.Type.t))
	}
	return base.Extend(decls...)
}

// namespaces returns the first word of every dotted function name, such as math, json, base64.
func namespaces(e *cel.Env) map[string]bool {
	out := map[string]bool{"optional": true, "cel": true}
	for name := range e.Functions() {
		if head, _, dotted := strings.Cut(name, "."); dotted && isPlainName(head) {
			out[head] = true
		}
	}
	return out
}

// Namespaces lists the names of the groups of functions (math, json, ...) that no value may be called.
func Namespaces() []string {
	e, err := newBase(append(extensions(false), library(DefaultLimits())...)...)
	if err != nil {
		return nil
	}
	var out []string
	for n := range namespaces(e) {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// knownNames lists what an author may type as a name: the values, and the functions without a receiver.
func (s *Surface) knownNames() []string {
	set := map[string]bool{}
	for _, v := range s.vars {
		set[v.Name] = true
	}
	for name := range s.env.Functions() {
		if _, off := replacementFor(name); !off && !strings.HasPrefix(name, "_") && !strings.HasPrefix(name, "@") && !strings.ContainsAny(name, "!") {
			set[name] = true
		}
	}
	out := make([]string, 0, len(set))
	for n := range set {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// sizeEstimator tells the static cost estimate how big the values of a surface may be, so a loop over a
// variable is priced for a list of the size the surface says, not for an unbounded one.
type sizeEstimator struct{ s *Surface }

func (e sizeEstimator) EstimateSize(node cost.AstNode) *cost.SizeEstimate {
	path := node.Path()
	if len(path) == 0 && (node.ComputedSize() != nil || !sized(node.Type().Kind())) {
		return nil
	}
	if ex := node.Expr(); ex != nil && ex.Kind() == celast.LiteralKind && len(path) == 0 {
		switch lit := ex.AsLiteral().Value().(type) {
		case string:
			size := cost.FixedSizeEstimate(unsigned(len(lit)))
			return &size
		case []byte:
			size := cost.FixedSizeEstimate(unsigned(len(lit)))
			return &size
		}
	}
	name := ""
	if len(path) > 0 {
		name = path[0]
	}
	size := cost.FixedSizeEstimate(e.s.varEntries(name))
	if k := node.Type().Kind(); k == cel.StringKind || k == cel.BytesKind {
		size = cost.FixedSizeEstimate(e.s.textEstimate(name, len(path) > 1))
	}
	return &size
}

// textEstimate is how many bytes a text of a value may have, for pricing. A text that is an item of a list or map is
// one of up to varEntries, and the whole value may hold only ValueBytes, so the items together read no more than
// that: each is priced at its share, and no more than the longest single text.
func (s *Surface) textEstimate(name string, item bool) uint64 {
	if name == "" {
		return s.limits.VarSize // a text the estimate has no size for: not a value of the surface, so no declared size
	}
	most := s.varText(name)
	if !item {
		return most
	}
	share := unsigned(s.limits.ValueBytes) / max(1, s.varEntries(name))
	return max(1, min(most, share))
}

// sized says whether values of a kind have a size that the cost depends on.
func sized(k cel.Kind) bool {
	switch k {
	case cel.StringKind, cel.BytesKind, cel.ListKind, cel.MapKind, cel.DynKind:
		return true
	}
	return false
}

// EstimateCallCost prices @ordered, which hands on its argument sorted, as the size of the argument; every
// other function is priced by the library.
func (e sizeEstimator) EstimateCallCost(function, _ string, _ *cost.AstNode, args []cost.AstNode) *cost.CallEstimate {
	if function != orderedName || len(args) != 1 {
		return nil
	}
	size := cost.EstimateSize(e, args[0])
	return cost.NewCallEstimate(cost.FixedCostEstimate(size.Max), &size)
}

// celExpr is the expression type of the macro interface.
type celExpr = celast.Expr
