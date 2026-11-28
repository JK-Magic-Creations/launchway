package api

// The Home dashboard: a grid of widgets that each person arranges, starting from the default of their role. The widget
// catalog is one shared definition (the page draws each widget from its id; this file says which exist, which sizes
// and scopes each takes and where its data comes from). A layout is checked against the catalog before it is kept:
// known widgets, each once, a size and a scope the widget supports, and a bounded length.

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/auth"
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
}

var allScopes = []string{scopeMine, scopeProjects, scopeAll}

// DashboardCatalog lists the widgets, in the order the catalog panel shows them.
var DashboardCatalog = withSettings([]WidgetDef{
	{ID: "needs", View: "list", Title: "Needs you", Summary: "What waits on a decision or has failed, one action each.", Sizes: []string{"m", "l"}, Scopes: allScopes, Source: "GET /api/v1/home"},
	{ID: "clearances", View: "number", Title: "{Clearances} waiting on me", Summary: "{Clearances} that wait on this person.", Sizes: []string{"s", "m"}, Source: "GET /api/v1/approvals"},
	{ID: "running", View: "list", Title: "{Runs} in the air", Summary: "{Runs} that are running or waiting, with their progress.", Sizes: []string{"m", "l"}, Scopes: allScopes, Source: "GET /api/v1/home"},
	{ID: "failed", View: "list", Title: "Failed {runs}", Summary: "{Runs} that failed and are not being retried.", Sizes: []string{"s", "m"}, Scopes: allScopes, Source: "GET /api/v1/runs"},
	{ID: "changes", View: "line-of-changes", Title: "Changes on their way", Summary: "The three most relevant changes: waiting on me, then failed, then furthest along.", Sizes: []string{"l"}, Scopes: allScopes, Source: "GET /api/v1/launch-lines"},
	{ID: "metrics", View: "chart", Title: "Delivery metrics", Summary: "Deployments a week, lead time and change failure rate.", Sizes: []string{"m", "l"}, Source: "GET /api/v1/insights"},
	{ID: "projects", View: "table", Title: "My {units}", Summary: "The {units} of {projects} with their health.", Sizes: []string{"m", "l"}, Scopes: allScopes, Source: "GET /api/v1/home", Tall: true},
	{ID: "security", View: "number", Title: "Security findings", Summary: "Findings of the latest run of each pipeline, by severity.", Sizes: []string{"s", "m"}, Scopes: allScopes, Source: "GET /api/v1/projects"},
	{ID: "queue", View: "number", Title: "{Queue} and {runners}", Summary: "{Runs} waiting for a {runner}, and how busy the {runners} are.", Sizes: []string{"s", "m"}, Source: "GET /api/v1/runners"},
	{ID: "prs", View: "list", Title: "Open pull requests", Summary: "Pull requests that wait on this person.", Sizes: []string{"m", "l"}, Source: "GET /api/v1/pulls/inbox"},
	{ID: "activity", View: "list", Title: "Recent activity", Summary: "{Runs} that finished lately.", Sizes: []string{"m", "l"}, Scopes: allScopes, Source: "GET /api/v1/home"},
	{ID: "setup", View: "list", Title: "Finish setting up", Summary: "The next setup step, until setup is done.", Sizes: []string{"s", "m"}, Source: "GET /api/v1/projects"},
})

// withSettings gives every shipped widget the one setting it has (its scope, where it has a scope switch) and a scope list that is never null.
func withSettings(defs []WidgetDef) []WidgetDef {
	for i := range defs {
		if defs[i].Scopes == nil {
			defs[i].Scopes = []string{} // a list, never null, for the page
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
		case "changes":
			it.Size = "l"
		case "metrics", "projects", "prs", "activity", "running":
			it.Size = "m"
		}
		l.Widgets = append(l.Widgets, it)
	}
	return l
}

