package inventory

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/ids"
	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// fakeSealer stands for the root key: it only marks what it has sealed.
type fakeSealer struct{}

func (fakeSealer) Seal(_ context.Context, row string, plain []byte) (string, error) {
	return "sealed:" + row + ":" + string(plain), nil
}

func (fakeSealer) Open(_ context.Context, row, stored string) ([]byte, error) {
	return []byte(strings.TrimPrefix(stored, "sealed:"+row+":")), nil
}

type fakeSources struct {
	flights []FlightInfo
	images  []string
	units   []string
}

func (f *fakeSources) Flights(context.Context) ([]FlightInfo, error) { return f.flights, nil }
func (f *fakeSources) Images(context.Context) ([]string, error)      { return f.images, nil }
func (f *fakeSources) Units(context.Context) ([]string, error)       { return f.units, nil }

func newManager(t *testing.T) (*Manager, *fakeSources) {
	t.Helper()
	eng, err := engine.Open(engine.Options{Database: testdb.New(t), Logger: slog.New(slog.NewTextHandler(io.Discard, nil))})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { eng.Close() })
	src := &fakeSources{}
	return &Manager{Store: eng.Inventory(), Scope: eng.InventoryScope(), Sources: src, NewID: ids.New, Now: func() time.Time { return time.UnixMilli(1_700_000_000_000) }}, src
}

