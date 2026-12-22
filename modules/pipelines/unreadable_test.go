package pipelines_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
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

// What a later step could not do is added to what an earlier one could not: a lost log does not hide a refused credential.
func TestTheProblemsOfLaterStepsAreAddedToTheFlightOnce(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "p", "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  a: {run: make}\n  b: {run: make}\n  c: {run: make}\n")
	lost := 0
	for i := range 3 {
		h := w.take(t)
		code := pipelines.CodeAccessRefused
		if i == 0 {
			code = pipelines.CodeScriptExit
		}
		in := failResult(h, code)
		if i != 1 {
			in.LogUnfinished, lost = true, lost+1
		}
		w.mustEnd(t, h, in)
	}
	got := w.flightOf(t, f.ID)
	codes := map[string]int{}
	for _, p := range got.Problems {
		codes[string(p.Code)]++
	}
	if len(got.Problems) != 1+lost || codes[pipelines.CodeAccessRefused] != 1 || codes["log_not_kept"] != lost {
		t.Errorf("the problems of the Flight: %+v", got.Problems)
	}
}

// A Flight holds at most one hundred problems, the first ones: more are left out, and the report that brings them is not refused.
func TestAFlightHoldsNoMoreThanOneHundredProblems(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "p", "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  a: {run: make}\n  b: {run: make}\n")
	h := w.take(t)
	// in the unit of a step's report, which records what it changes: the Flight goes on, for its other step
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		if _, err := w.flights.FinishStep(ctx, u, h.item, failResult(h, pipelines.CodeScriptExit)); err != nil {
			return err
		}
		for _, r := range [][2]int{{0, 60}, {30, 150}} {
			var said []string
			for i := r[0]; i < r[1]; i++ {
				said = append(said, fmt.Sprintf(`{"severity":"warning","code":"log_not_kept","message":"problem %03d"}`, i))
			}
			noted, err := pipelinesdb.New(u.Tx()).NoteFlightProblems(ctx, pipelinesdb.NoteFlightProblemsParams{OrgID: u.Organization(), ID: f.ID, Problems: []byte("[" + strings.Join(said, ",") + "]")})
			if err != nil || noted != 1 {
				return fmt.Errorf("noted %d: %w", noted, err)
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	got := w.flightOf(t, f.ID)
	if len(got.Problems) != 100 || got.Problems[0].Message != "problem 000" || got.Problems[99].Message != "problem 099" {
		t.Errorf("%d problems: %+v", len(got.Problems), got.Problems)
	}
}
