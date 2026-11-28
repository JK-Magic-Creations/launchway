package api

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// A person sees the changes of the Repositories they may read, and a change they may not read is not there.
func TestChangeRecordsOverHTTP(t *testing.T) {
	e := setupAuth(t, envOpts{})
	ada, vic, nobody := e.signIn(t, "ada"), e.signIn(t, "vic"), e.signIn(t, "nobody")
	cs, sc := e.api.Engine.Changes(), e.api.Engine.InventoryScope()
	for _, c := range []store.Change{
		{ID: "chg_pay", Project: "payments", Repository: "pay-api", Environment: "production", Version: "1.2.0", State: store.ChangeImplementing, Receipt: true, Starter: "ada", Why: "Fix rounding", CreatedAt: 20},
		{ID: "chg_web", Project: "storefront", Repository: "web", Environment: "production", Version: "9.0.0", State: store.ChangeClosedSuccess, CreatedAt: 10},
		{ID: "chg_link", Project: "payments", ExternalID: "CHG0042", State: store.ChangeRecorded, Source: store.ChangeSourceLink, CreatedAt: 5},
	} {
		if _, err := cs.Insert(sc, c); err != nil {
			t.Fatal(err)
		}
	}
	if err := cs.AddEvent(sc, "chg_pay", store.ChangeEvent{At: 21, Kind: "opened", Actor: "ada", Detail: "Launch pay-api 1.2.0 to production"}); err != nil {
		t.Fatal(err)
	}
	ids := func(b *browser, query string) []string {
		t.Helper()
		r := b.do("GET", e.srv.URL+"/api/v1/changes"+query, "")
		if r.status != 200 {
			t.Fatalf("list %s: %d %s", query, r.status, r.body)
		}
		var list []store.Change
		if err := json.Unmarshal(r.body, &list); err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, c := range list {
			out = append(out, c.ID)
		}
		return out
	}
	same := func(got []string, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("got %v, want %v", got, want)
		}
		for i := range got {
			if got[i] != want[i] {
				t.Fatalf("got %v, want %v", got, want)
			}
		}
	}
	same(ids(ada, ""), "chg_pay", "chg_web", "chg_link") // an administrator sees everything, newest first
	same(ids(ada, "?open=1"), "chg_pay")
	same(ids(ada, "?repository=web"), "chg_web")
	same(ids(ada, "?project=payments"), "chg_pay", "chg_link")
	same(ids(vic, ""), "chg_pay") // a viewer on pay-* sees pay-api's change, not web's, and no link
	same(ids(vic, "?repository=web"))
	same(ids(nobody, ""))

	r := ada.do("GET", e.srv.URL+"/api/v1/changes/chg_pay", "")
	var one struct {
		Change store.Change        `json:"change"`
		Events []store.ChangeEvent `json:"events"`
	}
	if err := json.Unmarshal(r.body, &one); err != nil || r.status != 200 || one.Change.Why != "Fix rounding" || !one.Change.Receipt || len(one.Events) != 1 || one.Events[0].Kind != "opened" {
		t.Fatalf("one change: %d %s", r.status, r.body)
	}
	if r := vic.do("GET", e.srv.URL+"/api/v1/changes/chg_pay", ""); r.status != 200 {
		t.Fatalf("a viewer could not read a change of a Repository they read: %d", r.status)
	}
	// Not allowed answers as not found: the same as a change that is nowhere.
	for _, id := range []string{"chg_web", "chg_link", "chg_nowhere"} {
		got := vic.do("GET", e.srv.URL+"/api/v1/changes/"+id, "")
		control := vic.do("GET", e.srv.URL+"/api/v1/changes/chg_x", "")
		if got.status != 404 || strings.ReplaceAll(string(got.body), id, "chg_x") != string(control.body) {
			t.Fatalf("%s: %d %s (a change that is nowhere answers %d %s)", id, got.status, got.body, control.status, control.body)
		}
	}
}

