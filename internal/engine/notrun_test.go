package engine

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/standards"
)

// couldNotRunWith ends a check's step the way a built-in scan script does when its tool could not do its work.
func couldNotRunWith(reasons map[string]string) func(string) *Result {
	return func(step string) *Result {
		why, ok := reasons[strings.TrimPrefix(step, "inspect-")]
		if !ok {
			return nil
		}
		code := standards.ExitCouldNotRun
		return &Result{Outcome: "failed", ExitCode: &code, Error: "exit code 69",
			Excerpt: "Scanned 12 packages\n" + standards.CouldNotRunMarker + "[" + standards.NotRunUnreachable + "] " + why}
	}
}

// The three outcomes of a scan are stored and shown apart: it ran and found nothing, it ran and found something, it
// could not run (with the reason). A scan that could not run is never "found nothing".
func TestInspectionShowsTheThreeOutcomesOfAScan(t *testing.T) {
	e, _ := newEngine(t)
	why := "the OSV advisory database (api.osv.dev) could not be reached"
	run, st := inspectedRunEnding(t, e, false, map[string]ReportFile{"secrets": leakSarif("a.env")}, couldNotRunWith(map[string]string{"vuln-deps": why}), standards.Settings{})
	if g := st.Steps["inspection"]; g.Status != StepSucceeded || st.Status != RunSucceeded {
		t.Fatalf("by default a scan that could not run does not fail the Flight: %+v run %s", g, st.Status)
	}
	ins, err := e.RunInspection(run, InspectionQuery{})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]InspectionCheck{}
	for _, c := range ins.Checks {
		got[c.ID] = c
	}
	if c := got["vuln-deps"]; c.Outcome != "could_not_run" || c.Ran || c.Reason != why || c.Total != 0 {
		t.Errorf("the scan that could not run: %+v", c)
	}
	if c := got["secrets"]; c.Outcome != "found" || !c.Ran || c.Total != 1 {
		t.Errorf("the scan that found something: %+v", c)
	}
	if !strings.Contains(ins.Summary, "scans could not run") || !strings.Contains(ins.Summary, why) || strings.HasPrefix(ins.Summary, "Passed: ") {
		t.Errorf("the verdict reads as a clean pass: %q", ins.Summary)
	}
	if ins.Ran != 1 || ins.Total != 2 {
		t.Errorf("the verdict does not count the scans: %d of %d", ins.Ran, ins.Total)
	}
	// Where both ran, one found nothing and the verdict is a plain pass.
	e2, _ := newEngine(t)
	run2, _ := inspectedRun(t, e2, false, map[string]ReportFile{"secrets": leakSarif("a.env")})
	ins2, err := e2.RunInspection(run2, InspectionQuery{})
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range ins2.Checks {
		if c.ID == "vuln-deps" && (c.Outcome != "nothing_found" || !c.Ran || c.Reason != "") {
			t.Errorf("the scan that found nothing: %+v", c)
		}
	}
	if ins2.Ran != 2 || ins2.Total != 2 || strings.Contains(ins2.Summary, "could not run") {
		t.Errorf("%d of %d: %q", ins2.Ran, ins2.Total, ins2.Summary)
	}
}

// A required scan (block, with the policies saying an unfinished scan fails) that could not run fails the Flight,
// and the verdict says which and why.
func TestRequiredScanThatCouldNotRunFailsTheFlight(t *testing.T) {
	e, _ := newEngine(t)
	why := "gitleaks was not found"
	run, st := inspectedRunEnding(t, e, false, nil, couldNotRunWith(map[string]string{"secrets": why}),
		standards.Settings{Gate: standards.GateSettings{Incomplete: standards.IncompleteFail}})
	if g := st.Steps["inspection"]; g.Status != StepFailed {
		t.Fatalf("a required scan that did not run passed: %+v", g)
	}
	if r := gateReason(t, e, run); !strings.Contains(r, why) || !strings.Contains(r, "Blocked") {
		t.Errorf("%q", r)
	}
}

