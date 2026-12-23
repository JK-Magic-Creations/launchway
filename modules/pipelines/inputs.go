package pipelines

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// The inputs of a Flight: the values its start gives are kept with it, and once its definition is read every declared input gets its
// value from them, from the variable it names or from its default. A step reads each as LAUNCHWAY_INPUT_<NAME>.

// CauseInputsRefused is the cause of a Flight that failed because an input has no value it may take; its problems say which and why.
const CauseInputsRefused = "inputs_refused"

// variableReader reads by name the variables a resource of the module has: its Project's over the Organization's.
type variableReader interface {
	VariablesFor(ctx context.Context, u *work.Unit, kind string, id uuid.UUID, names ...string) (map[string]module.Variable, error)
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
		case module.LooksLikeCredential(value), module.LooksLikeCredential(name):
			return refuse(ErrInvalid, "a value given looks like a credential, and inputs are shown with the Flight: keep it in a secret")
		}
	}
	return nil
}

// resolveInputs gives the declared inputs of a Flight their values, or says why some cannot have one.
func (f *Flights) resolveInputs(ctx context.Context, u *work.Unit, pipeline uuid.UUID, raw []byte, def *definition.Definition, defaultsOnly bool) ([]definition.InputValue, []definition.Problem, error) {
	if defaultsOnly {
		values, problems := defaults(def.Inputs)
		return values, problems, nil
	}
	given := map[string]string{}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &given); err != nil {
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
		found, err := f.variables.VariablesFor(ctx, u, resourcePipeline, pipeline, names...)
		if err != nil {
			return nil, nil, err
		}
		for name, v := range found {
			variables[name] = definition.VariableValue{Value: v.Value, Locked: v.Locked}
		}
	}
	values, refused := definition.ResolveInputs(def.Inputs, given, variables)
	return values, inputProblems(refused), nil
}

// keptInputs are the rows of the inputs of those of the Flights that have any.
func keptInputs(ctx context.Context, u *work.Unit, ids ...uuid.UUID) (map[uuid.UUID]pipelinesdb.InputsOfFlightsRow, error) {
	rows, err := pipelinesdb.New(u.Tx()).InputsOfFlights(ctx, pipelinesdb.InputsOfFlightsParams{OrgID: u.Organization(), Ids: ids})
	out := make(map[uuid.UUID]pipelinesdb.InputsOfFlightsRow, len(rows))
	for _, r := range rows {
		out[r.ID] = r
	}
	return out, err
}

// withInputs gives the Flights the values their inputs have; none before the definition was read.
func withInputs(ctx context.Context, u *work.Unit, flights ...*Flight) error {
	ids := make([]uuid.UUID, len(flights))
	for i, f := range flights {
		ids[i] = f.ID
	}
	kept, err := keptInputs(ctx, u, ids...)
	if err != nil {
		return err
	}
	for _, f := range flights {
		f.Inputs = inputValues(kept[f.ID].Resolved)
	}
	return nil
}

// inputValues reads the values as they are kept.
func inputValues(raw []byte) []definition.InputValue {
	var out []definition.InputValue
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &out); err != nil {
			return nil
		}
	}
	return out
}

// inputEnv adds the variables a step reads the inputs of its Flight from.
func inputEnv(ctx context.Context, u *work.Unit, flightID uuid.UUID, env map[string]string) error {
	kept, err := keptInputs(ctx, u, flightID)
	if err != nil {
		return err
	}
	for _, v := range inputValues(kept[flightID].Resolved) {
		env[definition.Input{Name: v.Name}.EnvName()] = v.Value
	}
	return nil
}

// giveInputs gives the declared inputs of a Flight whose definition has been read their values, once. It answers why when some
// cannot have one.
func (f *Flights) giveInputs(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, def *definition.Definition) ([]definition.Problem, error) {
	kept, err := keptInputs(ctx, u, fl.ID)
	if err != nil {
		return nil, err
	}
	row := kept[fl.ID]
	if row.Resolved != nil || len(def.Inputs) == 0 && row.Given == nil {
		return nil, nil
	}
	values, refused, err := f.resolveInputs(ctx, u, fl.PipelineID, row.Given, def, eventOf(fl) == eventForPull)
	if err != nil || len(refused) > 0 {
		return refused, err
	}
	raw, err := json.Marshal(values)
	if err != nil {
		return nil, err
	}
	return nil, pipelinesdb.New(u.Tx()).SetFlightInputs(ctx, pipelinesdb.SetFlightInputsParams{OrgID: u.Organization(), ID: fl.ID, Resolved: raw})
}

// eventForPull is the event of a run of a pull request.
const eventForPull = "pull_request"

// defaults are the values of the inputs of a run of a pull request: their defaults and nothing else. What is proposed there gets
// no variable and no value of a start.
func defaults(declared []definition.Input) ([]definition.InputValue, []definition.Problem) {
	alone := slices.Clone(declared)
	for i := range alone {
		alone[i].From = ""
	}
	values, refused := definition.ResolveInputs(alone, nil, nil)
	return values, inputProblems(refused)
}

// inputProblems are the refusals of the inputs as problems of a Flight.
func inputProblems(refused []string) []definition.Problem {
	var problems []definition.Problem
	for _, sentence := range refused {
		name, _, _ := strings.Cut(sentence, ": ")
		problems = append(problems, definition.Problem{Severity: definition.SeverityError, Code: definition.CodeValue, Path: "inputs." + name, Message: sentence})
	}
	return problems
}
