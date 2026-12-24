package pipelines_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

const asksInputs = "defaults: {image: 'registry.example/tool:1'}\ninputs:\n  region: {from: region, default: eu}\n  target: {required: true, options: [dev, prod]}\nsteps:\n  build: {run: make}\n"

type someVariables map[string]module.Variable

func (v someVariables) VariablesFor(context.Context, *work.Unit, string, uuid.UUID, ...string) (map[string]module.Variable, error) {
	return v, nil
}

// startWith starts a Flight with inputs and has the Station report the definition.
func (w *flightWorld) startWith(t *testing.T, given map[string]string) pipelines.Flight {
	t.Helper()
	var f pipelines.Flight
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		f, err = w.flights.StartWith(ctx, u, "payments", "", given)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	item, fence := w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, item, readResult(fence, asksInputs)); err != nil {
		t.Fatal(err)
	}
	return w.flightOf(t, f.ID)
}

// A step reads the value each input has: what the start gave, else the variable, and a repeat runs with the same values.
func TestAStepReadsTheInputsOfItsFlight(t *testing.T) {
	w := newFlightWorld(t)
	w.planFlight(t, "payments", "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  first: {run: make}\n")
	first := w.take(t)
	w.mustEnd(t, first, okResult(first))
	w.flights.WithVariables(someVariables{"region": {Value: "us"}})
	f := w.startWith(t, map[string]string{"target": "prod"})
	h := w.take(t)
	if h.work.Env["LAUNCHWAY_INPUT_REGION"] != "us" || h.work.Env["LAUNCHWAY_INPUT_TARGET"] != "prod" || len(f.Inputs) != 2 {
		t.Fatalf("%v %+v", h.work.Env, f.Inputs)
	}
	w.mustEnd(t, h, okResult(h))
	w.flights.WithVariables(someVariables{"region": {Value: "ap"}})
	w.mustRerun(t, f.ID, pipelines.RerunSelection{})
	if h = w.take(t); h.work.Env["LAUNCHWAY_INPUT_REGION"] != "us" {
		t.Errorf("a repeat reads %v", h.work.Env)
	}
}

// A Flight whose inputs have no value they may take fails and says why; a credential is refused before anything is kept.
func TestAFlightWithInputsThatDoNotFitFails(t *testing.T) {
	w := newFlightWorld(t)
	w.planFlight(t, "payments", "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  first: {run: make}\n")
	first := w.take(t)
	w.mustEnd(t, first, okResult(first))
	f := w.startWith(t, nil)
	if f.Status != flight.Failed || f.Cause != pipelines.CauseInputsRefused || len(f.Problems) != 1 || f.Problems[0].Path != "inputs.target" {
		t.Fatalf("%+v", f)
	}
	err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.StartWith(ctx, u, "payments", "", map[string]string{"target": "AKIA" + "ABCDEFGHIJKLMNOP"})
		return err
	})
	if !errors.Is(err, pipelines.ErrInvalid) {
		t.Fatalf("a credential as an input: %v", err)
	}
}

// A run of a pull request reads no variable: its inputs have their defaults, and so have those of its repeat.
func TestARunOfAPullRequestAndItsRepeatReadTheDefault(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	w.flights.WithVariables(someVariables{"region": {Value: "us"}})
	f := w.pullPlanned(t, pullOf(t, repo, 1, nil), "on: {pull_request: {}}\ndefaults: {image: 'registry.example/tool:1'}\ninputs:\n  region: {from: region, default: eu}\nsteps:\n  build: {run: make}\n")
	for range 2 {
		h := w.take(t)
		if got := h.work.Env["LAUNCHWAY_INPUT_REGION"]; got != "eu" || h.work.Event != pipelines.EventPullRequest {
			t.Errorf("a step of a run of a %s reads %q, want the default", h.work.Event, got)
		}
		w.mustEnd(t, h, okResult(h))
		if f.RerunOf == nil {
			f = w.mustRerun(t, f.ID, pipelines.RerunSelection{})
			if len(f.Inputs) != 1 {
				t.Errorf("the repeat shows the inputs %+v", f.Inputs)
			}
		}
	}
}