// Clearances over HTTP: who may give one, that the author may not, that a refusal and a withdrawal end the change, and
// that an emergency needs a reason.
func TestChangeClearancesOverHTTP(t *testing.T) {
	e := setupAuth(t, envOpts{})
	ada, otto, vic := e.signIn(t, "ada"), e.signIn(t, "otto"), e.signIn(t, "vic")
	cs, sc := e.api.Engine.Changes(), e.api.Engine.InventoryScope()
	for _, id := range []string{"chg_a", "chg_b", "chg_c", "chg_d"} {
		if _, err := cs.Insert(sc, store.Change{ID: id, Project: "payments", Repository: "pay-api", Environment: "production", Version: "1.0", State: store.ChangeAwaitingClearance,
			Needed: 1, Starter: "ada", Authors: []string{"ada"}, CreatedAt: 5}); err != nil {
			t.Fatal(err)
		}
	}
	// Signing in made people the Organization knows: three of them, so the author may not clear their own change.
	post := func(b *browser, id, action, body string) (int, string) {
		r := b.do("POST", e.srv.URL+"/api/v1/changes/"+id+"/"+action, body)
		return r.status, string(r.body)
	}
	if code, _ := post(vic, "chg_a", "approve", ""); code != 403 {
		t.Fatalf("a viewer gave a Clearance: %d", code)
	}
	if code, body := post(ada, "chg_a", "approve", `{"comment":"mine"}`); code != 403 || !strings.Contains(body, "made this change") {
		t.Fatalf("the author cleared their own change: %d %s", code, body)
	}
	code, body := post(otto, "chg_a", "approve", `{"comment":"checked"}`)
	if code != 200 || !strings.Contains(body, `"done":true`) || !strings.Contains(body, `"implementing"`) {
		t.Fatalf("a Clearance: %d %s", code, body)
	}
	if code, _ := post(otto, "chg_a", "approve", ""); code != 409 {
		t.Fatalf("a Clearance on a change that was cleared: %d", code)
	}
	if code, body := post(otto, "chg_b", "reject", `{"comment":"not today"}`); code != 200 || !strings.Contains(body, `"cancelled"`) {
		t.Fatalf("a refusal: %d %s", code, body)
	}
	if code, body := post(ada, "chg_c", "cancel", `{"reason":"wrong build"}`); code != 200 || !strings.Contains(body, "cancelled") {
		t.Fatalf("a withdrawal: %d %s", code, body)
	}
	if code, body := post(otto, "chg_d", "emergency", `{"reason":""}`); code != 400 || !strings.Contains(body, "reason") {
		t.Fatalf("an emergency with no reason: %d %s", code, body)
	}
	if code, body := post(otto, "chg_d", "emergency", `{"reason":"checkout is down"}`); code != 200 || !strings.Contains(body, "emergency") {
		t.Fatalf("an emergency: %d %s", code, body)
	}
	if code, _ := post(ada, "chg_d", "review", `{"note":"I wrote it"}`); code != 403 {
		t.Fatalf("the author reviewed their own emergency: %d", code)
	}
	if code, body := post(otto, "chg_d", "review", `{"note":"fine"}`); code != 200 || !strings.Contains(body, "otto") {
		t.Fatalf("a review: %d %s", code, body)
	}
	// The record shows who did what.
	r := ada.do("GET", e.srv.URL+"/api/v1/changes/chg_a", "")
	if !strings.Contains(string(r.body), `"actor":"otto"`) || !strings.Contains(string(r.body), `"decision":"approve"`) {
		t.Fatalf("the record: %s", r.body)
	}
	// The policy: anyone signed in reads it, only an administrator changes it, and a bad rule is refused.
	if r := vic.do("PUT", e.srv.URL+"/api/v1/change-policy", `{}`); r.status != 403 {
		t.Fatalf("a viewer set the policy: %d", r.status)
	}
	if r := ada.do("PUT", e.srv.URL+"/api/v1/change-policy", `{"rules":[{"name":"x","weight":5,"when":"change.files_changed >"}]}`); r.status != 400 {
		t.Fatalf("a rule that is not CEL: %d %s", r.status, r.body)
	}
	if r := ada.do("PUT", e.srv.URL+"/api/v1/change-policy", `{"rules":[{"name":"Many files","weight":50,"when":"change.files_changed > 10"}],"cab":{"groups":["cab"],"count":2}}`); r.status != 200 {
		t.Fatalf("a good policy: %d %s", r.status, r.body)
	}
	r = vic.do("GET", e.srv.URL+"/api/v1/change-policy", "")
	if !strings.Contains(string(r.body), "Many files") || !strings.Contains(string(r.body), `"default":false`) {
		t.Fatalf("the policy: %s", r.body)
	}
}

