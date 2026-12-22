package pipelines_test

import (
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
	if len(got.Problems) != 1 || !strings.Contains(got.Problems[0].Message, "renamed or moved") {
		t.Errorf("the problems of the Flight: %+v", got.Problems)
	}
}
