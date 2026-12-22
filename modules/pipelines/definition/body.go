package definition

import (
	"fmt"
	"math"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// The body of a step that is not a script: the keys of an approval, an image build, a delivery, a verification
// and a rollback. Each key has a reader that checks the value and returns it in one canonical form, so that
// the same meaning is the same bytes. The body is kept as a tree of the values the readers return (text,
// numbers, booleans, lists and mappings, keys sorted by the JSON writer): the slices that give the kinds their
// behavior decode it into their own types, and a key a reader does not know cannot be in it.

// readFn reads the value of one key. It reports false when it refused the value, after saying why.
type readFn func(p *parser, n *yaml.Node, at string) (any, bool)

// fieldOf builds the keySpec of a key of a body: its reader, its schema shape and what the tables say.
type fieldOpt func(*keySpec)

func required() fieldOpt        { return func(k *keySpec) { k.required = true } }
func defaultsTo(v any) fieldOpt { return func(k *keySpec) { k.def = v } }

func field(name, doc string, read readFn, shape func(Limits) map[string]any, example string, opts ...fieldOpt) keySpec {
	k := keySpec{name: name, doc: doc, read: read, shape: shape, example: example}
	for _, o := range opts {
		o(&k)
	}
	return k
}

// readObject reads a mapping against its table with each key's reader. Keys whose value equals the key's default
// are left out. The required keys are checked, and it returns false when anything was refused.
func (p *parser) readObject(obj object, n *yaml.Node, at string) (map[string]any, bool) {
	out := map[string]any{}
	good := true
	if isNull(n) {
		p.fail(n, at, CodeRequired, fmt.Sprintf("%s is empty", pathName(at, obj.title)), "the keys of "+obj.title+" are "+strings.Join(obj.supported(), ", "))
		return out, false
	}
	if !p.object(n, at, obj, func(name string, _, v *yaml.Node) {
		spec, _ := obj.find(name)
		val, ok := spec.read(p, v, join(at, name))
		if !ok {
			good = false
			return
		}
		if spec.def != nil && fmt.Sprint(val) == fmt.Sprint(spec.def) {
			return
		}
		out[name] = val
	}) {
		return out, false
	}
	for _, k := range obj.keys {
		if k.required && k.later == "" {
			if _, wrote := out[k.name]; !wrote && !wroteKey(n, k.name) {
				p.fail(n, join(at, k.name), CodeRequired, fmt.Sprintf("%s needs %s", pathName(at, obj.title), k.name), "write "+k.name+": "+k.example)
				good = false
			}
		}
	}
	if good && obj.check != nil {
		good = obj.check(p, n, at, out)
	}
	return out, good
}

func wroteKey(n *yaml.Node, name string) bool {
	for i := 0; i+1 < len(n.Content); i += 2 {
		if n.Content[i].Value == name {
			return true
		}
	}
	return false
}

// rText reads a text that matches the pattern and is at most max bytes long.
func rText(re *regexp.Regexp, longest int, what string) readFn {
	return func(p *parser, n *yaml.Node, at string) (any, bool) {
		text, ok := p.text(n, at)
		switch {
		case !ok:
			return nil, false
		case len(text) > longest:
			p.failLimit(n, at, "body_text", fmt.Sprintf("%s is %d bytes long and the longest allowed is %d", at, len(text), longest), "")
			return nil, false
		case re != nil && !re.MatchString(text):
			p.fail(n, at, CodeValue, fmt.Sprintf("%q is not %s", text, what), "")
			return nil, false
		case re == nil && (strings.TrimSpace(text) == "" || strings.IndexFunc(text, func(r rune) bool { return r < ' ' && r != '\t' }) >= 0):
			p.fail(n, at, CodeValue, fmt.Sprintf("%s is empty or holds a control character", at), "")
			return nil, false
		}
		return text, true
	}
}

func textShape(longest int, pattern string) func(Limits) map[string]any {
	return func(Limits) map[string]any {
		s := map[string]any{"type": "string", "minLength": 1, "maxLength": longest}
		if pattern != "" {
			s["pattern"] = pattern
		}
		return s
	}
}

func rEnum(words ...string) readFn {
	return func(p *parser, n *yaml.Node, at string) (any, bool) {
		text, ok := p.text(n, at)
		if !ok {
			return nil, false
		}
		if !slices.Contains(words, text) {
			p.fail(n, at, CodeValue, fmt.Sprintf("%q is not one of %s", text, strings.Join(words, ", ")), "")
			return nil, false
		}
		return text, true
	}
}

func enumShape(words ...string) func(Limits) map[string]any {
	return func(Limits) map[string]any {
		out := make([]any, len(words))
		for i, w := range words {
			out[i] = w
		}
		return map[string]any{"enum": out}
	}
}

func rBool(p *parser, n *yaml.Node, at string) (any, bool) {
	v, ok := p.boolean(n, at)
	return v, ok
}

func boolShape(Limits) map[string]any { return map[string]any{"type": "boolean"} }

func rWhole(lo, hi int) readFn {
	return func(p *parser, n *yaml.Node, at string) (any, bool) {
		v, ok := p.whole(n, at, lo, hi)
		return v, ok
	}
}

func wholeShapeFn(lo, hi int) func(Limits) map[string]any {
	return func(Limits) map[string]any { return wholeShape(lo, hi) }
}

// rNumber reads a decimal number from lo to hi.
func rNumber(lo, hi float64) readFn {
	return func(p *parser, n *yaml.Node, at string) (any, bool) {
		if n.Kind == yaml.ScalarNode && (n.Tag == "!!int" || n.Tag == "!!float") {
			if v, err := strconv.ParseFloat(n.Value, 64); err == nil && !math.IsNaN(v) && !math.IsInf(v, 0) {
				if v < lo || v > hi {
					p.fail(n, at, CodeValue, fmt.Sprintf("%s must be from %v to %v, not %s", at, lo, hi, n.Value), "")
					return nil, false
				}
				return v, true
			}
		}
		if n.Kind != yaml.AliasNode {
			p.fail(n, at, CodeType, fmt.Sprintf("%s must be a number, but this is %s", at, describe(n)), "")
		}
		return nil, false
	}
}

func numberShape(Limits) map[string]any { return map[string]any{"type": "number"} }

// rSeconds reads a duration between lo and hi seconds and returns the seconds.
func rSeconds(lo, hi int) readFn {
	return func(p *parser, n *yaml.Node, at string) (any, bool) {
		v, ok := p.between(n, at, lo, hi)
		return v, ok
	}
}

func rBoolOr(read readFn) readFn {
	return func(p *parser, n *yaml.Node, at string) (any, bool) {
		if n.Kind == yaml.ScalarNode && n.Tag == "!!bool" {
			return rBool(p, n, at)
		}
		return read(p, n, at)
	}
}

// rObject reads a nested mapping with the table of the object.
func rObject(obj func() object) readFn {
	return func(p *parser, n *yaml.Node, at string) (any, bool) {
		o := attachChecks([]object{obj()})[0]
		return p.readObject(o, n, at)
	}
}

// rList reads a list of at least min and at most max items; one value is a list of one when oneOK.
func rList(item readFn, least, most int, oneOK, unique bool) readFn {
	return func(p *parser, n *yaml.Node, at string) (any, bool) {
		items := n.Content
		if n.Kind != yaml.SequenceNode {
			if !oneOK || n.Kind == yaml.MappingNode || isNull(n) {
				if n.Kind != yaml.AliasNode {
					p.fail(n, at, CodeType, fmt.Sprintf("%s must be a list, but this is %s", at, describe(n)), "")
				}
				return nil, false
			}
			items = []*yaml.Node{n}
		}
		if len(items) < least || len(items) > most {
			if len(items) > most {
				p.failLimit(n, at, "body_list", fmt.Sprintf("%s has %d items and the most allowed is %d", at, len(items), most), "")
			} else {
				p.fail(n, at, CodeRequired, fmt.Sprintf("%s needs at least %d item(s)", at, least), "")
			}
			return nil, false
		}
		out := make([]any, 0, len(items))
		seen := map[string]bool{}
		good := true
		for i, it := range items {
			ip := index(at, i)
			if n.Kind != yaml.SequenceNode {
				ip = at
			}
			v, ok := item(p, it, ip)
			if !ok {
				good = false
				continue
			}
			if unique {
				key := fmt.Sprint(v)
				if seen[key] {
					p.fail(it, ip, CodeValue, fmt.Sprintf("%v is listed twice", v), "remove one")
					good = false
					continue
				}
				seen[key] = true
			}
			out = append(out, v)
		}
		return out, good
	}
}

func listShape(item func(Limits) map[string]any, least, most int, oneOK bool) func(Limits) map[string]any {
	return func(l Limits) map[string]any {
		arr := map[string]any{"type": "array", "items": item(l), "maxItems": most}
		if least > 0 {
			arr["minItems"] = least
		}
		if oneOK {
			return map[string]any{"oneOf": []any{item(l), arr}}
		}
		return arr
	}
}

// rMap reads a mapping of names to values: at most max entries, keys that match the pattern.
func rMap(keyRe *regexp.Regexp, most int, val readFn) readFn {
	return func(p *parser, n *yaml.Node, at string) (any, bool) {
		out := map[string]any{}
		good := true
		count := 0
		if n.Kind != yaml.MappingNode {
			if n.Kind != yaml.AliasNode && !isNull(n) {
				p.fail(n, at, CodeType, fmt.Sprintf("%s must be a mapping, but this is %s", at, describe(n)), "")
			}
			return out, isNull(n)
		}
		p.object2(n, at, "values", func(k, v *yaml.Node) {
			if count++; count > most {
				if count == most+1 {
					p.failLimit(k, at, "body_map", fmt.Sprintf("%s has more than %d entries", at, most), "")
				}
				good = false
				return
			}
			if !keyRe.MatchString(k.Value) {
				p.fail(k, join(at, k.Value), CodeValue, fmt.Sprintf("%q is not a valid name here", k.Value), "")
				good = false
				return
			}
			if x, ok := val(p, v, join(at, k.Value)); ok {
				out[k.Value] = x
			} else {
				good = false
			}
		})
		return out, good
	}
}

func mapShape(keyPattern string, most int, val func(Limits) map[string]any) func(Limits) map[string]any {
	return func(l Limits) map[string]any {
		return map[string]any{"type": "object", "maxProperties": most,
			"propertyNames": map[string]any{"pattern": keyPattern}, "additionalProperties": val(l)}
	}
}

// flightFacts are what a value can take from the Flight.
func flightFacts() []string {
	return []string{"sha", "short_sha", "branch", "tag", "number", "commit_time"}
}

// Value forms: a value is written in place, or taken from an output of a step this step needs, a fact about the
// Flight, or an input of the run. A value is kept as {"text": ...}, {"output": "step.key"}, {"run": "short_sha"}
// or {"input": "name"}.
var (
	outputRefRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}\.[A-Za-z_][A-Za-z0-9_]{0,63}$`)
	inputNameRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,39}$`)
)

