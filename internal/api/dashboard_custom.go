package api

// Custom widgets: a widget is data. People create them from a definition (a title, a view, sizes, settings and a data
// source) for themselves, for a Project or, for administrators, for the whole installation. The data source is one of
//
//   - query:    a small description of a Launchway list (entity, filters, sort, limit), validated here and read with the
//     caller's own rights;
//   - insights: one measure of the Insights page over a period;
//   - code:     a lookup step of a Flight, run on a runner like the lookup steps of a form, returning JSON: never code in
//     the browser or in the server.
//
// The definitions are kept in the dashboards table (kind widget); see store.DashboardWidget.

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// Bounds. A definition is small, a person keeps few, and a widget reads a short list.
const (
	maxCustomPerPerson  = 100
	maxCustomPerProject = 50
	maxCustomOrg        = 200
	maxCustomBytes      = 8 << 10
	maxWidgetRows       = 50
	maxWidgetText       = 200
	codeWidgetFreshFor  = time.Minute
)

// The audiences of a custom widget.
const (
	audPerson  = "person"
	audProject = "project"
	audOrg     = "organization"
)

var (
	customIDRe = regexp.MustCompile(`^x-[a-z0-9]{6,16}$`)
	filterRe   = regexp.MustCompile(`^[A-Za-z0-9._/@:+ -]{1,100}$`)
)

