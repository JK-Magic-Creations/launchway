package engine

import (
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

func changesOf(t *testing.T, e *Engine) []store.Change {
	t.Helper()
	cs, err := e.Changes().List(e.scope0(), store.ChangeListFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return cs
}

// A Launch to production in a small install, with one person and nothing set up, still goes: it makes a receipt and
// does not wait.
func TestProductionLaunchMakesAReceiptAndDoesNotWait(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	id := createShop(t, e, shopPipeline, 1)
	build(t, e, id, "1.4.2")
	want(t, statuses(t, e, id), "deploy-prod", "queued") // no wait: the deployment is open

	cs := changesOf(t, e)
	if len(cs) != 1 {
		t.Fatalf("changes: %+v", cs)
	}
	c := cs[0]
	if c.Repository != "shop" || c.Project != "" || c.Environment != "prod" || c.Tier != "production" || c.Version != "1.4.2" || c.RunID != id || c.StepID != "deploy-prod" ||
		!c.Receipt || c.Mode != "required" || c.State != store.ChangeImplementing || c.Type != store.ChangeTypeNormal || c.Provider != "builtin" ||
		c.DeploymentID == "" || c.CommitSHA != "0000000000000000000000000000000000000001" || c.Summary == "" {
		t.Fatalf("change: %+v", c)
	}
	if evs, _ := e.Changes().Events(e.scope0(), c.ID); len(evs) == 0 || evs[0].Kind != "opened" {
		t.Fatalf("timeline: %+v", evs)
	}

	// The deployment goes on and closes: so does the change.
	applied(t, e, leaseDeploy(t, e, deployer), "c1")
	observe(t, e, deployer, watchOf(t, e, deployer, "deploy-prod"), healthy(true))
	ok(t, e, take(t, e), nil) // smoke
	c, err := e.Changes().Get(e.scope0(), c.ID)
	if err != nil || c.State != store.ChangeClosedSuccess || c.Result != store.ChangeResultSucceeded || c.ClosedAt == 0 {
		t.Fatalf("closed change: %+v, %v", c, err)
	}
	if got := changesOf(t, e); len(got) != 1 {
		t.Fatalf("a second record appeared: %+v", got)
	}
}

// A Launch is a change of the Project its Repository sits in.
func TestChangeBelongsToTheProjectOfItsRepository(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	inv, sc := e.Inventory(), e.scope0()
	if err := inv.UpsertComponent(sc, store.Component{ID: "cmp_shop", Kind: store.ComponentRepository, Name: "shop", Ref: "shop", Flight: "shop", Source: store.SourceBuiltin}); err != nil {
		t.Fatal(err)
	}
	if err := inv.LinkComponent(sc, "cmp_shop", "storefront", "manual", true); err != nil {
		t.Fatal(err)
	}
	id := createShop(t, e, shopPipeline, 1)
	build(t, e, id, "1.0.0")
	cs := changesOf(t, e)
	if len(cs) != 1 || cs[0].Project != "storefront" || cs[0].Repository != "shop" || cs[0].ComponentID != "cmp_shop" {
		t.Fatalf("changes: %+v", cs)
	}
	links, _ := inv.Changes(sc, "storefront", 0, 0)
	if len(links) != 1 || links[0].ID != cs[0].ID {
		t.Fatalf("the Project's page does not show it: %+v", links)
	}
}

// A rolled back Launch closes its change as rolled back, and the next change knows the service has failed.
func TestRolledBackLaunchClosesItsChange(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	first := createShop(t, e, shopPipeline, 1)
	deployToHealthy(t, e, first, "1.0.0", "c1")
	ok(t, e, take(t, e), nil)
	id := createShop(t, e, shopPipeline, 2)
	deployToHealthy(t, e, id, "1.1.0", "c2")
	fail(t, e, take(t, e)) // smoke fails
	j := leaseDeploy(t, e, deployer)
	if err := e.Finish(e.LiveScope(), j.LeaseID, Result{Outcome: "succeeded", Deploy: &DeployFacts{Commit: "c2", Revert: "r2", Reverted: true, Changed: true}}); err != nil {
		t.Fatal(err)
	}
	observe(t, e, deployer, watchOf(t, e, deployer, "rollback-prod"), healthy(true))
	var rolled *store.Change
	for _, c := range changesOf(t, e) {
		if c.RunID == id {
			rolled = &c
		}
	}
	if rolled == nil || rolled.State != store.ChangeClosedRolledBack || rolled.Result != store.ChangeResultRolledBack || rolled.PreviousVersion != "1.0.0" || rolled.BackOut == "" {
		t.Fatalf("rolled back change: %+v", rolled)
	}
	f, err := e.Changes().Failures(e.scope0(), "", "shop", 0)
	if err != nil || f.Changes != 2 || f.Failed != 1 {
		t.Fatalf("failure counts: %+v, %v", f, err)
	}
}

// What an Environment says decides whether a Launch makes a record at all.
func TestChangeSettingDecidesWhetherARecordIsMade(t *testing.T) {
	for name, env := range map[string]Environment{
		"staging tier": {Name: "prod", Target: "cluster-a", Projects: []string{"shop"}, Tier: "staging"},
		"none":         {Name: "prod", Target: "cluster-a", Projects: []string{"shop"}, Change: "none"},
		"dev by name":  {Name: "prod", Target: "cluster-a", Projects: []string{"shop"}, Tier: "dev", Change: ""},
	} {
		t.Run(name, func(t *testing.T) {
			e, _ := newDeployEngine(t, []Environment{env})
			id := createShop(t, e, shopPipeline, 1)
			build(t, e, id, "1.0.0")
			want(t, statuses(t, e, id), "deploy-prod", "queued")
			if cs := changesOf(t, e); len(cs) != 0 {
				t.Fatalf("a record was made: %+v", cs)
			}
		})
	}
	// Below production, record asks for one.
	e, _ := newDeployEngine(t, []Environment{{Name: "prod", Target: "cluster-a", Projects: []string{"shop"}, Tier: "staging", Change: "record"}})
	id := createShop(t, e, shopPipeline, 1)
	build(t, e, id, "1.0.0")
	if cs := changesOf(t, e); len(cs) != 1 || cs[0].Tier != "staging" {
		t.Fatalf("changes: %+v", cs)
	}
}

// A Project in card-data scope is always required in production, whatever the Environment says. (The wait itself comes
// with the Clearance: here the record says its mode.)
func TestCardDataScopeForcesRequiredInProduction(t *testing.T) {
	e, _ := newDeployEngine(t, []Environment{{Name: "prod", Target: "cluster-a", Projects: []string{"shop"}, Change: "none"}})
	if err := e.Inventory().UpsertComponent(e.scope0(), store.Component{ID: "cmp_shop", Kind: store.ComponentRepository, Name: "shop", Ref: "shop", Flight: "shop", Source: store.SourceBuiltin}); err != nil {
		t.Fatal(err)
	}
	if err := e.Inventory().LinkComponent(e.scope0(), "cmp_shop", "payments", "manual", true); err != nil {
		t.Fatal(err)
	}
	if err := e.Inventory().UpsertService(e.scope0(), store.Service{Project: "payments", PCIScope: true, Source: store.SourceManual, UpdatedAt: 1}); err != nil {
		t.Fatal(err)
	}
	id := createShop(t, e, shopPipeline, 1)
	build(t, e, id, "1.0.0")
	cs := changesOf(t, e)
	if len(cs) != 1 || cs[0].Mode != "required" {
		t.Fatalf("changes: %+v", cs)
	}
}

// A Launch that never opened a deployment cancels its record.
func TestLaunchThatDoesNotStartLeavesNoOpenChange(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	id := createShop(t, e, shopPipeline, 1)
	build(t, e, id, "1.0.0")
	if err := e.Cancel(e.LiveScope(), id, "test"); err != nil {
		t.Fatal(err)
	}
	for _, c := range changesOf(t, e) {
		if store.ChangeOpen(c.State) && c.DeploymentID == "" {
			t.Fatalf("an open change with no Launch: %+v", c)
		}
	}
}

// The records are a Base's own: the same ids in two Organizations are two things, and one asking for the other's learns
// what an empty Organization would tell it.
func TestChangeRecordsAreWalledPerBase(t *testing.T) {
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	cs := e.Changes()
	for _, sc := range []store.Scope{tb.a, tb.b} {
		if ok, err := cs.Insert(sc, store.Change{ID: "chg_1", Project: "shop", State: store.ChangeImplementing, Summary: "in " + string(sc.ID()), CreatedAt: 5}); err != nil || !ok {
			t.Fatalf("insert: %v %v", ok, err)
		}
	}
	if err := e.Inventory().AddChange(tb.a, store.ChangeLink{ID: "chg_link", Project: "shop", ExternalID: "CHG1", CreatedAt: 6}); err != nil {
		t.Fatal(err)
	}
	a, _ := cs.Get(tb.a, "chg_1")
	b, _ := cs.Get(tb.b, "chg_1")
	if a.Summary == b.Summary {
		t.Fatalf("one change in two Organizations: %+v %+v", a, b)
	}
	_, got := cs.Get(tb.b, "chg_link")
	_, control := cs.Get(tb.c, "chg_link")
	sameError(t, "a change that is in another Organization", got, control)
	if list, _ := cs.List(tb.c, store.ChangeListFilter{}); len(list) != 0 {
		t.Errorf("an empty Organization sees changes: %+v", list)
	}
	if _, err := cs.Update(tb.c, "chg_1", 9, func(c *store.Change) error { c.State = store.ChangeCancelled; return nil }); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("another Organization changed a change: %v", err)
	}
	if evs, _ := cs.Events(tb.c, "chg_1"); len(evs) != 0 {
		t.Errorf("events leaked: %+v", evs)
	}
	if links, _ := e.Inventory().Changes(tb.b, "shop", 0, 0); len(links) != 1 || links[0].ID != "chg_1" {
		t.Errorf("B's links: %+v", links)
	}
}

// Schema 80 copies the links of the old table into the new one, and the old API reads them from there.
func TestSchema80CopiesTheOldChangeLinks(t *testing.T) {
	addr, clk := testdb.Empty(t), newClock()
	old := mustOpenAs(t, addr, clk, schemaChangesIncidents, &syncBuffer{})
	if _, err := old.db.Exec(`INSERT INTO inventory_changes(base_id, id, external_id, project, component_id, deployment_id, run_id, summary, state, approved_by, source, created_by, created_at)
		VALUES('bs_default','chg_old','CHG0042','shop','cmp_1','dep_1','run_1','Move the database','approved','Dee says so','servicenow','dee',1700)`); err != nil {
		t.Fatal(err)
	}
	if _, err := old.db.Exec(`INSERT INTO inventory_changes(base_id, id, external_id, project, summary, state, source, created_by, created_at)
		VALUES('bs_default','chg_blank','CHG0043','shop','No state given','','manual','dee',1800)`); err != nil {
		t.Fatal(err)
	}
	old.Close()
	e := openDeploy(t, addr, clk, nil)
	links, err := e.Inventory().Changes(e.scope0(), "shop", 0, 0)
	if err != nil || len(links) != 2 {
		t.Fatalf("links: %+v, %v", links, err)
	}
	l := links[1] // newest first
	if l.ID != "chg_old" || l.ExternalID != "CHG0042" || l.Summary != "Move the database" || l.ApprovedBy != "Dee says so" || l.Source != "servicenow" || l.CreatedBy != "dee" || l.CreatedAt != 1700 {
		t.Fatalf("link: %+v", l)
	}
	c, err := e.Changes().Get(e.scope0(), "chg_old")
	if err != nil || c.State != "approved" || c.Source != store.ChangeSourceLink || c.DeploymentID != "dep_1" {
		t.Fatalf("change: %+v, %v", c, err)
	}
	if b, err := e.Changes().Get(e.scope0(), "chg_blank"); err != nil || b.State != store.ChangeRecorded {
		t.Fatalf("a link with no state is recorded: %+v, %v", b, err)
	}
	// The failure rate counts only changes a Launch made.
	if f, _ := e.Changes().Failures(e.scope0(), "", "shop", 0); f.Changes != 0 {
		t.Fatalf("a link was counted as a Launch: %+v", f)
	}
}