// rValue reads a value form. forms are the object forms allowed: output, run, input.
func rValue(forms ...string) readFn {
	return func(p *parser, n *yaml.Node, at string) (any, bool) {
		if n.Kind == yaml.ScalarNode {
			return p.writtenValue(n, at)
		}
		return p.takenValue(n, at, forms)
	}
}

// writtenValue reads a value written in place.
func (p *parser) writtenValue(n *yaml.Node, at string) (any, bool) {
	text, ok := p.text(n, at)
	if !ok {
		return nil, false
	}
	if len(text) > 2000 || strings.IndexFunc(text, func(r rune) bool { return r < ' ' && r != '\t' }) >= 0 {
		p.fail(n, at, CodeValue, "a value is at most 2000 characters on one line", "")
		return nil, false
	}
	p.checkText(n, at, text)
	return map[string]any{"text": text}, true
}

// takenValue reads a value taken from somewhere: exactly one of the forms.
func (p *parser) takenValue(n *yaml.Node, at string, forms []string) (any, bool) {
	var out map[string]any
	ok := true
	wrote := 0
	if !p.object(n, at, valueObject(), func(name string, _, v *yaml.Node) {
		wrote++
		if !slices.Contains(forms, name) {
			p.fail(v, join(at, name), CodeValue, fmt.Sprintf("a value of this key cannot be { %s: ... } here", name), "the forms allowed are "+strings.Join(forms, ", "))
			ok = false
			return
		}
		if text, good := p.takenFrom(name, v, join(at, name)); good {
			out = map[string]any{name: text}
		} else {
			ok = false
		}
	}) {
		return nil, false
	}
	if ok && wrote != 1 {
		p.fail(n, at, CodeValue, "a value is one of output, run and input", "write { output: build.tag }, { run: short_sha } or text")
		return nil, false
	}
	return out, ok && out != nil
}

