package pipeline

// The input step (kind: input) and the lookup step (kind: lookup).
//
// An input step pauses a Sortie and asks named people for typed answers: the
// same field types, lookups and checks as the inputs that start a Sortie. It
// waits like an approval does (same deadline, same waiting screen, same
// notices); when it is answered, the answers are the step's outputs, so a later
// step reads them with when: { output: ask.version, equals: v1 } and a template
// or a script gets them as outputs.
//
// A lookup step is a person's own small piece of code that makes the option
// list of a field: it runs on a Station (never in the server), in a Sortie of
// its own that only the form starts, with the answers so far as its inputs. It
// writes its list, as JSON, to the output called options.

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"gopkg.in/yaml.v3"
)

// Kinds of the two steps.
const (
	KindInput  = "input"
	KindLookup = "lookup"
)

// Limits and defaults.
const (
	DefaultInputTimeout  = 24 * time.Hour
	DefaultLookupTimeout = 30 * time.Second
	MaxLookupTimeout     = 2 * time.Minute
	// MaxLookupOutput is the longest list a lookup step may write, in bytes.
	MaxLookupOutput = 1 << 20
	// LookupOutput is the output a lookup step writes its list to.
	LookupOutput = "options"
	// MaxInputStepFields is the most fields one input step asks.
	MaxInputStepFields = 20
)

// On timeout: what an input step does when nobody answers in time.
const (
	OnTimeoutFail    = "fail"    // the step fails, as an approval nobody decided does
	OnTimeoutDefault = "default" // the step goes on with the defaults of its fields
)

// InputStep is what an input step asks.
type InputStep struct {
	Fields    []*Input `json:"fields"`
	OnTimeout string   `json:"on_timeout"`
}

var inputStepKeys = []string{"kind", "description", "needs", "when", "timeout", "message", "approvers", "inputs", "on_timeout"}

// IsInput reports whether the step asks a person for answers.
func (s *Step) IsInput() bool { return s.Kind == KindInput }

// IsLookup reports whether the step makes an option list.
func (s *Step) IsLookup() bool { return s.Kind == KindLookup }

// WaitsForPerson reports whether the step stops the Sortie until a person
// acts: an approval or an input step.
func (s *Step) WaitsForPerson() bool { return s.IsApproval() || s.IsInput() }

// Answers checks what a person answered an input step, completing the fields
// they left out with their defaults, as the inputs of a Sortie are.
func (s *Step) Answers(given map[string]string) (map[string]string, error) {
	if s.Ask == nil {
		return nil, fmt.Errorf("%s asks for nothing", s.ID)
	}
	return ResolveInputs(&Pipeline{Inputs: s.Ask.Fields}, given)
}

// AnswersOnTimeout is what an input step goes on with when nobody answered in
// time: the defaults, and whether they are enough.
func (s *Step) AnswersOnTimeout() (map[string]string, bool) {
	if s.Ask == nil || s.Ask.OnTimeout != OnTimeoutDefault {
		return nil, false
	}
	out, err := s.Answers(nil)
	return out, err == nil
}

