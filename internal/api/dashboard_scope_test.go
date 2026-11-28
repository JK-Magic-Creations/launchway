package api

import (
	"strings"
	"testing"
)

// The same widget system at every level: the catalog and the layouts are asked for a level, and each level keeps its own.
func TestLayoutsAreKeptForEachLevel(t *testing.T) {
	e := leadsEnv(t)
	base := e.srv.URL
	vic, nobody, ada := e.signIn(t, "vic"), e.signIn(t, "nobody"), e.signIn(t, "ada")

	var cat struct{ Widgets []WidgetDef }
	vic.do("GET", base+"/api/v1/dashboard/widgets?scope=environment", "").json(t, &cat)
	got := map[string]bool{}
	for _, d := range cat.Widgets {
		got[d.ID] = true
	}
	if !got["metrics"] || !got["launches"] || got["setup"] || got["queue"] {
		t.Errorf("the widgets of an environment: %v", got)
	}
	if r := vic.do("GET", base+"/api/v1/dashboard/widgets?scope=planet", ""); r.status != 400 {
		t.Errorf("an unknown level: %d", r.status)
	}

	// A level's own default, and nothing for what a person cannot see.
	var a dashAnswer
	vic.do("GET", base+"/api/v1/me/dashboard?scope=project&id=pay-api", "").json(t, &a)
	if a.Customized || widgetIDs(a.Layout) != "metrics,changes,running,failed,launches" {
		t.Errorf("project default: %+v", a)
	}
	if r := nobody.do("GET", base+"/api/v1/me/dashboard?scope=project&id=pay-api", ""); r.status != 404 {
		t.Errorf("a project the person cannot read: %d", r.status)
	}
	if r := vic.do("GET", base+"/api/v1/me/dashboard?scope=project", ""); r.status != 400 {
		t.Errorf("a level without what it is about: %d", r.status)
	}

	// A person's layout at one level changes nothing at another, or on Home.
	if r := vic.do("PUT", base+"/api/v1/me/dashboard?scope=project&id=pay-api", `{"widgets":[{"id":"setup","size":"s"}]}`); r.status != 400 || !strings.Contains(string(r.body), "not for the level") {
		t.Errorf("a widget the level does not take: %d %s", r.status, r.body)
	}
	if r := vic.do("PUT", base+"/api/v1/me/dashboard?scope=project&id=pay-api", `{"widgets":[{"id":"metrics","size":"l"}]}`); r.status != 200 {
		t.Fatalf("saving at a level: %d %s", r.status, r.body)
	}
	vic.do("GET", base+"/api/v1/me/dashboard?scope=project&id=pay-api", "").json(t, &a)
	if !a.Customized || widgetIDs(a.Layout) != "metrics" {
		t.Errorf("after saving: %+v", a)
	}
	a = dashAnswer{}
	vic.do("GET", base+"/api/v1/me/dashboard?scope=environment&id=pay-api/prod", "").json(t, &a)
	if a.Customized {
		t.Errorf("another level shows it: %+v", a)
	}
	if h := getDash(t, vic, base); h.Customized {
		t.Errorf("Home shows it: %+v", h)
	}
	if r := vic.do("DELETE", base+"/api/v1/me/dashboard?scope=project&id=pay-api", ""); r.status != 200 || strings.Contains(string(r.body), `"customized":true`) {
		t.Errorf("reset: %d %s", r.status, r.body)
	}

	// Each role has a default for each level, set by an administrator.
	if r := vic.do("PUT", base+"/api/v1/dashboards/roles/developer?scope=project", `{"widgets":[{"id":"failed","size":"m"}]}`); r.status != 403 {
		t.Errorf("a non-administrator: %d", r.status)
	}
	if r := ada.do("PUT", base+"/api/v1/dashboards/roles/developer?scope=project", `{"widgets":[{"id":"failed","size":"m"}]}`); r.status != 200 {
		t.Fatalf("a role's default at a level: %d %s", r.status, r.body)
	}
	vic.do("GET", base+"/api/v1/me/dashboard?scope=project&id=pay-api&role=developer", "").json(t, &a)
	if widgetIDs(a.Layout) != "failed" || a.Customized {
		t.Errorf("the role's default at the level: %+v", a)
	}
}
