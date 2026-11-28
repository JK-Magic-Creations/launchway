package api

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	forgeegress "github.com/jk-magic-creations/launchway/internal/forge/egress"
)

// The story of the inventory over HTTP: a small installation has Projects, components and links made by itself; a
// person with no rights is refused and the owner is not; allowed-to-deploy rules show on the page; a rule assigns; a
// generic CMDB is connected through the egress guard and read; the evidence pack is for an administrator or the owner.
func TestInventoryOverHTTP(t *testing.T) {
	e := setupAuth(t, envOpts{environments: []engine.Environment{
		{Name: "staging", Target: "lab", Projects: []string{"*"}},
		{Name: "production", Target: "lab", Projects: []string{"*"}, Protected: true},
	}})
	ada, otto := e.signIn(t, "ada"), e.signIn(t, "otto")
	u := e.srv.URL
	if _, err := e.api.Settings.ImportBootstrap(); err != nil {
		t.Fatal(err)
	}
	do := func(b *browser, method, path, body string) (int, string) {
		t.Helper()
		r := b.do(method, u+path, body)
		return r.status, string(r.body)
	}
	must := func(b *browser, method, path, body string, want int) string {
		t.Helper()
		code, out := do(b, method, path, body)
		if code != want {
			t.Fatalf("%s %s: %d (want %d) %s", method, path, code, want, out)
		}
		return out
	}
	must(ada, "POST", "/api/v1/units", `{"name":"payments"}`, 201)
	must(ada, "POST", "/api/v1/units", `{"name":"storefront"}`, 201)
	must(ada, "PUT", "/api/v1/config/projects/pay-api", `{"unit":"payments","spec":{"repo":"/tmp/x/pay"}}`, 201)

	// Zero setup: the page lists what Launchway knows, and the Project's components are made by themselves.
	var ov struct {
		Projects   []inventoryRow            `json:"projects"`
		Unassigned int                       `json:"unassigned"`
		Conn       struct{ Provider string } `json:"connection"`
	}
	must(ada, "GET", "/api/v1/inventory", "", 200)
	if err := json.Unmarshal([]byte(must(ada, "GET", "/api/v1/inventory", "", 200)), &ov); err != nil {
		t.Fatal(err)
	}
	var pay *inventoryRow
	for i := range ov.Projects {
		if ov.Projects[i].Name == "payments" {
			pay = &ov.Projects[i]
		}
	}
	if pay == nil || pay.Flights != 1 || pay.Components < 1 || ov.Conn.Provider != "builtin" {
		t.Fatalf("a built-in inventory with nothing set up: %+v %+v", pay, ov)
	}

	// Who may change the facts: an administrator, then the owner the administrator names; not an operator.
	if code, _ := do(otto, "PUT", "/api/v1/units/payments/service", `{"support_group":"x"}`); code != 403 {
		t.Fatalf("an operator who is not the owner changed the facts: %d", code)
	}
	must(ada, "PUT", "/api/v1/units/payments/service", `{"owner":"otto","support_group":"payments-oncall","business_application":"Card Payments","cmdb_id":"APM0004211","pci_scope":true}`, 200)
	must(otto, "PUT", "/api/v1/units/payments/service", `{"organization":"Retail"}`, 200)
	if code, body := do(ada, "PUT", "/api/v1/units/storefront/service", `{"cmdb_id":"APM0004211"}`); code != 409 || !strings.Contains(body, "already") {
		t.Fatalf("an application service belongs to one Project: %d %s", code, body)
	}
	page := must(otto, "GET", "/api/v1/units/payments/inventory", "", 200)
	var pg struct {
		Service    struct{ Owner, Organization string } `json:"service"`
		Components []struct {
			ID, Kind, Name string
			Allowed        []string `json:"allowed_environments"`
		} `json:"components"`
		Launches map[string]map[string]launchCell `json:"launches"`
		Envs     []string                         `json:"environments"`
		May      bool                             `json:"may_edit"`
	}
	if err := json.Unmarshal([]byte(page), &pg); err != nil || pg.Service.Owner != "otto" || pg.Service.Organization != "Retail" || !pg.May || len(pg.Components) == 0 {
		t.Fatalf("%v %s", err, page)
	}

	// The allowed-to-deploy rule shows as "not allowed" on the page.
	repo := pg.Components[0].ID
	for _, c := range pg.Components {
		if c.Kind == "repository" {
			repo = c.ID
		}
	}
	must(otto, "PUT", "/api/v1/inventory/components/"+repo, `{"allowed_environments":["staging"]}`, 200)
	must(otto, "PUT", "/api/v1/inventory/components/"+repo, `{"allowed_environments":["Not Valid"]}`, 400)
	if err := json.Unmarshal([]byte(must(otto, "GET", "/api/v1/units/payments/inventory", "", 200)), &pg); err != nil {
		t.Fatal(err)
	}
	if !pg.Launches[repo]["staging"].Allowed || pg.Launches[repo]["production"].Allowed {
		t.Fatalf("staging allowed, production not: %+v", pg.Launches[repo])
	}

	// Assign by hand, a suggestion, and a rule that keeps assigning; an unassign sticks.
	must(ada, "POST", "/api/v1/inventory/rules", `{"kind":"name","pattern":"web*","project":"storefront"}`, 201)
	must(ada, "POST", "/api/v1/inventory/rules", `{"kind":"name","pattern":"x","project":"missing"}`, 404)
	must(ada, "POST", "/api/v1/inventory/rules", `{"kind":"colour","pattern":"x","project":"storefront"}`, 400)
	var comps struct {
		Components []struct {
			ID, Name string
			Projects []string
		} `json:"components"`
	}
	if err := json.Unmarshal([]byte(must(ada, "GET", "/api/v1/inventory/components?project=storefront", "", 200)), &comps); err != nil {
		t.Fatal(err)
	}
	if len(comps.Components) != 0 {
		t.Fatalf("a rule's proposal counted before anyone confirmed it: %+v", comps.Components)
	}
	var waiting struct {
		Pending []struct {
			Component struct{ ID string } `json:"component"`
			Why       string
		} `json:"pending"`
	}
	if err := json.Unmarshal([]byte(must(ada, "GET", "/api/v1/inventory/components?pending=1&project=storefront", "", 200)), &waiting); err != nil || len(waiting.Pending) != 2 || waiting.Pending[0].Why != "rule" {
		t.Fatalf("the name rule proposes the web repository and its pipeline: %v %+v", err, waiting)
	}
	for _, l := range waiting.Pending {
		must(ada, "POST", "/api/v1/inventory/components/"+l.Component.ID+"/confirm", `{"project":"storefront"}`, 200)
	}
	must(ada, "POST", "/api/v1/inventory/components/"+waiting.Pending[0].Component.ID+"/confirm", `{"project":"storefront"}`, 404)
	if err := json.Unmarshal([]byte(must(ada, "GET", "/api/v1/inventory/components?project=storefront", "", 200)), &comps); err != nil || len(comps.Components) != 2 {
		t.Fatalf("confirmed, they count: %v %+v", err, comps.Components)
	}
	must(ada, "POST", "/api/v1/inventory/components/"+repo+"/assign", `{"project":"storefront"}`, 200)
	must(ada, "POST", "/api/v1/inventory/components/"+repo+"/unassign", `{"project":"storefront"}`, 200)
	must(otto, "POST", "/api/v1/inventory/components/"+repo+"/assign", `{"project":"storefront"}`, 403)
	must(ada, "GET", "/api/v1/inventory/components/"+repo+"/suggestions", "", 200)

	// A generic CMDB through the egress guard.
	cmdb := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b struct{ Op string }
		_ = json.NewDecoder(r.Body).Decode(&b)
		switch b.Op {
		case "list_services":
			_, _ = w.Write([]byte(`{"services":[{"id":"APM0004211","name":"Payments API","owner":"Zed","support_group":"other-group"},{"id":"APM9","name":"Loyalty Console","owner":"Maya"}]}`))
		case "get_service":
			_, _ = w.Write([]byte(`{"service":{"id":"APM9","name":"Loyalty Console","owner":"Maya","pci_scope":false}}`))
		case "list_components":
			_, _ = w.Write([]byte(`{"components":[]}`))
		default:
			_, _ = w.Write([]byte(`{"id":"X"}`))
		}
	}))
	defer cmdb.Close()
	conn := `{"provider":"rest","config":{"url":"` + cmdb.URL + `"}}`
	if code, body := do(ada, "PUT", "/api/v1/inventory/connection", conn); code != 400 || !strings.Contains(body, "outbound") {
		t.Fatalf("with no egress guard a CMDB cannot be reached: %d %s", code, body)
	}
	g, _ := forgeegress.New([]string{"127.0.0.1"})
	e.api.AdapterGuard = g
	must(otto, "PUT", "/api/v1/inventory/connection", conn, 403)
	must(ada, "PUT", "/api/v1/inventory/connection", conn, 200)
	must(ada, "PUT", "/api/v1/inventory/connection", `{"provider":"rest","config":{"url":"ftp://x"}}`, 400)
	var sync struct {
		Services, Available, Conflicts int
	}
	if err := json.Unmarshal([]byte(must(ada, "POST", "/api/v1/inventory/sync", "", 200)), &sync); err != nil {
		t.Fatal(err)
	}
	if sync.Services != 1 || sync.Available != 1 || sync.Conflicts != 3 {
		t.Fatalf("the owner, the support group and the PCI flag were set by hand here: three differences, nothing overwritten: %+v", sync)
	}
	if body := must(ada, "GET", "/api/v1/units/payments/inventory", "", 200); !strings.Contains(body, `"owner":"otto"`) {
		t.Fatalf("a sync overwrote the owner: %s", body)
	}
	must(ada, "POST", "/api/v1/inventory/import", `{"cmdb_id":"APM9"}`, 201)
	if body := must(ada, "GET", "/api/v1/inventory/conflicts", "", 200); !strings.Contains(body, "other-group") {
		t.Fatalf("the differences are listed: %s", body)
	}

	// Changes and incidents on the Project, and the pack.
	var chg struct{ ID string }
	if err := json.Unmarshal([]byte(must(otto, "POST", "/api/v1/units/payments/changes", `{"external_id":"CHG0031170","summary":"payments-api v2.4.1"}`, 201)), &chg); err != nil {
		t.Fatal(err)
	}
	must(otto, "POST", "/api/v1/units/payments/incidents", `{"title":"refund latency","external_id":"INC0098812","caused_by":"`+chg.ID+`"}`, 201)
	if body := must(otto, "POST", "/api/v1/units/payments/changes", `{"summary":"x","file":true}`, 201); !strings.Contains(body, `"external_id":"X"`) || !strings.Contains(body, `"source":"rest"`) {
		t.Fatalf("a change filed in the CMDB in charge keeps the number it gave: %s", body)
	}
	must(otto, "POST", "/api/v1/units/storefront/changes", `{"summary":"x","file":true}`, 403)
	if code, _ := do(e.signIn(t, "vic"), "GET", "/api/v1/units/payments/evidence", ""); code != 403 {
		t.Fatalf("a viewer fetched an evidence pack: %d", code)
	}
	r := otto.do("GET", u+"/api/v1/units/payments/evidence?from=2026-01-01&to=2026-12-31", "")
	if r.status != 200 || r.header.Get("Content-Type") != "application/zip" {
		t.Fatalf("%d %s %s", r.status, r.header.Get("Content-Type"), r.body)
	}
	zr, err := zip.NewReader(bytes.NewReader(r.body), int64(len(r.body)))
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, f := range zr.File {
		names[f.Name] = true
	}
	for _, n := range []string{"manifest.json", "inventory.ndjson", "changes.ndjson", "incidents.ndjson", "audit-verify.json"} {
		if !names[n] {
			t.Errorf("the pack lacks %s: %v", n, names)
		}
	}
	if r := otto.do("GET", u+"/api/v1/units/payments/evidence?format=ndjson", ""); r.status != 200 || !strings.Contains(string(r.body), `"section":"manifest"`) {
		t.Fatalf("ndjson: %d %.100s", r.status, r.body)
	}
	if code, _ := do(otto, "GET", "/api/v1/units/payments/evidence?from=2020-01-01&to=2026-01-01", ""); code != 400 {
		t.Fatalf("a period longer than 400 days: %d", code)
	}
}