func (ps *parser) parseInputStep(k, v *yaml.Node, at string) *Step {
	s := &Step{ID: k.Value, Line: k.Line, Kind: KindInput, Ask: &InputStep{OnTimeout: OnTimeoutFail}}
	s.Timeout = Duration(DefaultInputTimeout)
	var inputsNode *yaml.Node
	ps.eachKey(v, at, inputStepKeys, func(key, n *yaml.Node) {
		where := at + "." + key.Value
		switch key.Value {
		case "description":
			s.Description = strings.TrimSpace(ps.str(n, where))
			if strings.ContainsAny(s.Description, "\r\n") || utf8.RuneCountInString(s.Description) > MaxDescriptionLen {
				ps.add(n, where, "a description is one line of at most %d characters", MaxDescriptionLen)
			}
		case "needs":
			s.Needs, s.NeedsLine = ps.strList(n, where), n.Line
		case "when":
			s.When = ps.parseWhen(n, where)
		case "timeout":
			d, err := time.ParseDuration(ps.scalar(n, where))
			if err != nil || d < time.Second || d > MaxApprovalTimeout {
				ps.add(n, where, "write a duration from 1s to %s, such as 2h", Duration(MaxApprovalTimeout).Short())
			} else {
				s.Timeout, s.timeoutSet = Duration(d), true
			}
		case "message":
			s.Message = strings.TrimSpace(ps.scalar(n, where))
			switch {
			case s.Message == "":
				ps.add(n, where, "say what is being asked, for example: message: Which version should go to production?")
			case strings.ContainsAny(s.Message, "\r\n"):
				ps.add(n, where, "the message must be one line")
			case utf8.RuneCountInString(s.Message) > MaxMessageLen:
				ps.add(n, where, "the message is longer than %d characters", MaxMessageLen)
			}
		case "approvers":
			s.Approvers = ps.parseApprovers(n, where)
			if s.Approvers.Count > 1 {
				ps.add(n, where+".count", "an input step is answered by one person, so count is 1")
			}
		case "inputs":
			inputsNode = n
			tp := &Pipeline{}
			saved := ps.inputsAt
			ps.inputsAt = where
			ps.parseInputs(n, tp)
			ps.inputsAt = saved
			s.Ask.Fields = tp.Inputs
		case "on_timeout":
			s.Ask.OnTimeout = ps.str(n, where)
			if s.Ask.OnTimeout != OnTimeoutFail && s.Ask.OnTimeout != OnTimeoutDefault {
				ps.add(n, where, "on_timeout is fail (the step fails) or default (the step goes on with the defaults)")
			}
		}
	})
	if s.Message == "" && mappingValue(v, "message") == "" {
		ps.add(k, at+".message", "an input step needs a message saying what is asked")
	}
	switch {
	case inputsNode == nil:
		ps.add(k, at+".inputs", "an input step asks for something: list the fields under inputs, as a pipeline does")
	case len(s.Ask.Fields) == 0:
		ps.add(inputsNode, at+".inputs", "list at least one field")
	case len(s.Ask.Fields) > MaxInputStepFields:
		ps.add(inputsNode, at+".inputs", "an input step asks at most %d fields", MaxInputStepFields)
	}
	for _, f := range s.Ask.Fields {
		if f.OptionsFrom != nil && f.OptionsFrom.Source == SourceLookup {
			ps.add(inputsNode, at+".inputs."+f.Name+".options_from", "a field of an input step cannot use a lookup step: the options come from git, the artifacts, environments or runners, or are listed")
		}
	}
	if s.Ask.OnTimeout == OnTimeoutDefault {
		for _, f := range s.Ask.Fields {
			if f.Required && f.Default == nil && f.DefaultExpr == "" {
				ps.add(inputsNode, at+".on_timeout", "on_timeout: default needs a default for every required field; %s has none", f.Name)
			}
		}
	}
	return s
}

// lookupForbidden are the keys a lookup step does not take: it runs alone, makes
// nothing to keep, and has no secrets.
var lookupForbidden = []string{"needs", "secrets", "retry", "artifacts", "cache", "fetch", "services", "reports", "resources", "on_failure", "runner", "when", "for_each"}

func (ps *parser) parseLookupStep(k *yaml.Node, at string, s *Step, p *Pipeline, keys map[string]*yaml.Node, secrets *yaml.Node) {
	ps.parseRunStep(k, at, s, p, keys, secrets)
	for _, key := range lookupForbidden {
		if n := keys[key]; n != nil {
			ps.add(n, at+"."+key, "a lookup step makes an option list and nothing else, so it takes no %s", key)
		}
	}
	if n := keys["timeout"]; n != nil && s.timeoutSet && s.Timeout.D() > MaxLookupTimeout {
		ps.add(n, at+".timeout", "a lookup step has at most %s", Duration(MaxLookupTimeout).Short())
	}
}