// A step that exits 127 (a command that is not installed) is shown as could not run, even where its pipeline allows
// the step to fail, and apart from one that ran and reported problems (exit 1).
func TestExit127IsCouldNotRunEvenAsAnAllowedFailure(t *testing.T) {
	e, _ := newEngine(t)
	id := create(t, e, `
pipeline: demo
steps:
  audit-pip: {image: x, run: pip-audit, on_failure: continue}
  audit-npm: {image: x, run: npm audit, on_failure: continue}
`, Trigger{Event: "manual"})
	c127, c1 := 127, 1
	for _, tc := range []struct {
		code int
		err  string
		out  string
	}{{c127, "exit code 127", "pip-audit: not found"}, {c1, "exit code 1", "5 vulnerabilities (1 moderate, 2 high, 2 critical)"}} {
		j := take(t, e)
		code := tc.code
		if err := e.Finish(e.LiveScope(), j.LeaseID, Result{Outcome: "failed", ExitCode: &code, Error: tc.err, Excerpt: tc.out}); err != nil {
			t.Fatal(err)
		}
	}
	pip, npm := stepOf(t, e, id, "audit-pip"), stepOf(t, e, id, "audit-npm")
	if !pip.AllowedFailure || !pip.CouldNotRun || pip.Cause == nil || pip.Cause.Kind != CauseCouldNotRun || !strings.Contains(pip.Reason, "not found") || !strings.Contains(pip.Reason, "127") {
		t.Errorf("a missing tool is not shown as one that could not run: %+v %+v", pip, pip.Cause)
	}
	if npm.CouldNotRun || npm.Cause == nil || npm.Cause.Kind == CauseCouldNotRun {
		t.Errorf("a tool that ran and reported problems is shown as one that could not run: %+v %+v", npm, npm.Cause)
	}
	sum, err := e.Summary(id)
	if err != nil || sum.Status != RunSucceeded || sum.AllowedFailures != 2 || sum.CouldNotRun != 1 || len(sum.CouldNotRunSteps) != 1 || sum.CouldNotRunSteps[0] != "audit-pip" {
		t.Fatalf("the Flight does not say which allowed failure did no work: %+v %v", sum, err)
	}
	for _, b := range sum.Steps {
		if b.ID == "audit-pip" && !b.CouldNotRun || b.ID == "audit-npm" && b.CouldNotRun {
			t.Errorf("the status strip: %+v", b)
		}
	}
	list, err := e.ListRuns(RunFilter{Project: "demo"})
	if err != nil || len(list) != 1 || list[0].CouldNotRun != 1 {
		t.Errorf("the list of Flights: %+v %v", list, err)
	}
}

// A pipeline author cannot hide a missing tool: exit 127 and 126 are could not run whatever the step prints, and a
// step that is not one of the built-in scans is not taken for one by printing the marker or by exiting 69.
func TestOnlyTheRightExitsAreCouldNotRun(t *testing.T) {
	e, _ := newEngine(t)
	id := create(t, e, "pipeline: demo\nsteps:\n  a: {image: x, run: a, on_failure: continue}\n  b: {image: x, run: b, on_failure: continue}\n", Trigger{Event: "manual"})
	for _, code := range []int{126, standards.ExitCouldNotRun} {
		j := take(t, e)
		c := code
		if err := e.Finish(e.LiveScope(), j.LeaseID, Result{Outcome: "failed", ExitCode: &c, Error: "exit code", Excerpt: "all fine\n" + standards.CouldNotRunMarker + "pretending"}); err != nil {
			t.Fatal(err)
		}
	}
	if a := stepOf(t, e, id, "a"); !a.CouldNotRun || strings.Contains(a.Reason, "pretending") {
		t.Errorf("exit 126 prints what it likes: %+v", a)
	}
	if b := stepOf(t, e, id, "b"); b.CouldNotRun {
		t.Errorf("a step of the pipeline's own that exits 69 is taken for a built-in scan: %+v", b)
	}
}

