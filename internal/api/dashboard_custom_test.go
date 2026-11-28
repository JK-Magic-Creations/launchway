package api

import (
	"encoding/json"
	"strings"
	"sync"
	"testing"
)

const runsQuery = `{"title":"Failed on web","view":"list","sizes":["m"],"audience":"person","source":{"kind":"query","query":{"entity":"runs","filters":{"project":"web"},"limit":5}}}`

func createWidget(t *testing.T, b *browser, base, body string) (int, CustomWidget) {
	t.Helper()
	r := b.do("POST", base+"/api/v1/dashboard/custom-widgets", body)
	var w CustomWidget
	_ = json.Unmarshal(r.body, &w)
	return r.status, w
}

func TestCustomWidgetsAreValidatedBeforeTheyAreKept(t *testing.T) {
	e := leadsEnv(t)
	base := e.srv.URL
	otto := e.signIn(t, "otto")
	bad := map[string]string{
		"no title":              `{"title":"","view":"list","sizes":["m"],"audience":"person","source":{"kind":"query","query":{"entity":"runs"}}}`,
		"an unknown view":       `{"title":"x","view":"pie","sizes":["m"],"audience":"person","source":{"kind":"query","query":{"entity":"runs"}}}`,
		"an unknown size":       `{"title":"x","view":"list","sizes":["xl"],"audience":"person","source":{"kind":"query","query":{"entity":"runs"}}}`,
		"an unknown entity":     `{"title":"x","view":"list","sizes":["m"],"audience":"person","source":{"kind":"query","query":{"entity":"users"}}}`,
		"an unbounded query":    `{"title":"x","view":"list","sizes":["m"],"audience":"person","source":{"kind":"query","query":{"entity":"runs","limit":5000}}}`,
		"a filter it has not":   `{"title":"x","view":"list","sizes":["m"],"audience":"person","source":{"kind":"query","query":{"entity":"runs","filters":{"password":"x"}}}}`,
		"a filter that is code": `{"title":"x","view":"list","sizes":["m"],"audience":"person","source":{"kind":"query","query":{"entity":"runs","filters":{"project":"web'; DROP TABLE runs; --"}}}}`,
		"a value off the list":  `{"title":"x","view":"list","sizes":["m"],"audience":"person","source":{"kind":"query","query":{"entity":"runs","filters":{"status":"exploded"}}}}`,
		"two sources":           `{"title":"x","view":"list","sizes":["m"],"audience":"person","source":{"kind":"query","query":{"entity":"runs"},"insights":{"metric":"runs"}}}`,
		"an unknown metric":     `{"title":"x","view":"number","sizes":["s"],"audience":"person","source":{"kind":"insights","insights":{"metric":"salaries"}}}`,
		"too many days":         `{"title":"x","view":"number","sizes":["s"],"audience":"person","source":{"kind":"insights","insights":{"metric":"runs","days":900}}}`,
		"a link elsewhere":      `{"title":"x","view":"list","sizes":["m"],"audience":"person","settings":{"link":"https://example.com"},"source":{"kind":"query","query":{"entity":"runs"}}}`,
		"a setting it has not":  `{"title":"x","view":"list","sizes":["m"],"audience":"person","settings":{"token":"s3cret"},"source":{"kind":"query","query":{"entity":"runs"}}}`,
		"an organization one by someone who is not an administrator": `{"title":"x","view":"list","sizes":["m"],"audience":"organization","source":{"kind":"query","query":{"entity":"runs"}}}`,
		"a project one by someone who does not lead it":              `{"title":"x","view":"list","sizes":["m"],"audience":"project","project":"pay-api","source":{"kind":"query","query":{"entity":"runs"}}}`,
		"code in a chart":                `{"title":"x","view":"chart","sizes":["m"],"audience":"person","source":{"kind":"code","code":{"project":"pay-api","step":"s"}}}`,
		"code that is not a lookup step": `{"title":"x","view":"list","sizes":["m"],"audience":"person","source":{"kind":"code","code":{"project":"pay-api","step":"nothing"}}}`,
	}
	for name, body := range bad {
		if got, _ := createWidget(t, otto, base, body); got != 400 {
			t.Errorf("%s: %d", name, got)
		}
	}
	// A query without a limit gets one.
	got, w := createWidget(t, otto, base, `{"title":"Runs","view":"list","sizes":["m"],"audience":"person","source":{"kind":"query","query":{"entity":"runs"}}}`)
	if got != 201 || w.Source.Query.Limit != 10 || !strings.HasPrefix(w.ID, "x-") {
		t.Errorf("a plain query: %d %+v", got, w)
	}
	// Code needs the operator role on its Repository: a viewer's is refused whatever the step.
	vic := e.signIn(t, "vic")
	if got, _ := createWidget(t, vic, base, `{"title":"x","view":"list","sizes":["m"],"audience":"person","source":{"kind":"code","code":{"project":"pay-api","step":"s"}}}`); got != 400 {
		t.Errorf("a viewer running code: %d", got)
	}
}

