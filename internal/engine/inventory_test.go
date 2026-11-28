package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// The inventory's tables are Base tables: the same names in two Bases are two things, and one Base asking for the
// other's thing is told what a Base with nothing in it is told.
func TestInventoryIsolationBetweenBases(t *testing.T) {
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	inv := e.Inventory()
	for _, c := range []struct {
		sc    store.Scope
		owner string
	}{{tb.a, "alice"}, {tb.b, "bob"}} {
		if err := inv.UpsertService(c.sc, store.Service{Project: "shop", Owner: c.owner, Source: store.SourceManual, UpdatedAt: 1}); err != nil {
			t.Fatal(err)
		}
		if err := inv.UpsertComponent(c.sc, store.Component{ID: "cmp_1", Kind: store.ComponentRepository, Name: "shop-api", Ref: "shop-api", Flight: "shop-api", Source: store.SourceBuiltin}); err != nil {
			t.Fatal(err)
		}
		if err := inv.LinkComponent(c.sc, "cmp_1", "shop", "manual", true); err != nil {
			t.Fatal(err)
		}
	}
	if err := inv.SetAllowedEnvironments(tb.a, "cmp_1", []string{"staging"}); err != nil {
		t.Fatal(err)
	}
	a, _ := inv.Service(tb.a, "shop")
	b, _ := inv.Service(tb.b, "shop")
	if a.Owner != "alice" || b.Owner != "bob" {
		t.Fatalf("the same Project name is two Projects: %+v %+v", a, b)
	}
	// B has no rules, so nothing is refused there; A refuses production.
	if why, _ := inv.DeployRefusal(tb.b, "shop-api", "production"); why != "" {
		t.Errorf("another Base's rule limited this one: %q", why)
	}
	if why, _ := inv.DeployRefusal(tb.a, "shop-api", "production"); !strings.Contains(why, "staging") {
		t.Errorf("A's rule was not applied: %q", why)
	}
	if err := inv.UpsertService(tb.b, store.Service{Project: "only-b", Source: store.SourceManual}); err != nil {
		t.Fatal(err)
	}
	_, got := inv.Service(tb.a, "only-b")
	_, control := inv.Service(tb.c, "only-b")
	sameError(t, "a Project that is in another Base", got, control)
	cs, _ := inv.Components(tb.c, "")
	if len(cs) != 0 {
		t.Errorf("an empty Base sees components: %+v", cs)
	}
	if err := inv.DeleteComponent(tb.c, "cmp_1"); err == nil {
		t.Errorf("a Base deleted another's component")
	}
	if c, err := inv.Component(tb.b, "cmp_1"); err != nil || len(c.Allowed) != 0 {
		t.Errorf("B's component changed with A's rules: %+v %v", c, err)
	}
}

// With no rules at all a Launch is never refused; a component without rules of its own is not limited either.
func TestInventoryDeployRulesAreOffWithoutRules(t *testing.T) {
	e, _ := newEngine(t)
	inv, sc := e.Inventory(), e.InventoryScope()
	if why := e.inventoryRefusal("shop-api", "production"); why != "" {
		t.Fatalf("no rules: %q", why)
	}
	for _, id := range []string{"c1", "c2"} {
		if err := inv.UpsertComponent(sc, store.Component{ID: id, Kind: store.ComponentRepository, Name: id, Ref: id, Flight: id, Source: store.SourceBuiltin}); err != nil {
			t.Fatal(err)
		}
	}
	if err := inv.SetAllowedEnvironments(sc, "c1", []string{"staging", "prod-*"}); err != nil {
		t.Fatal(err)
	}
	if why := e.inventoryRefusal("c2", "production"); why != "" {
		t.Errorf("a component without rules was limited: %q", why)
	}
	if why := e.inventoryRefusal("c1", "prod-eu"); why != "" {
		t.Errorf("a pattern in the rule did not match: %q", why)
	}
	if why := e.inventoryRefusal("c1", "production"); !strings.Contains(why, "prod-*, staging") {
		t.Errorf("want a clear refusal naming the allowed environments, got %q", why)
	}
	_ = context.Background()
}

// A Launch to an environment the component may not use fails at the deploy step with a message that names where it
// may go; a Launch to an allowed one goes on as it always did.
func TestLaunchIsRefusedForAnEnvironmentTheComponentMayNotUse(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	if err := e.Inventory().UpsertComponent(e.InventoryScope(), store.Component{ID: "cmp_shop", Kind: store.ComponentRepository, Name: "shop", Ref: "shop", Flight: "shop", Source: store.SourceBuiltin}); err != nil {
		t.Fatal(err)
	}
	if err := e.Inventory().SetAllowedEnvironments(e.InventoryScope(), "cmp_shop", []string{"staging"}); err != nil {
		t.Fatal(err)
	}
	id := createShop(t, e, shopPipeline, 1)
	build(t, e, id, "1.4.2")
	v := stepOf(t, e, id, "deploy-prod")
	if v.Status != "failed" || !strings.Contains(v.Error, "may launch only to staging") || !strings.Contains(v.Error, "prod is not one of them") {
		t.Fatalf("the deploy step should fail with the rule's words: %q %q", v.Status, v.Error)
	}
	noDeploy(t, e, deployer)

	// With the environment allowed, the same pipeline gets its deploy action.
	if err := e.Inventory().SetAllowedEnvironments(e.InventoryScope(), "cmp_shop", []string{"staging", "prod"}); err != nil {
		t.Fatal(err)
	}
	id2 := createShop(t, e, shopPipeline, 2)
	build(t, e, id2, "1.4.3")
	want(t, statuses(t, e, id2), "deploy-prod", "queued")
}

// The guard fails closed: when the rules cannot be read, a Launch is held back and says why, rather than going through.
func TestLaunchIsHeldBackWhenTheRulesCannotBeRead(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	if err := e.Inventory().UpsertComponent(e.InventoryScope(), store.Component{ID: "cmp_shop", Kind: store.ComponentRepository, Name: "shop", Ref: "shop", Flight: "shop", Source: store.SourceBuiltin}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.db.Exec(`DROP TABLE component_environments`); err != nil {
		t.Fatal(err)
	}
	if why := e.inventoryRefusal("shop", "prod"); !strings.Contains(why, "could not be read") {
		t.Fatalf("a broken guard let the Launch through: %q", why)
	}
	id := createShop(t, e, shopPipeline, 1)
	build(t, e, id, "1.4.2")
	if v := stepOf(t, e, id, "deploy-prod"); v.Status != "failed" || !strings.Contains(v.Error, "held back") {
		t.Fatalf("%q %q", v.Status, v.Error)
	}
}

// A rollback goes through the same allowed-to-launch check as a Launch.
func TestRollbackIsRefusedForAnEnvironmentTheComponentMayNotUse(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	if err := e.Inventory().UpsertComponent(e.InventoryScope(), store.Component{ID: "cmp_shop", Kind: store.ComponentRepository, Name: "shop", Ref: "shop", Flight: "shop", Source: store.SourceBuiltin}); err != nil {
		t.Fatal(err)
	}
	if err := e.Inventory().SetAllowedEnvironments(e.InventoryScope(), "cmp_shop", []string{"staging"}); err != nil {
		t.Fatal(err)
	}
	if _, err := e.RollbackPlan("shop", "prod", ""); err == nil || !strings.Contains(err.Error(), "may launch only to staging") {
		t.Fatalf("a rollback to a place the component may not launch to: %v", err)
	}
}
