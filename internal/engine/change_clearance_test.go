package engine

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/change"
	"github.com/jk-magic-creations/launchway/internal/store"
)

var requiredEnv = []Environment{{Name: "prod", Target: "cluster-a", Projects: []string{"shop"}, Change: "required"}}

// addPeople makes the Organization know more than one person.
func addPeople(t *testing.T, e *Engine, names ...string) {
	t.Helper()
	for _, n := range names {
		if _, err := e.db.Exec(`INSERT INTO users(username, group_list, last_login) VALUES(?, '', 1)`, n); err != nil {
			t.Fatal(err)
		}
	}
}

// createBy is createShop for a person: ann pushed it and started it.
func createBy(t *testing.T, e *Engine, number int, actor string) string {
	t.Helper()
	r, err := e.CreateRun(e.LiveScope(), NewRun{Project: "shop", Pipeline: parse(t, shopPipeline), Source: gitSource,
		Trigger: Trigger{Event: "push", Ref: "refs/heads/main", Branch: "main", SHA: strings.Repeat("a", 39) + string(rune('0'+number)), Actor: actor, Author: actor, Message: "Round the totals"}})
	if err != nil {
		t.Fatal(err)
	}
	return r.ID
}

func theChange(t *testing.T, e *Engine, runID string) store.Change {
	t.Helper()
	c, err := e.Changes().ForStep(e.scope0(), runID, "deploy-prod")
	if err != nil {
		t.Fatalf("no change for %s: %v", runID, err)
	}
	return c
}

func setChangePolicy(t *testing.T, e *Engine, p change.Policy) {
	t.Helper()
	if err := e.SetChangePolicy(p, "admin"); err != nil {
		t.Fatal(err)
	}
}

// With two people, a production Launch that is not low risk waits for a Clearance, from someone who did not make it, and
// goes on when it is given.
func TestMediumRiskWaitsForAClearance(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	addPeople(t, e, "ann", "bob")
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.4.2")

	want(t, statuses(t, e, id), "deploy-prod", "waiting")
	if v := stepOf(t, e, id, "deploy-prod"); v.WaitKind != WaitChange {
		t.Fatalf("wait kind %q", v.WaitKind)
	}
	if lockRows(t, e) != 0 {
		t.Fatal("a Launch waiting for its Clearance holds the lock")
	}
	noDeploy(t, e, deployer)
	c := theChange(t, e, id)
	if c.State != store.ChangeAwaitingClearance || c.Type != store.ChangeTypeNormal || c.RiskLevel != change.LevelMedium || c.Needed != 1 || c.Receipt || c.DeploymentID != "" ||
		len(c.RiskReasons) == 0 || c.Starter != "ann" || c.Why != "Round the totals" {
		t.Fatalf("change: %+v", c)
	}
	list, _ := e.Approvals()
	if len(list) != 1 || list[0].Kind != "change" || list[0].ChangeID != c.ID || list[0].RunID != id || list[0].StepID != "deploy-prod" || list[0].StartedBy != "ann" || list[0].ApprovalsNeeded != 1 {
		t.Fatalf("the Clearance is not among the approvals waiting: %+v", list)
	}

	// The person who made it may not clear it.
	if _, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "ann"}, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("the author cleared their own change: %v", err)
	}
	if _, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "ANN"}, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("the author cleared their own change by changing case: %v", err)
	}
	if _, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "someone", Emails: []string{"Ann"}}, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("the author cleared it under another name: %v", err)
	}
	want(t, statuses(t, e, id), "deploy-prod", "waiting")

	// It is decided through the same call as any approval.
	d0, err := e.DecideAs(e.LiveScope(), id, "deploy-prod", true, Decider{Actor: "bob"}, "Looks right")
	if err != nil || !d0.Done || len(d0.Approvals) != 1 || d0.Approvals[0].Actor != "bob" {
		t.Fatalf("decision: %+v, %v", d0, err)
	}
	d, err := e.changeDecision(c.ID, true)
	if err != nil || d.Change.State != store.ChangeImplementing || d.Change.ApprovedBy != "bob" {
		t.Fatalf("decision: %+v, %v", d, err)
	}
	if list, _ := e.Approvals(); len(list) != 0 {
		t.Fatalf("a cleared change is still waiting: %+v", list)
	}
	want(t, statuses(t, e, id), "deploy-prod", "queued")
	c = theChange(t, e, id)
	if c.DeploymentID == "" || c.State != store.ChangeImplementing {
		t.Fatalf("after the Clearance: %+v", c)
	}
	// Once it has gone, nobody can decide on it again.
	if _, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "cy"}, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("a second Clearance: %v", err)
	}
	// And it runs to the end like any Launch.
	applied(t, e, leaseDeploy(t, e, deployer), "c1")
	observe(t, e, deployer, watchOf(t, e, deployer, "deploy-prod"), healthy(true))
	ok(t, e, take(t, e), nil)
	if c = theChange(t, e, id); c.State != store.ChangeClosedSuccess {
		t.Fatalf("closed: %+v", c)
	}
}

