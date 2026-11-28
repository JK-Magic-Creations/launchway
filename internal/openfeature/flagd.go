package openfeature

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/toggles"
)

// SchemaURL is where flagd's flag definition format is described.
const SchemaURL = "https://flagd.dev/schema/v0/flags.json"

// FlagdFlag is one flag in flagd's definition format.
type FlagdFlag struct {
	State          string         `json:"state"`
	Variants       map[string]any `json:"variants"`
	DefaultVariant string         `json:"defaultVariant"`
	Targeting      any            `json:"targeting,omitempty"`
	Metadata       map[string]any `json:"metadata,omitempty"`
}

// FlagdFile is the document flagd reads.
type FlagdFile struct {
	Schema   string               `json:"$schema"`
	Flags    map[string]FlagdFlag `json:"flags"`
	Metadata map[string]any       `json:"metadata,omitempty"`
}

// Compile turns a ruleset into flagd flag definitions. It is a projection:
// Launchway's rules stay the source, and the file is written afresh whenever
// they change. Rollouts become flagd's fractional operator, with the toggle's
// salt in the bucketing key so that a person stays in the same share; flagd
// hashes with its own function, so a person's share is stable but may differ
// from the one OFREP gives (see the guide). A flag that is not visible
// (visible returns false) is left out.
func Compile(rs *toggles.Ruleset, visible func(toggles.Flag) bool) *FlagdFile {
	out := &FlagdFile{Schema: SchemaURL, Flags: map[string]FlagdFlag{}}
	c := compiler{rs: rs}
	keys := make([]string, 0, len(rs.Toggles))
	for k := range rs.Toggles {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		f := rs.Toggles[k]
		if visible != nil && !visible(f) {
			continue
		}
		out.Flags[k] = c.flag(f)
	}
	return out
}

// Bytes is the file as JSON, and its ETag.
func (f *FlagdFile) Bytes() ([]byte, string) {
	b, _ := json.MarshalIndent(f, "", "  ")
	sum := sha256.Sum256(b)
	return append(b, '\n'), `"` + hex.EncodeToString(sum[:8]) + `"`
}

type compiler struct {
	rs       *toggles.Ruleset
	segDepth int
	// nodes counts the clauses and branches written for the flag being compiled: prerequisites are written
	// inline, so a chain of flags that need each other could otherwise grow without bound.
	nodes int
}

// maxNodes is the most clauses and branches one flag's targeting may have; a flag over it serves its off
// value to flagd and says so in its metadata.
const maxNodes = 2000

// names gives each distinct value of a flag a variant name, in a stable order.
type names struct {
	byValue map[string]string
	list    []string
	values  map[string]any
	typ     toggles.ValueType
}

func newNames(t toggles.ValueType) *names {
	return &names{byValue: map[string]string{}, values: map[string]any{}, typ: t}
}

func (n *names) of(v any) string {
	v = toggles.Normalize(v)
	canon := toggles.Canonical(v)
	if name, ok := n.byValue[canon]; ok {
		return name
	}
	name := ""
	switch x := v.(type) {
	case bool:
		name = map[bool]string{true: "on", false: "off"}[x]
	case string:
		if x != "" && len(x) <= 48 {
			name = x
		}
	case float64:
		name = "n_" + strconv.FormatFloat(x, 'f', -1, 64)
	}
	if name == "" {
		name = fmt.Sprintf("variant_%d", len(n.list)+1)
	}
	for taken(n.values, name) {
		name += "_"
	}
	n.byValue[canon] = name
	n.values[name] = v
	n.list = append(n.list, name)
	return name
}

func taken(m map[string]any, k string) bool { _, ok := m[k]; return ok }

