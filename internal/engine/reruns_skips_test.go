package engine

import (
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// twoStageRun is deploy-a, verify-a, rollback-a (skipped for skipKind),
// approve-b, deploy-b (failed): a Flight that failed at a later deploy.
func twoStageRun(skipKind string) *RunState {
	steps := []*pipeline.Step{
		{ID: "build"},
		{ID: "deploy-a", Kind: pipeline.KindDeploy, Needs: []string{"build"}, Environment: "a"},
		{ID: "verify-a", Kind: pipeline.KindVerify, Deployment: "deploy-a", Needs: []string{"deploy-a"}},
		{ID: "rollback-a", Kind: pipeline.KindRollback, Deployment: "deploy-a", Needs: []string{"verify-a"}},
		{ID: "approve-b", Kind: pipeline.KindApproval, Needs: []string{"verify-a"}},
		{ID: "deploy-b", Kind: pipeline.KindDeploy, Needs: []string{"approve-b"}, Environment: "b"},
	}
	st := &RunState{ID: "run_1", Number: 244, Pipeline: &pipeline.Pipeline{Steps: steps}, Status: RunFailed, Steps: map[string]*StepState{}}
	status := map[string]StepStatus{"build": StepSucceeded, "deploy-a": StepSucceeded, "verify-a": StepSucceeded,
		"rollback-a": StepSkippedS, "approve-b": StepSucceeded, "deploy-b": StepFailed}
	for i, d := range steps {
		st.Order = append(st.Order, d.ID)
		st.Steps[d.ID] = &StepState{ID: d.ID, Position: i, Status: status[d.ID], Outputs: map[string]string{}}
	}
	st.Steps["rollback-a"].SkipKind = skipKind
	st.Steps["deploy-a"].Dep = &DeployState{ID: "dep_1", Closed: true}
	return st
}

func TestRerunReusesASkipTheStepDecidedForItself(t *testing.T) {
	for _, kind := range []string{SkipNotNeeded, SkipPaths, "condition"} {
		t.Run(kind, func(t *testing.T) {
			plan, err := planRerun(twoStageRun(kind), []string{"deploy-b"}, false)
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(plan.Run, []string{"deploy-b"}) || !slices.Contains(plan.Reuse, "rollback-a") || len(plan.Reuse) != 5 {
				t.Fatalf("%+v", plan)
			}
		})
	}
}

func TestRerunRefusesASkipThatWasNotTheStepsOwnDecision(t *testing.T) {
	for _, kind := range []string{"upstream", SkipSuperseded, SkipRestricted} {
		t.Run(kind, func(t *testing.T) {
			_, err := planRerun(twoStageRun(kind), []string{"deploy-b"}, false)
			if err == nil || !strings.Contains(err.Error(), "rollback-a (skipped)") {
				t.Fatalf("%v", err)
			}
		})
	}
}

// Every skip kind the engine understands is decided on purpose.
func TestEverySkipKindHasARerunDecision(t *testing.T) {
	want := map[string]bool{"condition": true, SkipNotNeeded: true, SkipPaths: true, "upstream": false, SkipSuperseded: false, SkipRestricted: false}
	for _, k := range knownSkipKinds {
		w, ok := want[k]
		if !ok {
			t.Fatalf("skip kind %q has no re-run decision: add it here and to skipReusedOnRerun", k)
		}
		if skipReusedOnRerun(k) != w {
			t.Fatalf("skip kind %q", k)
		}
	}
}

// Whatever re-run a refused resume recommends, the planner accepts, so the
// two can never contradict each other.
func TestResumeRefusalRecommendsARerunThePlannerAccepts(t *testing.T) {
	for _, kind := range []string{SkipNotNeeded, SkipPaths, "condition"} {
		st := twoStageRun(kind)
		adv := st.resumeAdvice()
		if adv == nil || adv.Allowed || adv.RerunFrom == "" {
			t.Fatalf("%+v", adv)
		}
		if _, err := planRerun(st, []string{adv.RerunFrom}, false); err != nil {
			t.Fatalf("%s: resume says re-run from %s, which the planner refuses: %v", kind, adv.RerunFrom, err)
		}
		if msg := st.resumeRefusal(st.openedDeployment()); !strings.Contains(msg, "Re-run from "+adv.RerunFrom) {
			t.Fatal(msg)
		}
	}
	// Several failures in both orders, a canceled sibling, an open deployment: every piece of advice works.
	t.Run("several failures", TestEveryPieceOfAdviceNamesAnActionThatWorks)
}
