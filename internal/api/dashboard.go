package api

// The Home dashboard: a grid of widgets that each person arranges, starting from the default of their role. The widget
// catalog is one shared definition (the page draws each widget from its id; this file says which exist, which sizes
// and scopes each takes and where its data comes from). A layout is checked against the catalog before it is kept:
// known widgets, each once, a size and a scope the widget supports, and a bounded length.

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/store"
)

const maxDashboardWidgets = 24

// The kinds of stored document: a person's own, and a role's default.
const (
	dashUserKind = "user"
	dashRoleKind = "role"
)

// Scopes: whose things a widget lists. The server already filters every list by what the person may see.
const (
	scopeMine     = "mine" // started by me, from my commits, or waiting on me
	scopeProjects = "team" // in the places I belong to
	scopeAll      = "all"  // everything I can see
)

// WidgetDef is one widget of the catalog. The title and description may hold the installation's own words as tokens
// ({runs}, {Clearances}): the page fills them in, so a renamed word arrives on its own.
type WidgetDef struct {
	ID      string   `json:"id"`
	Title   string   `json:"title"`
	Summary string   `json:"description"`
	View    string   `json:"view"`   // how the page draws it: list, number, chart, table or line-of-changes
	Sizes   []string `json:"sizes"`  // s (one column), m (two) or l (the whole row)
	Scopes  []string `json:"scopes"` // empty: the widget has no scope switch
	Source  string   `json:"source"` // the API call the widget reads (a data source reference)
	// Settings is a JSON-schema-like description of the widget's own settings (filters and the like). Only scope is
	// used so far; the slot is kept so custom widgets can add more without a new layout format.
	Settings map[string]any `json:"settings"`
	Tall     bool           `json:"tall,omitempty"`
	// Multiple lets a layout hold several of the widget, each with its own settings: the second is "note-2".
	Multiple bool `json:"multiple,omitempty"`
	// Views are the views the widget may be drawn in besides its own, and Filters the filters a layout item may set
	// (settings view, filter_project, filter_branch): a shipped widget is customized, not forked.
	Views []string `json:"views,omitempty"`
	// Levels are the levels the widget supports: home, project, application, environment, repository, pipeline (see
	// dashboard_scope.go). A widget with none is for Home only. At a narrower level it shows more detail.
	Levels  []string `json:"levels,omitempty"`
	Filters []string `json:"filters,omitempty"`
	// Custom is the definition of a custom widget (see dashboard_custom.go); nil for a shipped one.
	Custom *CustomWidget `json:"custom,omitempty"`
}

var allScopes = []string{scopeMine, scopeProjects, scopeAll}

