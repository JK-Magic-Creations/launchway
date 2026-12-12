package expression

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"cel.dev/cel-go/cel"
)

// The harness behind the tests that go through the whole table of functions: for every overload of the environment it
// makes the arguments the overload takes (small, or as large as a surface allows) and the text of a call, so a test can
// run each entry typed and through dyn, and measure what each costs against what it was charged.

// probe is one overload with the values that call it.
type probe struct {
	id, name string
	member   bool
	types    []*cel.Type // the types of the arguments, receiver first, made concrete
}

// concreteType replaces the type parameters and dyn of a declared type by a type a value can have.
func concreteType(t *cel.Type) (*cel.Type, bool) {
	switch t.Kind() {
	case cel.TypeParamKind, cel.DynKind:
		return cel.StringType, true
	case cel.ListKind:
		e, ok := concreteType(t.Parameters()[0])
		return cel.ListType(e), ok
	case cel.MapKind:
		k, ok1 := concreteType(t.Parameters()[0])
		v, ok2 := concreteType(t.Parameters()[1])
		return cel.MapType(k, v), ok1 && ok2 && k.Kind() == cel.StringKind
	case cel.StringKind, cel.IntKind, cel.UintKind, cel.DoubleKind, cel.BoolKind, cel.BytesKind, cel.TimestampKind, cel.DurationKind:
		return t, true
	}
	return t, false
}

// probesOf lists the overloads of a surface's environment whose calls the harness can write.
func probesOf(s *Surface) (found []probe, skipped []string) {
	names := make([]string, 0, len(s.env.Functions()))
	for name := range s.env.Functions() {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, o := range s.env.Functions()[name].OverloadDecls() {
			p := probe{id: o.ID(), name: name, member: o.IsMemberFunction()}
			ok := true
			for _, at := range o.ArgTypes() {
				c, good := concreteType(at)
				ok = ok && good
				p.types = append(p.types, c)
			}
			if _, _, writable := p.text(nil, false); !writable {
				ok = false
			}
			if !ok {
				skipped = append(skipped, o.ID())
				continue
			}
			found = append(found, p)
		}
	}
	return found, skipped
}

var infixOperators = map[string]string{
	"_+_": "+", "_-_": "-", "_*_": "*", "_/_": "/", "_%_": "%", "_<_": "<", "_<=_": "<=", "_>_": ">", "_>=_": ">=",
	"_==_": "==", "_!=_": "!=", "@in": "in",
}

// text writes a call of the overload with the arguments named by args (each wrapped in dyn when dyn is true).
func (p probe) text(args []string, dyn bool) (string, []string, bool) {
	if len(args) == 0 {
		args = make([]string, len(p.types))
		for i := range args {
			args[i] = fmt.Sprintf("a%d", i)
		}
	}
	if dyn {
		wrapped := make([]string, len(args))
		for i, a := range args {
			wrapped[i] = "dyn(" + a + ")"
		}
		args = wrapped
	}
	if text, ok := p.operatorText(args); ok {
		return text, args, true
	}
	switch {
	case strings.HasPrefix(p.name, "_") || strings.HasPrefix(p.name, "@") || strings.HasPrefix(p.name, "optional") || p.name == "cel.@block" || p.name == "type":
		return "", nil, false
	case p.member && len(args) >= 1:
		return args[0] + "." + p.name + "(" + strings.Join(args[1:], ", ") + ")", args, true
	}
	return p.name + "(" + strings.Join(args, ", ") + ")", args, true
}

// operatorText writes a call of an operator the way it is written.
func (p probe) operatorText(args []string) (string, bool) {
	switch {
	case infixOperators[p.name] != "" && len(args) == 2:
		return "(" + args[0] + " " + infixOperators[p.name] + " " + args[1] + ")", true
	case p.name == "_[_]" && len(args) == 2:
		return args[0] + "[" + args[1] + "]", true
	case p.name == "_[?_]" && len(args) == 2:
		return args[0] + "[?" + args[1] + "]", true
	case p.name == "-_" && len(args) == 1:
		return "(-" + args[0] + ")", true
	}
	return "", false
}

// sizing is how large the made values are.
type sizing struct {
	text    int   // bytes of each text
	entries int   // entries of each list and map
	number  int64 // the value of each whole number; 0 is 3
}

// bigNumber is the largest whole number a limit lets an argument be: the most bytes a text may have at the highest limits.
// A call is also run with it for every entry that takes a number, so the work that grows with the number (a width, a
// count, a position, a size) is charged the way it is run. The texts and lists of such a run are kept small (see
// numberSizing), so that a call that is charged too little costs a few tens of megabytes before it is found, not more.
const bigNumber = 1 << 20

// numberSizing is the sizes of the values of a run with big numbers.
var numberSizing = sizing{text: 16, entries: 8, number: bigNumber}

// takesNumber says whether the overload has a whole number among its arguments.
func (p probe) takesNumber() bool {
	for _, t := range p.types {
		if t.Kind() == cel.IntKind || t.Kind() == cel.UintKind {
			return true
		}
	}
	return false
}

var smallSizing = sizing{text: 6, entries: 3}

// sampleText is text that most functions that read text can read: words, a number, a path and a version, which is
// repeated up to the size.
func sampleText(n int) string {
	const unit = "ab c,d-1 "
	if n <= len(unit) {
		return unit[:n]
	}
	return strings.Repeat(unit, n/len(unit)+1)[:n]
}