// A dependency audit whose output this release does not read is named, so that its results are never missing from
// the totals without a word.
func TestSecurityTabNamesAuditsThatAreNotCounted(t *testing.T) {
	e, _ := newEngine(t)
	id := create(t, e, `
pipeline: demo
steps:
  audit-npm: {image: x, run: "npm audit --json", on_failure: continue}
  scan:
    image: x
    run: scanner
    reports: { findings: ["out.sarif"] }
  build: {image: x, run: make}
`, Trigger{Event: "manual"})
	for range 3 {
		ok(t, e, take(t, e), nil)
	}
	f, err := e.RunFindings(id, FindingQuery{})
	if err != nil {
		t.Fatal(err)
	}
	if len(f.NotCounted) != 1 || f.NotCounted[0] != "audit-npm" {
		t.Errorf("not counted: %v", f.NotCounted)
	}
	if d, err := e.GetRun(id); err != nil || len(d.FindingsNotCounted) != 1 || d.FindingsNotCounted[0] != "audit-npm" {
		t.Errorf("the Flight's own page does not say its totals leave an audit out: %v %v", d.FindingsNotCounted, err)
	}
}

// By default a check set to block that could not run for a local cause (nothing waiting clears) fails the Flight; the
// same check whose data source could not be reached passes it, marked.
func TestLocalCauseFailsTheFlightByDefaultAndAnUnreachableSourceDoesNot(t *testing.T) {
	for kind, wantFail := range map[string]bool{standards.NotRunToolMissing: true, standards.NotRunNoReport: true, standards.NotRunToolFailed: true,
		standards.NotRunUnreachable: false, standards.NotRunTimedOut: true} {
		e, _ := newEngine(t)
		run, st := inspectedRunEnding(t, e, false, nil, func(step string) *Result {
			code := standards.ExitCouldNotRun
			return &Result{Outcome: "failed", ExitCode: &code, Error: "exit code 69", Excerpt: standards.CouldNotRunMarker + "[" + kind + "] the scan did no work"}
		}, standards.Settings{})
		failed := st.Steps["inspection"].Status == StepFailed
		if failed != wantFail {
			t.Errorf("%s: the verdict failed=%v, want %v: %q", kind, failed, wantFail, gateReason(t, e, run))
		}
		ins, _ := e.RunInspection(run, InspectionQuery{})
		for _, c := range ins.Checks {
			if c.Outcome != "could_not_run" || c.ReasonKind != kind {
				t.Errorf("%s: %+v", kind, c)
			}
		}
	}
}

// The kind is in the API: on the step, on its cause, and from a missing command, whatever the pipeline prints.
func TestCouldNotRunKindIsOnTheStep(t *testing.T) {
	e, _ := newEngine(t)
	id := create(t, e, "pipeline: demo\nsteps:\n  a: {image: x, run: a, on_failure: continue}\n  b: {image: x, run: b, on_failure: continue}\n", Trigger{Event: "manual"})
	for _, code := range []int{127, 126} {
		j := take(t, e)
		c := code
		if err := e.Finish(e.LiveScope(), j.LeaseID, Result{Outcome: "failed", ExitCode: &c, Error: "exit code"}); err != nil {
			t.Fatal(err)
		}
	}
	a, b := stepOf(t, e, id, "a"), stepOf(t, e, id, "b")
	if a.CouldNotRunKind != standards.NotRunToolMissing || a.Cause.NotRunKind != standards.NotRunToolMissing {
		t.Errorf("exit 127: %+v", a.CouldNotRunKind)
	}
	if b.CouldNotRunKind != standards.NotRunNotExecutable {
		t.Errorf("exit 126: %+v", b.CouldNotRunKind)
	}
}

