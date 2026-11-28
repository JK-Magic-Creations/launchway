package engine

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/change"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// A change cleared during a freeze still waits for the freeze to end.
func TestClearedChangeStillWaitsForAFreeze(t *testing.T) {
	e, clk := newDeployEngine(t, windowEnv(nil, "required"))
	knownRange(t, e)
	addPeople(t, e, "ann", "bob")
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	c := theChange(t, e, id)
	now := clk.Now().UnixMilli()
	f, err := e.AddFreeze(FreezeRequest{StartsAt: now - 1000, EndsAt: now + 48*3600*1000, Reason: "Audit", Actor: "ada"})
	if err != nil {
		t.Fatal(err)
	}
	if d, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "bob"}, ""); err != nil || !d.Done {
		t.Fatalf("%+v %v", d, err)
	}
	want(t, statuses(t, e, id), "deploy-prod", "waiting")
	if c = theChange(t, e, id); c.State != store.ChangeScheduled {
		t.Fatalf("after the Clearance, in a freeze: %+v", c)
	}
	// An emergency that no administrator declared does not go through a freeze, whatever its type says.
	if _, err := e.Changes().Update(e.scope0(), c.ID, 1, func(x *store.Change) error { x.Type = store.ChangeTypeEmergency; return nil }); err != nil {
		t.Fatal(err)
	}
	if err := e.DeleteFreeze("frz_nowhere"); !errors.Is(err, ErrNotFound) {
		t.Fatal(err)
	}
	_ = f
	if _, err := e.DeclareEmergency(c.ID, "bob", false, "late"); !errors.Is(err, ErrForbidden) {
		t.Fatalf("an emergency from someone who is not an administrator: %v", err)
	}
	want(t, statuses(t, e, id), "deploy-prod", "waiting")
	got, err := e.DeclareEmergency(c.ID, "ada", true, "Payments are down")
	if err != nil || got.EmergencyBy != "ada" {
		t.Fatalf("%+v %v", got, err)
	}
	want(t, statuses(t, e, id), "deploy-prod", "queued")
}

// A calendar that cannot be told holds the Launch: an Environment this server does not know has no answer.
func TestUnknownEnvironmentHoldsFailClosed(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	if h, err := e.ChangeHold(store.Change{Environment: "nowhere"}); err == nil || h != nil {
		t.Fatalf("%+v %v", h, err)
	}
}

// For card data an Environment that is protected, or that does not say what it is, is production.
func TestCardDataTreatsProtectedAndUnnamedEnvironmentsAsProduction(t *testing.T) {
	for name, env := range map[string]Environment{
		"protected":      {Name: "blue", Protected: true, Change: "none"},
		"no tier at all": {Name: "blue", Change: "none"},
	} {
		if got := env.changeMode(true); got != change.ModeRequired {
			t.Errorf("%s: %s", name, got)
		}
		if got := env.changeMode(false); got != change.ModeNone {
			t.Errorf("%s without card data: %s", name, got)
		}
	}
	for name, env := range map[string]Environment{
		"named staging": {Name: "staging", Change: "none"},
		"said dev":      {Name: "blue", Tier: "dev", Change: "none"},
	} {
		if got := env.changeMode(true); got != change.ModeNone {
			t.Errorf("%s: %s", name, got)
		}
	}
}

