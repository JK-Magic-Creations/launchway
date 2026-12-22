package pipelines_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// A step whose checkout cannot read the repository says so on the Flight, where an operator looks.
func TestAStepThatCannotReadTheRepositorySaysSoOnTheFlight(t *testing.T) {
	for code, want := range map[string]string{
		pipelines.CodeAccessRefused: "the Git server refused the credential",
		pipelines.CodeUnreachable:   "the Git server could not be reached",
	} {
		t.Run(code, func(t *testing.T) {
			w := newFlightWorld(t)
			f := w.planFlight(t, "p", "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n")
			h := w.take(t)
			w.mustEnd(t, h, failResult(h, code))
			got := w.flightOf(t, f.ID)
			if len(got.Problems) != 1 || string(got.Problems[0].Code) != code || !strings.Contains(got.Problems[0].Message, want) {
				t.Errorf("the problems of the Flight: %+v", got.Problems)
			}
		})
	}
}

// A pipeline whose repository was renamed is read with no credential, and the Flight says the address is no longer the repository's.
func TestAFlightOfARenamedRepositorySaysItsAddressIsNoLongerIts(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked0(t, "p", repo)
	w.repos.names[repo] = "renamed"
	f := w.mustStart(t, w.a, "p", "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.heldPlanOf(t, item, fence)
	if _, err := w.report(t, item, pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeAccessRefused}); err != nil {
		t.Fatal(err)
	}
	got := w.flightOf(t, f.ID)
	if len(got.Problems) != 1 || !strings.Contains(got.Problems[0].Message, "not the repository's current address") {
		t.Errorf("the problems of the Flight: %+v", got.Problems)
	}
}

// A repository that cannot be looked up does not stop the report of a Station: the Flight says the plain reason.
func TestALookUpThatFailsDoesNotStopAStationsReport(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked0(t, "p", repo)
	f := w.mustStart(t, w.a, "p", "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.heldPlanOf(t, item, fence)
	w.repos.err = errors.New("the lookup is not answering")
	if _, err := w.report(t, item, pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeAccessRefused}); err != nil {
		t.Fatal(err)
	}
	if got := w.flightOf(t, f.ID); len(got.Problems) != 1 || !strings.Contains(got.Problems[0].Message, "refused the credential") {
		t.Errorf("the problems of the Flight: %+v", got.Problems)
	}
}

// A step whose log the server never took ends as it ran, and the Flight says why there is no log.
func TestAStepWhoseLogWasNotKeptSaysSoOnTheFlight(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "p", "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n")
	h := w.take(t)
	in := failResult(h, pipelines.CodeScriptExit)
	in.LogUnfinished = true
	w.mustEnd(t, h, in)
	got := w.flightOf(t, f.ID)
	if len(got.Problems) != 1 || got.Problems[0].Code != "log_not_kept" || !strings.Contains(got.Problems[0].Message, `"build"`) {
		t.Errorf("the problems of the Flight: %+v", got.Problems)
	}
}
