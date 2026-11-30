package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/change"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/verify"
)

func eventKinds(t *testing.T, e *Engine, id string) []string {
	t.Helper()
	evs, err := e.Changes().Events(e.scope0(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, ev := range evs {
		out = append(out, ev.Kind)
	}
	return out
}

// A verification that passes puts the change in watching, with its verdict among the evidence.
func TestPassedVerificationIsOnTheChange(t *testing.T) {
	e, clk, _ := newVerifyEngine(t, prodEnv)
	id := createShop(t, e, verifiedCanary, 1)
	toPause(t, e, id)
	j := leaseVerify(t, e)
	var ack *VerifyAck
	for i := 0; i < 4; i++ {
		ack = report(t, e, clk, j, i, 0.003, 0.003)
	}
	if !ack.Final || ack.Verdict.Outcome != verify.Passed {
		t.Fatalf("verdict: %+v", ack.Verdict)
	}
	if err := e.Finish(e.LiveScope(), j.LeaseID, Result{Outcome: "succeeded", Verify: &VerifyResult{}}); err != nil {
		t.Fatal(err)
	}
	c := theChange(t, e, id)
	if c.State != store.ChangeWatching || c.Result != "" {
		t.Fatalf("change: %+v", c)
	}
	found := false
	for _, s := range c.Evidence.Steps {
		found = found || (s.Step == "verify-canary" && s.Kind == "verify" && s.Status == "passed")
	}
	if !found {
		t.Fatalf("evidence: %+v", c.Evidence.Steps)
	}
	if k := eventKinds(t, e, c.ID); k[len(k)-1] != "verified" {
		t.Fatalf("timeline: %v", k)
	}
}

// A verification that fails marks the change failed, says what failed, and the change stays open until its Launch ends.
func TestFailedVerificationFailsTheChange(t *testing.T) {
	e, clk, _ := newVerifyEngine(t, prodEnv)
	id := createShop(t, e, verifiedCanary, 1)
	toPause(t, e, id)
	j := leaseVerify(t, e)
	report(t, e, clk, j, 0, 0.003, 0.003)
	report(t, e, clk, j, 1, 0.042, 0.003)
	report(t, e, clk, j, 2, 0.044, 0.003)
	if err := e.Finish(e.LiveScope(), j.LeaseID, Result{Outcome: "succeeded", Verify: &VerifyResult{}}); err != nil {
		t.Fatal(err)
	}
	c := theChange(t, e, id)
	if c.Result != store.ChangeResultFailed || !strings.Contains(c.ResultDetail, "error-rate") || !store.ChangeOpen(c.State) {
		t.Fatalf("change: %+v", c)
	}
	if k := eventKinds(t, e, c.ID); k[len(k)-1] != "verification_failed" {
		t.Fatalf("timeline: %v", k)
	}
	// A failure counts toward the service's failure rate once it closes.
	fin := finalStateOf(t, store.ChangeResultFailed)
	if fin != store.ChangeClosedFailed {
		t.Fatalf("a deployment that was not rolled back but failed its verification ends %s", fin)
	}
}

func finalStateOf(t *testing.T, found string) string {
	t.Helper()
	state, _ := finalState(VerdictDeployed, found)
	return state
}

// The watch (a later slice) and incidents tell the record that the Launch caused trouble after it went.
func TestWatchBreachMarksTheChange(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	id := createShop(t, e, shopPipeline, 1)
	deployToHealthy(t, e, id, "1.0.0", "c1")
	ok(t, e, take(t, e), nil) // smoke: the deployment is closed, and so is the change
	c := theChange(t, e, id)
	if c.State != store.ChangeClosedSuccess {
		t.Fatalf("change: %+v", c)
	}
	out, err := e.ChangeWatchBreach(c.DeploymentID, "error rate 9% for 10 minutes")
	if err != nil || out.State != store.ChangeClosedFailed || out.Result != store.ChangeResultCausedIssue || !strings.Contains(out.ResultDetail, "error rate") {
		t.Fatalf("breach: %+v, %v", out, err)
	}
	// Said twice, it is said once.
	if _, err := e.ChangeWatchBreach(c.DeploymentID, "again"); err != nil {
		t.Fatal(err)
	}
	f, _ := e.Changes().Failures(e.scope0(), "", "shop", 0)
	if f.Changes != 1 || f.Failed != 1 {
		t.Fatalf("failure counts: %+v", f)
	}
	if _, err := e.ChangeWatchBreach("dep_nowhere", "x"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a breach for a deployment with no change: %v", err)
	}
}

// A rollback closes the changes it undoes, pointing at its own Flight, and has a record of its own: an emergency with the
// person's reason, needing no Clearance and no second review.
func TestRollbackUpdatesTheChangesItUndoes(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	addPeople(t, e, "ann", "bob")
	// Two launches that nobody has to clear: the policy scores nothing.
	setChangePolicy(t, e, change.Policy{Rules: []change.Rule{{Name: "Never", Weight: 10, When: `false`}}})
	ran := func(n int, tag, commit string) string {
		id := createBy(t, e, n, "ann")
		deployToHealthy(t, e, id, tag, commit)
		ok(t, e, take(t, e), nil)
		return id
	}
	r1, r2 := ran(1, "1.0.0", "c1"), ran(2, "1.1.0", "c2")
	c2 := theChange(t, e, r2)
	if c2.State != store.ChangeClosedSuccess {
		t.Fatalf("before the rollback: %+v", c2)
	}
	plan := rollbackPlanOf(t, e)
	sum, err := e.RequestRollback(RollbackRequest{Project: "shop", Environment: "prod", Actor: "ann", To: plan.Action.Targets[0].Deployment, Reason: "checkout is failing"})
	if err != nil {
		t.Fatal(err)
	}
	// The original change is closed as rolled back, pointing at the rollback's Flight.
	got, _ := e.Changes().Get(e.scope0(), c2.ID)
	if got.State != store.ChangeClosedRolledBack || got.Result != store.ChangeResultRolledBack || got.RollbackRun != sum.ID || !strings.Contains(got.ResultDetail, "checkout is failing") {
		t.Fatalf("the change that was undone: %+v", got)
	}
	if k := eventKinds(t, e, c2.ID); k[len(k)-1] != "rolled_back" {
		t.Fatalf("timeline: %v", k)
	}
	// The earlier change is untouched.
	if c1 := theChange(t, e, r1); c1.State != store.ChangeClosedSuccess {
		t.Fatalf("an older change: %+v", c1)
	}
	// The rollback's own record.
	child, err := e.Changes().ForStep(e.scope0(), sum.ID, "rollback")
	if err != nil {
		t.Fatal(err)
	}
	if child.Type != store.ChangeTypeEmergency || child.State != store.ChangeImplementing || !child.Receipt || child.EmergencyReason != "checkout is failing" ||
		child.Version != "1.0.0" || child.PreviousVersion != "1.1.0" || child.DeploymentID == "" {
		t.Fatalf("the rollback's change: %+v", child)
	}
	finishRollback(t, e, "rv1")
	if child, _ = e.Changes().Get(e.scope0(), child.ID); child.State != store.ChangeClosedSuccess {
		t.Fatalf("the rollback's change after it ran: %+v", child)
	}
	// A rollback is never an overdue review: its own review is the Environment's.
	if over, _ := e.OverdueReviews(); len(over) != 0 {
		t.Fatalf("overdue: %+v", over)
	}
}