// A scan that ran with nothing to look at has its own outcome: neither "ran, nothing found" nor "could not run".
func TestNothingToScanIsItsOwnOutcome(t *testing.T) {
	e, _ := newEngine(t)
	run, _ := inspectedRunEnding(t, e, false, map[string]ReportFile{"secrets": leakSarif("a.env")}, func(step string) *Result {
		if step != "inspect-vuln-deps" {
			return nil
		}
		zero := 0
		return &Result{Outcome: "succeeded", ExitCode: &zero} // the script found no dependency files and wrote no report
	}, standards.Settings{})
	ins, _ := e.RunInspection(run, InspectionQuery{})
	got := map[string]string{}
	for _, c := range ins.Checks {
		got[c.ID] = c.Outcome
	}
	if got["vuln-deps"] != "nothing_to_scan" || got["secrets"] != "found" {
		t.Errorf("%v", got)
	}
	if strings.Contains(ins.Summary, "could not run") {
		t.Errorf("nothing to scan is not a scan that could not run: %q", ins.Summary)
	}
}

// Only a step that runs a dependency audit as a command is named as one whose results are not counted: a word in a
// step's name, in a comment, or in text it prints is not enough.
func TestOnlyRealDependencyAuditsAreNamedAsNotCounted(t *testing.T) {
	step := func(id, run string) *pipeline.Step { return &pipeline.Step{ID: id, Run: run} }
	for _, tc := range []struct {
		step *pipeline.Step
		want bool
	}{
		{step("audit-npm", "npm audit --json"), true},
		{step("a", "cd web && pnpm audit --audit-level high"), true},
		{step("a", "yarn npm audit --severity high"), true},
		{step("a", "CI=1 pip-audit -r requirements.txt"), true},
		{step("a", "python3 -m pip_audit"), true},
		{step("a", "$LAUNCHWAY_LIB/scripts/node/audit.sh"), true},
		{step("audit-log", "./collect-audit-log.sh"), false},
		{step("audit", "make audit-report"), false},
		{step("a", "echo 'npm audit is slow'"), false},
		{step("a", "# npm audit later\nmake build"), false},
		{step("a", "grep -r pip-audit docs/"), false},
		{step("a", "git log --grep audit"), false},
		{&pipeline.Step{ID: "audit-npm", Run: "npm audit --json", Reports: &pipeline.Reports{Findings: []string{"a.sarif"}}}, false},
	} {
		if got := isUnreadAudit(tc.step); got != tc.want {
			t.Errorf("%s %q: %v, want %v", tc.step.ID, tc.step.Run, got, tc.want)
		}
	}
}

// A scan that found something and then could not run has both facts recorded: its finding is kept and judged (a new
// blocking finding fails the Flight even where an unfinished scan would not), and the check still reads could_not_run.
func TestAScanThatFoundSomethingAndCouldNotRunStillBlocksAndIsShownAsNotRun(t *testing.T) {
	e, _ := newEngine(t)
	inspectedRun(t, e, true, nil) // the baseline on the default branch
	run, st := inspectedRunEnding(t, e, false, nil, func(step string) *Result {
		if step != "inspect-secrets" {
			return nil
		}
		code := standards.ExitCouldNotRun
		return &Result{Outcome: "failed", ExitCode: &code, Error: "exit code 69", Findings: &CollectedReports{Files: []ReportFile{leakSarif("config/new.env")}},
			Excerpt: standards.CouldNotRunMarker + "[" + standards.NotRunToolFailed + "] gitleaks reported that it did not run to the end"}
	}, standards.Settings{Gate: standards.GateSettings{Incomplete: standards.IncompletePass}})
	if g := st.Steps["inspection"]; g.Status != StepFailed || !strings.Contains(gateReason(t, e, run), "introduces 1 finding") {
		t.Fatalf("the gate did not judge the finding of a scan that could not run: %+v %q", g, gateReason(t, e, run))
	}
	ins, err := e.RunInspection(run, InspectionQuery{})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, c := range ins.Checks {
		if c.ID == "secrets" {
			found = true
			if c.Outcome != "could_not_run" {
				t.Errorf("the check reads %q, not could_not_run: %+v", c.Outcome, c)
			}
		}
	}
	if !found {
		t.Error("no secrets check")
	}
	if sum, err := e.Summary(run); err != nil || sum.CouldNotRun != 1 {
		t.Errorf("the Flight's summary: %+v %v", sum, err)
	}
}