// DashboardCatalog lists the widgets, in the order the catalog panel shows them.
var DashboardCatalog = withSettings([]WidgetDef{
	{ID: "needs", View: "list", Title: "Needs you", Summary: "What waits on a decision or has failed, one action each.", Sizes: []string{"m", "l"}, Scopes: allScopes, Source: "GET /api/v1/home", Views: []string{"list", "number"}, Filters: []string{"project"}, Levels: []string{"home", "project"}},
	{ID: "clearances", View: "number", Title: "{Clearances} waiting on me", Summary: "{Clearances} that wait on this person.", Sizes: []string{"s", "m"}, Source: "GET /api/v1/approvals"},
	{ID: "running", View: "list", Title: "{Runs} in the air", Summary: "{Runs} that are running or waiting, with their progress.", Sizes: []string{"m", "l"}, Scopes: allScopes, Source: "GET /api/v1/home", Views: []string{"list", "number"}, Filters: []string{"project", "branch"}, Levels: []string{"home", "project", "repository", "pipeline"}},
	{ID: "failed", View: "list", Title: "Failed {runs}", Summary: "{Runs} that failed and are not being retried.", Sizes: []string{"s", "m"}, Scopes: allScopes, Source: "GET /api/v1/runs", Views: []string{"list", "number"}, Filters: []string{"project", "branch"}, Levels: []string{"home", "project", "repository", "pipeline"}},
	{ID: "changes", View: "line-of-changes", Title: "Changes on their way", Summary: "The three most relevant changes: waiting on me, then failed, then furthest along.", Sizes: []string{"l"}, Scopes: allScopes, Source: "GET /api/v1/launch-lines", Levels: []string{"home", "project", "application", "repository", "pipeline"}},
	{ID: "launches", View: "list", Title: "Latest {Deploys}", Summary: "The latest {Deploys}, each with its {environment} and version, and a way back where one is offered.", Sizes: []string{"m", "l"}, Scopes: allScopes, Source: "GET /api/v1/deployments", Views: []string{"list", "number"}, Filters: []string{"project"}, Levels: []string{"home", "project", "application", "environment"}},
	{ID: "metrics", View: "chart", Title: "Delivery metrics", Summary: "The four DORA measures: {deploys} frequency, lead time for changes, change failure rate and time to restore, each with its rating and its trend against the period before.", Sizes: []string{"m", "l"}, Source: "GET /api/v1/insights", Filters: []string{"project"}, Levels: []string{"home", "project", "application", "environment"}},
	{ID: "projects", View: "table", Title: "My {units}", Summary: "The {units} of {projects} with their health.", Sizes: []string{"m", "l"}, Scopes: allScopes, Source: "GET /api/v1/home", Tall: true},
	{ID: "security", View: "number", Title: "Security findings", Summary: "Findings of the latest run of each pipeline, by severity.", Sizes: []string{"s", "m"}, Scopes: allScopes, Source: "GET /api/v1/projects"},
	{ID: "queue", View: "number", Title: "{Queue} and {runners}", Summary: "{Runs} waiting for a {runner}, and how busy the {runners} are.", Sizes: []string{"s", "m"}, Source: "GET /api/v1/runners"},
	{ID: "prs", View: "list", Title: "Open pull requests", Summary: "Pull requests that wait on this person.", Sizes: []string{"m", "l"}, Source: "GET /api/v1/pulls/inbox"},
	{ID: "activity", View: "list", Title: "Recent activity", Summary: "{Runs} that finished lately.", Sizes: []string{"m", "l"}, Scopes: allScopes, Source: "GET /api/v1/home", Views: []string{"list", "number"}, Filters: []string{"project", "branch"}, Levels: []string{"home", "project", "repository", "pipeline"}},
	{ID: "work", View: "list", Title: "My work items", Summary: "Your open work items, the unread entries of your work inbox, and what agents did for you.", Sizes: []string{"m", "l"}, Source: "GET /api/v1/work/home"},
	{ID: "note", View: "text", Title: "Note", Summary: "Text with links, for example a team's runbook. Written in Markdown; only safe formatting is shown.", Sizes: []string{"s", "m", "l"}, Source: "its own settings", Multiple: true, Levels: []string{"home", "project", "application", "environment", "repository", "pipeline"},
		Settings: textSettings("title", "Title", "line", 80, "text", "Text", "textarea", 4000)},
	{ID: "pinned", View: "link", Title: "Pinned", Summary: "A link to a filtered list or any view of a page, kept on Home.", Sizes: []string{"s", "m"}, Source: "its own settings", Multiple: true, Levels: []string{"home", "project", "application", "environment", "repository", "pipeline"},
		Settings: textSettings("title", "Title", "line", 80, "href", "Address on this server, such as /pipelines?result=bad", "address", 300)},
	{ID: "project", View: "list", Title: "One {project}", Summary: "The status of a single {project}: its latest result, what runs, what needs a look.", Sizes: []string{"s", "m"}, Source: "GET /api/v1/home", Multiple: true,
		Settings: textSettings("project", "{Project}", "project", 100)},
	{ID: "setup", View: "list", Title: "Finish setting up", Summary: "The next setup step, until setup is done.", Sizes: []string{"s", "m"}, Source: "GET /api/v1/projects"},
})

// textSettings describes the settings of a widget as text fields: key, label, format and longest length, in turn. The
// page draws an editor from it, so a widget made later needs no page code to be set up.
func textSettings(f ...any) map[string]any {
	props := map[string]any{}
	for i := 0; i+3 < len(f); i += 4 {
		props[f[i].(string)] = map[string]any{"type": "string", "title": f[i+1], "format": f[i+2], "maxLength": f[i+3]}
	}
	return map[string]any{"type": "object", "properties": props}
}

