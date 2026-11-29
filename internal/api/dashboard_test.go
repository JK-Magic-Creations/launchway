package api

import (
	"strings"
	"testing"
)

func TestEveryRoleDefaultIsAValidDashboard(t *testing.T) {
	for _, r := range DashboardRoles {
		l := defaultDashboard(r.ID)
		if len(l.Widgets) == 0 {
			t.Errorf("%s: empty default", r.ID)
		}
		if _, bad := checkDashboard(l); bad != "" {
			t.Errorf("%s: %s", r.ID, bad)
		}
	}
}

func TestTheCatalogHasNoNullLists(t *testing.T) {
	for _, d := range DashboardCatalog {
		if d.Viewing == nil || d.Sizes == nil || d.Settings == nil || d.Title == "" || d.Summary == "" {
			t.Errorf("%s: a null list or an empty field", d.ID)
		}
	}
}

func TestCheckDashboardRefusesWhatTheCatalogDoesNot(t *testing.T) {
	cases := map[string]DashboardLayout{
		"unknown widget": {Widgets: []DashboardItem{{ID: "nope", Size: "s"}}},
		"twice":          {Widgets: []DashboardItem{{ID: "needs", Size: "m"}, {ID: "needs", Size: "m"}}},
		"bad size":       {Widgets: []DashboardItem{{ID: "setup", Size: "l"}}},
		"bad viewing":    {Widgets: []DashboardItem{{ID: "finished", Size: "m"}}, Viewing: "bogus"},
		"bad period":     {Widgets: []DashboardItem{{ID: "finished", Size: "m"}}, Period: 45},
	}
	for name, l := range cases {
		if _, bad := checkDashboard(l); bad == "" {
			t.Errorf("%s: accepted", name)
		}
	}
	long := DashboardLayout{}
	for i := 0; i < maxDashboardWidgets+1; i++ {
		long.Widgets = append(long.Widgets, DashboardItem{ID: "needs", Size: "m"})
	}
	if _, bad := checkDashboard(long); bad == "" {
		t.Error("an over-long dashboard was accepted")
	}
	got, bad := checkDashboard(DashboardLayout{Widgets: []DashboardItem{{ID: "needs", Size: "m"}}, Viewing: "mine", Period: 90})
	if bad != "" || got.Viewing != "mine" || got.Period != 90 {
		t.Errorf("the page's viewing and period are kept with the layout: %+v %q", got, bad)
	}
}

func TestDashboardRoundTripAndRoleDefaults(t *testing.T) {
	e, _ := hostedEnv(t, envOpts{})
	ada, otto := e.signIn(t, "ada"), e.signIn(t, "otto")
	base := e.srv.URL
	if r := otto.do("GET", base+"/api/v1/me/dashboard", ""); r.status != 200 || !strings.Contains(string(r.body), `"customized":false`) {
		t.Fatalf("a fresh dashboard: %d %s", r.status, r.body)
	}
	if r := otto.do("PUT", base+"/api/v1/me/dashboard", `{"widgets":[{"id":"nope","size":"s"}]}`); r.status != 400 {
		t.Errorf("an unknown widget: %d", r.status)
	}
	if r := otto.do("PUT", base+"/api/v1/me/dashboard", `{"widgets":[{"id":"setup","size":"s","settings":{"x":1}}]}`); r.status != 200 || !strings.Contains(string(r.body), `"customized":true`) {
		t.Fatalf("saving: %d %s", r.status, r.body)
	}
	if r := ada.do("GET", base+"/api/v1/me/dashboard", ""); strings.Contains(string(r.body), `"customized":true`) {
		t.Errorf("one person's arrangement reached another: %s", r.body)
	}
	if r := otto.do("DELETE", base+"/api/v1/me/dashboard", ""); !strings.Contains(string(r.body), `"customized":false`) {
		t.Errorf("reset: %s", r.body)
	}
	if r := otto.do("PUT", base+"/api/v1/dashboards/roles/developer", `{"widgets":[]}`); r.status != 403 {
		t.Errorf("a non-administrator setting a role default: %d", r.status)
	}
	if r := ada.do("PUT", base+"/api/v1/dashboards/roles/developer", `{"widgets":[{"id":"needs","size":"l","scope":"all"}]}`); r.status != 200 {
		t.Fatalf("role default: %d %s", r.status, r.body)
	}
	if r := otto.do("GET", base+"/api/v1/me/dashboard?role=developer", ""); !strings.Contains(string(r.body), `"size":"l"`) {
		t.Errorf("the role default did not reach a person: %s", r.body)
	}
	if r := ada.do("GET", base+"/api/v1/dashboard/widgets", ""); r.status != 200 || !strings.Contains(string(r.body), `"id":"finished"`) || strings.Contains(string(r.body), `"id":"changes"`) || strings.Contains(string(r.body), `"id":"failed"`) {
		t.Errorf("catalog: %d %s", r.status, r.body)
	}
}

