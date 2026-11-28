package pipeline

// The state of a run form for the answers so far: which fields are shown, what
// each holds, what is wrong with it, the options of the fields that look them
// up, and what will run. A form asks again after every change; the server is
// the one place that works any of this out, so the web form, the command line,
// the API and MCP cannot disagree.

import (
	"context"
	"fmt"
	"slices"
	"strings"
)

// FieldState is one field of a form.
type FieldState struct {
	Name     string `json:"name"`
	Visible  bool   `json:"visible"`
	Required bool   `json:"required"`
	// Value is the answer the field holds: what was given if it fits, else the
	// default. Given says which.
	Value string `json:"value"`
	Given bool   `json:"given"`
	// Error is what is wrong with a value that was given.
	Error string `json:"error,omitempty"`
	// Cleared says that a given value was dropped, and why.
	Cleared string `json:"cleared,omitempty"`
	// Options is the first page of the options of a field that looks them up.
	Options *OptionList `json:"options,omitempty"`
}

// PlanStep says what a step will do for the answers.
type PlanStep struct {
	ID   string `json:"id"`
	Kind string `json:"kind,omitempty"`
	// Will is run, skip or wait (an approval or an input step asks a person).
	Will string `json:"will"`
	Why  string `json:"why,omitempty"`
}

// FormState is what a form shows.
type FormState struct {
	Fields []FieldState `json:"fields"`
	// Missing lists the shown, required inputs that have no value yet.
	Missing []string `json:"missing"`
	// Valid is true when every shown input has a value that fits.
	Valid bool       `json:"valid"`
	Plan  []PlanStep `json:"plan"`
}

// FormRequest is a call: the answers so far, and, to fetch more of one field's
// options, which field and how.
type FormRequest struct {
	Given map[string]string
	Event string
	Field string
	Request
}

// Form works out the state of the form of a pipeline.
func (r *Resolver) Form(ctx context.Context, p *Pipeline, who Asker, rq FormRequest) *FormState {
	event := rq.Event
	if event == "" {
		event = EventManual
	}
	shown, failed := Visibility(ctx, p, rq.Given, &who, event)
	typed := typedAnswers(p, rq.Given)
	out := &FormState{Fields: []FieldState{}, Missing: []string{}, Plan: []PlanStep{}}
	values := map[string]string{}
	for _, in := range p.Inputs {
		f := FieldState{Name: in.Name, Visible: shown[in.Name]}
		raw, given := rq.Given[in.Name]
		switch {
		case failed[in.Name] != "":
			f.Visible = true
			f.Error = "the condition that shows this input could not be worked out: " + failed[in.Name]
		case !f.Visible:
			if in.Default != nil {
				f.Value = *in.Default
			} else {
				f.Value = in.zero()
			}
			out.Fields = append(out.Fields, f)
			values[in.Name] = f.Value
			continue
		}
		if given {
			f.Given = true
			if c, msg := in.Canon(raw); msg != "" {
				f.Error = msg
				f.Value = raw
			} else {
				f.Value = c
			}
		} else if v, ok, _ := in.DefaultFor(ctx, typed, &who, event); ok {
			f.Value = v
		} else {
			f.Value = in.zero()
		}
		f.Required = in.Required
		if in.Required && !given && f.Value == in.zero() {
			out.Missing = append(out.Missing, in.Name)
		}
		if in.Required && given && f.Error == "" && f.Value == in.zero() {
			f.Error = "a value is required"
		}
		if in.Dynamic() && (rq.Field == "" || rq.Field == in.Name) {
			r.fillOptions(ctx, in, &f, rq, typed, who)
		}
		out.Fields = append(out.Fields, f)
		if f.Error == "" {
			values[in.Name] = f.Value
		}
	}
	out.Valid = len(out.Missing) == 0
	for _, f := range out.Fields {
		if f.Error != "" {
			out.Valid = false
		}
	}
	out.Plan = plan(p, values)
	return out
}

