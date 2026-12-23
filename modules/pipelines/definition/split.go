package definition

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"gopkg.in/yaml.v3"
)

// A step can be divided into parts that run side by side. split says how many, or how long the parts should take, and list is a command that
// names what is to be done, one item a line: test packages, test files, anything. The parts are steps of their own from the moment the Flight is
// planned (Expand), so that each has its own attempts, log and result and can be run again alone; what an item is and which part gets it is
// decided when the first part has run the list.

// Split is how a step is divided. Parts is the number of parts, or 0 when TimeSeconds says how long the parts should take, with at most Max.
type Split struct {
	Parts       int `json:"parts,omitempty"`
	TimeSeconds int `json:"time_seconds,omitempty"`
	Max         int `json:"max,omitempty"`
	// List is the command that names the items, run with sh -e in the image of the step before its own commands.
	List string `json:"list"`
}

// Most is the most parts the step can have.
func (s Split) Most() int { return max(s.Parts, s.Max) }

// Member says that a step is one of several the platform made from one step of the file.
type Member struct {
	// Of is the name of the step in the file.
	Of string `json:"of"`
	// Part is which it is, from 1, and Parts how many there are.
	Part  int `json:"part"`
	Parts int `json:"parts"`
}

// minParts is the fewest parts worth a split: one part is a step without one.
const minParts = 2

// PartVariable is what stands for the number of the part in the path of an output of a step that is divided. It is the variable the commands
// read the number from, so that a file reads the same in both places.
const PartVariable = "$LAUNCHWAY_PART"

// longestDivided is the longest name of a step that is divided: the names of its parts are no longer than that of any step.
const longestDivided = 59

// partName is the name of a part of a step. No step of a file has a dot in its name, so it is nobody else's.
func partName(of string, part int) string { return of + "." + strconv.Itoa(part) }

// PartOf says of which step a name of a step of a Flight is a part, and which; ok is false for the name of a step that is not one.
func PartOf(name string) (of string, part int, ok bool) {
	of, number, ok := strings.Cut(name, ".")
	if !ok {
		return "", 0, false
	}
	part, err := strconv.Atoi(number)
	return of, part, err == nil
}

// partVariableRe finds PartVariable where a shell would read it as this variable and no longer one.
var partVariableRe = regexp.MustCompile(`\$LAUNCHWAY_PART(?:[^A-Za-z0-9_]|$)`)

func splitObject() object {
	return object{id: "split", title: "split", keys: []keySpec{
		{name: "time", doc: "How long the parts should take: the times of earlier runs say how many parts that needs. Without earlier runs there are as many as max says.",
			shape: durationShape(), example: "5m"},
		{name: "max", doc: "The most parts, with time.",
			shape: func(l Limits) map[string]any { return wholeShape(minParts, l.Parts) }, example: "12"},
	}}
}

func splitKeys() []keySpec {
	return []keySpec{
		{name: "split", doc: "Divides the step into parts that run side by side: how many, or { time, max } for as many as it takes to end in that time. Goes with list. The parts are dealt by how long each item took in earlier runs, every item to exactly one part.",
			shape: func(l Limits) map[string]any {
				return map[string]any{"oneOf": []any{wholeShape(minParts, l.Parts), ref("split")(l)}}
			}, example: "8"},
		{name: "list", doc: "For a step with split: the command that names what is to be divided, one item a line. Each part gets its lines on the standard input of run, and in the file $LAUNCHWAY_PART_FILE.",
			shape: func(Limits) map[string]any { return map[string]any{"type": "string", "minLength": 1} }, example: "go list ./..."},
	}
}

// parseSplit reads split: a number of parts, or a mapping with the time they should take.
func (p *parser) parseSplit(n *yaml.Node, at string) *Split {
	if n.Kind == yaml.ScalarNode && !isNull(n) {
		if parts, ok := p.whole(n, at, minParts, p.limits.Parts); ok {
			return &Split{Parts: parts}
		}
		return nil
	}
	if isNull(n) {
		p.fail(n, at, CodeRequired, "split is empty", "write split: 8, or split: { time: 5m, max: 12 }")
		return nil
	}
	s, good := &Split{}, true
	wrote := map[string]bool{}
	if !p.object(n, at, p.g.split, func(name string, _, v *yaml.Node) {
		wrote[name] = true
		var ok bool
		switch kp := at + "." + name; name {
		case "time":
			s.TimeSeconds, ok = p.duration(v, kp)
		case "max":
			s.Max, ok = p.whole(v, kp, minParts, p.limits.Parts)
		}
		good = good && ok
	}) {
		return nil
	}
	for _, need := range []string{"time", "max"} {
		if !wrote[need] {
			p.fail(n, join(at, need), CodeRequired, "split needs "+need+" when it is not a number of parts", "write split: { time: 5m, max: 12 }")
			good = false
		}
	}
	if !good {
		return nil
	}
	return s
}