func TestAStoredLayoutLosesOnlyWhatTheCatalogForgot(t *testing.T) {
	e, _ := hostedEnv(t, envOpts{})
	otto := e.signIn(t, "otto")
	doc := `{"widgets":[{"id":"needs","size":"m","scope":"mine"},{"id":"gone-widget","size":"s"},{"id":"setup","size":"s"}]}`
	if err := e.eng.DashboardPut("user", "otto", doc, "otto"); err != nil {
		t.Fatal(err)
	}
	r := otto.do("GET", e.srv.URL+"/api/v1/me/dashboard", "")
	if !strings.Contains(string(r.body), `"customized":true`) || strings.Contains(string(r.body), "gone-widget") || !strings.Contains(string(r.body), `"id":"setup"`) {
		t.Fatalf("the rest of the layout should stay: %s", r.body)
	}
}

func TestWidgetsWithSettingsAndTheSizeOfADashboard(t *testing.T) {
	e, _ := hostedEnv(t, envOpts{})
	otto := e.signIn(t, "otto")
	put := func(body string) int { return otto.do("PUT", e.srv.URL+"/api/v1/me/dashboard", body).status }
	if got := put(`{"widgets":[{"id":"note","size":"m","settings":{"title":"Runbook","text":"See **this**"}},{"id":"note-2","size":"s","settings":{"text":"two","extra":"dropped"}},{"id":"pinned","size":"s","settings":{"href":"/pipelines?result=bad"}}]}`); got != 200 {
		t.Fatalf("notes and a pinned view: %d", got)
	}
	r := otto.do("GET", e.srv.URL+"/api/v1/me/dashboard", "")
	if strings.Contains(string(r.body), "dropped") || !strings.Contains(string(r.body), "Runbook") {
		t.Errorf("settings: %s", r.body)
	}
	for name, body := range map[string]string{
		"a second widget that may be once": `{"widgets":[{"id":"needs-2","size":"m"}]}`,
		"an address elsewhere":             `{"widgets":[{"id":"pinned","size":"s","settings":{"href":"https://example.com"}}]}`,
		"a setting that is not text":       `{"widgets":[{"id":"note","size":"m","settings":{"text":5}}]}`,
		"a long note":                      `{"widgets":[{"id":"note","size":"m","settings":{"text":"` + strings.Repeat("x", 4001) + `"}}]}`,
	} {
		if got := put(body); got != 400 {
			t.Errorf("%s: %d", name, got)
		}
	}
	if got := put(`{"widgets":[],"pad":"` + strings.Repeat("x", 70<<10) + `"}`); got != 413 {
		t.Errorf("an over-long body: %d", got)
	}
}