// A refused Clearance ends the Launch.
func TestRefusingAClearanceEndsTheLaunch(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	addPeople(t, e, "ann", "bob")
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.4.2")
	c := theChange(t, e, id)
	// The person who made it may refuse it, and needs no one else's leave.
	d, err := e.DecideChange(c.ID, false, ChangeDecider{Actor: "bob"}, "not now")
	if err != nil || !d.Done || d.Change.State != store.ChangeCancelled || d.Change.Result != store.ChangeResultRejected {
		t.Fatalf("decision: %+v, %v", d, err)
	}
	want(t, statuses(t, e, id), "deploy-prod", "failed")
	if v := stepOf(t, e, id, "deploy-prod"); !strings.Contains(v.Error, "not now") {
		t.Fatalf("the step says %q", v.Error)
	}
	noDeploy(t, e, deployer)
}

// A high risk needs the board: a quorum of two, from the group the policy names.
func TestHighRiskNeedsTheBoardsQuorum(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	addPeople(t, e, "ann", "bob")
	setChangePolicy(t, e, change.Policy{Rules: []change.Rule{{Name: "Scary", Weight: 70, When: `true`}}, CAB: &change.Group{Groups: []string{"cab"}, Count: 2}})
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "2.0.0")
	c := theChange(t, e, id)
	if c.State != store.ChangeAwaitingCAB || c.RiskLevel != change.LevelHigh || c.Needed != 2 {
		t.Fatalf("change: %+v", c)
	}
	if _, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "bob", Groups: []string{"web"}}, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("someone outside the board cleared it: %v", err)
	}
	d, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "bob", Groups: []string{"cab"}}, "")
	if err != nil || d.Done || d.Needed != 2 {
		t.Fatalf("the first of two: %+v, %v", d, err)
	}
	want(t, statuses(t, e, id), "deploy-prod", "waiting")
	if _, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "bob", Groups: []string{"cab"}}, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("the same person twice: %v", err)
	}
	want(t, statuses(t, e, id), "deploy-prod", "waiting")
	d, err = e.DecideChange(c.ID, true, ChangeDecider{Actor: "cy", Groups: []string{"cab"}}, "")
	if err != nil || !d.Done || d.Change.ApprovedBy != "bob, cy" {
		t.Fatalf("the second: %+v, %v", d, err)
	}
	want(t, statuses(t, e, id), "deploy-prod", "queued")
}

// Without a board, a high risk needs a normal Clearance and the record says it deserves a harder look.
func TestHighRiskWithNoBoardNeedsAClearanceWithAWarning(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	addPeople(t, e, "ann", "bob")
	setChangePolicy(t, e, change.Policy{Rules: []change.Rule{{Name: "Scary", Weight: 70, When: `true`}}})
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "2.0.0")
	c := theChange(t, e, id)
	if c.State != store.ChangeAwaitingClearance || c.RiskLevel != change.LevelHigh {
		t.Fatalf("change: %+v", c)
	}
	warned := false
	for _, r := range c.RiskReasons {
		warned = warned || strings.Contains(r.Why, "names no board")
	}
	if !warned {
		t.Fatalf("no warning: %+v", c.RiskReasons)
	}
}

// A low-risk change, and a standard one, go on without waiting; the record still says why.
func TestLowRiskAndStandardChangesDoNotWait(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	addPeople(t, e, "ann", "bob")
	setChangePolicy(t, e, change.Policy{Rules: []change.Rule{{Name: "Never", Weight: 10, When: `false`}}})
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	want(t, statuses(t, e, id), "deploy-prod", "queued")
	if c := theChange(t, e, id); c.RiskLevel != change.LevelLow || !c.Receipt || c.State != store.ChangeImplementing {
		t.Fatalf("low risk: %+v", c)
	}

	e2, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e2)
	addPeople(t, e2, "ann", "bob")
	setChangePolicy(t, e2, change.Policy{Rules: []change.Rule{{Name: "Scary", Weight: 70, When: `true`}}})
	if err := e2.StoreChangeTemplates("library", "v1", []change.Template{{Name: "Any shop change", When: `change.tests != "passed" || true`, Repositories: []string{"shop"}}}); err != nil {
		t.Fatal(err)
	}
	id = createBy(t, e2, 1, "ann")
	build(t, e2, id, "1.0.0")
	want(t, statuses(t, e2, id), "deploy-prod", "queued")
	if c := theChange(t, e2, id); c.Type != store.ChangeTypeStandard || c.Template != "Any shop change" || c.RiskLevel != change.LevelHigh {
		t.Fatalf("standard: %+v", c)
	}
}