// Commits that were not read whole: a standard change does not match, and card data holds the Clearance.
func TestUnknownCommitsHoldStandardChangesAndCardData(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	addPeople(t, e, "ann", "bob")
	setChangePolicy(t, e, change.Policy{Rules: []change.Rule{{Name: "Never", Weight: 10, When: `false`}}})
	if err := e.StoreChangeTemplates("lib", "c", []change.Template{{Name: "Anything", When: `true`}}); err != nil {
		t.Fatal(err)
	}
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	c := theChange(t, e, id)
	if c.Type != store.ChangeTypeNormal || c.Template != "" || c.Evidence.Facts.KnownRange || c.Evidence.Facts.RangeNote == "" {
		t.Fatalf("a standard change matched commits that were not read: %+v", c)
	}
	// A range read only in part is as good as unread.
	e2, _ := newDeployEngine(t, requiredEnv)
	e2.SetChangeRange(func(project, to, from string) (ChangeRange, bool) {
		return ChangeRange{Files: 1, Partial: true, Note: "more than 500 commits"}, true
	})
	t.Cleanup(func() { e2.SetChangeRange(nil) })
	id2 := createBy(t, e2, 2, "ann")
	build(t, e2, id2, "1.0.1")
	if c2 := theChange(t, e2, id2); c2.Evidence.Facts.KnownRange || !strings.Contains(c2.Evidence.Facts.RangeNote, "more than 500") {
		t.Fatalf("%+v", c2.Evidence.Facts)
	}
}

func TestCardDataClearanceWaitsForCommitsToBeRead(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	e.Inventory().UpsertComponent(e.scope0(), store.Component{ID: "cmp_shop", Kind: store.ComponentRepository, Name: "shop", Ref: "shop", Flight: "shop", Source: store.SourceBuiltin})
	e.Inventory().LinkComponent(e.scope0(), "cmp_shop", "payments", "manual", true)
	e.Inventory().UpsertService(e.scope0(), store.Service{Project: "payments", PCIScope: true, Source: store.SourceManual, UpdatedAt: 1})
	addPeople(t, e, "ann", "eve")
	id := createBy(t, e, 1, "ann")
	build(t, e, id, "1.0.0")
	c := theChange(t, e, id)
	if _, err := e.DecideChange(c.ID, true, ChangeDecider{Actor: "eve"}, ""); !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "not read whole") {
		t.Fatalf("a card-data change with unread commits was cleared: %v", err)
	}
	if _, err := e.DecideChange(c.ID, false, ChangeDecider{Actor: "eve"}, "not yet"); err != nil {
		t.Fatalf("refusing is always possible: %v", err)
	}
}

// An incident can be tied only to a change of its own Project that the person may read, and rolled back only by someone who
// may operate the change's Repository in its Environment.
func TestIncidentLinkAndRollbackAreCheckedAgainstTheChange(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	e.Inventory().UpsertComponent(e.scope0(), store.Component{ID: "cmp_shop", Kind: store.ComponentRepository, Name: "shop", Ref: "shop", Flight: "shop", Source: store.SourceBuiltin})
	e.Inventory().LinkComponent(e.scope0(), "cmp_shop", "storefront", "manual", true)
	r1 := shopDone(t, e, 1, "1.0.0", "c1")
	c1 := theChange(t, e, r1)
	if c1.Project != "storefront" {
		t.Fatalf("%+v", c1)
	}
	other, err := e.DeclareIncident(IncidentDeclaration{Project: "other", Repository: "shop", Environment: "prod", Title: "x", Actor: "ann"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.LinkIncident(other.ID, c1.ID, "ann", everyone); !errors.Is(err, ErrConflict) || !strings.Contains(err.Error(), "Project") {
		t.Fatalf("a change of another Project: %v", err)
	}
	n, _ := e.DeclareIncident(IncidentDeclaration{Project: "storefront", Repository: "shop", Environment: "prod", Title: "x", Actor: "ann"})
	if _, err := e.LinkIncident(n.ID, c1.ID, "ann", func(string) bool { return false }); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a change of a Repository the person may not read: %v", err)
	}
	if _, err := e.LinkIncident(n.ID, c1.ID, "ann", everyone); err != nil {
		t.Fatal(err)
	}
	r2 := shopDone(t, e, 2, "1.1.0", "c2")
	c2 := theChange(t, e, r2)
	n2, _ := e.DeclareIncident(IncidentDeclaration{Project: "storefront", Repository: "shop", Environment: "prod", Title: "y", Actor: "ann"})
	if _, err := e.LinkIncident(n2.ID, c2.ID, "ann", everyone); err != nil {
		t.Fatal(err)
	}
	if _, err := e.RollBackIncident(n2.ID, "ann", func(repo, env string) bool { return repo == "elsewhere" }); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a rollback by someone who may not operate the change's Repository: %v", err)
	}
	if _, err := e.RollBackIncident(n2.ID, "ann", nil); !errors.Is(err, ErrForbidden) {
		t.Fatalf("a rollback with no one's role: %v", err)
	}
	if _, err := e.RollBackIncident(n2.ID, "ann", mayRollBack); err != nil {
		t.Fatal(err)
	}
}