// fillOptions looks the options of a field up, and drops a value that is not
// among them.
func (r *Resolver) fillOptions(ctx context.Context, in *Input, f *FieldState, rq FormRequest, typed map[string]any, who Asker) {
	list := r.Options(ctx, in, rq.Given, typed, who, rq.Request)
	f.Options = &list
	if list.Status == OptionsWaiting {
		if f.Given && f.Error == "" {
			f.Cleared = fmt.Sprintf("%s was cleared because %s changed", labelOf(in), strings.Join(list.WaitingFor, " and "))
			f.Value, f.Given = in.zero(), false
		}
		return
	}
	if list.Status != OptionsReady || !f.Given || f.Error != "" || in.AllowCustom || f.Value == in.zero() {
		return
	}
	all, st := r.full(ctx, in, rq.Given, typed, who)
	if st.Status != OptionsReady {
		return
	}
	keep, drop := splitMembers(in, f.Value, all)
	if len(drop) == 0 {
		return
	}
	f.Cleared = fmt.Sprintf("%s was cleared because %s is not available", labelOf(in), strings.Join(quoteAll(drop), ", "))
	f.Value, f.Given = keep, false
	if keep != in.zero() {
		f.Given = true
	}
}

// splitMembers separates the values of a choice that are among the options from those that
// are not; the first result is the value without the others.
func splitMembers(in *Input, value string, options []Option) (string, []string) {
	if !in.isMulti() {
		if Contains(options, value) {
			return value, nil
		}
		return in.zero(), []string{value}
	}
	var keep, drop []string
	for _, it := range ListItems(value) {
		if Contains(options, it) {
			keep = append(keep, it)
		} else {
			drop = append(drop, it)
		}
	}
	if keep == nil {
		keep = []string{}
	}
	return listJSON(keep), drop
}

func labelOf(in *Input) string {
	if in.Label != "" {
		return in.Label
	}
	return in.Name
}

// CheckChoices checks, for the values a run is started with, that each value of
// a choice whose options are looked up is among the options now. A value that
// is not, or a list that cannot be loaded to check it, is a problem for the
// input, unless it allows typed values. Inputs that are hidden are not checked.
func (r *Resolver) CheckChoices(ctx context.Context, p *Pipeline, values map[string]string, who Asker) InputErrors {
	errs := InputErrors{}
	shown, _ := Visibility(ctx, p, values, &who, EventManual)
	typed := typedAnswers(p, values)
	for _, in := range p.Inputs {
		v, ok := values[in.Name]
		if !ok || !in.Dynamic() || in.AllowCustom || !shown[in.Name] || v == in.zero() {
			continue
		}
		all, st := r.full(ctx, in, values, typed, who)
		switch st.Status {
		case OptionsReady:
			if _, drop := splitMembers(in, v, all); len(drop) > 0 {
				errs[in.Name] = fmt.Sprintf("%s is not one of the options now; choose another", strings.Join(quoteAll(drop), ", "))
			}
		case OptionsWaiting:
			errs[in.Name] = st.Message
		default:
			errs[in.Name] = "the options could not be loaded to check the value: " + st.Message
		}
	}
	if len(errs) == 0 {
		return nil
	}
	return errs
}

// plan says what each step will do for the answers: the steps that an input
// test skips, the ones that ask a person, and the rest.
func plan(p *Pipeline, values map[string]string) []PlanStep {
	out := make([]PlanStep, 0, len(p.Steps))
	for _, s := range p.Steps {
		st := PlanStep{ID: s.ID, Kind: s.Kind, Will: "run"}
		switch {
		case s.IsApproval():
			st.Will, st.Why = "wait", "asks for approval"
		case s.IsInput():
			st.Will, st.Why = "wait", "asks for answers"
		}
		if c := s.When; c != nil && c.Input != "" && len(c.Equals) > 0 {
			if v, ok := values[c.Input]; ok && !slices.Contains(c.Equals, v) {
				st.Will = "skip"
				st.Why = fmt.Sprintf("%s is %s, and this step needs it to be %s", c.Input, quoteOne(v), strings.Join(quoteAll(c.Equals), " or "))
			}
		}
		out = append(out, st)
	}
	return out
}