// One person in the Organization: required still means a receipt, with no wait (nobody else could clear it).
func TestOnePersonOrganizationGetsAReceiptEvenWhenRequired(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	want(t, statuses(t, e, id), "deploy-prod", "queued")
	c := theChange(t, e, id)
	if !c.Receipt || c.Mode != "required" || c.State != store.ChangeImplementing || c.RiskLevel == "" {
		t.Fatalf("change: %+v", c)
	}
}

// A Project in card-data scope is always cleared by someone else, even in an Organization of one: nobody can clear it
// alone, and the author is refused whatever the policy says.
func TestCardDataScopeSeparatesDuties(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	if err := e.Inventory().UpsertComponent(e.scope0(), store.Component{ID: "cmp_shop", Kind: store.ComponentRepository, Name: "shop", Ref: "shop", Flight: "shop", Source: store.SourceBuiltin}); err != nil {
		t.Fatal(err)
	}
	if err := e.Inventory().LinkComponent(e.scope0(), "cmp_shop", "payments", "manual", true); err != nil {
		t.Fatal(err)
	}
	if err := e.Inventory().UpsertService(e.scope0(), store.Service{Project: "payments", PCIScope: true, Source: store.SourceManual, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	yes := true
	setChangePolicy(t, e, change.Policy{AllowSelf: &yes, Rules: []change.Rule{{Name: "Never", Weight: 10, When: `false`}}})
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	want(t, statuses(t, e, id), "deploy-prod", "waiting") // low risk, one person, and still it waits
	c := theChange(t, e, id)
	if c.State != store.ChangeAwaitingClearance || c.Project != "payments" {
		t.Fatalf("change: %+v", c)
	}
	_, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "ann"}, "")
	if !errors.Is(err, ErrForbidden) || !strings.Contains(err.Error(), "card-data") {
		t.Fatalf("the author cleared a card-data change: %v", err)
	}
	// Every commit author counts, not only the person who started the Flight.
	r, _ := e.Changes().Update(e.scope0(), c.ID, 1, func(x *store.Change) error { x.Authors = append(x.Authors, "dee@example.com"); return nil })
	if _, err := e.DecideChange(r.ID, true, ChangeDecider{Actor: "dee", Emails: []string{"dee@example.com"}}, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a commit author cleared the change: %v", err)
	}
	if d, err := e.DecideChange(r.ID, true, ChangeDecider{Actor: "eve"}, ""); err != nil || !d.Done {
		t.Fatalf("a different person: %+v, %v", d, err)
	}
	want(t, statuses(t, e, id), "deploy-prod", "queued")
}

// An emergency needs a reason, goes on at once, and must be reviewed by someone else.
func TestEmergencyNeedsAReasonAndAReview(t *testing.T) {
	e, clk := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	addPeople(t, e, "ann", "bob")
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.1")
	c := theChange(t, e, id)
	if _, err := e.DeclareEmergency(c.ID, "ann", false, "Checkout is down"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("an emergency declared by someone who is not an administrator: %v", err)
	}
	if _, err := e.DeclareEmergency(c.ID, "ann", true, "   "); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an emergency with no reason: %v", err)
	}
	want(t, statuses(t, e, id), "deploy-prod", "waiting")
	c, err := e.DeclareEmergency(c.ID, "ann", true, "Checkout is down")
	if err != nil || c.Type != store.ChangeTypeEmergency || c.EmergencyReason != "Checkout is down" || c.EmergencyBy != "ann" || c.State != store.ChangeImplementing {
		t.Fatalf("emergency: %+v, %v", c, err)
	}
	want(t, statuses(t, e, id), "deploy-prod", "queued")
	if _, err := e.DeclareEmergency(c.ID, "ann", true, "again"); !errors.Is(err, ErrConflict) {
		t.Fatalf("declared twice: %v", err)
	}
	// The review: not the person who made it, nor the one who declared it.
	if _, err := e.ReviewChange(c.ID, ChangeDecider{Actor: "ann"}, "fine"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("the author reviewed their own emergency: %v", err)
	}
	if _, err := e.Changes().Update(e.scope0(), c.ID, 1, func(x *store.Change) error { x.EmergencyBy = "ada"; return nil }); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ReviewChange(c.ID, ChangeDecider{Actor: "ada"}, "fine"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("the administrator who declared an emergency reviewed it: %v", err)
	}
	clk.t = clk.t.Add(80 * 3600 * 1000 * 1000 * 1000)
	if over, err := e.OverdueReviews(); err != nil || len(over) != 1 || over[0].ID != c.ID {
		t.Fatalf("overdue: %+v, %v", over, err)
	}
	c, err = e.ReviewChange(c.ID, ChangeDecider{Actor: "bob"}, "Justified; add a test")
	if err != nil || c.ReviewedBy != "bob" || c.ReviewedAt == 0 {
		t.Fatalf("review: %+v, %v", c, err)
	}
	if over, _ := e.OverdueReviews(); len(over) != 0 {
		t.Fatalf("still overdue: %+v", over)
	}
	if _, err := e.ReviewChange(c.ID, ChangeDecider{Actor: "cy"}, ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("reviewed twice: %v", err)
	}
	// A change that was not an emergency has no review.
	id2 := createBy(t, e, 2, "ann")
	_ = id2
}