// Incidents over HTTP: declared by someone who may operate the Repository, read by anyone who may read it, a cause suggested
// and tied by a person, resolved with a time to restore, and the rollback offered but never started by itself.
func TestIncidentsOverHTTP(t *testing.T) {
	e := setupAuth(t, envOpts{})
	ada, otto, vic, nobody := e.signIn(t, "ada"), e.signIn(t, "otto"), e.signIn(t, "vic"), e.signIn(t, "nobody")
	cs, sc := e.api.Engine.Changes(), e.api.Engine.InventoryScope()
	launched := time.Now().Add(-30 * time.Minute).UnixMilli()
	if _, err := cs.Insert(sc, store.Change{ID: "chg_pay", Repository: "pay-api", Environment: "production", DeploymentID: "dep_1", Version: "1.2.0", State: store.ChangeClosedSuccess,
		Source: store.ChangeSourceLaunch, CreatedAt: launched}); err != nil {
		t.Fatal(err)
	}
	u := e.srv.URL
	post := func(b *browser, path, body string) (int, string) {
		r := b.do("POST", u+path, body)
		return r.status, string(r.body)
	}
	// Who may declare: an operator of the Repository, not a viewer, not a stranger.
	decl := `{"repository":"pay-api","environment":"production","title":"Checkout returns 500","severity":"P1"}`
	if code, _ := post(vic, "/api/v1/incidents", decl); code != 403 {
		t.Fatalf("a viewer declared an incident: %d", code)
	}
	if code, _ := post(nobody, "/api/v1/incidents", decl); code != 403 {
		t.Fatalf("someone with no role declared an incident: %d", code)
	}
	if code, body := post(otto, "/api/v1/incidents", `{"repository":"pay-api","title":""}`); code != 400 {
		t.Fatalf("an incident with no title: %d %s", code, body)
	}
	code, body := post(otto, "/api/v1/incidents", decl)
	if code != 201 {
		t.Fatalf("declare: %d %s", code, body)
	}
	var n store.IncidentRecord
	_ = json.Unmarshal([]byte(body), &n)
	if n.Repository != "pay-api" || n.Severity != "P1" || n.State != "open" || n.Source != "manual" || n.CreatedBy != "otto" {
		t.Fatalf("incident: %+v", n)
	}
	// Anyone who may read the Repository reads it; the cause is suggested, not tied.
	r := vic.do("GET", u+"/api/v1/incidents/"+n.ID, "")
	var one struct {
		Incident store.IncidentRecord `json:"incident"`
		Causes   []store.IncidentLink `json:"causes"`
		Rollback struct {
			Available bool   `json:"available"`
			Why       string `json:"why"`
		} `json:"rollback"`
	}
	if err := json.Unmarshal(r.body, &one); err != nil || r.status != 200 || one.Incident.ID != n.ID || len(one.Causes) != 1 || one.Causes[0].ChangeID != "chg_pay" ||
		one.Causes[0].State != store.LinkSuggested || one.Incident.ChangeID != "" || one.Rollback.Available || one.Rollback.Why == "" {
		t.Fatalf("incident: %d %s", r.status, r.body)
	}
	if r := nobody.do("GET", u+"/api/v1/incidents/"+n.ID, ""); r.status != 404 {
		t.Fatalf("a stranger read an incident: %d", r.status)
	}
	if got := nobody.do("GET", u+"/api/v1/incidents", ""); strings.Contains(string(got.body), n.ID) {
		t.Fatalf("a stranger saw it listed: %s", got.body)
	}
	if got := vic.do("GET", u+"/api/v1/incidents?open=1&repository=pay-api", ""); !strings.Contains(string(got.body), n.ID) {
		t.Fatalf("a reader did not see it listed: %s", got.body)
	}
	// A viewer may not act on it; an operator ties the cause, mitigates and resolves; each only once.
	if code, _ := post(vic, "/api/v1/incidents/"+n.ID+"/link", `{"change":"chg_pay"}`); code != 403 {
		t.Fatalf("a viewer tied a cause: %d", code)
	}
	if code, _ := post(otto, "/api/v1/incidents/"+n.ID+"/link", `{}`); code != 400 {
		t.Fatalf("a link with no change: %d", code)
	}
	if code, body := post(otto, "/api/v1/incidents/"+n.ID+"/link", `{"change":"chg_pay"}`); code != 200 || !strings.Contains(body, `"change_id":"chg_pay"`) {
		t.Fatalf("link: %d %s", code, body)
	}
	if code, body := post(otto, "/api/v1/incidents/"+n.ID+"/rollback", ``); code != 409 {
		t.Fatalf("a rollback with nothing to roll back to: %d %s", code, body)
	}
	if code, _ := post(otto, "/api/v1/incidents/"+n.ID+"/mitigate", ``); code != 200 {
		t.Fatalf("mitigate: %d", code)
	}
	if code, _ := post(otto, "/api/v1/incidents/"+n.ID+"/resolve", `{"note":"rolled forward"}`); code != 200 {
		t.Fatalf("resolve: %d", code)
	}
	if code, _ := post(otto, "/api/v1/incidents/"+n.ID+"/resolve", ``); code != 409 {
		t.Fatalf("resolved twice: %d", code)
	}
	r = ada.do("GET", u+"/api/v1/incidents/"+n.ID, "")
	if !strings.Contains(string(r.body), `"minutes_to_restore"`) || !strings.Contains(string(r.body), `"kind":"resolved"`) {
		t.Fatalf("the resolved incident: %s", r.body)
	}
	// The change is now marked as the cause, and counts as a failure.
	cr := ada.do("GET", u+"/api/v1/changes/chg_pay", "")
	if !strings.Contains(string(cr.body), `"result":"caused_incident"`) {
		t.Fatalf("the change: %s", cr.body)
	}
	// A draft is confirmed by an operator.
	if _, err := e.api.Engine.Incidents().Insert(sc, store.IncidentRecord{ID: "inc_draft", Repository: "pay-api", Title: "Verification failed", Draft: true, Source: "verification", OpenedAt: 5}); err != nil {
		t.Fatal(err)
	}
	if got := vic.do("GET", u+"/api/v1/incidents?drafts=1", ""); !strings.Contains(string(got.body), "inc_draft") {
		t.Fatalf("the drafts: %s", got.body)
	}
	if code, _ := post(otto, "/api/v1/incidents/inc_draft/confirm", ``); code != 200 {
		t.Fatalf("confirm: %d", code)
	}
	if code, _ := post(otto, "/api/v1/incidents/inc_draft/confirm", ``); code != 409 {
		t.Fatalf("confirmed twice: %d", code)
	}
}