// withSettings gives every shipped widget the one setting it has (its scope, where it has a scope switch) and a scope list that is never null.
func withSettings(defs []WidgetDef) []WidgetDef {
	for i := range defs {
		if defs[i].Scopes == nil {
			defs[i].Scopes = []string{} // a list, never null, for the page
		}
		if defs[i].Settings != nil {
			continue
		}
		defs[i].Settings = map[string]any{"type": "object", "properties": map[string]any{}}
		if len(defs[i].Scopes) > 0 {
			defs[i].Settings["properties"] = map[string]any{"scope": map[string]any{"enum": defs[i].Scopes}}
		}
	}
	return defs
}

// DashboardItem is one widget of a layout.
type DashboardItem struct {
	ID    string `json:"id"`
	Size  string `json:"size"`
	Scope string `json:"scope,omitempty"`
	// Settings are the widget's own choices (filters); kept as given, up to a bound.
	Settings map[string]any `json:"settings,omitempty"`
}

// DashboardLayout is the arrangement: the widgets in reading order.
type DashboardLayout struct {
	Widgets []DashboardItem `json:"widgets"`
}

// DashboardRoles are the roles that have a default layout, with the words the page shows.
var DashboardRoles = []struct{ ID, Title string }{
	{"developer", "Developer"}, {"team-lead", "Team lead"}, {"approver", "Approver"}, {"administrator", "Administrator"},
}

func widgetDef(id string) *WidgetDef {
	for i := range DashboardCatalog {
		if DashboardCatalog[i].ID == id {
			return &DashboardCatalog[i]
		}
	}
	return nil
}

// defFor finds the definition of a layout item: a shipped widget, or a custom one the resolver knows.
func defFor(id string, res resolver) *WidgetDef {
	if customIDRe.MatchString(id) {
		if res == nil {
			return nil
		}
		return res(id)
	}
	return defOfItem(id)
}

var instanceRe = regexp.MustCompile(`^[a-z]+(-[a-z0-9]{1,8})?$`)

// defOfItem finds the catalog definition of a layout item: its id is the widget's id, or, for a widget that may be
// there several times, the widget's id and a suffix ("note-2").
func defOfItem(id string) *WidgetDef {
	if !instanceRe.MatchString(id) {
		return nil
	}
	base, suffix, has := strings.Cut(id, "-")
	d := widgetDef(base)
	if d == nil || (has && (!d.Multiple || suffix == "")) {
		return nil
	}
	return d
}

// dropUnknown leaves out the widgets of a stored layout that the catalog no longer knows, so one widget taken out of a
// newer or older server never makes the rest of a person's Home unreadable.
func dropUnknown(l DashboardLayout) DashboardLayout { return dropUnknownWith(l, nil) }

// dropUnknownWith is dropUnknown for a person who may also use custom widgets (res says which).
func dropUnknownWith(l DashboardLayout, res resolver) DashboardLayout {
	out := DashboardLayout{Widgets: make([]DashboardItem, 0, len(l.Widgets))}
	for _, it := range l.Widgets {
		if defFor(it.ID, res) != nil {
			out.Widgets = append(out.Widgets, it)
		}
	}
	return out
}

