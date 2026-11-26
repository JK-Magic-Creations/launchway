package pipeline

// The settings that make an input a field of a run form: a label, checks on
// length and on the number of items, a condition that shows the field only
// when it applies (CEL over the other answers), a default made by an
// expression (expr), and a list of options that the server looks up.
//
// The platform has two expression languages and no third (see
// internal/expression): CEL decides, so when: is CEL; expr produces, so a
// default expression and the values that parameterise an option source are
// expr. Both read the same names: inputs.<name> (null while unanswered; a
// name with a hyphen is written inputs["my-input"]), me and run.

import (
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/jk-magic-creations/launchway/internal/expression"
)

// Option sources: where a choice gets its options from.
const (
	SourceGitBranches = "git.branches" // branches of the repository
	SourceGitTags     = "git.tags"     // tags of the repository, newest first
	SourceReleases    = "releases"     // releases of the project, newest first
	SourceDepotImages = "depot.images" // repositories in the Depot
	SourceDepotTags   = "depot.tags"   // tags of one repository in the Depot, newest first
	SourceAirfields   = "airfields"    // Airfields the person may launch to
	SourceStations    = "stations"     // Station pools
	SourcePrevious    = "previous"     // values earlier Sorties of this pipeline were started with
	SourceLookup      = "lookup"       // the answer of a lookup step: the person's own small code
)

// sourceParams lists, for each source, the keys of with: it takes, and whether
// each is required.
var sourceParams = map[string]map[string]bool{
	SourceGitBranches: {"match": false},
	SourceGitTags:     {"match": false, "semver": false},
	SourceReleases:    {},
	SourceDepotImages: {"match": false},
	SourceDepotTags:   {"image": true, "match": false, "semver": false},
	SourceAirfields:   {},
	SourceStations:    {},
	SourcePrevious:    {"input": false},
	SourceLookup:      {"step": true},
}

// OptionSources lists the sources, in the order they are documented.
var OptionSources = []string{SourceGitBranches, SourceGitTags, SourceReleases, SourceDepotImages, SourceDepotTags,
	SourceAirfields, SourceStations, SourcePrevious, SourceLookup}

// Limits of forms.
const (
	MaxExpressionLen = 300
	MaxOptionLabel   = 200
	MaxOptionsKept   = 5000
	MaxPageSize      = 500
	DefaultPageSize  = 50
)

// SourceParam is one parameter of an option source: text, or an expr expression
// over the other answers.
type SourceParam struct {
	Text string `json:"text,omitempty"`
	Expr string `json:"expr,omitempty"`

	val *expression.Value
}

// OptionsFrom says where a choice gets its options: a source, its parameters,
// and how the list is shaped.
type OptionsFrom struct {
	Source string                 `json:"source"`
	With   map[string]SourceParam `json:"with,omitempty"`
	// Search lets a person type to narrow the list; the source is asked for
	// what matches. Lists are always searchable in the form; the setting is
	// for clients that fetch pages.
	Search bool `json:"search,omitempty"`
	// TTL is how many seconds an answer is kept, from 1 to MaxTTL; 0 is the
	// source's own (10 seconds).
	TTL int `json:"ttl,omitempty"`
}

// MaxTTL is the longest an option list may be kept, in seconds.
const MaxTTL = 600

var inputRefRe = regexp.MustCompile(`inputs\.([A-Za-z_][A-Za-z0-9_]*)|inputs\[\s*"([^"]+)"\s*\]|inputs\[\s*'([^']+)'\s*\]`)

// refsOf lists the inputs an expression reads.
func refsOf(text string) []string {
	var out []string
	for _, m := range inputRefRe.FindAllStringSubmatch(text, -1) {
		name := m[1] + m[2] + m[3]
		if !slices.Contains(out, name) {
			out = append(out, name)
		}
	}
	return out
}

// DependsOn lists the inputs this input's condition, default expression and
// option parameters read: when one of them changes, this field is worked out
// again.
func (in *Input) DependsOn() []string {
	var out []string
	add := func(text string) {
		for _, n := range refsOf(text) {
			if !slices.Contains(out, n) {
				out = append(out, n)
			}
		}
	}
	add(in.When)
	add(in.DefaultExpr)
	if in.OptionsFrom != nil {
		keys := make([]string, 0, len(in.OptionsFrom.With))
		for k := range in.OptionsFrom.With {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			add(in.OptionsFrom.With[k].Expr)
		}
	}
	slices.Sort(out)
	return out
}

