package engine

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/change"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

func incidentsOf(t *testing.T, e *Engine) []store.IncidentRecord {
	t.Helper()
	ns, err := e.Incidents().List(e.scope0(), store.IncidentFilter{})
	if err != nil {
		t.Fatal(err)
	}
	return ns
}

func failVerification(t *testing.T, e *Engine, clk *clock) string {
	t.Helper()
	id := createShop(t, e, verifiedCanary, 1)
	toPause(t, e, id)
	j := leaseVerify(t, e)
	report(t, e, clk, j, 0, 0.003, 0.003)
	report(t, e, clk, j, 1, 0.042, 0.003)
	report(t, e, clk, j, 2, 0.044, 0.003)
	if err := e.Finish(e.LiveScope(), j.LeaseID, Result{Outcome: "succeeded", Verify: &VerifyResult{}}); err != nil {
		t.Fatal(err)
	}
	return id
}

// A failed verification opens an incident on its own: a draft, tied to its own change at full score, severity by tier.
func TestFailedVerificationOpensADraftIncident(t *testing.T) {
	e, clk, _ := newVerifyEngine(t, prodEnv)
	id := failVerification(t, e, clk)
	c := theChange(t, e, id)
	ns := incidentsOf(t, e)
	if len(ns) != 1 {
		t.Fatalf("incidents: %+v", ns)
	}
	n := ns[0]
	if !n.Draft || n.Source != store.IncidentFromVerification || n.State != store.IncidentOpen || n.Severity != "P2" || n.ChangeID != c.ID || n.DeploymentID != c.DeploymentID ||
		n.Repository != "shop" || n.Environment != "prod" || !strings.Contains(n.Detail, "error-rate") {
		t.Fatalf("incident: %+v", n)
	}
	links, _ := e.Incidents().Links(e.scope0(), n.ID)
	if len(links) != 1 || links[0].ChangeID != c.ID || links[0].Score != 100 || links[0].State != store.LinkConfirmed || links[0].DecidedBy != "launchway" {
		t.Fatalf("links: %+v", links)
	}
	// It is on the Project's page, as a draft.
	e.Inventory().UpsertService(e.scope0(), store.Service{Project: "storefront", Source: store.SourceManual, UpdatedAt: 1})
	// Said twice, it is one incident.
	e.incidentFromChange(c, store.IncidentFromVerification, "again", clk.Now().UnixMilli())
	if got := incidentsOf(t, e); len(got) != 1 {
		t.Fatalf("a second incident for the same signal: %+v", got)
	}
	// A second signal agrees: the draft is real.
	if _, err := e.ChangeWatchBreach(c.DeploymentID, "error rate stays high"); err != nil {
		t.Fatal(err)
	}
	if got := incidentsOf(t, e); len(got) != 1 || got[0].Draft {
		t.Fatalf("after the second signal: %+v", got)
	}
	// A person may confirm a draft, once.
	if _, err := e.ConfirmIncident(n.ID, "ann"); !errors.Is(err, ErrConflict) {
		t.Fatalf("confirming what is no draft: %v", err)
	}
}