// cleanSettings keeps the settings a widget declares, each a text of at most the declared length.
func cleanSettings(d *WidgetDef, id string, in map[string]any) (map[string]any, string) {
	props, _ := d.Settings["properties"].(map[string]any)
	var out map[string]any
	for k, v := range in {
		if k == "view" || strings.HasPrefix(k, "filter_") {
			// What a shipped widget lets a person change without making a copy: how it is drawn, and what it is narrowed to.
			t, isText := v.(string)
			switch {
			case k == "view" && len(d.Views) > 0, strings.HasPrefix(k, "filter_") && slices.Contains(d.Filters, strings.TrimPrefix(k, "filter_")):
				if !isText || (t != "" && k == "view" && !slices.Contains(d.Views, t)) || (t != "" && k != "view" && !filterRe.MatchString(t)) {
					return nil, "the setting " + quote(k) + " of the widget " + quote(id) + " is not one it takes"
				}
				if t != "" {
					if out == nil {
						out = map[string]any{}
					}
					out[k] = t
				}
			}
			continue
		}
		p, ok := props[k].(map[string]any)
		if !ok || k == "scope" {
			continue // not a setting of this widget: left out
		}
		t, isText := v.(string)
		max, _ := p["maxLength"].(int)
		if !isText || (max > 0 && len([]rune(t)) > max) {
			return nil, "the setting " + quote(k) + " of the widget " + quote(id) + " is a text of at most " + strconv.Itoa(max) + " characters"
		}
		if p["format"] == "address" && t != "" && (!strings.HasPrefix(t, "/") || strings.HasPrefix(t, "//")) {
			return nil, "the address of the widget " + quote(id) + " must be a path on this server, such as /pipelines"
		}
		if out == nil {
			out = map[string]any{}
		}
		out[k] = t
	}
	return out, ""
}

func dashRole(id string) bool {
	return slices.ContainsFunc(DashboardRoles, func(r struct{ ID, Title string }) bool { return r.ID == id })
}

// defaultDashboard is the built-in layout of a role. Developers and approvers start on their own work, team leads on
// their projects, administrators on everything.
func defaultDashboard(role string) DashboardLayout {
	ids := map[string][]string{
		"developer":     {"needs", "running", "failed", "clearances", "changes", "prs", "activity", "setup"},
		"team-lead":     {"needs", "metrics", "projects", "changes", "failed", "security", "queue"},
		"approver":      {"clearances", "needs", "changes", "activity"},
		"administrator": {"needs", "queue", "security", "setup", "metrics", "projects", "activity"},
	}[role]
	scope := map[string]string{"developer": scopeMine, "team-lead": scopeProjects, "approver": scopeMine, "administrator": scopeAll}[role]
	l := DashboardLayout{Widgets: []DashboardItem{}}
	for _, id := range ids {
		d := widgetDef(id)
		it := DashboardItem{ID: id, Size: d.Sizes[0]}
		if len(d.Scopes) > 0 {
			it.Scope = scope
			if !slices.Contains(d.Scopes, scope) {
				it.Scope = d.Scopes[0]
			}
		}
		// The widths of the approved design.
		switch id {
		case "changes", "metrics":
			it.Size = "l"
		case "projects", "prs", "activity", "running":
			it.Size = "m"
		}
		l.Widgets = append(l.Widgets, it)
	}
	return l
}

// checkDashboard says what is wrong with a layout, or "" when it is fit to keep. It returns the layout cleaned: a
// scope left out is filled in for a widget that has one.
func checkDashboard(l DashboardLayout) (DashboardLayout, string) { return checkLayout(l, nil) }

// checkDashboardFor is checkDashboard for a person, who may also use the custom widgets they can see.
func (s *Server) checkDashboardFor(id *identity, l DashboardLayout) (DashboardLayout, string) {
	return checkLayout(l, s.resolverFor(id))
}

func checkLayout(l DashboardLayout, res resolver) (DashboardLayout, string) {
	if len(l.Widgets) > maxDashboardWidgets {
		return l, "a dashboard holds at most 24 widgets"
	}
	seen := map[string]bool{}
	out := DashboardLayout{Widgets: make([]DashboardItem, 0, len(l.Widgets))}
	for _, it := range l.Widgets {
		d := defFor(it.ID, res)
		switch {
		case d == nil:
			return l, "there is no widget called " + quote(it.ID) + "; GET /api/v1/dashboard/widgets lists them"
		case seen[it.ID]:
			return l, "the widget " + quote(it.ID) + " is there twice"
		case !slices.Contains(d.Sizes, it.Size):
			return l, "the widget " + quote(it.ID) + " has sizes " + strings.Join(d.Sizes, ", ") + ", not " + quote(it.Size)
		}
		seen[it.ID] = true
		var bad string
		if it.Settings, bad = cleanSettings(d, it.ID, it.Settings); bad != "" {
			return l, bad
		}
		switch {
		case len(d.Scopes) == 0:
			it.Scope = ""
		case it.Scope == "":
			it.Scope = d.Scopes[0]
		case !slices.Contains(d.Scopes, it.Scope):
			return l, "the widget " + quote(it.ID) + " has scopes " + strings.Join(d.Scopes, ", ") + ", not " + quote(it.Scope)
		}
		out.Widgets = append(out.Widgets, it)
	}
	return out, ""
}