// Owning a Project does not let a person take another Project's repository, change what it may launch to, or read what
// they could not read; and the pack holds only what its caller reads.
func TestInventoryTakeoverAndVisibility(t *testing.T) {
	pol, err := auth.NewPolicy([]auth.Binding{
		{Group: "admins", Role: auth.Admin},
		{Group: "pay-ops", Role: auth.Operator, Projects: []string{"pay-*"}},
		{Group: "pay-view", Role: auth.Viewer, Projects: []string{"pay-*"}},
		{User: "otto", Role: auth.Operator, Projects: []string{"web"}}, // otto reads both repositories
		{User: "dana", Role: auth.Operator, Projects: []string{"web"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	e := setupAuth(t, envOpts{policy: pol})
	ada, otto, dana := e.signIn(t, "ada"), e.signIn(t, "otto"), e.signIn(t, "dana")
	u := e.srv.URL
	if _, err := e.api.Settings.ImportBootstrap(); err != nil {
		t.Fatal(err)
	}
	must := func(b *browser, method, path, body string, want int) string {
		t.Helper()
		r := b.do(method, u+path, body)
		if r.status != want {
			t.Fatalf("%s %s: %d (want %d) %s", method, path, r.status, want, r.body)
		}
		return string(r.body)
	}
	must(ada, "POST", "/api/v1/units", `{"name":"payments"}`, 201)
	must(ada, "POST", "/api/v1/units", `{"name":"storefront"}`, 201)
	must(ada, "PUT", "/api/v1/config/projects/pay-api", `{"unit":"payments","spec":{"repo":"/tmp/x/pay"}}`, 201)
	must(ada, "PUT", "/api/v1/config/projects/web", `{"unit":"storefront","spec":{"repo":"/tmp/x/web"}}`, 201)
	must(ada, "PUT", "/api/v1/units/payments/service", `{"owner":"otto"}`, 200)
	must(ada, "PUT", "/api/v1/units/storefront/service", `{"owner":"dana"}`, 200)
	must(ada, "GET", "/api/v1/inventory", "", 200) // makes the inventory

	ids := map[string]string{}
	var list struct {
		Components []struct{ ID, Name, Kind string } `json:"components"`
	}
	if err := json.Unmarshal([]byte(must(ada, "GET", "/api/v1/inventory/components", "", 200)), &list); err != nil {
		t.Fatal(err)
	}
	for _, c := range list.Components {
		if c.Kind == "repository" {
			ids[c.Name] = c.ID
		}
	}
	web, pay := ids["web"], ids["pay-api"]
	if web == "" || pay == "" {
		t.Fatalf("the repositories are components: %v", ids)
	}

	// otto owns payments and reads web, but web's home is storefront: he cannot take it, nor change what it may launch to.
	must(otto, "POST", "/api/v1/inventory/components/"+web+"/assign", `{"project":"payments"}`, 403)
	must(otto, "PUT", "/api/v1/inventory/components/"+web, `{"allowed_environments":["staging"]}`, 403)
	must(otto, "PUT", "/api/v1/inventory/components/"+web, `{"cmdb_id":"CI-TAKEN"}`, 403)
	// dana owns storefront and cannot read pay-api at all: it is not there for her.
	must(dana, "POST", "/api/v1/inventory/components/"+pay+"/assign", `{"project":"storefront"}`, 404)
	must(dana, "GET", "/api/v1/inventory/components/"+pay+"/suggestions", "", 404)
	must(dana, "GET", "/api/v1/units/payments/inventory", "", 404)
	if body := must(dana, "GET", "/api/v1/inventory/components", "", 200); strings.Contains(body, "pay-api") {
		t.Fatalf("a component of a repository she may not read is listed: %s", body)
	}
	// An administrator may share it; the owner of its home Project may too.
	must(ada, "POST", "/api/v1/inventory/components/"+web+"/assign", `{"project":"payments"}`, 200)
	must(dana, "PUT", "/api/v1/inventory/components/"+web, `{"allowed_environments":["staging"]}`, 200)
	// Only an administrator changes the PCI flag.
	must(otto, "PUT", "/api/v1/units/payments/service", `{"pci_scope":true}`, 403)
	must(ada, "PUT", "/api/v1/units/payments/service", `{"pci_scope":true}`, 200)
	// The CMDB id names one component.
	must(dana, "PUT", "/api/v1/inventory/components/"+web, `{"cmdb_id":"CI-1"}`, 200)
	must(ada, "PUT", "/api/v1/inventory/components/"+pay, `{"cmdb_id":"CI-1"}`, 409)

	// otto's pack holds web (he reads it); a person who reads only pay-api gets a pack without it.
	pack := func(b *browser) string {
		r := b.do("GET", u+"/api/v1/units/payments/evidence?format=ndjson", "")
		if r.status != 200 {
			t.Fatalf("pack: %d %s", r.status, r.body)
		}
		return string(r.body)
	}
	if body := pack(otto); !strings.Contains(body, `"name":"web"`) || !strings.Contains(body, `"complete":true`) {
		t.Fatalf("otto's pack: %.300s", body)
	}
	must(ada, "PUT", "/api/v1/units/payments/service", `{"owner":"vic"}`, 200)
	vic := e.signIn(t, "vic") // a viewer of pay-* only
	if body := pack(vic); strings.Contains(body, `"name":"web"`) || !strings.Contains(body, `"name":"pay-api"`) {
		t.Fatalf("the pack of a person who may not read web holds it: %.1500s", body)
	}
}