func (c *compiler) flag(f toggles.Flag) FlagdFlag {
	n := newNames(f.Type)
	def := n.of(f.OffValue)
	fl := FlagdFlag{State: "ENABLED", Metadata: map[string]any{"launchwayKind": string(f.Kind)}}
	if f.Kind == "" {
		fl.Metadata = nil
	}
	c.nodes = 0
	if f.On {
		fl.Targeting = c.targeting(f, n, 0)
		if c.nodes > maxNodes {
			fl.Targeting = nil
			if fl.Metadata == nil {
				fl.Metadata = map[string]any{}
			}
			fl.Metadata["launchwayUnsupported"] = "its rules, with the prerequisites written inline, are too large for flagd: read it over OFREP"
		}
		if canon, ok := toggles.Settled(f.State); ok {
			var v any
			if json.Unmarshal([]byte(canon), &v) == nil {
				def = n.of(v)
				fl.Targeting = nil
			}
		}
	}
	fl.DefaultVariant = def
	fl.Variants = n.values
	return fl
}

// targeting is the JsonLogic expression that gives a flag's variant name:
// prerequisites first, then each rule in order, then the fallthrough.
func (c *compiler) targeting(f toggles.Flag, n *names, depth int) any {
	c.nodes++
	if c.nodes > maxNodes {
		return n.of(f.OffValue)
	}
	off := n.of(f.OffValue)
	var chain []any
	for _, p := range f.Prerequisites {
		pf, ok := c.rs.Toggles[p.Toggle]
		if !ok || depth > 8 {
			return off // never satisfied: the flag serves its off value
		}
		pn := newNames(pf.Type)
		pexpr := c.variantOf(pf, pn, depth+1)
		chain = append(chain, map[string]any{"!=": []any{pexpr, pn.of(p.Value)}}, off)
	}
	for _, r := range f.Rules {
		chain = append(chain, c.all(r.Clauses), c.serve(f, r.Serve, n))
	}
	chain = append(chain, c.serve(f, f.Fallthrough, n))
	if len(chain) == 1 {
		return chain[0]
	}
	return map[string]any{"if": chain}
}

// variantOf is the expression of another flag's value (for a prerequisite),
// as a variant name in names pn.
func (c *compiler) variantOf(f toggles.Flag, pn *names, depth int) any {
	if !f.On {
		return pn.of(f.OffValue)
	}
	return c.targeting(f, pn, depth)
}

func (c *compiler) serve(f toggles.Flag, s toggles.Serve, n *names) any {
	if s.Rollout == nil {
		return n.of(s.Value)
	}
	by := s.Rollout.By
	if by == "" {
		by = "key"
	}
	key := map[string]any{"cat": []any{f.Salt, map[string]any{"var": attr(by)}}}
	parts := []any{key}
	for _, b := range s.Rollout.Buckets {
		parts = append(parts, []any{n.of(b.Value), b.Weight})
	}
	return map[string]any{"fractional": parts}
}

func attr(a string) string {
	if a == "key" {
		return "targetingKey"
	}
	return a
}

func (c *compiler) all(cl []toggles.Clause) any {
	if len(cl) == 0 {
		return true
	}
	if len(cl) == 1 {
		return c.clause(cl[0])
	}
	var parts []any
	for _, x := range cl {
		parts = append(parts, c.clause(x))
	}
	return map[string]any{"and": parts}
}

func (c *compiler) clause(cl toggles.Clause) any {
	e := c.clauseTrue(cl)
	if cl.Negate {
		return map[string]any{"!": []any{e}}
	}
	return e
}

func v(a string) map[string]any { return map[string]any{"var": attr(a)} }

// isText and isNumber are guards that hold only for a value of that type. JsonLogic as flagd evaluates it coerces
// types (a string "5" is below 7, "5" == 5), where Launchway's rules never do: a string is not a number and
// equality is of the same type. JsonLogic has no typeof, so the guards use two of its own: cat of a string is
// that string and unary plus of a number is that number, and strict equality (===) tells whether the value
// came back unchanged.
func isText(a string) any {
	return map[string]any{"===": []any{v(a), map[string]any{"cat": []any{v(a)}}}}
}
func isNumber(a string) any {
	return map[string]any{"===": []any{v(a), map[string]any{"+": []any{v(a)}}}}
}

// dotted says whether an attribute name has a dot: JsonLogic reads "a.b" as the path a, then b, where Launchway's
// attribute is the one key "a.b". Such a clause cannot be written for flagd, and (as the toggle editor refuses
// such names) is written as never true.
func dotted(a string) bool { return strings.Contains(a, ".") }

