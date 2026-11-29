package api

import (
	"bytes"
	_ "embed"
	"encoding/json"
	"fmt"
	"regexp"
	"slices"
)

// The catalog of shipped widgets is written once, in web/src/dash/widgets (one file per widget). `npm run widgets:catalog`
// writes this file from them (web/src/dash/catalog.test.ts, which also fails when it is out of date), and the server
// embeds it to check layouts and to answer GET /api/v1/dashboard/widgets, the CLI and MCP. A widget added on one side only
// is caught by a test on each side (TestWidgetCatalog here, the catalog test there) before it can be hidden from a person.
//
//go:embed widgets.json
var widgetsJSON []byte

// DashboardCatalog lists the shipped widgets, in the order of their ids.
var DashboardCatalog = mustCatalog(widgetsJSON)

var (
	widgetIDRe     = regexp.MustCompile(`^[a-z][a-z0-9]{1,15}$`)
	catalogSizes   = []string{"s", "m", "l"}
	catalogWho     = []string{"", "administrator", "runners"}
	catalogFormats = []string{"line", "textarea", "address", "project"}
	catalogViews   = []string{"list", "number"}
	catalogFilters = []string{"project", "branch"}
)

// parseCatalog reads and checks the embedded catalog: every field is known, every widget well formed. A widget with no
// viewing choices or settings gets an empty list (the page reads a list, never null).
func parseCatalog(b []byte) ([]WidgetDef, error) {
	var file struct {
		Widgets []WidgetDef `json:"widgets"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&file); err != nil {
		return nil, fmt.Errorf("widgets.json: %w", err)
	}
	seen := map[string]bool{}
	for i := range file.Widgets {
		d := &file.Widgets[i]
		if err := checkWidget(d); err != nil {
			return nil, fmt.Errorf("widgets.json: widget %q: %w", d.ID, err)
		}
		if seen[d.ID] {
			return nil, fmt.Errorf("widgets.json: the widget %q is there twice", d.ID)
		}
		seen[d.ID] = true
		if d.Viewing == nil {
			d.Viewing = []string{}
		}
		if d.Settings == nil {
			d.Settings = map[string]any{"type": "object", "properties": map[string]any{}}
		}
	}
	if len(file.Widgets) == 0 {
		return nil, fmt.Errorf("widgets.json holds no widget")
	}
	return file.Widgets, nil
}

func checkWidget(d *WidgetDef) error {
	allViewings := []string{viewMine, viewTeam, viewAll}
	switch {
	case !widgetIDRe.MatchString(d.ID):
		return fmt.Errorf("the id is a lower case word of at most 16 letters and digits")
	case d.Title == "" || d.Summary == "":
		return fmt.Errorf("it needs a title and the question it answers")
	case len(d.Sizes) == 0 || !subset(d.Sizes, catalogSizes):
		return fmt.Errorf("its sizes are some of s, m and l, the default first")
	case len(d.Levels) == 0 || !subset(d.Levels, dashLevels):
		return fmt.Errorf("it names the levels it is for, among %v", dashLevels)
	case !subset(d.Viewing, allViewings):
		return fmt.Errorf("its viewing is some of %v", allViewings)
	case !subset(d.Views, catalogViews) || !subset(d.Filters, catalogFilters):
		return fmt.Errorf("its views are some of %v and its filters some of %v", catalogViews, catalogFilters)
	case !slices.Contains(catalogWho, d.Who):
		return fmt.Errorf("who is administrator or runners, or not said")
	case d.Custom != nil || d.View != "":
		return fmt.Errorf("a shipped widget draws itself: it has no custom definition or view")
	}
	props, _ := d.Settings["properties"].(map[string]any)
	if d.Settings != nil && d.Settings["type"] != "object" {
		return fmt.Errorf("its settings are an object")
	}
	for k, v := range props {
		p, _ := v.(map[string]any)
		if p["type"] != "string" || !slices.Contains(catalogFormats, fmt.Sprint(p["format"])) || p["title"] == "" || p["maxLength"] == nil {
			return fmt.Errorf("the setting %q is a text with a title, a format (%v) and a longest length", k, catalogFormats)
		}
	}
	return nil
}

// subset reports whether every member of in is one of the allowed.
func subset(in, allowed []string) bool {
	for _, x := range in {
		if !slices.Contains(allowed, x) {
			return false
		}
	}
	return true
}

func mustCatalog(b []byte) []WidgetDef {
	defs, err := parseCatalog(b)
	if err != nil {
		panic(err) // the file is part of the build: a bad one is caught by TestWidgetCatalog long before it is shipped
	}
	return defs
}