// takenFrom reads what a form names.
func (p *parser) takenFrom(form string, v *yaml.Node, at string) (string, bool) {
	text, ok := p.text(v, at)
	switch {
	case !ok:
		return "", false
	case form == "output" && !outputRefRe.MatchString(text):
		p.fail(v, at, CodeValue, fmt.Sprintf("%q is not an output: write step.key", text), "")
	case form == "run" && !slices.Contains(flightFacts(), text):
		p.fail(v, at, CodeValue, fmt.Sprintf("%q is not a fact about the Flight", text), "the facts are "+strings.Join(flightFacts(), ", "))
	case form == "input" && !inputNameRe.MatchString(text):
		p.fail(v, at, CodeValue, fmt.Sprintf("%q is not an input name", text), "")
	default:
		return text, true
	}
	return "", false
}

func valueObject() object {
	text := func(Limits) map[string]any { return map[string]any{"type": "string", "minLength": 1} }
	return object{id: "value", title: "a value", keys: []keySpec{
		{name: "output", doc: "An output of a step this step needs, as step.key.", shape: text, example: "build.tag"},
		{name: "run", doc: "A fact about the Flight: sha, short_sha, branch, tag, number or commit_time.", shape: text, example: "short_sha"},
		{name: "input", doc: "An input of the run.", shape: text, example: "version"},
	}}
}