func TestCustomWidgetsAreSeenAndReadWithTheCallersRights(t *testing.T) {
	e := leadsEnv(t)
	base := e.srv.URL
	ada, lena, otto, vic, nobody := e.signIn(t, "ada"), e.signIn(t, "lena"), e.signIn(t, "otto"), e.signIn(t, "vic"), e.signIn(t, "nobody")
	e.startRun(t, "web")
	e.startRun(t, "pay-api")

	// A person's own widget is theirs alone.
	st, mine := createWidget(t, ada, base, runsQuery)
	if st != 201 {
		t.Fatal(st)
	}
	var list struct{ Widgets []CustomWidget }
	vic.do("GET", base+"/api/v1/dashboard/custom-widgets", "").json(t, &list)
	if len(list.Widgets) != 0 {
		t.Errorf("vic sees another person's widget: %+v", list.Widgets)
	}
	if r := vic.do("GET", base+"/api/v1/dashboard/custom-widgets/"+mine.ID+"/data", ""); r.status != 404 {
		t.Errorf("reading another person's widget: %d", r.status)
	}
	if r := vic.do("PUT", base+"/api/v1/dashboard/custom-widgets/"+mine.ID, runsQuery); r.status != 404 {
		t.Errorf("editing another person's widget: %d", r.status)
	}
	if r := vic.do("PUT", base+"/api/v1/me/dashboard", `{"widgets":[{"id":"`+mine.ID+`","size":"m"}]}`); r.status != 400 {
		t.Errorf("putting another person's widget on a layout: %d", r.status)
	}

	// A widget for a Project is seen by those who can read it, edited by its lead.
	body := `{"title":"Pay runs","view":"list","sizes":["m"],"audience":"project","project":"pay-api","source":{"kind":"query","query":{"entity":"runs","filters":{"project":"pay-api"}}}}`
	if st, _ := createWidget(t, otto, base, body); st != 400 {
		t.Errorf("an operator sharing with the Project: %d", st)
	}
	st, pw := createWidget(t, lena, base, body)
	if st != 201 {
		t.Fatalf("a lead sharing with the Project: %d", st)
	}
	list.Widgets = nil
	vic.do("GET", base+"/api/v1/dashboard/custom-widgets", "").json(t, &list)
	if len(list.Widgets) != 1 || list.Widgets[0].ID != pw.ID || list.Widgets[0].MayEdit {
		t.Errorf("vic's widgets: %+v", list.Widgets)
	}
	list.Widgets = nil
	nobody.do("GET", base+"/api/v1/dashboard/custom-widgets", "").json(t, &list)
	if len(list.Widgets) != 0 {
		t.Errorf("a person who cannot read the Project sees its widget: %+v", list.Widgets)
	}
	if r := vic.do("DELETE", base+"/api/v1/dashboard/custom-widgets/"+pw.ID, ""); r.status != 403 {
		t.Errorf("a viewer deleting a Project's widget: %d", r.status)
	}
	var data WidgetData
	if r := vic.do("GET", base+"/api/v1/dashboard/custom-widgets/"+pw.ID+"/data", ""); r.status != 200 {
		t.Fatalf("data: %d %s", r.status, r.body)
	} else {
		r.json(t, &data)
	}
	if data.Count != 1 || len(data.Rows) != 1 || !strings.HasPrefix(data.Rows[0].Label, "pay-api #") || !strings.HasPrefix(data.Rows[0].Href, "/runs/") {
		t.Errorf("the rows: %+v", data)
	}

	// The same query, pointed at a Project the caller may not read, answers nothing rather than leaking.
	st, spy := createWidget(t, vic, base, strings.Replace(runsQuery, `"person"`, `"person"`, 1))
	if st != 201 {
		t.Fatal(st)
	}
	if r := vic.do("GET", base+"/api/v1/dashboard/custom-widgets/"+spy.ID+"/data", ""); r.status != 200 {
		t.Fatal(r.status)
	} else if json.Unmarshal(r.body, &data); data.Count != 0 || len(data.Rows) != 0 {
		t.Errorf("vic read the runs of web: %+v", data)
	}
	if r := ada.do("GET", base+"/api/v1/dashboard/custom-widgets/"+mine.ID+"/data", ""); r.status != 200 {
		t.Fatal(r.status)
	} else if json.Unmarshal(r.body, &data); data.Count != 1 {
		t.Errorf("ada reading web: %+v", data)
	}

	// An administrator's widget for everyone, and it appears in the catalog like a shipped one.
	st, org := createWidget(t, ada, base, strings.Replace(runsQuery, `"person"`, `"organization"`, 1))
	if st != 201 {
		t.Fatalf("an organization widget: %d", st)
	}
	var cat struct{ Widgets []WidgetDef }
	nobody.do("GET", base+"/api/v1/dashboard/widgets", "").json(t, &cat)
	found := false
	for _, d := range cat.Widgets {
		found = found || (d.ID == org.ID && d.Custom != nil)
		if d.ID == mine.ID {
			t.Error("a personal widget is in another person's catalog")
		}
	}
	if !found {
		t.Error("the organization widget is not in the catalog")
	}
	// It can sit on a layout, and, once deleted, falls off it without breaking the rest.
	if r := nobody.do("PUT", base+"/api/v1/me/dashboard", `{"widgets":[{"id":"needs","size":"m"},{"id":"`+org.ID+`","size":"m"}]}`); r.status != 200 {
		t.Fatalf("layout with a custom widget: %d %s", r.status, r.body)
	}
	if r := nobody.do("DELETE", base+"/api/v1/dashboard/custom-widgets/"+org.ID, ""); r.status != 403 && r.status != 404 {
		t.Errorf("a non-administrator deleting an organization widget: %d", r.status)
	}
	if r := ada.do("DELETE", base+"/api/v1/dashboard/custom-widgets/"+org.ID, ""); r.status != 200 {
		t.Fatal(r.status)
	}
	var a dashAnswer
	nobody.do("GET", base+"/api/v1/me/dashboard", "").json(t, &a)
	if widgetIDs(a.Layout) != "needs" {
		t.Errorf("after deleting: %s", widgetIDs(a.Layout))
	}
}

