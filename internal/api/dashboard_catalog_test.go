package api

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

// The catalog of shipped widgets is written in web/src/dash/widgets and embedded here as widgets.json (the web test
// catalog.test.ts writes it and fails when it is out of date). These tests are the server's half: the file is well formed,
// every id the server's own defaults name is in it, at a level and a size it supports, and every level has a default, so a
// widget that exists on one side only is caught by a test and never hidden from a person.

func TestWidgetCatalog(t *testing.T) {
	defs, err := parseCatalog(widgetsJSON)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]bool{}
	for _, d := range defs {
		if ids[d.ID] {
			t.Errorf("%s is there twice", d.ID)
		}
		ids[d.ID] = true
		if d.Sizes[0] == "" || d.Settings == nil || d.Viewing == nil {
			t.Errorf("%s: a null list", d.ID)
		}
	}
	if !slices.IsSortedFunc(defs, func(a, b WidgetDef) int { return strings.Compare(a.ID, b.ID) }) {
		t.Error("the catalog is in the order of the ids, as the web writes it")
	}
	// The widgets taken out by the owner's decision are gone for good.
	for _, gone := range []string{"changes", "failed", "project", "activity"} {
		if ids[gone] {
			t.Errorf("%s was removed from the catalog", gone)
		}
	}
	// Every default, of every role and of every level, is made of widgets that are there, take the level and the size.
	for _, r := range DashboardRoles {
		checkDefault(t, "role "+r.ID, "home", defaultDashboard(r.ID))
	}
	for _, level := range dashLevels[1:] {
		l := defaultAtLevel(level)
		if len(l.Widgets) == 0 {
			t.Errorf("the level %s has no default", level)
		}
		checkDefault(t, "level "+level, level, l)
	}
}

func checkDefault(t *testing.T, name, level string, l DashboardLayout) {
	t.Helper()
	if len(l.Widgets) == 0 {
		t.Errorf("%s: empty", name)
	}
	for _, it := range l.Widgets {
		d := widgetDef(it.ID)
		switch {
		case d == nil:
			t.Errorf("%s: the widget %q is not in the catalog", name, it.ID)
		case !slices.Contains(d.Sizes, it.Size):
			t.Errorf("%s: %s has no size %s", name, it.ID, it.Size)
		case !supportsLevel(d, level):
			t.Errorf("%s: %s is not for the level %s", name, it.ID, level)
		}
	}
}

func TestWidgetCatalogRefusesABadFile(t *testing.T) {
	good := `{"id":"wx","title":"X","description":"Why?","sizes":["m"],"levels":["home"],"viewing":[],"settings":{"type":"object","properties":{}}}`
	cases := map[string]string{
		"an unknown field":    strings.Replace(good, `"viewing":[]`, `"viewing":[],"tall":true`, 1),
		"a bad id":            strings.Replace(good, `"id":"wx"`, `"id":"X-1"`, 1),
		"no sizes":            strings.Replace(good, `"sizes":["m"]`, `"sizes":[]`, 1),
		"an unknown size":     strings.Replace(good, `"sizes":["m"]`, `"sizes":["xl"]`, 1),
		"an unknown level":    strings.Replace(good, `"levels":["home"]`, `"levels":["planet"]`, 1),
		"no level":            strings.Replace(good, `"levels":["home"]`, `"levels":[]`, 1),
		"an unknown who":      strings.Replace(good, `"viewing":[]`, `"viewing":[],"who":"everyone"`, 1),
		"an unknown format":   strings.Replace(good, `"properties":{}`, `"properties":{"a":{"type":"string","title":"A","format":"html","maxLength":5}}`, 1),
		"no question":         strings.Replace(good, `"description":"Why?"`, `"description":""`, 1),
		"a custom definition": strings.Replace(good, `"viewing":[]`, `"viewing":[],"custom":{}`, 1),
	}
	if _, err := parseCatalog([]byte(`{"widgets":[` + good + `]}`)); err != nil {
		t.Fatalf("the good one: %v", err)
	}
	if _, err := parseCatalog([]byte(`{"widgets":[` + good + `,` + good + `]}`)); err == nil {
		t.Error("the same id twice was accepted")
	}
	for name, w := range cases {
		if _, err := parseCatalog([]byte(`{"widgets":[` + w + `]}`)); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

// The API, the CLI and MCP all read the one embedded file: the ids they list are the same set.
func TestCatalogParity(t *testing.T) {
	e := leadsEnv(t)
	vic := e.signIn(t, "vic")
	var got struct{ Widgets []WidgetDef }
	vic.do("GET", e.srv.URL+"/api/v1/dashboard/widgets", "").json(t, &got)
	var served, embedded []string
	for _, d := range got.Widgets {
		if d.Custom == nil {
			served = append(served, d.ID)
		}
	}
	for _, d := range DashboardCatalog {
		embedded = append(embedded, d.ID)
	}
	if !slices.Equal(served, embedded) {
		t.Errorf("served %v, embedded %v", served, embedded)
	}
	// The embedded bytes are the file on disk, so a test run from a stale build cannot pass for the file in the tree.
	disk, err := os.ReadFile("widgets.json")
	if err != nil || !bytes.Equal(disk, widgetsJSON) {
		t.Errorf("widgets.json on disk differs from the embedded one: %v", err)
	}
	var again struct{ Widgets []json.RawMessage }
	if json.Unmarshal(widgetsJSON, &again) != nil || len(again.Widgets) != len(DashboardCatalog) {
		t.Error("the embedded file is not the catalog")
	}
}
