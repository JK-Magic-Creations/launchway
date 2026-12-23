package pipelines

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// The inputs of a Flight: the values its start gives are kept with it, and once its definition is read every declared input gets its
// value from them, from the variable it names or from its default. A step reads each as LAUNCHWAY_INPUT_<NAME>.

// CauseInputsRefused is the cause of a Flight that failed because an input has no value it may take; its problems say which and why.
const CauseInputsRefused = "inputs_refused"

// variableReader reads the variables of the unit's Organization by name.
type variableReader interface {
	OrganizationVariables(ctx context.Context, u *work.Unit, names ...string) (map[string]module.Variable, error)
}

// WithVariables makes the Flights read the variables that inputs name. Without it no input finds one.
func (f *Flights) WithVariables(v variableReader) *Flights {
	f.variables = v
	return f
}

// checkGiven refuses what no start may give, before anything is kept: how many, how long, and what looks like a credential.
func checkGiven(given map[string]string) error {
	if len(given) > definition.MaxInputs {
		return refuse(ErrInvalid, fmt.Sprintf("a start gives at most %d inputs", definition.MaxInputs))
	}
	for name, value := range given {
		switch {
		case name == "" || len(name) > 64:
			return refuse(ErrInvalid, "the name of an input holds 1 to 64 characters")
		case len(value) > definition.MaxInputBytes || strings.ContainsRune(value, 0):
			return refuse(ErrInvalid, fmt.Sprintf("the value of an input holds at most %d bytes and no NUL byte", definition.MaxInputBytes))
		case module.LooksLikeCredential(value):
			return refuse(ErrInvalid, "a value given looks like a credential, and inputs are shown with the Flight: keep it in a secret")
		}
	}
	return nil
}

// resolveInputs gives the declared inputs of a Flight their values, or says why some cannot have one.
func (f *Flights) resolveInputs(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, def *definition.Definition) ([]definition.InputValue, []definition.Problem, error) {
	given := map[string]string{}
	if len(fl.InputsGiven) > 0 {
		if err := json.Unmarshal(fl.InputsGiven, &given); err != nil {
			return nil, nil, fmt.Errorf("reading the inputs a Flight was started with: %w", err)
		}
	}
	var names []string
	for _, in := range def.Inputs {
		if in.From != "" && !slices.Contains(names, in.From) {
			names = append(names, in.From)
		}
	}
	variables := map[string]definition.VariableValue{}
	if len(names) > 0 && f.variables != nil {
		found, err := f.variables.OrganizationVariables(ctx, u, names...)
		if err != nil {
			return nil, nil, err
		}
		for name, v := range found {
			variables[name] = definition.VariableValue{Value: v.Value, Locked: v.Locked}
		}
	}
	values, refused := definition.ResolveInputs(def.Inputs, given, variables)
	var problems []definition.Problem
	for _, sentence := range refused {
		name, _, _ := strings.Cut(sentence, ": ")
		problems = append(problems, definition.Problem{Severity: definition.SeverityError, Code: definition.CodeValue, Path: "inputs." + name, Message: sentence})
	}
	return values, problems, nil
}

// flightInputs are the values kept with a Flight; none before its definition was read.
func flightInputs(fl pipelinesdb.PipelinesFlight) []definition.InputValue {
	var out []definition.InputValue
	if len(fl.Inputs) > 0 {
		if err := json.Unmarshal(fl.Inputs, &out); err != nil {
			return nil
		}
	}
	return out
}

// inputEnv are the variables a step reads the inputs of its Flight from.
func inputEnv(fl pipelinesdb.PipelinesFlight) map[string]string {
	out := map[string]string{}
	for _, v := range flightInputs(fl) {
		out[definition.Input{Name: v.Name}.EnvName()] = v.Value
	}
	return out
}