func TestAnInsightsWidgetAnswersOnlyForWhatThePersonMaySee(t *testing.T) {
	e := leadsEnv(t)
	base := e.srv.URL
	vic := e.signIn(t, "vic")
	st, w := createWidget(t, vic, base, `{"title":"Flights","view":"number","sizes":["s"],"audience":"person","source":{"kind":"insights","insights":{"metric":"runs","days":7}}}`)
	if st != 201 {
		t.Fatal(st)
	}
	var d WidgetData
	r := vic.do("GET", base+"/api/v1/dashboard/custom-widgets/"+w.ID+"/data", "")
	r.json(t, &d)
	if r.status != 200 || d.Value == nil {
		t.Errorf("insights data: %d %s", r.status, r.body)
	}
	if st, _ := createWidget(t, vic, base, `{"title":"Flights","view":"number","sizes":["s"],"audience":"person","source":{"kind":"insights","insights":{"metric":"runs","project":"web"}}}`); st != 400 {
		t.Errorf("a measure of a Project the person cannot read: %d", st)
	}
}

// A widget whose data is made by code runs a lookup step on a runner, under the form lookup's caps and rights; the
// browser and the server run nothing.
func TestCodeBehindAWidgetUsesTheLookupContractAndCaps(t *testing.T) {
	e := lookupEnv(t)
	base := e.srv.URL
	ada, otto, vic := e.signIn(t, "ada"), e.signIn(t, "otto"), e.signIn(t, "vic")
	code := func(aud, step string) string {
		proj := ""
		if aud == "project" {
			proj = `,"project":"pay-look"`
		}
		return `{"title":"Clusters","view":"table","sizes":["m"],"audience":"` + aud + `"` + proj + `,"source":{"kind":"code","code":{"project":"pay-look","step":"` + step + `"}}}`
	}
	if st, _ := createWidget(t, otto, base, code("person", "gate")); st != 400 {
		t.Errorf("a step that is not a lookup step: %d", st)
	}
	st, mine := createWidget(t, otto, base, code("person", "clusters"))
	if st != 201 {
		t.Fatalf("a lookup step: %d", st)
	}
	st, second := createWidget(t, otto, base, code("person", "clusters"))
	if st != 201 {
		t.Fatal(st)
	}
	read := func(b *browser, id string) WidgetData {
		var d WidgetData
		r := b.do("GET", base+"/api/v1/dashboard/custom-widgets/"+id+"/data", "")
		if r.status != 200 {
			t.Fatalf("data: %d %s", r.status, r.body)
		}
		r.json(t, &d)
		return d
	}
	if d := read(otto, mine.ID); !d.Preparing || len(d.Rows) != 0 {
		t.Errorf("first read: %+v", d)
	}
	if n := lookupRuns(t, e); n != 1 {
		t.Fatalf("%d lookup Flights for one widget", n)
	}
	// Asked again at once, the same Flight is waited for; another widget of the same person is held back a second.
	read(otto, mine.ID)
	if d := read(otto, second.ID); !d.Preparing {
		t.Errorf("the second widget: %+v", d)
	}
	if n := lookupRuns(t, e); n != 1 {
		t.Errorf("%d lookup Flights: one a second at most per person", n)
	}

	// A Repository's widget shown to a viewer starts nothing for them.
	st, shared := createWidget(t, ada, base, code("project", "clusters"))
	if st != 201 {
		t.Fatalf("a project widget: %d", st)
	}
	before := lookupRuns(t, e)
	if d := read(vic, shared.ID); d.Preparing || !strings.Contains(d.Note, "operator role") {
		t.Errorf("a viewer's read: %+v", d)
	}
	if lookupRuns(t, e) != before {
		t.Error("a viewer made code run")
	}
}