func TestOldHomePanelsBecomeWidgetsOnce(t *testing.T) {
	e, _ := hostedEnv(t, envOpts{})
	otto := e.signIn(t, "otto")
	if err := e.eng.SetUserLayout("otto", "home", `{"hidden":["x"],"panels":[{"id":"note:a1","type":"note","title":"Runbook","size":2,"settings":{"text":"hello"}},{"id":"pin:b2","type":"pinned","title":"Bad ones","size":1,"settings":{"href":"/pipelines?result=bad"}},{"id":"c","type":"continue","title":"x","size":3,"settings":{}}]}`); err != nil {
		t.Fatal(err)
	}
	r := otto.do("GET", e.srv.URL+"/api/v1/me/dashboard?role=developer", "")
	for _, want := range []string{`"id":"note"`, `"id":"pinned"`, "Runbook", "hello", "/pipelines?result=bad", `"customized":true`} {
		if !strings.Contains(string(r.body), want) {
			t.Errorf("missing %s: %s", want, r.body)
		}
	}
	if strings.Contains(string(r.body), `"continue"`) {
		t.Errorf("a panel that is not a widget came along: %s", r.body)
	}
	if doc, _ := e.eng.UserLayout("otto", "home"); strings.Contains(doc, "panels") || !strings.Contains(doc, "hidden") {
		t.Errorf("the old document should lose only its panels: %s", doc)
	}
	otto.do("DELETE", e.srv.URL+"/api/v1/me/dashboard", "")
	if r := otto.do("GET", e.srv.URL+"/api/v1/me/dashboard?role=developer", ""); strings.Contains(string(r.body), `"id":"note"`) {
		t.Errorf("a reset brought the notes back: %s", r.body)
	}
}

// A shipped widget is customized, not forked: how it is drawn and what it is narrowed to are settings of the layout item.
func TestShippedWidgetsTakeAViewAndFilters(t *testing.T) {
	ok, bad := checkDashboard(DashboardLayout{Widgets: []DashboardItem{{ID: "finished", Size: "m", Settings: map[string]any{"view": "number", "filter_project": "web", "filter_branch": "main", "other": "x"}}}})
	if bad != "" {
		t.Fatal(bad)
	}
	got := ok.Widgets[0].Settings
	if got["view"] != "number" || got["filter_project"] != "web" || got["filter_branch"] != "main" || got["other"] != nil {
		t.Errorf("settings kept: %v", got)
	}
	for name, set := range map[string]map[string]any{
		"a view it cannot take":     {"view": "chart"},
		"a filter that is code":     {"filter_project": "x'; DROP TABLE runs"},
		"a filter that is not text": {"filter_project": 5},
	} {
		if _, bad := checkDashboard(DashboardLayout{Widgets: []DashboardItem{{ID: "finished", Size: "m", Settings: set}}}); bad == "" {
			t.Errorf("%s: accepted", name)
		}
	}
	// A widget that declares no filters does not keep one.
	l, bad := checkDashboard(DashboardLayout{Widgets: []DashboardItem{{ID: "setup", Size: "s", Settings: map[string]any{"filter_project": "web", "view": "number"}}}})
	if bad != "" || l.Widgets[0].Settings != nil {
		t.Errorf("setup: %v %q", l.Widgets[0].Settings, bad)
	}
}

// Recent activity was renamed Finished Flights: a stored layout keeps it, with its size and settings, unless the new
// one is already there. The widgets that were removed outright are dropped.
func TestARenamedWidgetKeepsItsPlace(t *testing.T) {
	in := DashboardLayout{Widgets: []DashboardItem{
		{ID: "needs", Size: "m"}, {ID: "changes", Size: "l"},
		{ID: "activity", Size: "l", Settings: map[string]any{"view": "number"}}, {ID: "failed", Size: "s"},
	}}
	got := dropUnknown(in)
	if len(got.Widgets) != 2 || got.Widgets[1].ID != "finished" || got.Widgets[1].Size != "l" || got.Widgets[1].Settings["view"] != "number" {
		t.Errorf("renamed: %+v", got.Widgets)
	}
	both := dropUnknown(DashboardLayout{Widgets: []DashboardItem{{ID: "finished", Size: "m"}, {ID: "activity", Size: "m"}}})
	if len(both.Widgets) != 1 || both.Widgets[0].ID != "finished" {
		t.Errorf("both: %+v", both.Widgets)
	}
	if _, bad := checkLayout(got, nil); bad != "" {
		t.Errorf("the result is a valid layout: %s", bad)
	}
}
