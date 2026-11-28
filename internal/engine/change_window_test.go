package engine

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/change"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// weekdays 09:00 to 16:00 UTC. The test clock starts on a Saturday morning, so the window is shut.
var businessWindow = &change.Window{Days: []string{"mon", "tue", "wed", "thu", "fri"}, From: "09:00", To: "16:00", Zone: "UTC"}

func windowEnv(w *change.Window, mode string) []Environment {
	return []Environment{{Name: "prod", Target: "cluster-a", Projects: []string{"shop"}, Change: mode, Window: w}}
}

func releaseHolds(e *Engine) {
	holdsChecked.Delete(e)
	e.openHolds()
}

// Outside its window a Launch waits, holding no lock, and goes on when the window opens.
func TestLaunchWaitsForItsWindow(t *testing.T) {
	e, clk := newDeployEngine(t, windowEnv(businessWindow, ""))
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	want(t, statuses(t, e, id), "deploy-prod", "waiting")
	if v := stepOf(t, e, id, "deploy-prod"); v.WaitKind != WaitChange {
		t.Fatalf("wait kind %q", v.WaitKind)
	}
	if lockRows(t, e) != 0 {
		t.Fatal("a Launch waiting for its window holds the lock")
	}
	noDeploy(t, e, deployer)
	c := theChange(t, e, id)
	if c.State != store.ChangeScheduled || c.DeploymentID != "" {
		t.Fatalf("change: %+v", c)
	}
	if k := eventKinds(t, e, c.ID); k[len(k)-1] != "held" {
		t.Fatalf("timeline: %v", k)
	}
	// Still shut on Sunday: nothing moves.
	clk.Add(24 * time.Hour)
	releaseHolds(e)
	want(t, statuses(t, e, id), "deploy-prod", "waiting")
	// Monday 09:00: the window opens.
	clk.t = time.Date(2026, 11, 16, 9, 0, 0, 0, time.UTC)
	releaseHolds(e)
	want(t, statuses(t, e, id), "deploy-prod", "queued")
	if c = theChange(t, e, id); c.State != store.ChangeImplementing || c.DeploymentID == "" {
		t.Fatalf("after the window opened: %+v", c)
	}
	// It runs to its end like any other.
	applied(t, e, leaseDeploy(t, e, deployer), "c1")
	observe(t, e, deployer, watchOf(t, e, deployer, "deploy-prod"), healthy(true))
	ok(t, e, take(t, e), nil)
	if c = theChange(t, e, id); c.State != store.ChangeClosedSuccess {
		t.Fatalf("closed: %+v", c)
	}
	// A window that is open lets a Launch through at once.
	id2 := createBy(t, e, 2, "ann")
	build(t, e, id2, "1.0.1")
	want(t, statuses(t, e, id2), "deploy-prod", "queued")
}

// A window that says refuse refuses a Launch outside it, with the reason, and makes no record.
func TestWindowThatRefusesRefuses(t *testing.T) {
	w := *businessWindow
	w.Outside = "refuse"
	e, _ := newDeployEngine(t, windowEnv(&w, ""))
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	want(t, statuses(t, e, id), "deploy-prod", "failed")
	if v := stepOf(t, e, id, "deploy-prod"); !strings.Contains(v.Error, "refused") || !strings.Contains(v.Error, "mon, tue") {
		t.Fatalf("the step says %q", v.Error)
	}
	if cs := changesOf(t, e); len(cs) != 0 {
		t.Fatalf("a record for a refused Launch: %+v", cs)
	}
}