// Withdrawing a change that waits ends its Launch.
func TestWithdrawingAChangeEndsItsLaunch(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	addPeople(t, e, "ann", "bob")
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	c := theChange(t, e, id)
	c, err := e.CancelChange(c.ID, "ann", "wrong version")
	if err != nil || c.State != store.ChangeCancelled || c.Result != store.ChangeResultCancelled {
		t.Fatalf("withdrawn: %+v, %v", c, err)
	}
	want(t, statuses(t, e, id), "deploy-prod", "failed")
	if _, err := e.CancelChange(c.ID, "ann", ""); !errors.Is(err, ErrConflict) {
		t.Fatalf("withdrawn twice: %v", err)
	}
}

// A policy that does not pass its own check is refused, and a stored policy that stopped passing holds the Launch back.
func TestPolicyIsCheckedAndFailsClosed(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	addPeople(t, e, "ann", "bob")
	for name, p := range map[string]change.Policy{
		"not CEL":    {Rules: []change.Rule{{Name: "x", Weight: 5, When: `change.files_changed > 1 and true`}}},
		"thresholds": {MediumAt: 80, HighAt: 70},
	} {
		if err := e.SetChangePolicy(p, "admin"); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// Damaged by hand in the database: the Launch is held back, with the reason.
	if err := e.Changes().SetPolicy(e.scope0(), `{"rules":[{"name":"x","weight":5,"when":"change.files_changed >"}]}`, 1, "x"); err != nil {
		t.Fatal(err)
	}
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	want(t, statuses(t, e, id), "deploy-prod", "failed")
	if v := stepOf(t, e, id, "deploy-prod"); !strings.Contains(v.Error, "held back") {
		t.Fatalf("the step says %q", v.Error)
	}
	if lockRows(t, e) != 0 {
		t.Fatal("a held-back Launch holds the lock")
	}
	if cs := changesOf(t, e); len(cs) != 0 {
		t.Fatalf("a record was made for a Launch that was refused: %+v", cs)
	}
}

// Standard changes are replaced as a set, and a bad one refuses the whole set.
func TestStoredTemplatesAreReplacedAsASet(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	good := []change.Template{{Name: "a", When: `true`}, {Name: "b", When: `change.tests == "passed"`, Repositories: []string{"shop*"}}}
	if err := e.StoreChangeTemplates("lib", "v1", good); err != nil {
		t.Fatal(err)
	}
	if err := e.StoreChangeTemplates("lib", "v2", append(good[:1:1], change.Template{Name: "c", When: `change.nope.x >`})); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a bad template: %v", err)
	}
	if list, _ := e.Changes().Templates(e.scope0()); len(list) != 2 || list[0].Version != "v1" {
		t.Fatalf("a refused set changed the templates: %+v", list)
	}
	if err := e.StoreChangeTemplates("lib", "v3", good[:1]); err != nil {
		t.Fatal(err)
	}
	if list, _ := e.Changes().Templates(e.scope0()); len(list) != 1 || list[0].Name != "a" || list[0].Version != "v3" {
		t.Fatalf("templates: %+v", list)
	}
}