func TestAPersonConfirmsADraft(t *testing.T) {
	e, clk, _ := newVerifyEngine(t, prodEnv)
	failVerification(t, e, clk)
	n := incidentsOf(t, e)[0]
	got, err := e.ConfirmIncident(n.ID, "ann")
	if err != nil || got.Draft {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := e.ConfirmIncident("inc_nowhere", "ann"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("%v", err)
	}
	if k := incidentKinds(t, e, n.ID); k[len(k)-1] != "confirmed" {
		t.Fatalf("timeline: %v", k)
	}
}

func incidentKinds(t *testing.T, e *Engine, id string) []string {
	t.Helper()
	evs, err := e.Incidents().Events(e.scope0(), id)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, ev := range evs {
		out = append(out, ev.Kind)
	}
	return out
}

// A declared incident gets a suggested cause: one change just before is a strong suggestion that a person confirms; two close
// together are only candidates.
func TestDeclaredIncidentSuggestsItsLikelyCause(t *testing.T) {
	e, clk := newDeployEngine(t, prodEnv)
	shopDone(t, e, 1, "1.0.0", "c1")
	clk.Add(10 * time.Minute)
	n, err := e.DeclareIncident(IncidentDeclaration{Repository: "shop", Environment: "prod", Title: "Checkout returns 500", Severity: "P1", Actor: "ann"})
	if err != nil || n.Draft || n.State != store.IncidentOpen || n.ChangeID != "" || n.Severity != "P1" {
		t.Fatalf("incident: %+v %v", n, err)
	}
	links, _ := e.Incidents().Links(e.scope0(), n.ID)
	c1 := changesOf(t, e)[0]
	if len(links) != 1 || links[0].ChangeID != c1.ID || !links[0].Strong || links[0].State != store.LinkSuggested {
		t.Fatalf("links: %+v", links)
	}
	if n.ChangeID != "" {
		t.Fatal("a suggestion was confirmed without a person")
	}
	if c, _ := e.Changes().Get(e.scope0(), c1.ID); c.Result == store.ChangeResultCausedIssue {
		t.Fatalf("the change was marked before a person confirmed: %+v", c)
	}
	// The person confirms: the change counts as a failure.
	n, err = e.LinkIncident(n.ID, c1.ID, "ann", everyone)
	if err != nil || n.ChangeID != c1.ID {
		t.Fatalf("link: %+v %v", n, err)
	}
	if c, _ := e.Changes().Get(e.scope0(), c1.ID); c.Result != store.ChangeResultCausedIssue || c.State != store.ChangeClosedFailed {
		t.Fatalf("the change after the link: %+v", c)
	}
	f, _ := e.Changes().Failures(e.scope0(), "", "shop", 0)
	if f.Changes != 1 || f.Failed != 1 {
		t.Fatalf("failure counts: %+v", f)
	}
	// Two changes within two hours: neither is strong.
	shopDone(t, e, 2, "1.1.0", "c2")
	clk.Add(5 * time.Minute)
	n2, _ := e.DeclareIncident(IncidentDeclaration{Repository: "shop", Environment: "prod", Title: "Slow again", Actor: "ann"})
	links, _ = e.Incidents().Links(e.scope0(), n2.ID)
	if len(links) != 2 {
		t.Fatalf("links: %+v", links)
	}
	for _, l := range links {
		if l.Strong {
			t.Fatalf("a guess between two changes was strong: %+v", links)
		}
	}
}

func TestAutoConfirmIsOptInAndOnlyForAStrongLink(t *testing.T) {
	e, clk := newDeployEngine(t, prodEnv)
	setChangePolicy(t, e, change.Policy{AutoConfirmIncidents: true})
	shopDone(t, e, 1, "1.0.0", "c1")
	clk.Add(10 * time.Minute)
	n, err := e.DeclareIncident(IncidentDeclaration{Repository: "shop", Environment: "prod", Title: "Checkout returns 500", Actor: "ann"})
	if err != nil {
		t.Fatal(err)
	}
	c1 := changesOf(t, e)[0]
	if n.ChangeID != c1.ID {
		t.Fatalf("a strong link was not confirmed: %+v", n)
	}
	links, _ := e.Incidents().Links(e.scope0(), n.ID)
	if len(links) != 1 || links[0].State != store.LinkConfirmed || links[0].DecidedBy != "launchway" {
		t.Fatalf("links: %+v", links)
	}
	// With two changes close together nothing is confirmed, switch or no switch.
	shopDone(t, e, 2, "1.1.0", "c2")
	clk.Add(time.Minute)
	n2, _ := e.DeclareIncident(IncidentDeclaration{Repository: "shop", Environment: "prod", Title: "Again", Actor: "ann"})
	if n2.ChangeID != "" {
		t.Fatalf("an unsure link was confirmed: %+v", n2)
	}
}

func TestIncidentRefusals(t *testing.T) {
	e, clk := newDeployEngine(t, prodEnv)
	shopDone(t, e, 1, "1.0.0", "c1")
	c1 := changesOf(t, e)[0]
	for name, d := range map[string]IncidentDeclaration{
		"no title":    {Repository: "shop", Actor: "a"},
		"no subject":  {Title: "x", Actor: "a"},
		"bad level":   {Repository: "shop", Title: "x", Severity: "urgent", Actor: "a"},
		"long title":  {Repository: "shop", Title: strings.Repeat("x", 301), Actor: "a"},
		"long detail": {Repository: "shop", Title: "x", Detail: strings.Repeat("x", 4001), Actor: "a"},
	} {
		if _, err := e.DeclareIncident(d); !errors.Is(err, ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	clk.Add(time.Hour)
	n, _ := e.DeclareIncident(IncidentDeclaration{Repository: "shop", Environment: "prod", Title: "x", Actor: "a"})
	// A change of another Repository cannot have caused it; nor can one launched after it opened.
	other, _ := e.Changes().Insert(e.scope0(), store.Change{ID: "chg_web", Repository: "web", Environment: "prod", DeploymentID: "dep_w", State: store.ChangeClosedSuccess, CreatedAt: 1})
	_ = other
	if _, err := e.LinkIncident(n.ID, "chg_web", "ann", everyone); !errors.Is(err, ErrConflict) {
		t.Errorf("a change of another Repository: %v", err)
	}
	e.Changes().Insert(e.scope0(), store.Change{ID: "chg_later", Repository: "shop", Environment: "prod", DeploymentID: "dep_l", State: store.ChangeClosedSuccess, CreatedAt: n.OpenedAt + 1000})
	if _, err := e.LinkIncident(n.ID, "chg_later", "ann", everyone); !errors.Is(err, ErrConflict) {
		t.Errorf("a change made after the incident: %v", err)
	}
	e.Changes().Insert(e.scope0(), store.Change{ID: "chg_link", Repository: "", Project: "x", State: store.ChangeRecorded, Source: store.ChangeSourceLink, CreatedAt: 1})
	if _, err := e.LinkIncident(n.ID, "chg_link", "ann", everyone); !errors.Is(err, ErrConflict) {
		t.Errorf("a link kept elsewhere: %v", err)
	}
	if _, err := e.LinkIncident(n.ID, "chg_nowhere", "ann", everyone); !errors.Is(err, ErrNotFound) {
		t.Errorf("a change that is not there: %v", err)
	}
	if _, err := e.LinkIncident(n.ID, c1.ID, "ann", everyone); err != nil {
		t.Errorf("the right change: %v", err)
	}
	// States go one way.
	if _, err := e.MitigateIncident(n.ID, "ann"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.MitigateIncident(n.ID, "ann"); !errors.Is(err, ErrConflict) {
		t.Errorf("mitigated twice: %v", err)
	}
	if _, err := e.ResolveIncident(n.ID, "ann", "rolled forward"); err != nil {
		t.Fatal(err)
	}
	if _, err := e.ResolveIncident(n.ID, "ann", ""); !errors.Is(err, ErrConflict) {
		t.Errorf("resolved twice: %v", err)
	}
}

// The time to restore is from the incident opening to its resolution; drafts are left out; with nothing resolved there is no
// figure.
func TestTimeToRestoreOfResolvedIncidents(t *testing.T) {
	e, clk := newDeployEngine(t, nil)
	if r, err := e.RestoreMeasures("", 90); err != nil || r.Available {
		t.Fatalf("nothing resolved, and still a figure: %+v %v", r, err)
	}
	for i, mins := range []int{10, 50} {
		n, err := e.DeclareIncident(IncidentDeclaration{Project: "storefront", Title: "x", Actor: "ann"})
		if err != nil {
			t.Fatal(err)
		}
		clk.Add(time.Duration(mins) * time.Minute)
		if _, err := e.ResolveIncident(n.ID, "ann", ""); err != nil {
			t.Fatal(err)
		}
		_ = i
	}
	// A draft that was resolved was not an incident.
	e.Incidents().Insert(e.scope0(), store.IncidentRecord{ID: "inc_draft", Project: "storefront", Title: "noise", Draft: true, State: store.IncidentResolved, OpenedAt: 1, ResolvedAt: 2, Source: "verification"})
	r, err := e.RestoreMeasures("storefront", 90)
	if err != nil || !r.Available || r.Incidents != 2 || r.MeanMinutes != 30 || r.MedianMinutes != 30 {
		t.Fatalf("%+v %v", r, err)
	}
}

// One tap rolls back to before the change that caused the incident, when that change is what the Environment runs now; it is
// never done on its own, and not offered when it would undo something else.
func TestRollbackIsOneTapAndNeverAutomatic(t *testing.T) {
	e, clk := newDeployEngine(t, prodEnv)
	shopDone(t, e, 1, "1.0.0", "c1")
	r2 := shopDone(t, e, 2, "1.1.0", "c2")
	c2 := theChange(t, e, r2)
	_ = clk
	n, err := e.DeclareIncident(IncidentDeclaration{Repository: "shop", Environment: "prod", Title: "Checkout returns 500", Actor: "ann"})
	if err != nil {
		t.Fatal(err)
	}
	// Declared, with a likely cause suggested, and nothing rolled back by itself.
	var runs int
	_ = e.db.QueryRow(`SELECT COUNT(*) FROM runs WHERE event = 'rollback'`).Scan(&runs)
	if runs != 0 {
		t.Fatalf("a rollback was started without a person: %d", runs)
	}
	offer := e.IncidentRollback(n)
	if offer.Available && offer.Change != c2.ID {
		t.Fatalf("offer for the wrong change: %+v", offer)
	}
	// Not offered while nothing is tied (two changes are close: no strong suggestion).
	if offer.Available {
		t.Fatalf("offered with no cause confirmed and no strong suggestion: %+v", offer)
	}
	if _, err := e.LinkIncident(n.ID, c2.ID, "ann", everyone); err != nil {
		t.Fatal(err)
	}
	n, _ = e.Incidents().Get(e.scope0(), n.ID)
	offer = e.IncidentRollback(n)
	if !offer.Available || offer.FromVersion != "1.1.0" || offer.ToVersion != "1.0.0" || offer.Environment != "prod" || offer.Risk == "" {
		t.Fatalf("offer: %+v", offer)
	}
	sum, err := e.RollBackIncident(n.ID, "ann", mayRollBack)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(sum.Message, "Incident "+n.ID) {
		t.Fatalf("the rollback's reason does not name the incident: %q", sum.Message)
	}
	if k := incidentKinds(t, e, n.ID); k[len(k)-1] != "rollback_requested" {
		t.Fatalf("timeline: %v", k)
	}
	// Once the rollback has run, that change is not what the Environment runs.
	finishRollback(t, e, "rv1")
	if offer := e.IncidentRollback(n); offer.Available || !strings.Contains(offer.Why, "not what") {
		t.Fatalf("offered after the rollback: %+v", offer)
	}
	if _, err := e.RollBackIncident(n.ID, "ann", mayRollBack); !errors.Is(err, ErrConflict) {
		t.Fatalf("a second rollback: %v", err)
	}
}

// An incident with nothing tied to it offers nothing.
func TestNoRollbackOfferWithoutACause(t *testing.T) {
	e, _ := newDeployEngine(t, prodEnv)
	n, _ := e.DeclareIncident(IncidentDeclaration{Project: "storefront", Title: "x", Actor: "ann"})
	if o := e.IncidentRollback(n); o.Available || o.Why == "" {
		t.Fatalf("%+v", o)
	}
	if _, err := e.RollBackIncident(n.ID, "ann", mayRollBack); !errors.Is(err, ErrConflict) {
		t.Fatalf("%v", err)
	}
}

// Incidents are a Base's own.
func TestIncidentsAreWalledPerBase(t *testing.T) {
	e := openMulti(t, testdb.New(t), newClock())
	tb := newTwoBases(t, e)
	is := e.Incidents()
	for _, sc := range []store.Scope{tb.a, tb.b} {
		if ok, err := is.Insert(sc, store.IncidentRecord{ID: "inc_1", Project: "shop", Repository: "shop-api", Title: "in " + string(sc.ID()), OpenedAt: 5}); err != nil || !ok {
			t.Fatalf("%v %v", ok, err)
		}
	}
	if err := is.SetLink(tb.a, "inc_1", store.IncidentLink{ChangeID: "chg_1", Score: 90, State: store.LinkSuggested}); err != nil {
		t.Fatal(err)
	}
	if err := is.AddEvent(tb.a, "inc_1", store.ChangeEvent{At: 6, Kind: "opened"}); err != nil {
		t.Fatal(err)
	}
	a, _ := is.Get(tb.a, "inc_1")
	b, _ := is.Get(tb.b, "inc_1")
	if a.Title == b.Title {
		t.Fatalf("one incident in two Organizations: %+v %+v", a, b)
	}
	if _, err := is.Insert(tb.a, store.IncidentRecord{ID: "inc_only_a", Title: "A's", OpenedAt: 5}); err != nil {
		t.Fatal(err)
	}
	_, got := is.Get(tb.b, "inc_only_a")
	_, control := is.Get(tb.c, "inc_only_a")
	sameError(t, "an incident that is in another Organization", got, control)
	if l, _ := is.Links(tb.b, "inc_1"); len(l) != 0 {
		t.Errorf("links leaked: %+v", l)
	}
	if ev, _ := is.Events(tb.b, "inc_1"); len(ev) != 0 {
		t.Errorf("events leaked: %+v", ev)
	}
	if list, _ := is.List(tb.c, store.IncidentFilter{}); len(list) != 0 {
		t.Errorf("an empty Organization sees incidents: %+v", list)
	}
	if _, err := is.Update(tb.c, "inc_1", 9, func(n *store.IncidentRecord) error { n.State = store.IncidentResolved; return nil }); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("another Organization changed an incident: %v", err)
	}
	if err := e.Inventory().CloseIncident(tb.c, "inc_1", 9); !errors.Is(err, store.ErrNotFound) {
		t.Errorf("another Organization closed an incident: %v", err)
	}
}

// Schema 82 copies the incident links of the old table, and the old API reads them from the new one.
func TestSchema82CopiesTheOldIncidents(t *testing.T) {
	addr, clk := testdb.Empty(t), newClock()
	old := mustOpenAs(t, addr, clk, schemaChangeClearance, &syncBuffer{})
	for _, row := range []string{
		`('bs_default','inc_open','INC0001','checkout down','P1','open','shop','cmp_1','CHG0042','servicenow',1000,0,'dee')`,
		`('bs_default','inc_done','','slow','P3','closed','shop','','','manual',2000,5000,'dee')`,
	} {
		if _, err := old.db.Exec(`INSERT INTO inventory_incidents(base_id, id, external_id, title, severity, state, project, component_id, caused_by, source, opened_at, closed_at, created_by) VALUES` + row); err != nil {
			t.Fatal(err)
		}
	}
	old.Close()
	e := openDeploy(t, addr, clk, nil)
	links, err := e.Inventory().Incidents(e.scope0(), "shop", 0, 0)
	if err != nil || len(links) != 2 {
		t.Fatalf("%+v %v", links, err)
	}
	by := map[string]store.Incident{}
	for _, l := range links {
		by[l.ID] = l
	}
	if o := by["inc_open"]; o.ExternalID != "INC0001" || o.State != "open" || o.CausedBy != "CHG0042" || o.Source != "servicenow" || o.Severity != "P1" || o.OpenedAt != 1000 {
		t.Fatalf("open: %+v", o)
	}
	if d := by["inc_done"]; d.State != store.IncidentResolved || d.ClosedAt != 5000 {
		t.Fatalf("done: %+v", d)
	}
	r, err := e.Incidents().RestoreTimes(e.scope0(), "shop", 0)
	if err != nil || len(r) != 1 || r[0] != 3000 {
		t.Fatalf("restore times: %v %v", r, err)
	}
	// The old call still closes an incident, by the new table.
	if err := e.Inventory().CloseIncident(e.scope0(), "inc_open", 9000); err != nil {
		t.Fatal(err)
	}
	if n, _ := e.Incidents().Get(e.scope0(), "inc_open"); n.State != store.IncidentResolved || n.ResolvedAt != 9000 {
		t.Fatalf("%+v", n)
	}
}

var everyone = func(string) bool { return true }
var mayRollBack = func(string, string) bool { return true }
