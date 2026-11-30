package engine

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/standards"
)

// finishScan ends the scan step of a pipeline the way its test wants: with a clean empty report, or as a tool that
// could not run (exit 127).
func gateWithScan(t *testing.T, scanRuns bool) (*Engine, string, StepView) {
	t.Helper()
	policyText := strings.Replace(gatePolicy, "      tests: { min: 2 }\n", "      findings: { max_severity: high }\n", 1)
	pipe := strings.Replace(gatePipeline, "steps:\n", "steps:\n  scan: {image: x, run: scanner, on_failure: continue, reports: { findings: [out.sarif] }}\n", 1)
	pipe = strings.Replace(pipe, "needs: [build, approve]", "needs: [build, approve, scan]", 1)
	e, _, _ := newPolicyEngine(t, prodEnv, policyText)
	r, err := e.CreateRun(e.LiveScope(), NewRun{Project: "shop", Pipeline: parse(t, pipe), Source: gitSource,
		Trigger: Trigger{Event: "manual", Ref: "refs/heads/main", Branch: "main", SHA: strings.Repeat("a", 40), Actor: "dana"}})
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		j := take(t, e)
		switch {
		case j.StepID == "scan" && !scanRuns:
			code := 127
			if err := e.Finish(e.LiveScope(), j.LeaseID, Result{Outcome: "failed", ExitCode: &code, Error: "exit code 127", Excerpt: "scanner: not found"}); err != nil {
				t.Fatal(err)
			}
		case j.StepID == "scan":
			zero := 0
			res := Result{Outcome: "succeeded", ExitCode: &zero, Findings: &CollectedReports{Files: []ReportFile{{Path: "out.sarif", Data: []byte(`{"version":"2.1.0","runs":[{"tool":{"driver":{"name":"scanner"}},"results":[]}]}`)}}}}
			if err := e.Finish(e.LiveScope(), j.LeaseID, res); err != nil {
				t.Fatal(err)
			}
		default:
			ok(t, e, j, map[string]string{"tag": "1.0"})
		}
	}
	if err := e.Decide(e.LiveScope(), r.ID, "approve", true, "sam", ""); err != nil {
		t.Fatal(err)
	}
	return e, r.ID, stepViewOf(t, e, r.ID, "deploy-prod")
}

// A scan that could not run is not zero findings: a policy that asks for no finding worse than high does not pass
// on it, and says which scan could not run.
func TestPolicyDoesNotPassOnAScanThatCouldNotRun(t *testing.T) {
	_, _, s := gateWithScan(t, false)
	if s.Status != StepFailed || !strings.Contains(s.Error, "scan") || !strings.Contains(s.Error, "could not run") {
		t.Fatalf("a deployment went on after a scan that did no work: %s %q", s.Status, s.Error)
	}
}

// And a scan that ran and found nothing still passes it.
func TestPolicyStillPassesOnAScanThatRan(t *testing.T) {
	_, _, s := gateWithScan(t, true)
	if s.Status == StepFailed {
		t.Fatalf("a clean scan failed the policy: %q", s.Error)
	}
}

// The change's risk knows which scans could not run, and the default rules weigh it.
func TestScansThatCouldNotRunRaiseTheRiskOfAChange(t *testing.T) {
	for _, runs := range []bool{false, true} {
		e, _ := newDeployEngine(t, requiredEnv)
		knownRange(t, e)
		addPeople(t, e, "ann", "bob")
		pipe := strings.Replace(shopPipeline, "steps:\n", "steps:\n  scan: {image: x, run: scanner, on_failure: continue, reports: { findings: [out.sarif] }}\n", 1)
		pipe = strings.Replace(pipe, "needs: build", "needs: [build, scan]", 1)
		r, err := e.CreateRun(e.LiveScope(), NewRun{Project: "shop", Pipeline: parse(t, pipe), Source: gitSource,
			Trigger: Trigger{Event: "push", Ref: "refs/heads/main", Branch: "main", SHA: strings.Repeat("a", 40), Actor: "ann", Author: "ann", Message: "m"}})
		if err != nil {
			t.Fatal(err)
		}
		for range 2 {
			j := take(t, e)
			switch {
			case j.StepID == "scan" && !runs:
				code := 127
				if err := e.Finish(e.LiveScope(), j.LeaseID, Result{Outcome: "failed", ExitCode: &code, Error: "exit code 127"}); err != nil {
					t.Fatal(err)
				}
			case j.StepID == "build":
				ok(t, e, j, map[string]string{"tag": "1.0.0"})
			default:
				ok(t, e, j, nil)
			}
		}
		c := theChange(t, e, r.ID)
		fired := false
		for _, rr := range c.RiskReasons {
			fired = fired || rr.Rule == "Security scans could not run"
		}
		if fired == runs {
			t.Errorf("scan ran %v: the rule fired %v: %+v", runs, fired, c.RiskReasons)
		}
		if !runs && (len(c.Evidence.Facts.ScansCouldNotRun) != 1 || c.Evidence.Facts.ScansCouldNotRun[0] != "scan") {
			t.Errorf("the change does not name the scan that could not run: %+v", c.Evidence.Facts)
		}
	}
}