// decodeSmall reads a dashboard from a request: at most 64 KB.
func decodeSmall(w http.ResponseWriter, r *http.Request, v any) bool {
	r.Body = http.MaxBytesReader(w, r.Body, 64<<10)
	if err := json.NewDecoder(r.Body).Decode(v); err != nil && err != io.EOF {
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			writeErr(w, http.StatusRequestEntityTooLarge, "a dashboard is at most 64 KB")
			return false
		}
		writeErr(w, http.StatusBadRequest, "the request body is not valid JSON: "+err.Error())
		return false
	}
	return true
}

func quote(s string) string {
	if len(s) > 40 {
		s = s[:40]
	}
	return `"` + s + `"`
}

var dashRoleRe = regexp.MustCompile(`^[a-z][a-z-]{1,30}$`)

func (s *Server) dashboardRoutes() []route {
	return append(append(s.sharedRoutes(), s.customRoutes()...), []route{
		{"GET /api/v1/dashboard/widgets", signedIn, "", s.dashboardWidgets},
		{"GET /api/v1/me/dashboard", signedIn, "", s.myDashboardGet},
		{"PUT /api/v1/me/dashboard", signedIn, "prefs.dashboard.set", s.myDashboardSet},
		{"DELETE /api/v1/me/dashboard", signedIn, "prefs.dashboard.reset", s.myDashboardReset},
		{"GET /api/v1/dashboards/roles/{role}", administer, "", s.roleDashboardGet},
		{"PUT /api/v1/dashboards/roles/{role}", administer, "dashboard.role.set", s.roleDashboardSet},
		{"DELETE /api/v1/dashboards/roles/{role}", administer, "dashboard.role.reset", s.roleDashboardReset},
	}...)
}

func (s *Server) dashboardWidgets(w http.ResponseWriter, r *http.Request) {
	roles := []map[string]string{}
	for _, d := range DashboardRoles {
		roles = append(roles, map[string]string{"id": d.ID, "title": d.Title})
	}
	level := r.URL.Query().Get("scope")
	if level != "" && !slices.Contains(dashLevels, level) {
		writeErr(w, http.StatusBadRequest, "the scope is one of "+strings.Join(dashLevels, ", "))
		return
	}
	widgets := []WidgetDef{}
	for _, d := range DashboardCatalog {
		if level == "" || supportsLevel(&d, level) {
			widgets = append(widgets, d)
		}
	}
	for _, c := range s.visibleCustom(identityFrom(r)) { // custom widgets are entries of the catalog too, at every level
		widgets = append(widgets, customDef(c))
	}
	writeJSON(w, http.StatusOK, map[string]any{"widgets": widgets, "roles": roles, "max_widgets": maxDashboardWidgets})
}

// roleDefault is the layout of a role: the one an administrator set, else the built-in one.
func (s *Server) roleDefault(role string) (DashboardLayout, bool, error) {
	doc, ok, err := s.Engine.DashboardGet(dashRoleKind, role)
	if err != nil || !ok {
		return defaultDashboard(role), false, err
	}
	var l DashboardLayout
	if json.Unmarshal([]byte(doc), &l) != nil {
		return defaultDashboard(role), false, nil
	}
	if c, bad := checkLayout(dropUnknownWith(l, s.orgResolver()), s.orgResolver()); bad == "" { // a widget removed from the catalog since is dropped, not shown broken
		return c, true, nil
	}
	return defaultDashboard(role), false, nil
}

