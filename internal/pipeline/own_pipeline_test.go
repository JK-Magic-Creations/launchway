package pipeline

import (
	"os"
	"slices"
	"testing"
)

// The project's own pipeline (.launchway/pipeline.yaml) must stop the deploy when a check is red, and must still ask
// a person before each environment. These tests read the real file, so a check added without being wired into the
// image, or a deploy that stops waiting for its approval, fails here and not in production.

func loadOwnPipeline(t *testing.T) (*Pipeline, map[string]*Step) {
	t.Helper()
	data, err := os.ReadFile("../../.launchway/pipeline.yaml")
	if err != nil {
		t.Fatal(err)
	}
	p, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]*Step{}
	for _, s := range p.Steps {
		byID[s.ID] = s
	}
	return p, byID
}

// ancestors returns every step id a step waits for, directly or through others.
func ancestors(byID map[string]*Step, id string) map[string]bool {
	seen := map[string]bool{}
	var walk func(string)
	walk = func(id string) {
		s := byID[id]
		if s == nil {
			return
		}
		for _, n := range s.Needs {
			if !seen[n] {
				seen[n] = true
				walk(n)
			}
		}
	}
	walk(id)
	return seen
}

// Every step that runs a script and is not allowed to fail is waited for by the image. Steps that come after the
// image (the deploy steps and what watches them) are not checks.
func TestOwnPipelineEveryRequiredStepGatesTheImage(t *testing.T) {
	_, byID := loadOwnPipeline(t)
	if byID["image"] == nil {
		t.Fatal("no image step")
	}
	gates := ancestors(byID, "image")
	checks := 0
	for id, s := range byID {
		if s.Kind != "" || s.OnFailure == "continue" || id == "image" {
			continue
		}
		if ancestors(byID, id)["image"] {
			continue // after the image
		}
		checks++
		if !gates[id] {
			t.Errorf("step %q runs a script and may not fail, but the image does not wait for it: a red %s would not stop the deploy", id, id)
		}
	}
	if checks < 10 {
		t.Errorf("only %d required checks found; the pipeline lost its checks", checks)
	}
	// The Go tests are one step repeated over shards (for_each), so a step that needs it needs every shard.
	if tests := byID["test"]; tests == nil || tests.ForEach == nil {
		t.Error("the test step is no longer a loop over shards")
	}
	if !ancestors(byID, "build-ui")["test"] {
		t.Error("build-ui no longer waits for the tests")
	}
}

// A step allowed to fail is a decision: it has a name that says so, and the list stays short and visible.
func TestOwnPipelineAllowedFailuresAreListed(t *testing.T) {
	p, _ := loadOwnPipeline(t)
	var got []string
	for _, s := range p.Steps {
		if s.OnFailure == "continue" {
			got = append(got, s.ID)
		}
	}
	slices.Sort(got)
	// A loop's continue_for lets named members fail without failing the run: a shard allowed to fail unseen.
	for _, s := range p.Steps {
		if s.ForEach != nil && len(s.ForEach.ContinueFor) > 0 {
			t.Errorf("step %q has a continue_for: members of its loop may fail unseen", s.ID)
		}
	}
	// check-lint: make lint fails on main until its baseline is brought down (see the comment above the step).
	// Remove it from this list when the step becomes required; adding another needs a reason in the pipeline file.
	want := []string{"check-lint"}
	if !slices.Equal(got, want) {
		t.Errorf("steps allowed to fail: %v, want %v", got, want)
	}
}

// The approvals still gate the deploys, and the dev deploy still follows the sandbox's verification.
func TestOwnPipelineApprovalsStillGateTheDeploys(t *testing.T) {
	_, byID := loadOwnPipeline(t)
	for _, c := range []struct{ step, after string }{
		{"approve-sandbox", "image"},
		{"deploy-sandbox", "approve-sandbox"},
		{"deploy-sandbox", "image"},
		{"verify-sandbox", "deploy-sandbox"},
		{"approve-dev", "verify-sandbox"},
		{"deploy-dev", "approve-dev"},
		{"deploy-dev", "image"},
		{"verify-dev", "deploy-dev"},
	} {
		if byID[c.step] == nil {
			t.Fatalf("no step %q", c.step)
		}
		if !ancestors(byID, c.step)[c.after] {
			t.Errorf("%s no longer waits for %s", c.step, c.after)
		}
	}
	for _, id := range []string{"approve-sandbox", "approve-dev"} {
		if s := byID[id]; s.Kind != KindApproval {
			t.Errorf("%s is %q, not an approval", id, s.Kind)
		}
	}
	// The image and everything after it is for main only.
	for _, id := range []string{"image-context", "image", "approve-sandbox", "deploy-sandbox", "approve-dev", "deploy-dev"} {
		s := byID[id]
		if s.When == nil || !slices.Equal(s.When.Branch, []string{"main"}) {
			t.Errorf("%s must run on the branch main and no other", id)
		}
	}
}