func quoteOne(v string) string {
	if v == "" {
		return "empty"
	}
	return fmt.Sprintf("%q", clipText(v, 40))
}

// LenientValues are the answers a lookup step is given: each input's answer if
// it fits, else its default, else nothing: a form asks before everything is
// answered, so a missing or wrong answer is left out, never an error.
func LenientValues(p *Pipeline, given map[string]string) map[string]string {
	out := map[string]string{}
	for _, in := range p.Inputs {
		if raw, ok := given[in.Name]; ok {
			if c, msg := in.canonLoose(raw); msg == "" {
				out[in.Name] = c
			}
		}
	}
	return out
}

// LookupAnswers are the answers a lookup step is given: those of the inputs it
// reads (reads:), and no others.
func LookupAnswers(p *Pipeline, step *Step, given map[string]string) map[string]string {
	all := LenientValues(p, given)
	out := map[string]string{}
	for _, r := range step.Reads {
		if v, ok := all[r]; ok {
			out[r] = v
		}
	}
	return out
}

// OptionalInputs are the inputs of p with nothing required and no condition, so
// that a Sortie that only looks something up can start with the answers so far.
func OptionalInputs(p *Pipeline) []*Input {
	out := make([]*Input, len(p.Inputs))
	for i, in := range p.Inputs {
		c := *in
		c.Required, c.When, c.From = false, "", "" // a lookup is given answers, never the variables a Flight sets
		c.OptionsFrom, c.DefaultExpr = nil, ""
		if c.Type == InputChoice {
			c.Type, c.Options, c.Multiple = InputString, nil, false
			c.Pattern, c.pattern = "", nil
		}
		out[i] = &c
	}
	return out
}

// ValuesSchema is a JSON Schema (draft 2020-12) of the values of a form: what an
// agent or a client may send for the inputs. The checks that need a lookup (a
// value is one of the options now) or the other answers (a condition) are not
// in it; the server's validate answers those.
func ValuesSchema(inputs []*Input) map[string]any {
	props := map[string]any{}
	var required []string
	for _, in := range inputs {
		p := map[string]any{}
		if d := in.Description; d != "" {
			p["description"] = d
		}
		if in.Label != "" {
			p["title"] = in.Label
		}
		item := map[string]any{"type": "string"}
		switch in.Type {
		case InputBoolean:
			p["type"] = "boolean"
		case InputNumber:
			p["type"] = "number"
			if in.Min != nil {
				p["minimum"] = *in.Min
			}
			if in.Max != nil {
				p["maximum"] = *in.Max
			}
		case InputDate:
			p["type"], p["format"] = "string", "date"
		case InputDateTime:
			p["type"], p["format"] = "string", "date-time"
		case InputList, InputChoice:
			if in.Type == InputChoice && !in.Multiple {
				p["type"] = "string"
				if len(in.Options) > 0 {
					p["enum"] = in.Options
				}
				break
			}
			if len(in.Options) > 0 {
				item["enum"] = in.Options
			}
			p["type"], p["items"] = "array", item
			if in.MinItems != nil {
				p["minItems"] = *in.MinItems
			}
			if in.MaxItems != nil {
				p["maxItems"] = *in.MaxItems
			}
		default:
			p["type"] = "string"
			if in.Pattern != "" {
				p["pattern"] = in.Pattern
			}
			if in.MinLength != nil {
				p["minLength"] = *in.MinLength
			}
			if in.MaxLength != nil {
				p["maxLength"] = *in.MaxLength
			}
		}
		if in.Default != nil {
			p["default"] = *in.Default
		}
		if in.Required && in.Default == nil && in.When == "" {
			required = append(required, in.Name)
		}
		props[in.Name] = p
	}
	out := map[string]any{"$schema": "https://json-schema.org/draft/2020-12/schema", "type": "object", "properties": props, "additionalProperties": false}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}