// Dynamic reports whether the options of a choice come from a source.
func (in *Input) Dynamic() bool { return in.OptionsFrom != nil }

// formEnv is what expressions of a form read, for a person and an event.
func formVars(typed map[string]any, who *Asker, event string) map[string]any {
	me := map[string]any(nil)
	if who != nil && who.User != "" {
		groups := make([]any, len(who.Groups))
		for i, g := range who.Groups {
			groups[i] = g
		}
		me = map[string]any{"user": who.User, "groups": groups}
	}
	return map[string]any{"inputs": typed, "me": me, "run": map[string]any{"event": event}}
}

// Asker is the person a form is for: the options they are offered are only
// what they may see.
type Asker struct {
	User   string   `json:"user"`
	Groups []string `json:"groups,omitempty"`
}

// Typed is a canonical value as the expressions read it: true or false for a
// boolean, a number, a list, else text. A name with no value is null.
func (in *Input) Typed(canon string, have bool) any {
	if !have {
		return nil
	}
	switch {
	case in.Type == InputBoolean:
		return canon == "true"
	case in.Type == InputNumber:
		var f float64
		if _, err := fmt.Sscan(canon, &f); err == nil {
			return f
		}
		return nil
	case in.isMulti():
		items := ListItems(canon)
		out := make([]any, len(items))
		for i, it := range items {
			out[i] = it
		}
		return out
	}
	return canon
}

// isMulti reports whether the value is a list: a list input, or a choice that
// takes several options.
func (in *Input) isMulti() bool {
	return in.Type == InputList || (in.Type == InputChoice && in.Multiple)
}

// Visibility works out which inputs are shown for the answers so far: an input
// with no when: always is; one with it is shown when it is true. Answers hidden
// inputs would give count as their default. It returns a reason for an input
// whose condition could not be worked out (that input stays shown).
func Visibility(ctx context.Context, p *Pipeline, given map[string]string, who *Asker, event string) (shown map[string]bool, failed map[string]string) {
	shown, failed = map[string]bool{}, map[string]string{}
	typed := typedAnswers(p, given)
	for _, in := range p.Inputs {
		shown[in.Name] = true
		if in.When == "" {
			continue
		}
		d, err := expression.CompileDecision(expression.FormEnv, in.When)
		if err != nil {
			failed[in.Name] = err.Error()
			continue
		}
		ok, err := d.Evaluate(ctx, formVars(typed, who, event))
		if err != nil {
			failed[in.Name] = err.Error()
			continue
		}
		shown[in.Name] = ok
		if !ok {
			// A hidden input takes its default, whatever was given.
			if in.Default != nil {
				typed[in.Name] = in.Typed(*in.Default, true)
			} else {
				typed[in.Name] = nil
			}
		}
	}
	return shown, failed
}

// canonLoose checks a value without requiring it: for reading answers that
// other fields' expressions depend on.
func (in *Input) canonLoose(raw string) (string, string) {
	req := in.Required
	in.Required = false
	defer func() { in.Required = req }()
	return in.Canon(raw)
}

// DefaultFor works out the default of an input for the answers so far: its
// default expression if it has one and it gives a value that fits, else the
// plain default. The second result says why an expression's value was not
// used, if it was not.
func (in *Input) DefaultFor(ctx context.Context, typed map[string]any, who *Asker, event string) (string, bool, string) {
	if in.DefaultExpr != "" {
		v, err := expression.CompileValue(expression.FormEnv, in.DefaultExpr)
		if err == nil {
			var out any
			if out, err = v.Evaluate(ctx, formVars(typed, who, event)); err == nil && out != nil {
				text := expressionText(out)
				if c, msg := in.canonLoose(text); msg == "" {
					return c, true, ""
				} else {
					return pickDefault(in, "the default expression gave a value that does not fit: "+msg)
				}
			}
		}
		if err != nil {
			return pickDefault(in, "the default expression failed: "+err.Error())
		}
	}
	return pickDefault(in, "")
}

func pickDefault(in *Input, why string) (string, bool, string) {
	if in.Default != nil {
		return *in.Default, true, why
	}
	return "", false, why
}

// expressionText writes a value an expression made as the text an input holds:
// a list as a JSON array of text, everything else as text.
func expressionText(v any) string {
	if l, ok := v.([]any); ok {
		items := make([]string, len(l))
		for i, it := range l {
			items[i] = expression.Stringify(it)
		}
		return listJSON(items)
	}
	return expression.Stringify(v)
}