// LookupSteps lists the lookup steps of a pipeline.
func (p *Pipeline) LookupSteps() []*Step {
	var out []*Step
	for _, s := range p.Steps {
		if s.IsLookup() {
			out = append(out, s)
		}
	}
	return out
}

// LookupRun makes the pipeline of a Sortie that only runs the lookup step: that
// one step, as a plain step, and nothing else.
func LookupRun(p *Pipeline, stepID string) (*Pipeline, error) {
	var found *Step
	for _, s := range p.Steps {
		if s.ID == stepID && s.IsLookup() {
			found = s
		}
	}
	if found == nil {
		return nil, fmt.Errorf("the pipeline has no lookup step called %s", stepID)
	}
	c := *found
	c.Kind, c.Secrets = "", nil
	c.When, c.Needs = nil, nil
	if c.Timeout.D() > MaxLookupTimeout || !c.timeoutSet {
		c.Timeout = Duration(min(MaxLookupTimeout, max(c.Timeout.D(), DefaultLookupTimeout)))
		if !found.timeoutSet {
			c.Timeout = Duration(DefaultLookupTimeout)
		}
	}
	out := *p
	out.Steps = []*Step{&c}
	out.Inputs = nil
	out.On = Triggers{}
	return &out, nil
}

// ParseLookupOutput reads what a lookup step wrote: a JSON list of { value,
// label, description, group }, or of plain strings. Anything else is refused,
// with the reason.
func ParseLookupOutput(text string) ([]Option, error) {
	if len(text) > MaxLookupOutput {
		return nil, fmt.Errorf("the lookup wrote more than %d KiB", MaxLookupOutput>>10)
	}
	text = strings.TrimSpace(text)
	var raw []json.RawMessage
	if err := json.Unmarshal([]byte(text), &raw); err != nil {
		return nil, fmt.Errorf("the output %s must be a JSON list of { \"value\": …, \"label\": … }", LookupOutput)
	}
	out := make([]Option, 0, len(raw))
	for i, r := range raw {
		var plain string
		if json.Unmarshal(r, &plain) == nil {
			out = append(out, Option{Value: plain})
			continue
		}
		var o Option
		dec := json.NewDecoder(strings.NewReader(string(r)))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&o); err != nil || o.Value == "" {
			return nil, fmt.Errorf("item %d of the list is not { \"value\": …, \"label\": … }", i+1)
		}
		out = append(out, o)
	}
	return out, nil
}

// checkLookups checks that lookup steps are what inputs use, and nothing else
// depends on them.
func (ps *parser) checkLookups(p *Pipeline) {
	lookups := map[string]bool{}
	for _, s := range p.Steps {
		if s.IsLookup() {
			lookups[s.ID] = true
		}
	}
	for _, s := range p.Steps {
		for _, n := range s.Needs {
			if lookups[n] {
				ps.problems = append(ps.problems, Problem{Line: s.NeedsLine, Path: "steps." + s.ID + ".needs", Message: n +
					" is a lookup step: it makes the options of a field and is never part of a Flight, so nothing can need it"})
			}
		}
	}
	for _, s := range p.Steps {
		if !s.IsLookup() {
			continue
		}
		for _, r := range s.Reads {
			if p.Input(r) == nil {
				ps.problems = append(ps.problems, Problem{Line: s.Line, Path: "steps." + s.ID + ".reads", Message: "reads names the input " + clipText(r, 40) + ", which the pipeline does not declare"})
			}
		}
	}
	for _, in := range p.Inputs {
		if of := in.OptionsFrom; of != nil && of.Source == SourceLookup {
			if step := of.With["step"].Text; of.With["step"].Expr != "" || !lookups[step] {
				ps.problems = append(ps.problems, Problem{Line: in.Line, Path: "inputs." + in.Name + ".options_from.with.step",
					Message: "name a lookup step of this pipeline (kind: lookup)"})
			}
		}
	}
}