func valueShape(Limits) map[string]any {
	return map[string]any{"oneOf": []any{map[string]any{"type": "string", "maxLength": 2000}, map[string]any{"type": "object", "additionalProperties": false, "maxProperties": 1,
		"properties": map[string]any{"output": map[string]any{"type": "string"}, "run": map[string]any{"type": "string"}, "input": map[string]any{"type": "string"}}}}}
}

// rSecretRef reads a secret reference: store, key and optional field. It is never a value.
func rSecretRef(p *parser, n *yaml.Node, at string) (any, bool) {
	if n.Kind == yaml.ScalarNode && !isNull(n) {
		p.fail(n, at, CodeInlineSecret, "a secret is a reference, never a value: this is text where a reference belongs", "write { store: <store>, key: <name of the secret> }")
		return nil, false
	}
	out := map[string]any{}
	ref, ok := p.secretRef(n, n, at)
	if !ok {
		return nil, false
	}
	out["store"], out["key"] = ref.Store, ref.Key
	if ref.Field != "" {
		out["field"] = ref.Field
	}
	return out, true
}

func secretRefShape(l Limits) map[string]any { return ref("secret")(l) }

// rURL reads an http or https address of at most 2000 characters without spaces or a user name.
func rURL(p *parser, n *yaml.Node, at string) (any, bool) {
	text, ok := p.text(n, at)
	if !ok {
		return nil, false
	}
	u, err := url.Parse(text)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || u.User != nil || len(text) > 2000 || strings.ContainsAny(text, " \t\r\n") {
		p.fail(n, at, CodeValue, fmt.Sprintf("%q is not an http or https address without a user name", clip(text, 60)), "")
		return nil, false
	}
	return text, true
}