// ---- reading the settings ----

var formInputKeys = []string{"label", "message", "min_length", "max_length", "min_items", "max_items", "multiple",
	"allow_custom", "when", "default_expr", "placeholder"}

// parseFormKey reads one of the settings above; it reports whether key was one.
func (ps *parser) parseFormKey(in *Input, k, v *yaml.Node, where string) bool {
	switch k.Value {
	case "label":
		in.Label = strings.TrimSpace(ps.str(v, where))
		if strings.ContainsAny(in.Label, "\r\n") || utf8.RuneCountInString(in.Label) > MaxOptionLabel {
			ps.add(v, where, "a label is one line of at most %d characters", MaxOptionLabel)
		}
	case "placeholder":
		in.Placeholder = strings.TrimSpace(ps.str(v, where))
		if strings.ContainsAny(in.Placeholder, "\r\n") || utf8.RuneCountInString(in.Placeholder) > MaxOptionLabel {
			ps.add(v, where, "a placeholder is one line of at most %d characters", MaxOptionLabel)
		}
	case "message":
		in.Message = strings.TrimSpace(ps.str(v, where))
		if strings.ContainsAny(in.Message, "\r\n") || utf8.RuneCountInString(in.Message) > MaxDescriptionLen {
			ps.add(v, where, "a message is one line of at most %d characters", MaxDescriptionLen)
		}
	case "min_length", "max_length", "min_items", "max_items":
		n := ps.count(v, where)
		switch k.Value {
		case "min_length":
			in.MinLength = &n
		case "max_length":
			in.MaxLength = &n
		case "min_items":
			in.MinItems = &n
		default:
			in.MaxItems = &n
		}
	case "multiple":
		in.Multiple = ps.bool(v, where)
	case "allow_custom":
		in.AllowCustom = ps.bool(v, where)
	case "when":
		in.When = strings.TrimSpace(ps.str(v, where))
	case "default_expr":
		in.DefaultExpr = strings.TrimSpace(ps.str(v, where))
	default:
		return false
	}
	return true
}

func (ps *parser) count(n *yaml.Node, at string) int {
	var v int
	if _, err := fmt.Sscanf(ps.scalar(n, at), "%d", &v); err != nil || v < 0 || v > MaxInputValueLen {
		ps.add(n, at, "write a whole number from 0 to %d", MaxInputValueLen)
		return 0
	}
	return v
}

// parseOptionsFrom reads options_from: { source, with: { key: text or { expr: … } }, search, ttl }.
func (ps *parser) parseOptionsFrom(in *Input, n *yaml.Node, at string) {
	of := &OptionsFrom{With: map[string]SourceParam{}}
	ps.eachKey(n, at, []string{"source", "with", "search", "ttl"}, func(k, v *yaml.Node) {
		w := at + "." + k.Value
		switch k.Value {
		case "source":
			of.Source = ps.str(v, w)
			if !slices.Contains(OptionSources, of.Source) {
				ps.add(v, w, "the source is one of %s", strings.Join(OptionSources, ", "))
			}
		case "search":
			of.Search = ps.bool(v, w)
		case "ttl":
			of.TTL = ps.count(v, w)
			if of.TTL < 1 || of.TTL > MaxTTL {
				ps.add(v, w, "ttl is a number of seconds from 1 to %d", MaxTTL)
			}
		case "with":
			ps.parseSourceWith(of, v, w)
		}
	})
	if of.Source == "" {
		ps.add(n, at+".source", "name a source: options_from: { source: git.tags }")
	}
	if allowed, ok := sourceParams[of.Source]; ok {
		for key := range of.With {
			if _, known := allowed[key]; !known {
				ps.add(n, at+".with."+key, "the source %s takes %s", of.Source, paramList(allowed))
			}
		}
		for key, required := range allowed {
			if _, have := of.With[key]; required && !have {
				ps.add(n, at+".with", "the source %s needs %s", of.Source, key)
			}
		}
	}
	in.OptionsFrom = of
}

func paramList(allowed map[string]bool) string {
	if len(allowed) == 0 {
		return "no parameters"
	}
	names := make([]string, 0, len(allowed))
	for k := range allowed {
		names = append(names, k)
	}
	sort.Strings(names)
	return strings.Join(names, ", ")
}