// CustomWidget is one custom widget definition.
type CustomWidget struct {
	ID          string            `json:"id"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	View        string            `json:"view"`
	Sizes       []string          `json:"sizes"`
	Audience    string            `json:"audience"`
	Project     string            `json:"project,omitempty"` // for the audience project
	Settings    map[string]string `json:"settings,omitempty"`
	Source      CustomSource      `json:"source"`
	Owner       string            `json:"owner,omitempty"`
	UpdatedAt   int64             `json:"updated_at,omitempty"`
	MayEdit     bool              `json:"may_edit,omitempty"`
}

// CustomSource says where the data comes from; exactly the member of its kind is used.
type CustomSource struct {
	Kind     string          `json:"kind"` // query, insights or code
	Query    *WidgetQuery    `json:"query,omitempty"`
	Insights *InsightsSource `json:"insights,omitempty"`
	Code     *CodeSource     `json:"code,omitempty"`
}

// WidgetQuery is the small, safe description of a list: no free text reaches the database, every filter is named and its
// values are checked, and the answer is cut to Limit rows.
type WidgetQuery struct {
	Entity  string            `json:"entity"`
	Filters map[string]string `json:"filters,omitempty"`
	Sort    string            `json:"sort,omitempty"` // newest (default) or oldest
	Limit   int               `json:"limit,omitempty"`
}

// InsightsSource is one measure of the Insights page.
type InsightsSource struct {
	Metric  string `json:"metric"`
	Days    int    `json:"days,omitempty"`    // 1 to 90; 28 by default
	Project string `json:"project,omitempty"` // empty: everything the caller may see
}

// CodeSource names the lookup step whose JSON the widget shows.
type CodeSource struct {
	Project string `json:"project"`
	File    string `json:"file,omitempty"`
	Step    string `json:"step"`
}

var customViews = []string{"list", "number", "chart", "table", "line-of-changes"}

// The entities a query may read and the filters each has; a filter with a list of values takes one of them.
var queryEntities = map[string]map[string][]string{
	"runs":       {"project": nil, "branch": nil, "actor": nil, "status": {"queued", "running", "succeeded", "failed", "canceled"}, "within_hours": nil},
	"launches":   {"project": nil, "environment": nil, "verdict": {"deployed", "failed", "rolled_back", "abandoned"}},
	"clearances": {"project": nil, "mine": {"true"}},
	"findings":   {"project": nil, "min_severity": {"critical", "high", "medium", "low"}},
	"tests":      {"project": nil, "failing": {"true"}, "branch": nil},
}

var insightMetrics = []string{"runs", "success_rate", "duration_p50_s", "queue_wait_p50_s", "tests_failed", "launches", "deploys_per_week", "lead_time_median_s", "change_failure_rate"}

func newCustomID() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	const letters = "abcdefghijklmnopqrstuvwxyz0123456789"
	out := make([]byte, 0, 12)
	out = append(out, 'x', '-')
	for _, c := range b {
		out = append(out, letters[int(c)%len(letters)], letters[int(c>>3)%len(letters)])
	}
	return string(out)
}

func ownerKey(w *CustomWidget, user string) string {
	switch w.Audience {
	case audPerson:
		return "user:" + user + ":" + w.ID
	case audProject:
		return "project:" + w.Project + ":" + w.ID
	}
	return "org::" + w.ID
}

// validateCustom says what is wrong with a definition, or "" when it is fit to keep; it cleans what it can.
func (s *Server) validateCustom(ctx context.Context, id *identity, w *CustomWidget) string {
	w.Title, w.Description = strings.TrimSpace(w.Title), strings.TrimSpace(w.Description)
	switch {
	case w.Title == "" || len([]rune(w.Title)) > 80:
		return "a widget needs a title of at most 80 characters"
	case len([]rune(w.Description)) > 300:
		return "the description is at most 300 characters"
	case !slices.Contains(customViews, w.View):
		return "the view is one of " + strings.Join(customViews, ", ")
	case len(w.Sizes) == 0 || len(w.Sizes) > 3:
		return "give the sizes the widget may take: s, m or l"
	}
	seen := map[string]bool{}
	for _, z := range w.Sizes {
		if z != "s" && z != "m" && z != "l" || seen[z] {
			return "the sizes are s, m and l, each once"
		}
		seen[z] = true
	}
	for k, v := range w.Settings {
		max := map[string]int{"empty": 120, "unit": 20, "link": 300}[k]
		switch {
		case max == 0:
			return "the settings are empty (the text shown when there is nothing), unit and link; not " + quote(k)
		case len([]rune(v)) > max:
			return "the setting " + quote(k) + " is at most " + fmt.Sprint(max) + " characters"
		case k == "link" && v != "" && !samePath(v):
			return "the link must be a path on this server, such as /pipelines"
		}
	}
	switch w.Audience {
	case audPerson:
		w.Project = ""
	case audProject:
		if w.Project == "" || !s.authorize(id, auth.AdministerProject, w.Project) {
			return "sharing a widget with a Project needs the admin role on it"
		}
	case audOrg:
		w.Project = ""
		if !s.authorize(id, auth.Administer, "") {
			return "a widget for the whole installation is for administrators"
		}
	default:
		return "the audience is person, project or organization"
	}
	if bad := s.validateSource(ctx, id, &w.Source, w.View); bad != "" {
		return bad
	}
	if c := w.Source.Code; c != nil && w.Audience == audProject && c.Project != w.Project {
		return "a widget for a Project runs code of that Project's own Repository only"
	}
	if b, _ := json.Marshal(w); len(b) > maxCustomBytes {
		return "a widget definition is at most 8 KB"
	}
	return ""
}

func (s *Server) validateSource(ctx context.Context, id *identity, src *CustomSource, view string) string {
	switch src.Kind {
	case "query":
		q := src.Query
		if q == nil || src.Insights != nil || src.Code != nil {
			return "a query source holds a query, and nothing else"
		}
		allowed, ok := queryEntities[q.Entity]
		if !ok {
			return "the entity is one of {runs}, launches, clearances, findings or tests"
		}
		if len(q.Filters) > 6 {
			return "a query has at most 6 filters"
		}
		for k, v := range q.Filters {
			vals, known := allowed[k]
			switch {
			case !known:
				return "the entity " + q.Entity + " has no filter " + quote(k)
			case vals != nil && !slices.Contains(vals, v):
				return "the filter " + k + " is one of " + strings.Join(vals, ", ")
			case !filterRe.MatchString(v):
				return "the filter " + k + " is a short plain value"
			case k == "within_hours" && !regexp.MustCompile(`^[0-9]{1,3}$`).MatchString(v):
				return "within_hours is a number of hours, at most 720"
			}
		}
		if q.Filters["within_hours"] != "" {
			var h int
			fmt.Sscan(q.Filters["within_hours"], &h)
			if h < 1 || h > 720 {
				return "within_hours is between 1 and 720"
			}
		}
		if q.Sort != "" && q.Sort != "newest" && q.Sort != "oldest" {
			return "the sort is newest or oldest"
		}
		if q.Limit < 0 || q.Limit > maxWidgetRows {
			return "the limit is at most 50 rows"
		}
		if q.Limit == 0 {
			q.Limit = 10 // a query never reads without a bound
		}
	case "insights":
		in := src.Insights
		if in == nil || src.Query != nil || src.Code != nil {
			return "an insights source holds a metric, and nothing else"
		}
		if !slices.Contains(insightMetrics, in.Metric) {
			return "the metric is one of " + strings.Join(insightMetrics, ", ")
		}
		if in.Days == 0 {
			in.Days = 28
		}
		if in.Days < 1 || in.Days > 90 {
			return "days is between 1 and 90"
		}
		if in.Project != "" && !s.authorize(id, auth.Read, in.Project) {
			return "you cannot read " + quote(in.Project)
		}
	case "code":
		c := src.Code
		if c == nil || src.Query != nil || src.Insights != nil {
			return "a code source names a Repository, a pipeline file and a lookup step, and nothing else"
		}
		if view == "chart" {
			return "a chart reads a query or an insights measure; code returns a list of rows"
		}
		if c.Project == "" || c.Step == "" || len(c.File) > 200 || len(c.Step) > 100 {
			return "name the Repository and the lookup step"
		}
		if !s.authorize(id, auth.Operate, c.Project) {
			return "running code needs the operator role on " + quote(c.Project)
		}
		if s.Projects == nil {
			return "this server has no Repositories to run code from"
		}
		pl, err := s.Projects.FormPipeline(ctx, c.Project, "", c.File)
		if err != nil {
			return "the pipeline could not be read: " + clip(err.Error(), 160)
		}
		if !slices.ContainsFunc(pl.LookupSteps(), func(st *pipeline.Step) bool { return st.ID == c.Step }) {
			return "the pipeline has no lookup step called " + quote(c.Step)
		}
	default:
		return "the source is query, insights or code"
	}
	return ""
}

// customOf reads a stored definition.
func customOf(r engine.DashboardRow) (*CustomWidget, bool) {
	var w CustomWidget
	if json.Unmarshal([]byte(r.Doc), &w) != nil || !customIDRe.MatchString(w.ID) {
		return nil, false
	}
	w.Owner, w.UpdatedAt = r.By, r.At
	return &w, true
}

// visibleCustom lists the custom widgets the person may use: their own, those of every Project they can read, and the
// installation's. It is worked out once for a request.
func (s *Server) visibleCustom(id *identity) []*CustomWidget {
	if id.customs != nil {
		return *id.customs
	}
	out := []*CustomWidget{}
	add := func(prefix string, limit int, ok func(*CustomWidget) bool) {
		rows, err := s.Engine.DashboardList(store.DashboardWidget, prefix, limit)
		if err != nil {
			return
		}
		for _, r := range rows {
			if w, good := customOf(r); good && ok(w) {
				w.MayEdit = s.mayEditCustom(id, w)
				out = append(out, w)
			}
		}
	}
	add("user:"+id.User+":", maxCustomPerPerson, func(w *CustomWidget) bool { return w.Audience == audPerson })
	// One look for each Project the person can read, so a busy installation's widgets never crowd out those of a small one.
	projects, err := s.visibleProjects(id)
	if err == nil && projects == nil {
		projects, err = s.knownProjects()
	}
	if err == nil {
		for _, p := range projects {
			add("project:"+p+":", maxCustomPerProject, func(w *CustomWidget) bool { return w.Audience == audProject && w.Project == p })
		}
	}
	add("org::", maxCustomOrg, func(w *CustomWidget) bool { return w.Audience == audOrg })
	id.customs = &out
	return out
}

func (s *Server) mayEditCustom(id *identity, w *CustomWidget) bool {
	switch w.Audience {
	case audPerson:
		return true // only the person's own prefix is ever listed
	case audProject:
		return s.authorize(id, auth.AdministerProject, w.Project)
	}
	return s.authorize(id, auth.Administer, "")
}

func (s *Server) customByID(id *identity, cid string) *CustomWidget {
	for _, w := range s.visibleCustom(id) {
		if w.ID == cid {
			return w
		}
	}
	return nil
}

// customDef shows a custom widget to the page as an entry of the catalog.
func customDef(w *CustomWidget) WidgetDef {
	sum := w.Description
	if sum == "" {
		sum = "A custom widget."
	}
	return WidgetDef{ID: w.ID, Title: w.Title, Summary: sum, View: w.View, Sizes: w.Sizes, Scopes: []string{}, Source: "GET /api/v1/dashboard/custom-widgets/" + w.ID + "/data",
		Settings: map[string]any{"type": "object", "properties": map[string]any{}}, Custom: w}
}

// A resolver says what a layout item that is not a shipped widget stands for.
type resolver func(id string) *WidgetDef

func (s *Server) resolverFor(id *identity) resolver {
	m := map[string]*WidgetDef{}
	for _, w := range s.visibleCustom(id) {
		d := customDef(w)
		m[w.ID] = &d
	}
	return func(cid string) *WidgetDef { return m[cid] }
}

func (s *Server) customRoutes() []route {
	return []route{
		{"GET /api/v1/dashboard/custom-widgets", signedIn, "", s.customList},
		{"POST /api/v1/dashboard/custom-widgets", signedIn, "dashboard.widget.create", s.customCreate},
		{"PUT /api/v1/dashboard/custom-widgets/{id}", signedIn, "dashboard.widget.update", s.customUpdate},
		{"DELETE /api/v1/dashboard/custom-widgets/{id}", signedIn, "dashboard.widget.delete", s.customDelete},
		{"GET /api/v1/dashboard/custom-widgets/{id}/data", signedIn, "", s.customData},
	}
}

func (s *Server) customList(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"widgets": s.visibleCustom(identityFrom(r)), "views": customViews, "entities": queryEntities, "metrics": insightMetrics})
}

func (s *Server) countCustom(id *identity, in *CustomWidget) int {
	n := 0
	for _, w := range s.visibleCustom(id) {
		if w.Audience == in.Audience && (in.Audience != audProject || w.Project == in.Project) {
			n++
		}
	}
	return n
}

func (s *Server) customCreate(w http.ResponseWriter, r *http.Request) {
	id := identityFrom(r)
	var in CustomWidget
	if !decodeSmall(w, r, &in) {
		return
	}
	if bad := s.validateCustom(r.Context(), id, &in); bad != "" {
		writeErr(w, http.StatusBadRequest, bad)
		return
	}
	limit := map[string]int{audPerson: maxCustomPerPerson, audProject: maxCustomPerProject, audOrg: maxCustomOrg}[in.Audience]
	if s.countCustom(id, &in) >= limit {
		writeErr(w, http.StatusConflict, fmt.Sprintf("there are already %d widgets for this audience; delete one first", limit))
		return
	}
	in.ID, in.Owner, in.UpdatedAt, in.MayEdit = newCustomID(), "", 0, false
	setAudit(r, in.ID, in.Title)
	b, _ := json.Marshal(in)
	if err := s.Engine.DashboardPut(store.DashboardWidget, ownerKey(&in, id.User), string(b), id.User); err != nil {
		s.fail(w, err)
		return
	}
	id.customs = nil
	writeJSON(w, http.StatusCreated, s.customByID(id, in.ID))
}

func (s *Server) customUpdate(w http.ResponseWriter, r *http.Request) {
	id := identityFrom(r)
	cur := s.customByID(id, r.PathValue("id"))
	if cur == nil {
		writeErr(w, http.StatusNotFound, "there is no custom widget "+quote(r.PathValue("id"))+" that you can see")
		return
	}
	if !cur.MayEdit {
		writeErr(w, http.StatusForbidden, "you may not change this widget")
		return
	}
	var in CustomWidget
	if !decodeSmall(w, r, &in) {
		return
	}
	if in.Audience != cur.Audience || (cur.Audience == audProject && in.Project != cur.Project) {
		writeErr(w, http.StatusBadRequest, "the audience of a widget does not change; create a new one for another")
		return
	}
	if bad := s.validateCustom(r.Context(), id, &in); bad != "" {
		writeErr(w, http.StatusBadRequest, bad)
		return
	}
	in.ID, in.Owner, in.UpdatedAt, in.MayEdit = cur.ID, "", 0, false
	setAudit(r, in.ID, in.Title)
	b, _ := json.Marshal(in)
	if err := s.Engine.DashboardPut(store.DashboardWidget, ownerKey(&in, id.User), string(b), id.User); err != nil {
		s.fail(w, err)
		return
	}
	id.customs = nil
	writeJSON(w, http.StatusOK, s.customByID(id, in.ID))
}

func (s *Server) customDelete(w http.ResponseWriter, r *http.Request) {
	id := identityFrom(r)
	cur := s.customByID(id, r.PathValue("id"))
	if cur == nil {
		writeErr(w, http.StatusNotFound, "there is no custom widget "+quote(r.PathValue("id"))+" that you can see")
		return
	}
	if !cur.MayEdit {
		writeErr(w, http.StatusForbidden, "you may not delete this widget")
		return
	}
	setAudit(r, cur.ID, cur.Title)
	if err := s.Engine.DashboardDelete(store.DashboardWidget, ownerKey(cur, id.User)); err != nil {
		s.fail(w, err)
		return
	}
	id.customs = nil
	writeJSON(w, http.StatusOK, map[string]any{"deleted": cur.ID})
}

// orgResolver knows only the installation's own custom widgets: what a role's default may hold.
func (s *Server) orgResolver() resolver {
	m := map[string]*WidgetDef{}
	if rows, err := s.Engine.DashboardList(store.DashboardWidget, "org::", maxCustomOrg); err == nil {
		for _, r := range rows {
			if w, ok := customOf(r); ok && w.Audience == audOrg {
				d := customDef(w)
				m[w.ID] = &d
			}
		}
	}
	return func(cid string) *WidgetDef { return m[cid] }
}

// shareable says why a layout cannot be shared with a Project: it holds a widget only its maker can see.
func (s *Server) shareable(id *identity, project string, l DashboardLayout) string {
	for _, it := range l.Widgets {
		if !customIDRe.MatchString(it.ID) {
			continue
		}
		w := s.customByID(id, it.ID)
		if w == nil || w.Audience == audPerson || (w.Audience == audProject && w.Project != project) {
			return "the widget " + quote(it.ID) + " is only for you or for another Project, so others would not see it; share it first, or take it out"
		}
	}
	return ""
}

// samePath says whether v is a path on this server: one leading slash, no scheme or host, no backslash (some browsers
// read it as a slash), no control characters.
func samePath(v string) bool {
	if !strings.HasPrefix(v, "/") || strings.HasPrefix(v, "//") || strings.ContainsAny(v, "\\") || strings.HasPrefix(v, "/\\") {
		return false
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return false
		}
	}
	u, err := url.Parse(v)
	return err == nil && u.Scheme == "" && u.Host == "" && u.User == nil && strings.HasPrefix(u.Path, "/") && !strings.HasPrefix(u.Path, "//")
}