func (c *compiler) clauseTrue(cl toggles.Clause) any {
	c.nodes++
	vals := make([]any, len(cl.Values))
	for i, x := range cl.Values {
		vals[i] = toggles.Normalize(x)
	}
	first := any(nil)
	if len(vals) > 0 {
		first = vals[0]
	}
	if cl.Op != toggles.OpInSegment && dotted(cl.Attribute) {
		return false
	}
	a := cl.Attribute
	switch cl.Op {
	case toggles.OpEquals:
		return map[string]any{"===": []any{v(a), first}}
	case toggles.OpIn:
		return anyOf(vals, func(x any) any { return map[string]any{"===": []any{v(a), x}} })
	case toggles.OpPrefix:
		return anyOf(vals, func(x any) any { return and2(isText(a), map[string]any{"starts_with": []any{v(a), x}}) })
	case toggles.OpSuffix:
		return anyOf(vals, func(x any) any { return and2(isText(a), map[string]any{"ends_with": []any{v(a), x}}) })
	case toggles.OpContains:
		return anyOf(vals, func(x any) any { return and2(isText(a), map[string]any{"in": []any{x, v(a)}}) })
	case toggles.OpExists:
		return map[string]any{"!==": []any{v(a), nil}}
	case toggles.OpInSegment:
		return c.segments(vals)
	case toggles.OpSemverEq, toggles.OpSemverLt, toggles.OpSemverLte, toggles.OpSemverGt, toggles.OpSemverGte:
		op := map[string]string{toggles.OpSemverEq: "=", toggles.OpSemverLt: "<", toggles.OpSemverLte: "<=", toggles.OpSemverGt: ">", toggles.OpSemverGte: ">="}[cl.Op]
		return and2(isText(a), map[string]any{"sem_ver": []any{v(a), op, first}})
	case toggles.OpNumberEq, toggles.OpNumberLt, toggles.OpNumberLte, toggles.OpNumberGt, toggles.OpNumberGte:
		op := map[string]string{toggles.OpNumberEq: "===", toggles.OpNumberLt: "<", toggles.OpNumberLte: "<=", toggles.OpNumberGt: ">", toggles.OpNumberGte: ">="}[cl.Op]
		return and2(isNumber(a), map[string]any{op: []any{v(a), first}})
	}
	return false
}

func and2(a, b any) any { return map[string]any{"and": []any{a, b}} }

func anyOf(vals []any, f func(any) any) any {
	if len(vals) == 1 {
		return f(vals[0])
	}
	var parts []any
	for _, x := range vals {
		parts = append(parts, f(x))
	}
	if len(parts) == 0 {
		return false
	}
	return map[string]any{"or": parts}
}

// segments writes the membership of any of the named segments: a context is in
// one when its key is not excluded and is included, or when any rule matches.
func (c *compiler) segments(names []any) any {
	if c.segDepth > 5 {
		return false
	}
	c.segDepth++
	defer func() { c.segDepth-- }()
	var any_ []any
	for _, nm := range names {
		name, _ := nm.(string)
		seg, ok := c.rs.Segments[name]
		if !ok {
			continue
		}
		var in []any
		if len(seg.Included) > 0 {
			inc := make([]any, len(seg.Included))
			for i, s := range seg.Included {
				inc[i] = s
			}
			in = append(in, map[string]any{"in": []any{v("key"), inc}})
		}
		for _, r := range seg.Rules {
			in = append(in, c.all(r.Clauses))
		}
		if len(in) == 0 {
			continue
		}
		var member any = in[0]
		if len(in) > 1 {
			member = map[string]any{"or": in}
		}
		if len(seg.Excluded) > 0 {
			exc := make([]any, len(seg.Excluded))
			for i, s := range seg.Excluded {
				exc[i] = s
			}
			member = map[string]any{"and": []any{map[string]any{"!": []any{map[string]any{"in": []any{v("key"), exc}}}}, member}}
		}
		any_ = append(any_, member)
	}
	switch len(any_) {
	case 0:
		return false
	case 1:
		return any_[0]
	}
	return map[string]any{"or": any_}
}