// stepSplit gives the step what split and list say. Each needs the other.
func (p *parser) stepSplit(r *stepRead, f *stepFields) {
	switch {
	case f.splitNode == nil && f.listNode == nil:
		return
	case f.listNode == nil:
		p.fail(f.splitNode, r.path+".list", CodeRequired, fmt.Sprintf("the step %q is divided, and nothing says into what", r.step.Name), "write list: with a command that prints one item a line, for example list: go list ./...")
		return
	case f.splitNode == nil:
		p.fail(f.listNode, r.path+".split", CodeRequired, fmt.Sprintf("the step %q has a list and is not divided", r.step.Name), "write split: with the number of parts, for example split: 8")
		return
	}
	if len(r.step.Name) > longestDivided {
		p.fail(f.splitNode, r.path+".split", CodeValue, fmt.Sprintf("the name of a step that is divided has at most %d characters, because its parts are named after it, and %q has %d", longestDivided, r.step.Name, len(r.step.Name)), "give the step a shorter name")
		return
	}
	text, ok := p.text(f.listNode, r.path+".list")
	if !ok || f.split == nil {
		return
	}
	if strings.TrimSpace(text) == "" {
		p.fail(f.listNode, r.path+".list", CodeRequired, "list is empty", "write a command that prints one item a line, for example list: go list ./...")
		return
	}
	f.split.List = text
	r.step.Split = f.split
}

// partPath is the path of an output of a step that is divided, for one of its parts.
func partPath(path string, part int) string {
	return partVariableRe.ReplaceAllStringFunc(path, func(m string) string {
		return strconv.Itoa(part) + strings.TrimPrefix(m, PartVariable)
	})
}

// outputsMade are the outputs a step makes, each with the paths its parts write it to.
func (p *parser) outputsMade(s *stepRead) []madeOutput {
	var out []madeOutput
	for _, o := range s.step.Outputs {
		if s.step.Split == nil {
			out = append(out, madeOutput{Output: o, by: s})
			continue
		}
		if !partVariableRe.MatchString(o.Path) {
			p.fail(s.key, s.path+".outputs."+o.Name+".path", CodeValue,
				fmt.Sprintf("every part of the step %q would hand on its output %q at %s, and a step that needs them could not hold them", s.step.Name, o.Name, o.Path),
				"put "+PartVariable+" in the path, for example out/"+PartVariable)
			continue
		}
		for part := 1; part <= s.step.Split.Most(); part++ {
			made := o
			made.Path = partPath(o.Path, part)
			out = append(out, madeOutput{Output: made, by: s})
		}
	}
	return out
}

// checkParts holds the steps to the limits as they are once every step that is divided has its parts.
func (p *parser) checkParts(steps []*stepRead) {
	parts := make(map[string]int, len(steps))
	total, divided := 0, false
	for _, s := range steps {
		parts[s.step.Name] = 1
		if s.step.Split != nil {
			parts[s.step.Name], divided = s.step.Split.Most(), true
		}
		total += parts[s.step.Name]
	}
	if !divided {
		return
	}
	if total > p.limits.Steps {
		p.failLimit(nil, "steps", "steps", fmt.Sprintf("with the parts of the steps that are divided there are %d steps, and the most allowed is %d", total, p.limits.Steps), "divide the steps into fewer parts")
		return
	}
	needs := 0
	for _, s := range steps {
		for _, n := range s.step.Needs {
			needs += parts[s.step.Name] * parts[n]
		}
	}
	if needs > p.limits.ImplicitNeeds {
		p.failLimit(nil, "steps", "implicit_needs", fmt.Sprintf("each part of a step waits for every part of the steps it needs, which makes %d needs, and the most allowed is %d", needs, p.limits.ImplicitNeeds),
			"divide the steps into fewer parts, or put a step between two that are divided")
	}
}

// Expand is the definition with every step that is divided replaced by its parts: parts says how many a step has, and is asked once for each. A
// step that needs one that is divided needs all of its parts. A definition with no such step, or one that was expanded already, is answered
// as it is. The definition given is not changed.
func Expand(d *Definition, parts func(Step) int) *Definition {
	names := map[string][]string{}
	steps := make([]Step, 0, len(d.Steps))
	for _, s := range d.Steps {
		if s.Split == nil || s.Member != nil {
			steps = append(steps, s)
			continue
		}
		n := min(max(parts(s), 1), s.Split.Most())
		for part := 1; part <= n; part++ {
			m := s.Clone()
			m.Name, m.Member = partName(s.Name, part), &Member{Of: s.Name, Part: part, Parts: n}
			for i := range m.Outputs {
				m.Outputs[i].Path = partPath(m.Outputs[i].Path, part)
			}
			names[s.Name] = append(names[s.Name], m.Name)
			steps = append(steps, m)
		}
	}
	if len(names) == 0 {
		return d
	}
	for i := range steps {
		var needs []string
		for _, n := range steps[i].Needs {
			if of, divided := names[n]; divided {
				needs = append(needs, of...)
				continue
			}
			needs = append(needs, n)
		}
		if needs != nil {
			steps[i].Needs = needs
		}
	}
	out := *d
	out.Steps = steps
	return &out
}