// checkDashboard says what is wrong with a layout, or "" when it is fit to keep. It returns the layout cleaned: a
// scope left out is filled in for a widget that has one.
func checkDashboard(l DashboardLayout) (DashboardLayout, string) {
	if len(l.Widgets) > maxDashboardWidgets {
		return l, "a dashboard holds at most 24 widgets"
	}
	seen := map[string]bool{}
	out := DashboardLayout{Widgets: make([]DashboardItem, 0, len(l.Widgets))}
	for _, it := range l.Widgets {
		d := widgetDef(it.ID)
		switch {
		case d == nil:
			return l, "there is no widget called " + quote(it.ID) + "; GET /api/v1/dashboard/widgets lists them"
		case seen[it.ID]:
			return l, "the widget " + quote(it.ID) + " is there twice"
		case !slices.Contains(d.Sizes, it.Size):
			return l, "the widget " + quote(it.ID) + " has sizes " + strings.Join(d.Sizes, ", ") + ", not " + quote(it.Size)
		}
		seen[it.ID] = true
		if b, _ := json.Marshal(it.Settings); len(b) > 2048 {
			return l, "the settings of the widget " + quote(it.ID) + " are too long"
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

func quote(s string) string {
	if len(s) > 40 {
		s = s[:40]
	}
	return `"` + s + `"`
}

var dashRoleRe = regexp.MustCompile(`^[a-z][a-z-]{1,30}$`)

func (s *Server) dashboardRoutes() []route {
	return []route{
		{"GET /api/v1/dashboard/widgets", signedIn, "", s.dashboardWidgets},
		{"GET /api/v1/me/dashboard", signedIn, "", s.myDashboardGet},
		{"PUT /api/v1/me/dashboard", signedIn, "prefs.dashboard.set", s.myDashboardSet},
		{"DELETE /api/v1/me/dashboard", signedIn, "prefs.dashboard.reset", s.myDashboardReset},
		{"GET /api/v1/dashboards/roles/{role}", administer, "", s.roleDashboardGet},
		{"PUT /api/v1/dashboards/roles/{role}", administer, "dashboard.role.set", s.roleDashboardSet},
		{"DELETE /api/v1/dashboards/roles/{role}", administer, "dashboard.role.reset", s.roleDashboardReset},
	}
}

func (s *Server) dashboardWidgets(w http.ResponseWriter, r *http.Request) {
	roles := []map[string]string{}
	for _, d := range DashboardRoles {
		roles = append(roles, map[string]string{"id": d.ID, "title": d.Title})
	}
	writeJSON(w, http.StatusOK, map[string]any{"widgets": DashboardCatalog, "roles": roles, "max_widgets": maxDashboardWidgets})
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
	if c, bad := checkDashboard(l); bad == "" { // a widget removed from the catalog since is dropped, not shown broken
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
	out := map[string]any{"role": role, "default": def, "layout": def, "customized": false}
	doc, ok, err := s.Engine.DashboardGet(dashUserKind, id.User)
	if err != nil {
		s.fail(w, err)
		return
	}
	if ok {
		var l DashboardLayout
		if json.Unmarshal([]byte(doc), &l) == nil {
			if c, bad := checkDashboard(l); bad == "" {
				out["layout"], out["customized"] = c, true
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) myDashboardGet(w http.ResponseWriter, r *http.Request) {
	s.dashboardAnswer(w, identityFrom(r), r.URL.Query().Get("role"))
}

func (s *Server) myDashboardSet(w http.ResponseWriter, r *http.Request) {
	id := identityFrom(r)
	var in DashboardLayout
	if !decode(w, r, &in) {
		return
	}
	l, bad := checkDashboard(in)
	if bad != "" {
		writeErr(w, http.StatusBadRequest, bad)
		return
	}
	b, _ := json.Marshal(l)
	if err := s.Engine.DashboardPut(dashUserKind, id.User, string(b), id.User); err != nil {
		s.fail(w, err)
		return
	}
	s.dashboardAnswer(w, id, r.URL.Query().Get("role"))
}

func (s *Server) myDashboardReset(w http.ResponseWriter, r *http.Request) {
	id := identityFrom(r)
	if err := s.Engine.DashboardDelete(dashUserKind, id.User); err != nil {
		s.fail(w, err)
		return
	}
	s.dashboardAnswer(w, id, r.URL.Query().Get("role"))
}

func (s *Server) roleDashboardGet(w http.ResponseWriter, r *http.Request) {
	role := r.PathValue("role")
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
	if !dashRole(role) {
		writeErr(w, http.StatusNotFound, "there is no role called "+quote(role)+"; the roles are developer, team-lead, approver and administrator")
		return
	}
	var in DashboardLayout
	if !decode(w, r, &in) {
		return
	}
	l, bad := checkDashboard(in)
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
