package engine

import (
	"regexp"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// adviceRun is a Flight that opened a deployment, then failed: build, then lint and deploy-b side by side. deploy-b failed and
// lint was canceled by fail-fast, or the other way round (lintFirst puts lint ahead of deploy-b in the Flight's order).
func adviceRun(lintFirst bool, extraFailure bool) *RunState {
	steps := []*pipeline.Step{
		{ID: "build"},
		{ID: "lint", Needs: []string{"build"}},
		{ID: "deploy-b", Kind: pipeline.KindDeploy, Needs: []string{"build"}, Environment: "b"},
	}
	if !lintFirst {
		steps[1], steps[2] = steps[2], steps[1]
	}
	st := &RunState{ID: "run_1", Number: 7, Pipeline: &pipeline.Pipeline{Steps: steps}, Status: RunFailed, Steps: map[string]*StepState{}}
	status := map[string]StepStatus{"build": StepSucceeded, "lint": StepCanceledS, "deploy-b": StepFailed}
	if extraFailure {
		status["lint"] = StepFailed
	}
	for i, d := range steps {
		st.Order = append(st.Order, d.ID)
		st.Steps[d.ID] = &StepState{ID: d.ID, Position: i, Status: status[d.ID], Outputs: map[string]string{}}
	}
	st.Steps["deploy-b"].Dep = &DeployState{ID: "dep_1", Closed: true}
	return st
}

// Whatever a refused resume, a policy refusal or a planner refusal recommends, it works: the re-run it names is one the planner
// accepts, and "resume the run" is only said where resume would be accepted.
func TestEveryPieceOfAdviceNamesAnActionThatWorks(t *testing.T) {
	for _, lintFirst := range []bool{true, false} {
		for _, both := range []bool{false, true} {
			st := adviceRun(lintFirst, both)
			adv := st.resumeAdvice()
			if adv == nil || adv.Allowed {
				t.Fatalf("lintFirst=%v both=%v: a run that opened a deployment can be resumed: %+v", lintFirst, both, adv)
			}
			switch {
			case adv.RerunFailed:
				if _, err := planRerun(st, nil, true); err != nil {
					t.Errorf("lintFirst=%v both=%v: advice is the failed-only re-run, which the planner refuses: %v", lintFirst, both, err)
				}
			case adv.RerunFrom != "":
				if _, err := planRerun(st, []string{adv.RerunFrom}, false); err != nil {
					t.Errorf("lintFirst=%v both=%v: resume says re-run from %s, which the planner refuses: %v", lintFirst, both, adv.RerunFrom, err)
				}
			default:
				t.Errorf("lintFirst=%v both=%v: no advice: %+v", lintFirst, both, adv)
			}
			if msg := st.resumeRefusal(st.openedDeployment()); strings.Contains(msg, "Re-run from") != (adv.RerunFrom != "") {
				t.Errorf("lintFirst=%v both=%v: the refusal says %q but the advice is %+v", lintFirst, both, msg, adv)
			}
			// What the planner says when it refuses must not send a person back to resume, and what it recommends instead works.
			for _, from := range [][]string{{"lint"}, {"deploy-b"}, {"build"}} {
				_, err := planRerun(st, from, false)
				if err == nil {
					continue
				}
				if strings.Contains(err.Error(), "resume the run") {
					t.Errorf("lintFirst=%v both=%v from %v: the planner recommends resuming a run that opened a deployment: %v", lintFirst, both, from, err)
				}
				for _, m := range regexp.MustCompile(`[Rr]e-run from ([a-z][a-z-]*)[ (.]`).FindAllStringSubmatch(err.Error(), -1) {
					if m[1] == "an" || m[1] == "a" || m[1] == "another" {
						continue // "from an earlier step", "from a step it needs": no step named
					}
					if _, e2 := planRerun(st, []string{m[1]}, false); e2 != nil {
						t.Errorf("lintFirst=%v both=%v from %v: the planner says to re-run from %s, which it refuses (%v): %v", lintFirst, both, from, m[1], e2, err)
					}
				}
				if strings.Contains(err.Error(), "re-run the failed steps together") {
					if _, e2 := planRerun(st, nil, true); e2 != nil {
						t.Errorf("lintFirst=%v both=%v from %v: the planner says to re-run the failed steps, which it refuses: %v", lintFirst, both, from, e2)
					}
				}
			}
			// And the messages written while a step is being refused.
			if got := st.afterRefusal("deploy-b"); strings.Contains(got, "resume the run") {
				t.Errorf("lintFirst=%v both=%v: %q recommends resuming a run that opened a deployment", lintFirst, both, got)
			}
		}
	}
}

// A run with no deployment opened is resumed, as before.
func TestAdviceSaysResumeWhereResumeWorks(t *testing.T) {
	st := adviceRun(true, false)
	st.Steps["deploy-b"].Dep = nil
	if got := st.afterRefusal("deploy-b"); got != "resume the run" {
		t.Errorf("%q", got)
	}
	if adv := st.resumeAdvice(); adv == nil || !adv.Allowed {
		t.Errorf("%+v", adv)
	}
}
