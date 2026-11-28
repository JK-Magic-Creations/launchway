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
		if d.Scopes == nil || d.Sizes == nil || d.Settings == nil || d.View == "" || d.Title == "" || d.Summary == "" {
			t.Errorf("%s: a null list or an empty field", d.ID)
		}
	}
}

func TestCheckDashboardRefusesWhatTheCatalogDoesNot(t *testing.T) {
	cases := map[string]DashboardLayout{
		"unknown widget": {Widgets: []DashboardItem{{ID: "nope", Size: "s"}}},
		"twice":          {Widgets: []DashboardItem{{ID: "needs", Size: "m"}, {ID: "needs", Size: "m"}}},
		"bad size":       {Widgets: []DashboardItem{{ID: "clearances", Size: "l"}}},
		"bad scope":      {Widgets: []DashboardItem{{ID: "failed", Size: "s", Scope: "bogus"}}},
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
	got, bad := checkDashboard(DashboardLayout{Widgets: []DashboardItem{{ID: "needs", Size: "m"}, {ID: "setup", Size: "s", Scope: "mine"}}})
	if bad != "" || got.Widgets[0].Scope != "mine" || got.Widgets[1].Scope != "" {
		t.Errorf("scopes not cleaned: %+v %q", got, bad)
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
	if r := ada.do("GET", base+"/api/v1/dashboard/widgets", ""); r.status != 200 || !strings.Contains(string(r.body), `"view":"line-of-changes"`) {
		t.Errorf("catalog: %d %s", r.status, r.body)
	}
}