func (s *Server) dashboardAnswer(w http.ResponseWriter, id *identity, role string) {
	if role == "" {
		role = "developer"
		if s.authorize(id, auth.Administer, "") {
			role = "administrator"
		}
	}
	if !dashRole(role) {
		writeErr(w, http.StatusBadRequest, "the role is developer, team-lead, approver or administrator")
		return
	}
	def, _, err := s.roleDefault(role)
	if err != nil {
		s.fail(w, err)
		return
	}
	res := s.resolverFor(id)
	out := map[string]any{"role": role, "default": def, "layout": def, "customized": false, "following": nil}
	doc, ok, err := s.Engine.DashboardGet(dashUserKind, id.User)
	if err != nil {
		s.fail(w, err)
		return
	}
	if ok {
		var l DashboardLayout
		if json.Unmarshal([]byte(doc), &l) == nil {
			if c, bad := checkLayout(dropUnknownWith(l, res), res); bad == "" {
				out["layout"], out["customized"] = c, true
			}
		}
	} else if sh := s.following(id, res); sh != nil {
		// Following a Project's layout: what the Project shares now, until the person arranges their own.
		out["layout"], out["following"] = sh.Layout, map[string]any{"project": sh.Project, "name": sh.Name, "by": sh.By, "at": sh.At}
	} else if mig := s.migratedPanels(id.User, def); len(mig.Widgets) > len(def.Widgets) {
		// What the person kept on the old Home (notes, saved views, a pinned project) moves into their own layout once.
		if b, err := json.Marshal(mig); err == nil && s.Engine.DashboardPut(dashUserKind, id.User, string(b), id.User) == nil {
			out["layout"], out["customized"] = mig, true
			s.forgetOldPanels(id.User)
		}
	}
	out["shared"] = s.sharedOffers(id)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) myDashboardGet(w http.ResponseWriter, r *http.Request) {
	if c, ok := s.readScope(w, r, identityFrom(r), true); !ok {
		return
	} else if !c.home() {
		s.scopedMine(w, r, identityFrom(r), c)
		return
	}
	s.dashboardAnswer(w, identityFrom(r), r.URL.Query().Get("role"))
}

func (s *Server) myDashboardSet(w http.ResponseWriter, r *http.Request) {
	if c, ok := s.readScope(w, r, identityFrom(r), true); !ok {
		return
	} else if !c.home() {
		s.scopedMine(w, r, identityFrom(r), c)
		return
	}
	id := identityFrom(r)
	var in DashboardLayout
	if !decodeSmall(w, r, &in) {
		return
	}
	l, bad := s.checkDashboardFor(id, in)
	if bad != "" {
		writeErr(w, http.StatusBadRequest, bad)
		return
	}
	b, _ := json.Marshal(l)
	if err := s.Engine.DashboardPut(dashUserKind, id.User, string(b), id.User); err != nil {
		s.fail(w, err)
		return
	}
	// Arranging a Home of their own ends following a Project's: what they kept is theirs now.
	if err := s.Engine.DashboardDelete(store.DashboardFollow, id.User); err != nil {
		s.fail(w, err)
		return
	}
	s.dashboardAnswer(w, id, r.URL.Query().Get("role"))
}

func (s *Server) myDashboardReset(w http.ResponseWriter, r *http.Request) {
	if c, ok := s.readScope(w, r, identityFrom(r), true); !ok {
		return
	} else if !c.home() {
		s.scopedMine(w, r, identityFrom(r), c)
		return
	}
	id := identityFrom(r)
	if err := s.Engine.DashboardDelete(dashUserKind, id.User); err != nil {
		s.fail(w, err)
		return
	}
	_ = s.Engine.DashboardDelete(store.DashboardFollow, id.User)
	s.dashboardAnswer(w, id, r.URL.Query().Get("role"))
}

func (s *Server) roleDashboardGet(w http.ResponseWriter, r *http.Request) {
	role := r.PathValue("role")
	if c, ok := s.readScope(w, r, identityFrom(r), false); !ok {
		return
	} else if !c.home() && dashRole(role) {
		s.scopedRole(w, r, role, c)
		return
	}
	if !dashRoleRe.MatchString(role) || !dashRole(role) {
		writeErr(w, http.StatusNotFound, "there is no role called "+quote(role)+"; the roles are developer, team-lead, approver and administrator")
		return
	}
	l, custom, err := s.roleDefault(role)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"role": role, "layout": l, "customized": custom, "built_in": defaultDashboard(role)})
}