// A freeze holds a rollback too, unless an administrator asked for it with break-glass.
func TestFreezeRefusesARollbackUnlessBreakGlass(t *testing.T) {
	e, clk := newDeployEngine(t, prodEnv)
	shopDone(t, e, 1, "1.0.0", "c1")
	shopDone(t, e, 2, "1.1.0", "c2")
	now := clk.Now().UnixMilli()
	if _, err := e.AddFreeze(FreezeRequest{StartsAt: now - 1000, EndsAt: now + 24*3600*1000, Reason: "Audit", Actor: "ada"}); err != nil {
		t.Fatal(err)
	}
	sum, err := e.RequestRollback(RollbackRequest{Project: "shop", Environment: "prod", Actor: "ann", Reason: "checkout fails"})
	if err != nil {
		t.Fatal(err)
	}
	want(t, statuses(t, e, sum.ID), "rollback", "failed")
	if v := stepOf(t, e, sum.ID, "rollback"); !strings.Contains(v.Error, "freeze") || !strings.Contains(v.Error, "break-glass") {
		t.Fatalf("the step says %q", v.Error)
	}
	if lockRows(t, e) != 0 {
		t.Fatal("a refused rollback holds the lock")
	}
	sum, err = e.RequestRollback(RollbackRequest{Project: "shop", Environment: "prod", Actor: "ada", Reason: "checkout fails", BreakGlass: true})
	if err != nil {
		t.Fatal(err)
	}
	want(t, statuses(t, e, sum.ID), "rollback", "queued")
	child, err := e.Changes().ForStep(e.scope0(), sum.ID, "rollback")
	if err != nil || child.Type != store.ChangeTypeEmergency || child.EmergencyBy != "ada" {
		t.Fatalf("the rollback's own record: %+v %v", child, err)
	}
	_ = time.Second
}

// Only an address the provider vouched for names a person.
func TestOnlyVerifiedAddressesNameAuthors(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	if err := e.SignIn("vera", nil, Profile{Name: "Vera", Email: "vera@example.com", Verified: true}, "h1", 1, 1<<40, 0); err != nil {
		t.Fatal(err)
	}
	if err := e.SignIn("una", nil, Profile{Name: "Una", Email: "una@example.com", Verified: false}, "h2", 1, 1<<40, 0); err != nil {
		t.Fatal(err)
	}
	got, err := e.Changes().PeopleByEmail(e.scope0(), []string{"VERA@example.com", "una@example.com"})
	if err != nil || len(got) != 1 || got["vera@example.com"] != "vera" {
		t.Fatalf("%v %v", got, err)
	}
	// Signing in again with an address nobody vouched for takes the vouching away.
	if err := e.SignIn("vera", nil, Profile{Email: "vera@example.com", Verified: false}, "h3", 2, 1<<40, 0); err != nil {
		t.Fatal(err)
	}
	if got, _ := e.Changes().PeopleByEmail(e.scope0(), []string{"vera@example.com"}); len(got) != 0 {
		t.Fatalf("%v", got)
	}
}

// Standard changes are pinned to a full commit id: a tag can be moved.
func TestTemplatesArePinnedToACommit(t *testing.T) {
	e, _ := newDeployEngine(t, requiredEnv)
	if err := e.SetChangePolicy(change.Policy{Templates: &change.TemplateSource{Library: "org", Version: "v1"}}, "ada"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("a tag: %v", err)
	}
	if err := e.SetChangePolicy(change.Policy{Templates: &change.TemplateSource{Library: "org", Version: strings.Repeat("a", 40)}}, "ada"); err != nil {
		t.Fatal(err)
	}
}