// The three views of a step agree on whether it could not run, whatever its kind: a deploy step whose command is
// not found did no work, as much as any other.
func TestAStepOfAnyKindCouldNotRunByTheSameRule(t *testing.T) {
	code := 127
	s := &StepState{ID: "deploy-prod", Status: StepFailed, ExitCode: &code}
	for _, def := range []*pipeline.Step{nil, {ID: "deploy-prod", Kind: "deploy"}, {ID: "deploy-prod", Run: "x"}} {
		if !couldNotRunStep(s, def) {
			t.Errorf("%+v: not could-not-run, while the views of the step say it is", def)
		}
	}
	if !couldNotRunExit("deploy-prod", 127) || couldNotRunExit("deploy-prod", 1) {
		t.Error("the exit statuses")
	}
}

// A check left out of a Flight whose policies require it is unmet and fails the Flight, by default.
func TestARequiredCheckThatWasSkippedFailsTheFlight(t *testing.T) {
	e, _ := newEngine(t)
	skipSecrets := func(pl *pipeline.Pipeline) {
		pl.Step("inspect-secrets").When = &pipeline.Condition{Branch: []string{"never-this-branch"}}
	}
	run, st := inspectedRunWithPipeline(t, e, skipSecrets)
	if g := st.Steps["inspection"]; g.Status != StepFailed {
		t.Fatalf("a required check that never ran passed: %+v %q", g, gateReason(t, e, run))
	}
	ins, _ := e.RunInspection(run, InspectionQuery{})
	for _, c := range ins.Checks {
		if c.ID == "secrets" && (c.Outcome != "not_run" || c.ReasonKind != standards.NotRunSkipped) {
			t.Errorf("the skipped check: %+v", c)
		}
	}
	// The setting stays the override: with gate.incomplete: pass the same Flight passes, marked.
	e2, _ := newEngine(t)
	run2, st2 := inspectedRunWithPipelineSettings(t, e2, skipSecrets, standards.Settings{Gate: standards.GateSettings{Incomplete: standards.IncompletePass}})
	if g := st2.Steps["inspection"]; g.Status != StepSucceeded || !strings.Contains(gateReason(t, e2, run2), "could not run") {
		t.Fatalf("gate.incomplete: pass did not hold: %+v %q", g, gateReason(t, e2, run2))
	}
}

// A check that failed without the could-not-run exit (exit 1 and no report, or out of time) did no work either: the
// change names it, so the risk rule and the policies see it.
func TestACheckThatFailedOrTimedOutIsNamedByTheChange(t *testing.T) {
	for _, tc := range []struct {
		name string
		res  Result
		want bool
	}{
		{"exit 1", Result{Outcome: "failed", ExitCode: new(int), Error: "exit code 1"}, true},
		{"timeout", Result{Outcome: "failed", Cause: "timeout", Error: "the step timed out"}, true},
		{"fine", Result{Outcome: "succeeded"}, false},
		{"skipped", Result{}, true},
	} {
		if tc.name == "exit 1" {
			*tc.res.ExitCode = 1
		}
		e, _ := newDeployEngine(t, requiredEnv)
		knownRange(t, e)
		addPeople(t, e, "ann", "bob")
		pipe := strings.Replace(shopPipeline, "steps:\n", "steps:\n  inspect-vuln-deps: {image: x, run: scanner, on_failure: continue"+map[bool]string{true: ", when: {branch: [never-this-branch]}"}[tc.name == "skipped"]+"}\n", 1)
		if tc.name != "skipped" {
			pipe = strings.Replace(pipe, "needs: build", "needs: [build, inspect-vuln-deps]", 1)
		}
		r, err := e.CreateRun(e.LiveScope(), NewRun{Project: "shop", Pipeline: parse(t, pipe), Source: gitSource,
			Trigger: Trigger{Event: "push", Ref: "refs/heads/main", Branch: "main", SHA: strings.Repeat("a", 40), Actor: "ann", Author: "ann", Message: "m"}})
		if err != nil {
			t.Fatal(err)
		}
		for range map[bool]int{true: 1, false: 2}[tc.name == "skipped"] {
			j := take(t, e)
			switch j.StepID {
			case "inspect-vuln-deps":
				if err := e.Finish(e.LiveScope(), j.LeaseID, tc.res); err != nil {
					t.Fatal(err)
				}
			case "build":
				ok(t, e, j, map[string]string{"tag": "1.0.0"})
			default:
				ok(t, e, j, nil)
			}
		}
		got := theChange(t, e, r.ID).Evidence.Facts.ScansCouldNotRun
		if (len(got) == 1 && got[0] == "inspect-vuln-deps") != tc.want {
			t.Errorf("%s: the change names %v, want named=%v", tc.name, got, tc.want)
		}
	}
}