// maxSampleLeaves and maxSampleBytes bound one value the harness makes, whatever the sizing asks for: a list of lists of
// text of the largest sizes a surface allows would be terabytes, and a test must never be able to make that.
const (
	maxSampleLeaves = 20000
	maxSampleBytes  = 2 << 20
)

// leaves counts the scalars a value of the type holds when each list and map has n entries.
func leaves(t *cel.Type, n int) int {
	switch t.Kind() {
	case cel.ListKind:
		return max(1, n) * leaves(t.Parameters()[0], n)
	case cel.MapKind:
		return max(1, n) * leaves(t.Parameters()[1], n)
	}
	return 1
}

// sampleValue makes a value of the type, with the entries and text the sizing asks for as far as the bounds allow:
// the entries of nested lists are cut until the value has at most maxSampleLeaves scalars, and each text is cut until
// the texts together are at most maxSampleBytes.
func sampleValue(t *cel.Type, z sizing) any {
	n := z.entries
	for n > 1 && leaves(t, n) > maxSampleLeaves {
		n--
	}
	z.entries = n
	z.text = max(1, min(z.text, maxSampleBytes/leaves(t, n)))
	return makeSample(t, z, sampleText(z.text))
}

func makeSample(t *cel.Type, z sizing, text string) any {
	switch t.Kind() {
	case cel.StringKind:
		return text
	case cel.IntKind:
		return max(z.number, 3)
	case cel.UintKind:
		return uint64(max(z.number, 3))
	case cel.DoubleKind:
		return 1.5
	case cel.BoolKind:
		return true
	case cel.BytesKind:
		return []byte(text)
	case cel.TimestampKind:
		return time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	case cel.DurationKind:
		return time.Hour
	case cel.ListKind:
		out := make([]any, z.entries)
		item := t.Parameters()[0]
		for i := range out {
			out[i] = makeSample(item, z, text)
		}
		return out
	case cel.MapKind:
		out := make(map[string]any, z.entries)
		item := t.Parameters()[1]
		for i := 0; i < z.entries; i++ {
			out[fmt.Sprintf("k%d", i)] = makeSample(item, z, text)
		}
		return out
	}
	return nil
}

// harness is a surface with a value for every type the overloads take, and the means to call each overload.
type harness struct {
	s      *Surface
	probes []probe
	vars   map[string]string // the name of the value of each type, by the type
}

// newHarness makes a surface whose values have the types of the overloads of a surface made with limits.
func newHarness(l Limits, z sizing) (*harness, []string, error) {
	base, err := NewSurface("probe", "", ResultAny, nil, l)
	if err != nil {
		return nil, nil, err
	}
	found, skipped := probesOf(base)
	h := &harness{probes: found, vars: map[string]string{}}
	var vars []Var
	for _, p := range found {
		for _, t := range p.types {
			if _, ok := h.vars[t.String()]; ok {
				continue
			}
			name := fmt.Sprintf("v%d", len(h.vars))
			h.vars[t.String()] = name
			vars = append(vars, Var{Name: name, Type: Type{t}, MaxEntries: unsigned(max(z.entries, 1)), MaxText: unsigned(max(z.text, 1))})
		}
	}
	h.s, err = NewSurface("probe", "", ResultAny, vars, l)
	return h, skipped, err
}

// callWithNumber writes the call of a probe with its whole numbers written out as numbers in the expression: the first is
// big, the others are 3 (a position and a length, a width and a fill), the way a author writes them. The values it reads
// are the sizes z gives.
func (h *harness) callWithNumber(p probe, z sizing, big int64) (string, map[string]any) {
	_, values := h.call(p, false, z)
	args := make([]string, len(p.types))
	first := true
	for i, t := range p.types {
		args[i] = h.vars[t.String()]
		if t.Kind() == cel.IntKind || t.Kind() == cel.UintKind {
			n := int64(3)
			if first {
				n, first = big, false
			}
			args[i] = fmt.Sprint(n)
			if t.Kind() == cel.UintKind {
				args[i] += "u"
			}
		}
	}
	return p.rewrite(args, false), values
}

// call writes the call of a probe, and gives the values it reads.
func (h *harness) call(p probe, dyn bool, z sizing) (string, map[string]any) {
	args := make([]string, len(p.types))
	values := map[string]any{}
	for i, t := range p.types {
		args[i] = h.vars[t.String()]
		values[args[i]] = sampleValue(t, z)
	}
	return p.rewrite(args, dyn), values
}

// rewrite writes the call of a probe with the arguments, giving a pattern function the pattern it needs.
func (p probe) rewrite(args []string, dyn bool) string {
	switch p.name {
	case "globMatch", "anyMatch", "allMatch", "countMatch":
		args[1] = "'**/a*b?c*'" // the pattern has to be written out, or it is refused when saved
	}
	if isPatternFunction(p.name) && len(args) > 1 {
		// The pattern has to be written out in the expression, and one that matches every character is the best probe.
		args[1] = "'.'"
		if p.name == "regex.replace" && len(args) > 2 {
			args[2] = "'x'"
		}
	}
	text, _, _ := p.text(args, dyn)
	return text
}