func (s *Server) roleDashboardSet(w http.ResponseWriter, r *http.Request) {
	role := r.PathValue("role")
	if c, ok := s.readScope(w, r, identityFrom(r), false); !ok {
		return
	} else if !c.home() && dashRole(role) {
		s.scopedRole(w, r, role, c)
		return
	}
	if !dashRole(role) {
		writeErr(w, http.StatusNotFound, "there is no role called "+quote(role)+"; the roles are developer, team-lead, approver and administrator")
		return
	}
	var in DashboardLayout
	if !decodeSmall(w, r, &in) {
		return
	}
	l, bad := checkLayout(in, s.orgResolver())
	if bad != "" {
		writeErr(w, http.StatusBadRequest, bad)
		return
	}
	setAudit(r, role, "")
	b, _ := json.Marshal(l)
	if err := s.Engine.DashboardPut(dashRoleKind, role, string(b), identityFrom(r).User); err != nil {
		s.fail(w, err)
		return
	}
	s.roleDashboardGet(w, r)
}

func (s *Server) roleDashboardReset(w http.ResponseWriter, r *http.Request) {
	role := r.PathValue("role")
	if c, ok := s.readScope(w, r, identityFrom(r), false); !ok {
		return
	} else if !c.home() && dashRole(role) {
		s.scopedRole(w, r, role, c)
		return
	}
	if !dashRole(role) {
		writeErr(w, http.StatusNotFound, "there is no role called "+quote(role))
		return
	}
	setAudit(r, role, "")
	if err := s.Engine.DashboardDelete(dashRoleKind, role); err != nil {
		s.fail(w, err)
		return
	}
	s.roleDashboardGet(w, r)
}

// migratedPanels adds the panels of the person's old Home (a note, a saved view, one project) to a layout as widgets,
// once: the old document keeps them, and this runs only while the person has no dashboard of their own.
func (s *Server) migratedPanels(user string, base DashboardLayout) DashboardLayout {
	doc, err := s.Engine.UserLayout(user, "home")
	if err != nil || doc == "" {
		return base
	}
	var old struct {
		Panels []struct {
			ID       string         `json:"id"`
			Type     string         `json:"type"`
			Title    string         `json:"title"`
			Size     int            `json:"size"`
			Settings map[string]any `json:"settings"`
		} `json:"panels"`
	}
	if json.Unmarshal([]byte(doc), &old) != nil {
		return base
	}
	out := DashboardLayout{Widgets: append([]DashboardItem{}, base.Widgets...)}
	have := map[string]bool{}
	for _, it := range out.Widgets {
		have[it.ID] = true
	}
	n := 0
	for _, p := range old.Panels {
		d := widgetDef(p.Type)
		if d == nil || !d.Multiple || len(out.Widgets) >= maxDashboardWidgets {
			continue
		}
		n++
		id := p.Type
		if have[id] {
			id = p.Type + "-" + strconv.Itoa(n)
		}
		size := map[int]string{1: "s", 2: "m", 3: "l"}[p.Size]
		if !slices.Contains(d.Sizes, size) {
			size = d.Sizes[0]
		}
		set := map[string]any{}
		for k, v := range p.Settings {
			set[k] = v
		}
		if p.Title != "" {
			set["title"] = p.Title
		}
		it := DashboardItem{ID: id, Size: size, Settings: set}
		if c, bad := checkDashboard(DashboardLayout{Widgets: []DashboardItem{it}}); bad == "" {
			have[id] = true
			out.Widgets = append(out.Widgets, c.Widgets[0])
		}
	}
	return out
}

// forgetOldPanels takes the panels out of the person's old Home document once they are widgets, so a reset to the role's
// default does not bring them back; the rest of that document (order, hidden sections) is kept.
func (s *Server) forgetOldPanels(user string) {
	doc, err := s.Engine.UserLayout(user, "home")
	if err != nil {
		return
	}
	var m map[string]json.RawMessage
	if json.Unmarshal([]byte(doc), &m) != nil || m["panels"] == nil {
		return
	}
	delete(m, "panels")
	b, _ := json.Marshal(m)
	_ = s.Engine.SetUserLayout(user, "home", string(b))
}