func (ps *parser) parseSourceWith(of *OptionsFrom, n *yaml.Node, at string) {
	if n.Kind != yaml.MappingNode {
		ps.add(n, at, "with is a mapping, for example: with: { match: \"v*\" }")
		return
	}
	for i := 0; i+1 < len(n.Content); i += 2 {
		k, v := n.Content[i], n.Content[i+1]
		w := at + "." + k.Value
		switch {
		case v.Kind == yaml.ScalarNode:
			of.With[k.Value] = SourceParam{Text: v.Value}
		case v.Kind == yaml.MappingNode && len(v.Content) == 2 && v.Content[0].Value == "expr":
			p := SourceParam{Expr: strings.TrimSpace(ps.str(v.Content[1], w+".expr"))}
			if p.Expr == "" || len(p.Expr) > MaxExpressionLen {
				ps.add(v, w, "an expression is 1 to %d characters", MaxExpressionLen)
			}
			of.With[k.Value] = p
		default:
			ps.add(v, w, "write a value, or { expr: \"inputs.name\" } to read another answer")
		}
	}
}

// checkForm checks the expressions and the dependencies of every input, now
// that every input is known.
func (ps *parser) checkForm(p *Pipeline, nodes map[string]map[string]*yaml.Node) {
	for _, in := range p.Inputs {
		at := ps.inputBase() + "." + in.Name
		n := nodes[in.Name]
		pos := func(key string) *yaml.Node {
			if x := n[key]; x != nil {
				return x
			}
			return nil
		}
		if in.When != "" {
			if len(in.When) > MaxExpressionLen {
				ps.add(pos("when"), at+".when", "an expression is at most %d characters", MaxExpressionLen)
			} else if _, err := expression.CompileDecision(expression.FormEnv, in.When); err != nil {
				ps.add(pos("when"), at+".when", "when is a CEL condition over the answers, such as inputs.kind == \"custom\": %v", err)
			}
		}
		if in.DefaultExpr != "" {
			if len(in.DefaultExpr) > MaxExpressionLen {
				ps.add(pos("default_expr"), at+".default_expr", "an expression is at most %d characters", MaxExpressionLen)
			} else if _, err := expression.CompileValue(expression.FormEnv, in.DefaultExpr); err != nil {
				ps.add(pos("default_expr"), at+".default_expr", "default_expr is an expr expression over the answers, such as upper(inputs.name): %v", err)
			}
		}
		if in.OptionsFrom != nil {
			for key, param := range in.OptionsFrom.With {
				if param.Expr == "" {
					continue
				}
				if _, err := expression.CompileValue(expression.FormEnv, param.Expr); err != nil {
					ps.add(pos("options_from"), at+".options_from.with."+key, "the expression does not work: %v", err)
				}
			}
		}
		for _, d := range in.DependsOn() {
			if d == in.Name {
				ps.add(pos("when"), at, "%s reads its own answer; an input may read only the others", in.Name)
			} else if p.Input(d) == nil {
				ps.add(pos("when"), at, "%s reads the input %q, which the pipeline does not declare", in.Name, clipText(d, 40))
			}
		}
	}
	if cycle := formCycle(p); cycle != "" {
		ps.add(nil, ps.inputBase(), "the inputs depend on each other in a circle (%s); break it so every field can be worked out", cycle)
	}
}

// formCycle finds a circle in the dependencies of inputs, and writes it as a
// chain of names; empty if there is none.
func formCycle(p *Pipeline) string {
	deps := map[string][]string{}
	for _, in := range p.Inputs {
		deps[in.Name] = in.DependsOn()
	}
	state := map[string]int{}
	var stack []string
	var visit func(n string) string
	visit = func(n string) string {
		switch state[n] {
		case 1:
			i := slices.Index(stack, n)
			return strings.Join(append(slices.Clone(stack[i:]), n), " -> ")
		case 2:
			return ""
		}
		state[n] = 1
		stack = append(stack, n)
		for _, d := range deps[n] {
			if _, ok := deps[d]; !ok || d == n {
				continue
			}
			if c := visit(d); c != "" {
				return c
			}
		}
		stack = stack[:len(stack)-1]
		state[n] = 2
		return ""
	}
	for _, in := range p.Inputs {
		if c := visit(in.Name); c != "" {
			return c
		}
	}
	return ""
}

// listJSON writes a list of text as a JSON array.
func listJSON(items []string) string {
	b, _ := json.Marshal(items)
	return string(b)
}