// A freeze holds Launches whatever the window says; an administrator's emergency goes through it with a reason; lifting the
// freeze lets the held ones go.
func TestFreezeHoldsLaunchesAndAnEmergencyGoesThrough(t *testing.T) {
	e, clk := newDeployEngine(t, windowEnv(nil, "record"))
	now := clk.Now().UnixMilli()
	for name, r := range map[string]FreezeRequest{
		"no reason":   {StartsAt: now, EndsAt: now + 1000},
		"ends first":  {StartsAt: now, EndsAt: now - 1, Reason: "x"},
		"no start":    {EndsAt: now + 1000, Reason: "x"},
		"a long time": {StartsAt: now, EndsAt: now + 400*24*3600*1000, Reason: "x"},
		"no such env": {Environment: "moon", StartsAt: now, EndsAt: now + 1000, Reason: "x"},
	} {
		if _, err := e.AddFreeze(r); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	// A freeze for another Environment holds nothing here.
	if _, err := e.AddFreeze(FreezeRequest{Environment: "prod", StartsAt: now + 7*24*3600*1000, EndsAt: now + 8*24*3600*1000, Reason: "later", Actor: "ada"}); err != nil {
		t.Fatal(err)
	}
	id1 := createBy(t, e, 1, "ann")
	build(t, e, id1, "1.0.0")
	want(t, statuses(t, e, id1), "deploy-prod", "queued")

	f, err := e.AddFreeze(FreezeRequest{StartsAt: now - 3600*1000, EndsAt: now + 48*3600*1000, Reason: "Holiday freeze", Actor: "ada"})
	if err != nil {
		t.Fatal(err)
	}
	applied(t, e, leaseDeploy(t, e, deployer), "c1")
	observe(t, e, deployer, watchOf(t, e, deployer, "deploy-prod"), healthy(true))
	ok(t, e, take(t, e), nil)

	id2 := createBy(t, e, 2, "ann")
	build(t, e, id2, "1.0.1")
	want(t, statuses(t, e, id2), "deploy-prod", "waiting")
	c := theChange(t, e, id2)
	if c.State != store.ChangeScheduled {
		t.Fatalf("change: %+v", c)
	}
	hold, err := e.ChangeHold(c)
	if err != nil || hold == nil || hold.Kind != HoldFreeze || !strings.Contains(hold.Why, "Holiday freeze") {
		t.Fatalf("hold: %+v %v", hold, err)
	}
	releaseHolds(e)
	want(t, statuses(t, e, id2), "deploy-prod", "waiting") // the freeze is still in force
	if _, err := e.DeclareEmergency(c.ID, "ada", true, ""); !errors.Is(err, ErrInvalid) {
		t.Fatalf("an emergency with no reason: %v", err)
	}
	c, err = e.DeclareEmergency(c.ID, "ada", true, "Payments are down")
	if err != nil || c.Type != store.ChangeTypeEmergency {
		t.Fatalf("emergency: %+v %v", c, err)
	}
	want(t, statuses(t, e, id2), "deploy-prod", "queued")

	// Lifting the freeze lets a held Launch go.
	applied(t, e, leaseDeploy(t, e, deployer), "c2")
	observe(t, e, deployer, watchOf(t, e, deployer, "deploy-prod"), healthy(true))
	ok(t, e, take(t, e), nil)
	id3 := createBy(t, e, 3, "ann")
	build(t, e, id3, "1.0.2")
	want(t, statuses(t, e, id3), "deploy-prod", "waiting")
	if err := e.DeleteFreeze(f.ID); err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteFreeze(f.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("lifted twice: %v", err)
	}
	releaseHolds(e)
	want(t, statuses(t, e, id3), "deploy-prod", "queued")
}

// A change that waited for a Clearance meets the window after it: cleared at a bad hour, it is scheduled.
func TestClearedChangeStillWaitsForTheWindow(t *testing.T) {
	e, clk := newDeployEngine(t, windowEnv(businessWindow, "required"))
	knownRange(t, e)
	addPeople(t, e, "ann", "bob")
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	c := theChange(t, e, id)
	if c.State != store.ChangeAwaitingClearance {
		t.Fatalf("change: %+v", c)
	}
	d, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "bob"}, "")
	if err != nil || !d.Done {
		t.Fatalf("decision: %+v %v", d, err)
	}
	want(t, statuses(t, e, id), "deploy-prod", "waiting")
	if c = theChange(t, e, id); c.State != store.ChangeScheduled || c.ApprovedBy != "bob" {
		t.Fatalf("after the Clearance: %+v", c)
	}
	clk.t = time.Date(2026, 11, 16, 10, 0, 0, 0, time.UTC)
	releaseHolds(e)
	want(t, statuses(t, e, id), "deploy-prod", "queued")
}

// Two open changes to one service in one Environment are flagged on both.
func TestConflictingChangesAreFlagged(t *testing.T) {
	e, _ := newDeployEngine(t, windowEnv(nil, "required"))
	knownRange(t, e)
	addPeople(t, e, "ann", "bob")
	first := createBy(t, e, 1, "ann")
	build(t, e, first, "1.0.0")
	second := createBy(t, e, 2, "bob")
	build(t, e, second, "1.0.1")
	c1, c2 := theChange(t, e, first), theChange(t, e, second)
	if c1.State != store.ChangeAwaitingClearance || c2.State != store.ChangeAwaitingClearance {
		t.Fatalf("changes: %+v %+v", c1, c2)
	}
	flagged := false
	for _, r := range c2.RiskReasons {
		flagged = flagged || (r.Rule == "Another change is open here" && strings.Contains(r.Why, c1.ID) && r.Weight == 0)
	}
	if !flagged {
		t.Fatalf("the second change does not name the first: %+v", c2.RiskReasons)
	}
	if k := eventKinds(t, e, c1.ID); k[len(k)-1] != "conflict" {
		t.Fatalf("the first change's timeline: %v", k)
	}
	if c1.RiskReasons != nil && len(c1.RiskReasons) > 0 {
		for _, r := range c1.RiskReasons {
			if r.Rule == "Another change is open here" {
				t.Fatalf("the first change was flagged before there was another: %+v", c1.RiskReasons)
			}
		}
	}
	// A change to another Environment's service is no conflict.
	if len(e.EnvironmentChanges()) != 1 {
		t.Fatalf("environments: %+v", e.EnvironmentChanges())
	}
}