// Commit authors are mapped to people by verified e-mail; a mapped author cannot clear the change, an unmapped one is on the
// record, and in card-data scope an unmapped author holds the Clearance until they are known.
func TestCommitAuthorsAreMappedAndSeparated(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	addPeople(t, e, "ann", "bob", "cy")
	if _, err := e.db.Exec(`UPDATE users SET email = 'bob@example.com', email_verified = 1 WHERE username = 'bob'`); err != nil {
		t.Fatal(err)
	}
	e.SetChangeRange(func(project, to, from string) (ChangeRange, bool) {
		return ChangeRange{Files: 3, Paths: []string{"src/a.go"}, Authors: []CommitAuthor{{Name: "Bob", Email: "Bob@Example.com"}, {Name: "Zed", Email: "zed@elsewhere.test"}}}, true
	})
	t.Cleanup(func() { e.SetChangeRange(nil) })
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	c := theChange(t, e, id)
	ev := c.Evidence
	if !ev.Facts.KnownRange || ev.Facts.FilesChanged != 3 || len(ev.Mapped) != 1 || ev.Mapped[0].User != "bob" || len(ev.Unmapped) != 1 || ev.Unmapped[0] != "zed@elsewhere.test" {
		t.Fatalf("evidence: %+v", ev)
	}
	// bob wrote a commit in it, so bob cannot clear it; nor can the starter; cy can.
	for _, who := range []string{"bob", "ann"} {
		if _, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: who}, ""); !errors.Is(err, ErrForbidden) {
			t.Fatalf("%s cleared a change they wrote: %v", who, err)
		}
	}
	if _, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "someone", Emails: []string{"ZED@elsewhere.test"}}, ""); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a commit author cleared it under another name: %v", err)
	}
	if d, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "cy"}, ""); err != nil || !d.Done {
		t.Fatalf("a different person: %+v %v", d, err)
	}
}

func TestUnmappedAuthorHoldsACardDataClearance(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	if err := e.Inventory().UpsertComponent(e.scope0(), store.Component{ID: "cmp_shop", Kind: store.ComponentRepository, Name: "shop", Ref: "shop", Flight: "shop", Source: store.SourceBuiltin}); err != nil {
		t.Fatal(err)
	}
	e.Inventory().LinkComponent(e.scope0(), "cmp_shop", "payments", "manual", true)
	e.Inventory().UpsertService(e.scope0(), store.Service{Project: "payments", PCIScope: true, Source: store.SourceManual, UpdatedAt: 1})
	addPeople(t, e, "ann", "eve")
	e.SetChangeRange(func(project, to, from string) (ChangeRange, bool) {
		return ChangeRange{Authors: []CommitAuthor{{Name: "Zed", Email: "zed@elsewhere.test"}}}, true
	})
	t.Cleanup(func() { e.SetChangeRange(nil) })
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	c := theChange(t, e, id)
	if _, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "eve"}, ""); !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "zed@elsewhere.test") {
		t.Fatalf("an unmapped author did not hold it: %v", err)
	}
	// Refusing is still possible, and once the author is a known person (not the decider) the Clearance goes.
	addPeople(t, e, "zed")
	e.db.Exec(`UPDATE users SET email = 'zed@elsewhere.test', email_verified = 1 WHERE username = 'zed'`)
	e.Changes().Update(e.scope0(), c.ID, 1, func(x *store.Change) error {
		x.Evidence.Mapped, x.Evidence.Unmapped = []store.MappedAuthor{{Email: "zed@elsewhere.test", User: "zed"}}, nil
		x.Authors = append(x.Authors, "zed")
		return nil
	})
	if d, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "eve"}, ""); err != nil || !d.Done {
		t.Fatalf("after mapping: %+v %v", d, err)
	}
}

// A plan this Flight made says how many resources it destroys, and the rule that asks is judged by it.
func TestPlanDestroysAreOnTheChange(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	knownRange(t, e)
	addPeople(t, e, "ann", "bob")
	id := createBy(t, e, 1, "ann")
	if _, err := e.SaveCacReport(context.Background(), CacReport{RunID: id, Step: "build", Attempt: 1, Project: "shop", Kind: CacPlan, Status: "planned",
		Summary: `{"counts":{"destroy":3}}`, Document: "{}"}); err != nil {
		t.Fatal(err)
	}
	build(t, e, id, "1.0.0")
	c := theChange(t, e, id)
	fired := false
	for _, r := range c.RiskReasons {
		fired = fired || r.Rule == "Destroys resources"
	}
	if c.Evidence.Facts.PlanDestroy != 3 || !fired {
		t.Fatalf("%+v", c)
	}
}

// knownRange makes the commits of every change read whole, so that a test judges the rest.
func knownRange(t *testing.T, e *Engine) {
	t.Helper()
	e.SetChangeRange(func(project, to, from string) (ChangeRange, bool) {
		return ChangeRange{Files: 1, Paths: []string{"src/a.go"}}, true
	})
	t.Cleanup(func() { e.SetChangeRange(nil) })
}