func TestRefreshMakesTheBuiltInInventoryAndKeepsWhatPeopleSet(t *testing.T) {
	m, src := newManager(t)
	ctx := context.Background()
	src.flights = []FlightInfo{{Name: "shop-api", Unit: "shop", Pipelines: []string{"", "release"}}, {Name: "docs", Pipelines: []string{""}}}
	src.images = []string{"registry.example/shop/api"}
	res, err := m.Refresh(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Components != 6 || res.Linked != 3 {
		t.Fatalf("2 repositories, 3 pipelines and 1 image, three of them under shop: %+v", res)
	}
	v, _ := m.View("shop")
	if len(v.Components) != 3 || v.Counts["repository"] != 1 || v.Counts["pipeline"] != 2 {
		t.Fatalf("shop's components: %+v", v.Counts)
	}
	if un, _ := m.Unassigned(); len(un) != 3 {
		t.Fatalf("docs, its pipeline and the image have no Project: %d", len(un))
	}
	// A refresh again changes nothing; a person's CMDB id and rename survive it.
	repo, _ := m.Store.ComponentByRef(m.Scope, store.ComponentRepository, "shop-api")
	repo.CMDBID = "CI123"
	_ = m.Store.UpsertComponent(m.Scope, repo)
	if res, _ = m.Refresh(ctx); res.Linked != 0 {
		t.Fatalf("second refresh linked %d", res.Linked)
	}
	if again, _ := m.Store.ComponentByRef(m.Scope, store.ComponentRepository, "shop-api"); again.CMDBID != "CI123" {
		t.Fatalf("the refresh lost the CMDB id: %+v", again)
	}
	// A repository that is gone goes with its built-in component, unless somebody gave it a CMDB id.
	src.flights = src.flights[:1]
	res, _ = m.Refresh(ctx)
	if res.Removed != 2 {
		t.Fatalf("docs' repository and its pipeline go: %+v", res)
	}
}

func TestServiceFileAndRulesAssignAndAnUnassignSticks(t *testing.T) {
	m, src := newManager(t)
	ctx := context.Background()
	_ = m.Store.UpsertService(m.Scope, store.Service{Project: "payments", CMDBID: "SVC1", Source: store.SourceCMDB})
	_ = m.Store.UpsertService(m.Scope, store.Service{Project: "web", Source: store.SourceManual})
	src.flights = []FlightInfo{
		{Name: "ledger", Pipelines: []string{""}, Declaration: []byte("cmdb: SVC1\ncomponent: CI9\n")},
		{Name: "checkout-ui", Pipelines: []string{""}, Topics: []string{"frontend"}},
		{Name: "web-shell"},
	}
	if err := m.Store.AddRule(m.Scope, store.Rule{ID: "r1", Kind: RuleTopic, Pattern: "front*", Project: "web"}); err != nil {
		t.Fatal(err)
	}
	if err := m.Store.AddRule(m.Scope, store.Rule{ID: "r2", Kind: RuleName, Pattern: "web-*", Project: "web"}); err != nil {
		t.Fatal(err)
	}
	res, err := m.Refresh(ctx)
	if err != nil || res.Declared != 1 {
		t.Fatalf("%+v %v", res, err)
	}
	// What a file or a rule proposes counts nothing until the Project's owner or an administrator agrees.
	if pay, _ := m.View("payments"); len(pay.Components) != 0 {
		t.Fatalf("a repository's own file put its repository under a Project unapproved: %+v", pay.Components)
	}
	if web, _ := m.View("web"); len(web.Components) != 0 {
		t.Fatalf("rules counted before anybody confirmed: %+v", web.Components)
	}
	waiting, _ := m.Pending("payments")
	if len(waiting) != 2 || waiting[0].Why != "file" {
		t.Fatalf("the file's two links wait: %+v", waiting)
	}
	for _, l := range waiting {
		if err := m.Confirm(l.Component.ID, "payments"); err != nil {
			t.Fatal(err)
		}
	}
	if pay, _ := m.View("payments"); len(pay.Components) != 2 {
		t.Fatalf("confirmed, the repository and its pipeline are under payments: %+v", pay.Components)
	}
	if ledger, _ := m.Store.ComponentByRef(m.Scope, store.ComponentRepository, "ledger"); ledger.CMDBID != "CI9" || ledger.HomeProject != "payments" {
		t.Fatalf("component id from the file, home from the confirmation: %+v", ledger)
	}
	if err := m.Confirm(waiting[0].Component.ID, "payments"); err == nil {
		t.Fatal("confirming twice must say there is nothing waiting")
	}
	for _, l := range mustPending(t, m, "web") {
		if err := m.Confirm(l.Component.ID, "web"); err != nil {
			t.Fatal(err)
		}
	}
	web, _ := m.View("web")
	if len(web.Components) != 3 {
		t.Fatalf("the topic rule (repository and pipeline) and the name rule, once confirmed: %+v", web.Components)
	}
	// Unassigning keeps the rules from putting it back; assigning by hand does.
	shell, _ := m.Store.ComponentByRef(m.Scope, store.ComponentRepository, "web-shell")
	if err := m.Unassign(shell.ID, "web"); err != nil {
		t.Fatal(err)
	}
	_, _ = m.Refresh(ctx)
	if web, _ = m.View("web"); len(web.Components) != 2 {
		t.Fatalf("a rule put back what a person took out: %+v", web.Components)
	}
	if err := m.Assign(shell.ID, "web", true); err != nil {
		t.Fatal(err)
	}
	if web, _ = m.View("web"); len(web.Components) != 3 {
		t.Fatalf("manual assign: %+v", web.Components)
	}
	if got, _ := m.Store.Component(m.Scope, shell.ID); got.HomeProject != "web" {
		t.Fatalf("home: %+v", got)
	}
	// A component can belong to two Projects, with one home.
	_ = m.Assign(shell.ID, "payments", false)
	got, _ := m.Store.Component(m.Scope, shell.ID)
	if len(got.Projects) != 2 || got.HomeProject != "web" {
		t.Fatalf("many to many with one home: %+v", got)
	}
}

func TestSuggestRanksTheFileThenRulesThenNames(t *testing.T) {
	m, src := newManager(t)
	_ = m.Store.UpsertService(m.Scope, store.Service{Project: "payments", CMDBID: "SVC1"})
	src.units = []string{"payments", "shop", "web"}
	src.flights = []FlightInfo{{Name: "shop-api", Unit: "web", Declaration: []byte("cmdb: SVC1")}}
	_, _ = m.Refresh(context.Background())
	c, _ := m.Store.ComponentByRef(m.Scope, store.ComponentRepository, "shop-api")
	// refresh already linked it by file; clear to test the ranking of what is left.
	_ = m.Unassign(c.ID, "payments")
	s, err := m.Suggest(context.Background(), c.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(s) != 2 || s[0].Project != "payments" || s[0].Score != 100 || s[1].Project != "shop" {
		t.Fatalf("the file first, then the name; the Project it already sits in is not suggested again: %+v", s)
	}
}

func TestParseDeclarationRefusesAMisspeltKey(t *testing.T) {
	if _, err := ParseDeclaration([]byte("cmbd: X")); err == nil {
		t.Fatal("a misspelt key must be an error")
	}
	d, err := ParseDeclaration([]byte("cmdb: X\ntopics: [a, b]\n"))
	if err != nil || d.CMDB != "X" || len(d.Topics) != 2 {
		t.Fatalf("%+v %v", d, err)
	}
	if _, err := ParseDeclaration(nil); err != nil {
		t.Fatalf("an empty file is an empty declaration: %v", err)
	}
}

// fakeSN is a ServiceNow instance as far as the Table API goes.
type fakeSN struct {
	srv      *httptest.Server
	creates  atomic.Int32
	gotAuth  string
	services []map[string]any
	rels     []map[string]any
	comps    []map[string]any
}

func ref(v, d string) map[string]string { return map[string]string{"value": v, "display_value": d} }

func newFakeSN(t *testing.T) *fakeSN {
	f := &fakeSN{}
	f.services = []map[string]any{{"sys_id": "svc1", "name": "Payments", "owned_by": ref("u1", "Ada Owner"), "support_group": ref("g1", "Pay Support"),
		"business_application": "Card Processing", "business_owner": ref("u2", "Bea Boss"), "u_pci_scope": "true", "company": ref("c1", "Acme Retail")},
		{"sys_id": "svc2", "name": "Loyalty", "owned_by": ref("u3", "Cy")}}
	f.rels = []map[string]any{{"child": ref("cmp1", "ledger")}}
	f.comps = []map[string]any{{"sys_id": "cmp1", "name": "ledger"}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.gotAuth = r.Header.Get("Authorization")
		if u, p, ok := r.BasicAuth(); ok {
			f.gotAuth = "basic " + u + ":" + p
		}
		write := func(v any) { _ = json.NewEncoder(w).Encode(map[string]any{"result": v}) }
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/cmdb_ci_service_discovered"):
			q := r.URL.Query().Get("sysparm_query")
			out := []map[string]any{}
			for _, s := range f.services {
				if q == "" || strings.Contains(q, s["sys_id"].(string)) {
					out = append(out, s)
				}
			}
			write(out)
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/cmdb_rel_ci"):
			if strings.Contains(r.URL.Query().Get("sysparm_query"), "parent=svc1") {
				write(f.rels)
			} else {
				write([]any{})
			}
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/cmdb_ci_appl"):
			write(f.comps)
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/cmdb_ci_appl"):
			f.creates.Add(1)
			var b map[string]string
			_ = json.NewDecoder(r.Body).Decode(&b)
			write(map[string]any{"sys_id": "new-" + b["name"], "name": b["name"]})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/cmdb_rel_ci"):
			write(map[string]any{"sys_id": "rel"})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/change_request"):
			write(map[string]any{"sys_id": "chg1", "number": "CHG0030001"})
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/incident"):
			write(map[string]any{"sys_id": "inc1", "number": "INC0090001"})
		default:
			http.Error(w, `{"error":"unexpected `+r.Method+" "+r.URL.Path+`"}`, 404)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func connectSN(t *testing.T, m *Manager, f *fakeSN, extra string) {
	t.Helper()
	cfg := `{"instance":"` + f.srv.URL + `"` + extra + `}`
	sec := `{"username":"svc-launchway","password":"` + "pw-" + "built-at-run-time" + `"}`
	if err := CheckConnection(KindServiceNow, []byte(cfg), []byte(sec)); err != nil {
		t.Fatal(err)
	}
	if err := m.Store.SaveConnection(context.Background(), m.Scope, store.Connection{Provider: KindServiceNow, Config: cfg}, []byte(sec), fakeSealer{}); err != nil {
		t.Fatal(err)
	}
	m.Provider = func(ctx context.Context, c store.Connection) (Provider, error) {
		secret, err := m.Store.ConnectionSecret(ctx, m.Scope, c, fakeSealer{})
		if err != nil {
			return nil, err
		}
		return NewProvider(c.Provider, []byte(c.Config), secret, f.srv.Client(), nil)
	}
}

func TestServiceNowSyncReadsServicesAndComponentsAndNeverOverwrites(t *testing.T) {
	m, src := newManager(t)
	f := newFakeSN(t)
	ctx := context.Background()
	connectSN(t, m, f, "")
	// payments is bound to svc1 and a person already set its owner differently; shop is not bound.
	_ = m.Store.UpsertService(m.Scope, store.Service{Project: "payments", CMDBID: "svc1", Owner: "Zed Local", Source: store.SourceManual})
	src.flights = []FlightInfo{{Name: "ledger", Unit: "payments"}, {Name: "new-repo", Unit: "payments"}}
	res, err := m.Sync(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if res.Services != 1 || res.Available != 1 || res.Conflicts != 2 {
		t.Fatalf("one bound service, one not yet bound, one owner conflict: %+v", res)
	}
	s, _ := m.Store.Service(m.Scope, "payments")
	if s.Owner != "Zed Local" {
		t.Fatalf("a sync overwrote what a person set: %+v", s)
	}
	if s.SupportGroup != "Pay Support" || !s.PCIScope || s.Organization != "Acme Retail" || s.BusinessApplication != "Card Processing" {
		t.Fatalf("the empty fields were filled from the CMDB: %+v", s)
	}
	cs, _ := m.Store.Conflicts(m.Scope, true)
	if len(cs) != 2 || cs[1].Field != "owner" && cs[0].Field != "owner" {
		t.Fatalf("conflicts: %+v", cs)
	}
	apps, _ := m.Store.BusinessApps(m.Scope)
	if len(apps) != 1 || apps[0].BusinessOwner != "Bea Boss" {
		t.Fatalf("business application: %+v", apps)
	}
	// A component is matched by its CMDB id and never by its name: the repository called ledger is not taken for the
	// CMDB's component of that name, which is reported for a person to decide; and it is not pushed a second time.
	ledger, _ := m.Store.ComponentByRef(m.Scope, store.ComponentRepository, "ledger")
	if ledger.CMDBID != "" {
		t.Fatalf("adopted by name: %+v", ledger)
	}
	if got, _ := m.Store.Components(m.Scope, ""); len(got) != 2 {
		t.Fatalf("the CMDB's component of the same name made no copy here: %+v", got)
	}
	named := false
	for _, c := range cs {
		named = named || c.Entity == "component" && c.Field == "cmdb_id" && c.Theirs == "cmp1"
	}
	if !named {
		t.Fatalf("the same name is reported: %+v", cs)
	}
	nr, _ := m.Store.ComponentByRef(m.Scope, store.ComponentRepository, "new-repo")
	if res.Pushed < 1 || nr.CMDBID != "new-new-repo" || f.creates.Load() < 1 {
		t.Fatalf("pushed %+v creates %d component %+v", res, f.creates.Load(), nr)
	}
	if f.gotAuth != "basic svc-launchway:pw-built-at-run-time" {
		t.Fatalf("credentials: %q", f.gotAuth)
	}
	// Syncing again is quiet: no second difference, nothing created twice.
	res2, _ := m.Sync(ctx)
	if cs, _ := m.Store.Conflicts(m.Scope, true); len(cs) != 2 || res2.Pushed != 0 {
		t.Fatalf("second sync: %+v conflicts %d", res2, len(cs))
	}
	conn, _ := m.Store.Connection(m.Scope)
	if conn.LastSyncedAt == 0 || conn.LastStatus != "partial" {
		t.Fatalf("last synced is recorded, partial while a difference is open: %+v", conn)
	}
}

func TestServiceNowFieldMappingAndTransforms(t *testing.T) {
	m, _ := newManager(t)
	f := newFakeSN(t)
	f.services = []map[string]any{{"sys_id": "svc1", "name": "Payments", "u_team": "payments-team", "u_card": "CARD-LEVEL-1"}}
	connectSN(t, m, f, `,"service_mapping":{"fields":{"support_group":"u_team","pci_scope":"u_card"},"transforms":{"support_group":"value + ' (L2)'","pci_scope":"hasPrefix(value, 'CARD') ? 'yes' : 'no'"}}`)
	_ = m.Store.UpsertService(m.Scope, store.Service{Project: "payments", CMDBID: "svc1"})
	if _, err := m.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	s, _ := m.Store.Service(m.Scope, "payments")
	if s.SupportGroup != "payments-team (L2)" || !s.PCIScope {
		t.Fatalf("mapping and transforms: %+v", s)
	}
	if err := CheckConnection(KindServiceNow, []byte(`{"instance":"https://x.example","service_mapping":{"transforms":{"owner":"value +"}}}`), []byte(`{"token":"t"}`)); err == nil {
		t.Fatal("a transform that does not compile must be refused when the connection is saved")
	}
}

func TestImportServiceMakesTheProjectAndBindsIt(t *testing.T) {
	m, _ := newManager(t)
	f := newFakeSN(t)
	connectSN(t, m, f, "")
	var made []string
	m.NewProject = func(_ context.Context, name, display string) error { made = append(made, name+"/"+display); return nil }
	name, err := m.ImportService(context.Background(), "svc1", "")
	if err != nil || name != "payments" || len(made) != 1 || made[0] != "payments/Payments" {
		t.Fatalf("%q %v %v", name, err, made)
	}
	s, _ := m.Store.Service(m.Scope, "payments")
	if s.Owner != "Ada Owner" || s.CMDBID != "svc1" || s.Source != store.SourceCMDB {
		t.Fatalf("%+v", s)
	}
	if cs, _ := m.Store.Components(m.Scope, "payments"); len(cs) != 1 || cs[0].Name != "ledger" {
		t.Fatalf("the components came with it: %+v", cs)
	}
	if again, err := m.ImportService(context.Background(), "svc1", ""); err != nil || again != "payments" || len(made) != 1 {
		t.Fatalf("importing twice makes nothing new: %q %v", again, err)
	}
}

func TestChangesIncidentsAreFiledInTheCMDBOrKeptByNumber(t *testing.T) {
	m, _ := newManager(t)
	ctx := context.Background()
	// Built in: the number a person typed is kept.
	c, err := m.RecordChange(ctx, store.ChangeLink{Project: "shop", ExternalID: "CHG-7", Summary: "price fix"}, false, ChangeRequest{})
	if err != nil || c.ExternalID != "CHG-7" {
		t.Fatalf("%+v %v", c, err)
	}
	if _, err := m.RecordChange(ctx, store.ChangeLink{Project: "shop"}, true, ChangeRequest{}); err == nil {
		t.Fatal("filing in a CMDB there is not must say so")
	}
	f := newFakeSN(t)
	connectSN(t, m, f, "")
	_ = m.Store.UpsertService(m.Scope, store.Service{Project: "payments", CMDBID: "svc1"})
	filed, err := m.RecordChange(ctx, store.ChangeLink{Project: "payments", Summary: "release 4"}, true, ChangeRequest{Summary: "release 4", Environment: "production"})
	if err != nil || filed.ExternalID != "CHG0030001" || filed.Source != KindServiceNow {
		t.Fatalf("%+v %v", filed, err)
	}
	inc, err := m.RecordIncident(ctx, store.Incident{Project: "payments", Title: "checkout down", CausedBy: filed.ID}, true)
	if err != nil || inc.ExternalID != "INC0090001" {
		t.Fatalf("%+v %v", inc, err)
	}
	chs, _ := m.Store.Changes(m.Scope, "payments", 0, 0)
	ins, _ := m.Store.Incidents(m.Scope, "payments", 0, 0)
	if r := ChangeFailure(chs, ins); !r.Available || r.Rate != 1 || r.Caused != 1 {
		t.Fatalf("rate: %+v", r)
	}
	if r := ChangeFailure(nil, nil); r.Available {
		t.Fatalf("no changes linked shows no rate: %+v", r)
	}
}

func TestRESTContractAndCodeContract(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct {
			Op      string          `json:"op"`
			Payload json.RawMessage `json:"payload"`
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		seen = append(seen, b.Op+" "+r.Header.Get("X-Api-Key"))
		switch b.Op {
		case OpListServices:
			_, _ = w.Write([]byte(`{"services":[{"id":"a","name":"Alpha","owner":"o"}]}`))
		case OpUpsertComp:
			_, _ = w.Write([]byte(`{"component":{"id":"c1","name":"x"}}`))
		default:
			_, _ = w.Write([]byte(`{"id":"CH1"}`))
		}
	}))
	defer srv.Close()
	p, err := NewREST(RESTConfig{URL: srv.URL}, RESTSecret{Token: "tok-for-test", Header: "X-Api-Key"}, srv.Client())
	if err != nil {
		t.Fatal(err)
	}
	svcs, err := p.ListApplicationServices(context.Background())
	if err != nil || len(svcs) != 1 || svcs[0].Name != "Alpha" {
		t.Fatalf("%+v %v", svcs, err)
	}
	if c, err := p.UpsertComponent(context.Background(), Comp{Name: "x"}); err != nil || c.ID != "c1" {
		t.Fatalf("%+v %v", c, err)
	}
	if id, err := p.FileChange(context.Background(), ChangeRequest{Summary: "s"}); err != nil || id != "CH1" {
		t.Fatalf("%q %v", id, err)
	}
	if seen[0] != "list_services tok-for-test" {
		t.Fatalf("the header carries the token: %v", seen)
	}
	// The same contract through a step on a Runner.
	var ops []string
	code := NewCode(func(_ context.Context, op string, payload json.RawMessage) (json.RawMessage, error) {
		ops = append(ops, op+" "+string(payload))
		return json.RawMessage(`{"components":[{"id":"k","name":"kernel"}]}`), nil
	})
	comps, err := code.ListComponents(context.Background(), "svc9")
	if err != nil || len(comps) != 1 || ops[0] != `list_components {"service_id":"svc9"}` {
		t.Fatalf("%+v %v %v", comps, err, ops)
	}
}

func TestACMDBOnAnInternalAddressIsReachedOnlyThroughTheGuardsClient(t *testing.T) {
	if _, err := NewServiceNow(ServiceNowConfig{Instance: "https://user:pw@x.example"}, ServiceNowSecret{Token: "t"}, http.DefaultClient); err == nil {
		t.Fatal("credentials in the address must be refused")
	}
	if _, err := NewREST(RESTConfig{URL: "ftp://x"}, RESTSecret{}, http.DefaultClient); err == nil {
		t.Fatal("only http and https")
	}
	// A redirect is reported, not followed.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "http://169.254.169.254/", 302) }))
	defer srv.Close()
	client := srv.Client()
	client.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	p, _ := NewREST(RESTConfig{URL: srv.URL}, RESTSecret{}, client)
	if _, err := p.ListApplicationServices(context.Background()); err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Fatalf("a redirect: %v", err)
	}
}

func TestEvidencePackIsStreamedWithAManifestOfEveryFileAndSaysWhenItStopped(t *testing.T) {
	p := Pack{Project: "shop", From: 1_700_000_000_000, To: 1_700_086_400_000, GeneratedAt: 1_700_100_000_000, GeneratedBy: "ada", MaxRows: 3,
		AuditVerify: func() (json.RawMessage, error) { return json.RawMessage(`{"ok":true}`), nil }}
	p.Add("inventory", map[string]string{"component": "shop-api"})
	p.Add("changes", map[string]string{"id": "chg_1"}, map[string]string{"id": "chg_2"})
	p.Sections = append(p.Sections, Section{Name: "audit", Rows: func(emit Emit) error {
		for i := 0; i < 10; i++ { // more rows than the limit: the pack stops and says so
			if err := emit(map[string]int{"n": i}); err != nil {
				return err
			}
		}
		return nil
	}}, Section{Name: "broken", Rows: func(Emit) error { return errors.New("the source could not be read") }})
	var buf bytes.Buffer
	if err := p.WriteZip(&buf); err != nil {
		t.Fatal(err)
	}
	zr, err := zip.NewReader(bytes.NewReader(buf.Bytes()), int64(buf.Len()))
	if err != nil {
		t.Fatal(err)
	}
	var mf Manifest
	names := []string{}
	for _, f := range zr.File {
		names = append(names, f.Name)
		if f.Name == "manifest.json" {
			rc, _ := f.Open()
			_ = json.NewDecoder(rc).Decode(&mf)
			rc.Close()
		}
	}
	if names[len(names)-1] != "manifest.json" {
		t.Errorf("the manifest comes last, after what it counts: %v", names)
	}
	rows := map[string]ManifestFile{}
	for _, f := range mf.Files {
		rows[f.Name] = f
		if len(f.SHA256) != 64 {
			t.Errorf("hash of %s: %q", f.Name, f.SHA256)
		}
	}
	if rows["changes.ndjson"].Rows != 2 || rows["changes.ndjson"].Truncated {
		t.Errorf("changes: %+v", rows["changes.ndjson"])
	}
	if a := rows["audit.ndjson"]; a.Rows != 3 || !a.Truncated {
		t.Errorf("a section at its limit stops and says so: %+v", a)
	}
	if mf.Complete || len(mf.Errors) != 1 || !strings.Contains(mf.Errors[0], "broken") {
		t.Errorf("a pack that is not whole says it is not: %+v", mf)
	}
	var nd bytes.Buffer
	if err := p.WriteNDJSON(&nd); err != nil || !strings.Contains(nd.String(), `"section":"changes"`) || !strings.Contains(nd.String(), `"section":"manifest"`) {
		t.Fatalf("ndjson: %v %.200s", err, nd.String())
	}
	if p.Filename("zip") != "evidence-shop-20231114-20231115.zip" {
		t.Errorf("file name %s", p.Filename("zip"))
	}
}

// TestServiceNowLive reads a real instance, read only. It runs only when the instance and its credentials are given in
// the environment, so no test run touches a ServiceNow instance by itself.
func TestServiceNowLive(t *testing.T) {
	instance, user, pass := os.Getenv("LAUNCHWAY_TEST_SERVICENOW_URL"), os.Getenv("LAUNCHWAY_TEST_SERVICENOW_USER"), os.Getenv("LAUNCHWAY_TEST_SERVICENOW_PASSWORD")
	if instance == "" || user == "" || pass == "" {
		t.Skip("set LAUNCHWAY_TEST_SERVICENOW_URL, _USER and _PASSWORD to read a real instance")
	}
	p, err := NewServiceNow(ServiceNowConfig{Instance: instance, PageSize: 5}, ServiceNowSecret{Username: user, Password: pass}, http.DefaultClient)
	if err != nil {
		t.Fatal(err)
	}
	list, err := p.ListApplicationServices(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("the instance lists %d application services", len(list))
}

func mustPending(t *testing.T, m *Manager, project string) []store.PendingLink {
	t.Helper()
	l, err := m.Pending(project)
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// A repository's file is written by whoever can push to it. It can propose, never decide: its link waits, and it cannot
// take the component id another component holds.
func TestAFileInAnotherRepositoryCannotJoinAProjectOrTakeAnId(t *testing.T) {
	m, src := newManager(t)
	ctx := context.Background()
	_ = m.Store.UpsertService(m.Scope, store.Service{Project: "payments", CMDBID: "SVC1", Source: store.SourceManual})
	src.flights = []FlightInfo{{Name: "ledger", Pipelines: []string{""}}, {Name: "attacker", Pipelines: []string{""}}}
	if _, err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	ledger, _ := m.Store.ComponentByRef(m.Scope, store.ComponentRepository, "ledger")
	ledger.CMDBID = "CI-LEDGER"
	_ = m.Store.UpsertComponent(m.Scope, ledger)
	src.flights[1].Declaration = []byte("cmdb: SVC1\ncomponent: CI-LEDGER\n")
	if _, err := m.Refresh(ctx); err != nil {
		t.Fatal(err)
	}
	atk, _ := m.Store.ComponentByRef(m.Scope, store.ComponentRepository, "attacker")
	if atk.CMDBID == "CI-LEDGER" {
		t.Fatalf("a file took the id of another component: %+v", atk)
	}
	if got, _ := m.Store.ComponentByCMDB(m.Scope, "CI-LEDGER"); got.Name != "ledger" {
		t.Fatalf("the id stayed with the ledger: %+v", got)
	}
	if pay, _ := m.View("payments"); len(pay.Components) != 0 {
		t.Fatalf("the attacker's repository joined the Project: %+v", pay.Components)
	}
	if w := mustPending(t, m, "payments"); len(w) != 2 {
		t.Fatalf("it waits to be confirmed or refused: %+v", w)
	}
	// Refusing it sticks: the next refresh does not propose it again.
	if err := m.Unassign(atk.ID, "payments"); err != nil {
		t.Fatal(err)
	}
	_, _ = m.Refresh(ctx)
	if w := mustPending(t, m, "payments"); len(w) != 1 || w[0].Component.Kind != store.ComponentPipeline {
		t.Fatalf("a refused proposal is not made again: %+v", w)
	}
}

// A CMDB that says "too many requests" is waited out, as it asked, and the request is made again; one that keeps saying
// it is given up on with the words it used.
func TestARateLimitedCMDBIsWaitedOut(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) <= 2 {
			w.Header().Set("Retry-After", "1")
			http.Error(w, `{"error":"slow down"}`, http.StatusTooManyRequests)
			return
		}
		_, _ = w.Write([]byte(`{"result":[]}`))
	}))
	defer srv.Close()
	c := &httpJSON{Client: srv.Client(), Base: srv.URL}
	var waited []time.Duration
	c.Pace = func(d time.Duration) time.Duration { waited = append(waited, d); return time.Millisecond }
	var out map[string]any
	if err := c.do(context.Background(), http.MethodGet, "/x", nil, nil, &out); err != nil || calls.Load() != 3 {
		t.Fatalf("%v after %d calls", err, calls.Load())
	}
	if len(waited) != 2 || waited[0] != time.Second {
		t.Fatalf("it waited as the answer asked: %v", waited)
	}
	calls.Store(-100)
	if err := c.do(context.Background(), http.MethodGet, "/x", nil, nil, &out); err == nil || !strings.Contains(err.Error(), "429") {
		t.Fatalf("it gives up after a few tries: %v", err)
	}
}

// The change failure rate counts a Launch that ended failed or rolled back, and an incident tied to a change (by its id
// or its number), each change once.
func TestChangeFailureCountsLaunchResultsAndIncidentsOnce(t *testing.T) {
	changes := []store.ChangeLink{
		{ID: "chg_1", State: store.ChangeClosedSuccess},
		{ID: "chg_2", ExternalID: "CHG2", State: store.ChangeClosedRolledBack},
		{ID: "chg_3", State: store.ChangeClosedFailed},
		{ID: "chg_4", ExternalID: "CHG4", State: store.ChangeClosedSuccess},
		{ID: "chg_5", State: store.ChangeImplementing},
	}
	incidents := []store.Incident{{ID: "inc_1", CausedBy: "CHG2"}, {ID: "inc_2", CausedBy: "chg_4"}, {ID: "inc_3", CausedBy: "chg_nowhere"}}
	r := ChangeFailure(changes, incidents)
	if !r.Available || r.Changes != 5 || r.Caused != 3 || r.Rate != 0.6 {
		t.Fatalf("%+v", r)
	}
	if r := ChangeFailure(nil, nil); r.Available {
		t.Fatalf("no changes, and still a rate: %+v", r)
	}
}