// What a Repository's lookup step made is for those who may read the Repository, whoever shares the widget.
func TestCodeWidgetsDoNotLeakAcrossProjects(t *testing.T) {
	e := lookupEnv(t)
	base := e.srv.URL
	ada, otto, dana := e.signIn(t, "ada"), e.signIn(t, "otto"), e.signIn(t, "dana")
	body := func(aud, proj string) string {
		p := ""
		if aud == "project" {
			p = `,"project":"` + proj + `"`
		}
		return `{"title":"Clusters","view":"table","sizes":["m"],"audience":"` + aud + `"` + p + `,"source":{"kind":"code","code":{"project":"pay-look","step":"clusters"}}}`
	}
	// A widget of one Project may run only that Project's own Repository.
	if st, _ := createWidget(t, ada, base, body("project", "web")); st != 400 {
		t.Errorf("a web widget reading pay-look: %d", st)
	}
	st, org := createWidget(t, ada, base, body("organization", ""))
	if st != 201 {
		t.Fatalf("an installation widget: %d", st)
	}
	// Someone who may not read pay-look is shown nothing from it and starts nothing.
	var d WidgetData
	r := dana.do("GET", base+"/api/v1/dashboard/custom-widgets/"+org.ID+"/data", "")
	r.json(t, &d)
	if r.status != 200 || d.Preparing || len(d.Rows) != 0 || d.Note != "" || lookupRuns(t, e) != 0 {
		t.Errorf("dana: %d %+v, %d lookups", r.status, d, lookupRuns(t, e))
	}
	// Someone who may starts one, and many readers at once still start one (single flight).
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			otto.do("GET", base+"/api/v1/dashboard/custom-widgets/"+org.ID+"/data", "")
		}()
	}
	wg.Wait()
	if n := lookupRuns(t, e); n != 1 {
		t.Errorf("%d lookup Flights for twenty simultaneous readers", n)
	}
}

func TestAWidgetLinkIsAPathOnThisServer(t *testing.T) {
	for v, want := range map[string]bool{"/pipelines": true, "/runs/x?y=1": true, "//evil.example": false, "/\\evil.example": false, "\\evil": false, "https://x.example": false, "/a\\b": false, "javascript:alert(1)": false, "/a\nb": false} {
		if samePath(v) != want {
			t.Errorf("%q: %v", v, !want)
		}
	}
}
