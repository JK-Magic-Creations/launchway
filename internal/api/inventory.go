package api

// The inventory of Projects over HTTP: Projects as application services, their components, the allowed-to-deploy
// rules, assignment rules and suggestions, the connection to a CMDB, changes and incidents, and the evidence pack
// (docs/guide/projects.md). The route words are the permanent names (unit for a Project); the pages say Project.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/ids"
	"github.com/jk-magic-creations/launchway/internal/inventory"
	"github.com/jk-magic-creations/launchway/internal/store"
)

func (s *Server) inventoryRoutes() []route {
	return []route{
		{"GET /api/v1/inventory", signedIn, "", s.inventoryOverview},
		{"GET /api/v1/units/{name}/inventory", signedIn, "", s.unitInventory},
		{"PUT /api/v1/units/{name}/service", signedIn, "inventory.service.set", s.unitServiceSet},
		{"GET /api/v1/inventory/components", signedIn, "", s.inventoryComponents},
		{"PUT /api/v1/inventory/components/{id}", signedIn, "inventory.component.set", s.inventoryComponentSet},
		{"POST /api/v1/inventory/components/{id}/assign", signedIn, "inventory.component.assign", s.inventoryAssign},
		{"POST /api/v1/inventory/components/{id}/confirm", signedIn, "inventory.component.confirm", s.inventoryConfirm},
		{"POST /api/v1/inventory/components/{id}/unassign", signedIn, "inventory.component.unassign", s.inventoryUnassign},
		{"GET /api/v1/inventory/components/{id}/suggestions", signedIn, "", s.inventorySuggest},
		{"GET /api/v1/inventory/rules", signedIn, "", s.inventoryRules},
		{"POST /api/v1/inventory/rules", administer, "inventory.rule.add", s.inventoryRuleAdd},
		{"DELETE /api/v1/inventory/rules/{id}", administer, "inventory.rule.delete", s.inventoryRuleDelete},
		{"GET /api/v1/inventory/connection", administer, "", s.inventoryConnection},
		{"PUT /api/v1/inventory/connection", administer, "inventory.connection.set", s.inventoryConnectionSet},
		{"POST /api/v1/inventory/sync", administer, "inventory.sync", s.inventorySync},
		{"GET /api/v1/inventory/services", administer, "", s.inventoryServices},
		{"POST /api/v1/inventory/import", administer, "inventory.import", s.inventoryImport},
		{"GET /api/v1/inventory/conflicts", administer, "", s.inventoryConflicts},
		{"POST /api/v1/inventory/conflicts/{id}/resolve", administer, "inventory.conflict.resolve", s.inventoryConflictResolve},
		{"POST /api/v1/units/{name}/changes", signedIn, "inventory.change.add", s.unitChangeAdd},
		{"POST /api/v1/units/{name}/incidents", signedIn, "inventory.incident.add", s.unitIncidentAdd},
		{"POST /api/v1/inventory/incidents/{id}/close", signedIn, "inventory.incident.close", s.inventoryIncidentClose},
		{"GET /api/v1/units/{name}/evidence", signedIn, "inventory.evidence.export", s.unitEvidence},
	}
}

// projectOwner says whether the person is the named owner (ATC) of the Project.
func (s *Server) projectOwner(r *http.Request, project string) bool {
	id := identityFrom(r)
	if id == nil || id.User == "" {
		return false
	}
	svc, err := s.Engine.Inventory().Service(s.requestScope(r), project)
	return err == nil && strings.EqualFold(svc.Owner, id.User)
}

// mayEditProject is for administrators and the Project's owner.
func (s *Server) mayEditProject(r *http.Request, project string) bool {
	return s.mayManage(r) || s.projectOwner(r, project)
}

const editWhy = "Only an administrator or the Project's owner (its ATC) may change this. Ask one of them."

func (s *Server) unitExists(name string) bool {
	if s.Settings == nil || !s.Settings.Available() {
		return false
	}
	l, err := s.Settings.Levels()
	if err != nil || l == nil {
		return false
	}
	for _, u := range l.Units {
		if u.Name == name {
			return true
		}
	}
	return false
}

func (s *Server) invFail(w http.ResponseWriter, err error) {
	if errors.Is(err, store.ErrNotFound) {
		writeErr(w, http.StatusNotFound, err.Error())
		return
	}
	s.fail(w, err)
}

// ---- the list ----

type inventoryRow struct {
	Name                string `json:"name"`
	DisplayName         string `json:"display_name"`
	Description         string `json:"description,omitempty"`
	Owner               string `json:"owner,omitempty"`
	SupportGroup        string `json:"support_group,omitempty"`
	BusinessApplication string `json:"business_application,omitempty"`
	CMDBID              string `json:"cmdb_id,omitempty"`
	PCIScope            bool   `json:"pci_scope"`
	Organization        string `json:"organization,omitempty"`
	Source              string `json:"source"`
	Flights             int    `json:"flights"`
	Components          int    `json:"components"`
	Needs               int    `json:"needs"`
	Running             int    `json:"running"`
	Health              string `json:"health"` // healthy, failing, running or none
	Mine                bool   `json:"mine"`
	LastAt              int64  `json:"last_at"` // when a Repository of it last finished a Flight
}

// GET /api/v1/inventory: the Projects with their application-service facts, the business applications, the
// connection and what waits for a person (components under no Project, differences from the CMDB).
func (s *Server) inventoryOverview(w http.ResponseWriter, r *http.Request) {
	m := s.inventoryManager(r)
	if err := s.refreshIfStale(r.Context(), m); err != nil {
		s.Log.Warn("the inventory could not be refreshed", "err", err)
	}
	by, lay, _, err := s.squadronData(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	svcs, err := m.Store.Services(m.Scope)
	if err != nil {
		s.fail(w, err)
		return
	}
	facts := map[string]store.Service{}
	for _, v := range svcs {
		facts[v.Project] = v
	}
	comps, err := m.Store.Components(m.Scope, "")
	if err != nil {
		s.fail(w, err)
		return
	}
	count, unassigned := map[string]int{}, 0
	for _, c := range comps {
		for _, p := range c.Projects {
			count[p]++
		}
		if len(c.Projects) == 0 {
			unassigned++
		}
	}
	me := ""
	if id := identityFrom(r); id != nil {
		me = id.User
	}
	rows := []inventoryRow{}
	if lay != nil {
		for _, u := range lay.Units {
			f := facts[u.Name]
			row := inventoryRow{Name: u.Name, DisplayName: nzs(u.DisplayName, u.Name), Description: u.Description, Owner: f.Owner, SupportGroup: f.SupportGroup,
				BusinessApplication: f.BusinessApplication, CMDBID: f.CMDBID, PCIScope: f.PCIScope, Organization: f.Organization, Source: nzs(f.Source, store.SourceBuiltin),
				Components: count[u.Name], Health: "none", Mine: me != "" && strings.EqualFold(f.Owner, me)}
			for _, fl := range by[u.Name] {
				row.Flights++
				row.Needs += fl.Needs
				row.LastAt = max(row.LastAt, fl.LastAt)
				row.Running += fl.Running
				switch {
				case fl.Last == "failed":
					row.Health = "failing"
				case fl.Running > 0 && row.Health != "failing":
					row.Health = "running"
				case fl.Last == "succeeded" && row.Health == "none":
					row.Health = "healthy"
				}
			}
			rows = append(rows, row)
		}
	}
	sort.SliceStable(rows, func(i, j int) bool {
		return strings.ToLower(rows[i].DisplayName) < strings.ToLower(rows[j].DisplayName)
	})
	apps, _ := m.Store.BusinessApps(m.Scope)
	conn, _ := m.Store.Connection(m.Scope)
	open, _ := m.Store.Conflicts(m.Scope, true)
	resp := map[string]any{"projects": rows, "business_applications": apps, "connection": connectionView(conn), "unassigned": unassigned,
		"conflicts": len(open), "may_manage": s.mayManage(r)}
	if !s.mayManage(r) {
		resp["why"] = manageWhy
	}
	writeJSON(w, http.StatusOK, resp)
}

func connectionView(c store.Connection) map[string]any {
	return map[string]any{"provider": c.Provider, "last_synced_at": c.LastSyncedAt, "last_status": c.LastStatus, "last_error": c.LastError, "has_secret": c.ConfigSealed != ""}
}

// lastRefreshes remembers, for each engine, when the built-in inventory was last made.
var lastRefreshes sync.Map

// refreshIfStale keeps a page from being a hand-made list. The first time a server is asked, it makes the built-in
// inventory before answering (so a small installation needs no setup and the first page is not empty); after that it
// makes it again in the background when the last time was over ten minutes ago, and the page answers at once.
func (s *Server) refreshIfStale(ctx context.Context, m *inventory.Manager) error {
	at, seen := lastRefreshes.Load(s.Engine)
	if seen && time.Since(at.(time.Time)) < 10*time.Minute {
		return nil
	}
	lastRefreshes.Store(s.Engine, time.Now())
	if seen {
		go func() {
			bg, cancel := context.WithTimeout(context.Background(), syncBudget)
			defer cancel()
			if _, err := m.Refresh(bg); err != nil {
				s.Log.Warn("the inventory could not be refreshed", "err", err)
			}
		}()
		return nil
	}
	first, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	_, err := m.Refresh(first)
	return err
}

// ---- one Project ----

// GET /api/v1/units/{name}/inventory: the Project's page: its facts and components, what is launched where (and where
// a component may not launch), Flights in the air, Clearances, changes, incidents and delivery measures.
func (s *Server) unitInventory(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	if !s.unitExists(name) {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("There is no Project called %s.", name))
		return
	}
	m := s.inventoryManager(r)
	_ = s.refreshIfStale(r.Context(), m)
	v, err := m.View(name)
	if err != nil {
		s.fail(w, err)
		return
	}
	by, lay, open, err := s.squadronData(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	flights := by[name]
	if flights == nil {
		flights = []flightRow{}
	}
	if len(flights) == 0 && !s.mayManage(r) && !s.projectOwner(r, name) {
		// A Project none of whose repositories the caller reads is, to them, a Project that is not there.
		writeErr(w, http.StatusNotFound, fmt.Sprintf("There is no Project called %s.", name))
		return
	}
	visible, mine := map[string]bool{}, map[string]bool{}
	for _, f := range flights {
		visible[f.Name] = true
		mine[f.Name] = true
	}
	v.Components = visibleComponents(v.Components, visible, s.mayManage(r))
	envs, matrix := s.launchMatrix(v.Components, mine)
	clearances := []engine.AttentionItem{}
	for _, n := range open {
		if mine[n.Project] {
			clearances = append(clearances, n)
		}
	}
	changes, _ := m.Store.Changes(m.Scope, name, 0, 0)
	incidents, _ := m.Store.Incidents(m.Scope, name, 0, 0)
	days := 90
	to := s.Now()
	metrics := s.deliveryMetrics(flights, to.AddDate(0, 0, -days), to)
	title := name
	if lay != nil {
		for _, u := range lay.Units {
			if u.Name == name {
				title = nzs(u.DisplayName, u.Name)
			}
		}
	}
	conn, _ := m.Store.Connection(m.Scope)
	resp := map[string]any{"name": name, "display_name": title, "service": v.Service, "components": v.Components, "counts": v.Counts,
		"environments": envs, "launches": matrix, "flights": flights, "clearances": clearances, "changes": changes, "incidents": incidents,
		"change_failure": inventory.ChangeFailure(changes, incidents), "delivery": metrics, "metrics_days": days,
		"connection": connectionView(conn), "may_edit": s.mayEditProject(r, name), "may_manage": s.mayManage(r)}
	if !s.mayEditProject(r, name) {
		resp["why"] = editWhy
	}
	if rs, err := s.Engine.RestoreMeasures(name, days); err == nil {
		resp["restore"] = rs // the time to restore of the Project's resolved incidents
	}
	writeJSON(w, http.StatusOK, resp)
}

// visibleComponents hides the components of Repositories the caller may not read. Components that belong to no Repository
// (an image) show to anyone who sees a Repository of the Project, or to an administrator.
func visibleComponents(all []store.Component, flights map[string]bool, admin bool) []store.Component {
	out := []store.Component{}
	for _, c := range all {
		if admin || (c.Flight != "" && flights[c.Flight]) || (c.Flight == "" && len(flights) > 0) {
			out = append(out, c)
		}
	}
	return out
}

type launchCell struct {
	Version string `json:"version,omitempty"`
	Since   int64  `json:"since,omitempty"`
	Run     string `json:"run,omitempty"`
	Allowed bool   `json:"allowed"`
	Waiting bool   `json:"waiting,omitempty"`
}

// launchMatrix says, for each component and each environment, what is launched there and whether the component may
// launch there at all. A component with no rules may launch anywhere; a component that has no Repository of its own shows
// no versions.
func (s *Server) launchMatrix(comps []store.Component, mine map[string]bool) ([]string, map[string]map[string]launchCell) {
	states, _ := s.Engine.EnvironmentStates(func(p string) bool { return mine[p] })
	names := []string{}
	cur := map[string]map[string]*engine.CurrentView{} // flight -> environment -> current
	for _, env := range states {
		names = append(names, env.Name)
		for _, sv := range env.Services {
			if sv.Current != nil {
				if cur[sv.Project] == nil {
					cur[sv.Project] = map[string]*engine.CurrentView{}
				}
				cur[sv.Project][env.Name] = sv.Current
			}
		}
	}
	sort.Strings(names)
	out := map[string]map[string]launchCell{}
	for _, c := range comps {
		cells := map[string]launchCell{}
		for _, e := range names {
			cell := launchCell{Allowed: allowedTo(c.Allowed, e)}
			if cv := cur[c.Flight][e]; cv != nil && c.Kind != store.ComponentImage {
				cell.Version, cell.Since, cell.Run = cv.Version, cv.Since, cv.Run
			}
			cells[e] = cell
		}
		out[c.ID] = cells
	}
	return names, out
}

func allowedTo(rules []string, env string) bool {
	if len(rules) == 0 {
		return true
	}
	for _, p := range rules {
		if ok, _ := path.Match(p, env); ok {
			return true
		}
	}
	return false
}

func (s *Server) deliveryMetrics(flights []flightRow, from, to time.Time) *engine.InsightsDelivery {
	names := make([]string, 0, len(flights))
	for _, f := range flights {
		names = append(names, f.Name)
	}
	if len(names) == 0 {
		return nil
	}
	in, err := s.Engine.Insights(engine.InsightsQuery{Projects: names, From: from, To: to})
	if err != nil || in == nil {
		return nil
	}
	return in.Delivery
}

// ---- facts ----

type serviceIn struct {
	Owner               *string `json:"owner"`
	SupportGroup        *string `json:"support_group"`
	BusinessApplication *string `json:"business_application"`
	CMDBID              *string `json:"cmdb_id"`
	PCIScope            *bool   `json:"pci_scope"`
	Organization        *string `json:"organization"`
}

// PUT /api/v1/units/{name}/service: set the Project's application-service facts. What a person sets is theirs: a sync
// from a CMDB reports a difference instead of overwriting it.
func (s *Server) unitServiceSet(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	setAudit(r, "unit/"+name, "")
	if !s.unitExists(name) {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("There is no Project called %s.", name))
		return
	}
	if !s.mayEditProject(r, name) {
		writeErr(w, http.StatusForbidden, editWhy)
		return
	}
	var in serviceIn
	if !decode(w, r, &in) {
		return
	}
	m := s.inventoryManager(r)
	cur, err := m.Store.Service(m.Scope, name)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		s.fail(w, err)
		return
	}
	cur.Project = name
	for _, f := range []struct {
		to *string
		v  *string
	}{{&cur.Owner, in.Owner}, {&cur.SupportGroup, in.SupportGroup}, {&cur.BusinessApplication, in.BusinessApplication}, {&cur.CMDBID, in.CMDBID}, {&cur.Organization, in.Organization}} {
		if f.v == nil {
			continue
		}
		v := strings.TrimSpace(*f.v)
		if len(v) > 200 {
			writeErr(w, http.StatusBadRequest, "A value here is at most 200 characters.")
			return
		}
		*f.to = v
	}
	if in.PCIScope != nil && *in.PCIScope != cur.PCIScope {
		if !s.mayManage(r) {
			// The flag decides which rules apply to a Project, so the person the rules apply to does not set it.
			writeErr(w, http.StatusForbidden, "Only an administrator changes whether a Project is in PCI scope.")
			return
		}
		cur.PCIScope = *in.PCIScope
	}
	if cur.CMDBID != "" && in.CMDBID != nil {
		if other := s.serviceBoundTo(m, cur.CMDBID, name); other != "" {
			writeJSON(w, http.StatusConflict, map[string]any{"error": fmt.Sprintf("The application service %s is already the one of the Project %s.", cur.CMDBID, other), "next": "A Project is one application service; open that Project, or use another id."})
			return
		}
	}
	cur.Source, cur.UpdatedAt = store.SourceManual, s.Now().UnixMilli()
	if err := m.Store.UpsertService(m.Scope, cur); err != nil {
		s.fail(w, err)
		return
	}
	if cur.BusinessApplication != "" {
		if err := s.ensureBusinessApp(m, cur.BusinessApplication); err != nil {
			s.fail(w, err)
			return
		}
	}
	setAudit(r, "", "facts set")
	writeJSON(w, http.StatusOK, cur)
}

func (s *Server) serviceBoundTo(m *inventory.Manager, cmdb, except string) string {
	all, _ := m.Store.Services(m.Scope)
	for _, v := range all {
		if v.CMDBID == cmdb && v.Project != except {
			return v.Project
		}
	}
	return ""
}

func (s *Server) ensureBusinessApp(m *inventory.Manager, display string) error {
	name := inventory.Slug(display)
	if name == "" {
		return nil
	}
	apps, err := m.Store.BusinessApps(m.Scope)
	if err != nil {
		return err
	}
	for _, a := range apps {
		if a.Name == name {
			return nil
		}
	}
	return m.Store.UpsertBusinessApp(m.Scope, store.BusinessApp{Name: name, DisplayName: display, Source: store.SourceManual, UpdatedAt: s.Now().UnixMilli()})
}

// ---- components ----

// GET /api/v1/inventory/components?project=&unassigned=1
func (s *Server) inventoryComponents(w http.ResponseWriter, r *http.Request) {
	m := s.inventoryManager(r)
	var list []store.Component
	var err error
	if r.URL.Query().Get("pending") != "" {
		// Links a repository's file or a rule proposed, waiting for the Project's owner or an administrator.
		links, e := m.Pending(r.URL.Query().Get("project"))
		if e != nil {
			s.fail(w, e)
			return
		}
		v, e := s.seenBy(r)
		if e != nil {
			s.fail(w, e)
			return
		}
		out := []store.PendingLink{}
		for _, l := range links {
			if v.mayRead(l.Component) && v.mayReadProject(l.Project) {
				out = append(out, l)
			}
		}
		writeJSON(w, http.StatusOK, map[string]any{"pending": out})
		return
	}
	if r.URL.Query().Get("unassigned") != "" {
		list, err = m.Unassigned()
	} else {
		list, err = m.Store.Components(m.Scope, r.URL.Query().Get("project"))
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	v, err := s.seenBy(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	shown := []store.Component{}
	for _, c := range list {
		if v.mayRead(c) {
			shown = append(shown, c)
		}
	}
	list = shown
	writeJSON(w, http.StatusOK, map[string]any{"components": list})
}

var envPattern = regexp.MustCompile(`^[a-z0-9*?-]{1,63}$`)

type componentIn struct {
	CMDBID  *string   `json:"cmdb_id"`
	Allowed *[]string `json:"allowed_environments"`
}

// PUT /api/v1/inventory/components/{id}: the component's CMDB id and the environments it may launch to.
func (s *Server) inventoryComponentSet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	setAudit(r, "component/"+id, "")
	m := s.inventoryManager(r)
	c, err := m.Store.Component(m.Scope, id)
	if err != nil {
		s.invFail(w, err)
		return
	}
	if v, err := s.seenBy(r); err != nil {
		s.fail(w, err)
		return
	} else if !v.mayRead(c) {
		s.invFail(w, store.ErrNotFound)
		return
	}
	if !s.mayChangeComponent(r, c) {
		writeErr(w, http.StatusForbidden, "Only an administrator or the owner of the Project that owns this component (its home) may change its CMDB id or where it may launch.")
		return
	}
	var in componentIn
	if !decode(w, r, &in) {
		return
	}
	if in.CMDBID != nil {
		c.CMDBID = strings.TrimSpace(*in.CMDBID)
		if len(c.CMDBID) > 200 {
			writeErr(w, http.StatusBadRequest, "A CMDB id is at most 200 characters.")
			return
		}
		if other, err := m.Store.ComponentByCMDB(m.Scope, c.CMDBID); c.CMDBID != "" && err == nil && other.ID != c.ID {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "Another component already holds the CMDB id " + c.CMDBID + ".", "next": "A CMDB id names one component. Change or clear the other one first."})
			return
		}
		if c.Source == store.SourceBuiltin {
			c.Source = store.SourceManual
		}
		c.UpdatedAt = s.Now().UnixMilli()
		if err := m.Store.UpsertComponent(m.Scope, c); err != nil {
			s.invFail(w, err)
			return
		}
	}
	if in.Allowed != nil {
		for _, e := range *in.Allowed {
			if !envPattern.MatchString(e) {
				writeErr(w, http.StatusBadRequest, fmt.Sprintf("%q is not an environment name: use lower-case letters, digits and hyphens (* and ? match several).", e))
				return
			}
		}
		if err := m.Store.SetAllowedEnvironments(m.Scope, id, *in.Allowed); err != nil {
			s.invFail(w, err)
			return
		}
	}
	got, err := m.Store.Component(m.Scope, id)
	if err != nil {
		s.invFail(w, err)
		return
	}
	setAudit(r, "", "changed")
	writeJSON(w, http.StatusOK, got)
}

type assignIn struct {
	Project string `json:"project"`
	Home    bool   `json:"home"`
}

// POST /api/v1/inventory/components/{id}/assign {project, home}
func (s *Server) inventoryAssign(w http.ResponseWriter, r *http.Request) {
	var in assignIn
	if !decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	setAudit(r, "component/"+id, "to "+in.Project)
	if !s.unitExists(in.Project) {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("There is no Project called %s.", in.Project))
		return
	}
	m := s.inventoryManager(r)
	c, err := m.Store.Component(m.Scope, id)
	if err != nil {
		s.invFail(w, err)
		return
	}
	v, err := s.seenBy(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !v.mayRead(c) {
		s.invFail(w, store.ErrNotFound)
		return
	}
	if !s.mayTakeComponent(r, c, in.Project, v) {
		writeErr(w, http.StatusForbidden, "That component belongs to another Project. Only an administrator or that Project's owner may move it, and you must be able to read its repository.")
		return
	}
	if err := m.Assign(id, in.Project, in.Home); err != nil {
		s.invFail(w, err)
		return
	}
	got, _ := m.Store.Component(m.Scope, id)
	writeJSON(w, http.StatusOK, got)
}

// POST /api/v1/inventory/components/{id}/unassign {project}
func (s *Server) inventoryUnassign(w http.ResponseWriter, r *http.Request) {
	var in assignIn
	if !decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	setAudit(r, "component/"+id, "out of "+in.Project)
	if !s.mayEditProject(r, in.Project) {
		writeErr(w, http.StatusForbidden, editWhy)
		return
	}
	m := s.inventoryManager(r)
	if c, err := m.Store.Component(m.Scope, id); err != nil {
		s.invFail(w, err)
		return
	} else if v, err := s.seenBy(r); err != nil {
		s.fail(w, err)
		return
	} else if !v.mayRead(c) {
		s.invFail(w, store.ErrNotFound)
		return
	}
	if err := m.Unassign(id, in.Project); err != nil {
		s.invFail(w, err)
		return
	}
	got, _ := m.Store.Component(m.Scope, id)
	writeJSON(w, http.StatusOK, got)
}

// GET /api/v1/inventory/components/{id}/suggestions
func (s *Server) inventorySuggest(w http.ResponseWriter, r *http.Request) {
	m := s.inventoryManager(r)
	c, err := m.Store.Component(m.Scope, r.PathValue("id"))
	if err != nil {
		s.invFail(w, err)
		return
	}
	v, err := s.seenBy(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !v.mayRead(c) {
		s.invFail(w, store.ErrNotFound)
		return
	}
	out, err := m.Suggest(r.Context(), c.ID)
	if err != nil {
		s.invFail(w, err)
		return
	}
	shown := out[:0]
	for _, sg := range out {
		if v.mayReadProject(sg.Project) {
			shown = append(shown, sg)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"suggestions": shown})
}

// ---- rules ----

// GET /api/v1/inventory/rules
func (s *Server) inventoryRules(w http.ResponseWriter, r *http.Request) {
	m := s.inventoryManager(r)
	rules, err := m.Store.Rules(m.Scope)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"rules": rules})
}

// POST /api/v1/inventory/rules {kind, pattern, project}: a rule that keeps assigning: it is evaluated at once and at
// every refresh.
func (s *Server) inventoryRuleAdd(w http.ResponseWriter, r *http.Request) {
	var in store.Rule
	if !decode(w, r, &in) {
		return
	}
	setAudit(r, "rule/"+in.Kind+" "+in.Pattern, "to "+in.Project)
	if err := inventory.CheckRule(in); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.unitExists(in.Project) {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("There is no Project called %s.", in.Project))
		return
	}
	m := s.inventoryManager(r)
	in.ID, in.CreatedAt, in.CreatedBy = ids.New("rul"), s.Now().UnixMilli(), identityFrom(r).User
	if err := m.Store.AddRule(m.Scope, in); err != nil {
		s.fail(w, err)
		return
	}
	res, err := m.Refresh(r.Context())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"rule": in, "refreshed": res})
}

// DELETE /api/v1/inventory/rules/{id}: stops the rule. What it already assigned stays assigned.
func (s *Server) inventoryRuleDelete(w http.ResponseWriter, r *http.Request) {
	setAudit(r, "rule/"+r.PathValue("id"), "")
	m := s.inventoryManager(r)
	if err := m.Store.DeleteRule(m.Scope, r.PathValue("id")); err != nil {
		s.invFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ---- changes and incidents ----

type inventoryChangeIn struct {
	ExternalID   string `json:"external_id"`
	ComponentID  string `json:"component_id"`
	DeploymentID string `json:"deployment_id"`
	RunID        string `json:"run_id"`
	Summary      string `json:"summary"`
	State        string `json:"state"`
	ApprovedBy   string `json:"approved_by"` // a note: kept as what the person wrote, never as a checked approval
	Environment  string `json:"environment"`
	Version      string `json:"version"`
	File         bool   `json:"file"`
}

// POST /api/v1/units/{name}/changes: tie a change record to the Project, or (file: true) open one in the CMDB in charge.
func (s *Server) unitChangeAdd(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	setAudit(r, "unit/"+name, "change")
	var in inventoryChangeIn
	if !decode(w, r, &in) {
		return
	}
	if !s.unitExists(name) {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("There is no Project called %s.", name))
		return
	}
	if !s.mayEditProject(r, name) {
		writeErr(w, http.StatusForbidden, editWhy)
		return
	}
	if len(in.Summary) > 500 || len(in.ExternalID) > 100 {
		writeErr(w, http.StatusBadRequest, "A summary is at most 500 characters and a change number at most 100.")
		return
	}
	m := s.inventoryManager(r)
	c, err := m.RecordChange(r.Context(), store.ChangeLink{Project: name, ExternalID: in.ExternalID, ComponentID: in.ComponentID, DeploymentID: in.DeploymentID, RunID: in.RunID,
		Summary: in.Summary, State: in.State, ApprovedBy: in.ApprovedBy, CreatedBy: identityFrom(r).User}, in.File,
		inventory.ChangeRequest{Summary: in.Summary, Environment: in.Environment, Version: in.Version, RunID: in.RunID})
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, c)
}

type inventoryIncidentIn struct {
	ExternalID  string `json:"external_id"`
	Title       string `json:"title"`
	Severity    string `json:"severity"`
	ComponentID string `json:"component_id"`
	CausedBy    string `json:"caused_by"`
	File        bool   `json:"file"`
}

// POST /api/v1/units/{name}/incidents: tie an incident to the Project, its component and the change likely to have
// caused it, or (file: true) open one in the CMDB in charge.
func (s *Server) unitIncidentAdd(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	setAudit(r, "unit/"+name, "incident")
	var in inventoryIncidentIn
	if !decode(w, r, &in) {
		return
	}
	if !s.unitExists(name) {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("There is no Project called %s.", name))
		return
	}
	if !s.mayEditProject(r, name) {
		writeErr(w, http.StatusForbidden, editWhy)
		return
	}
	if len(in.Title) > 300 || len(in.ExternalID) > 100 {
		writeErr(w, http.StatusBadRequest, "A title is at most 300 characters and an incident number at most 100.")
		return
	}
	m := s.inventoryManager(r)
	n, err := m.RecordIncident(r.Context(), store.Incident{Project: name, ExternalID: in.ExternalID, Title: in.Title, Severity: in.Severity, ComponentID: in.ComponentID,
		CausedBy: in.CausedBy, CreatedBy: identityFrom(r).User}, in.File)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

// POST /api/v1/inventory/incidents/{id}/close
func (s *Server) inventoryIncidentClose(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	setAudit(r, "incident/"+id, "")
	m := s.inventoryManager(r)
	if !s.mayManage(r) {
		// The Project's owner may close the incident of their own Project.
		found := false
		for _, p := range s.ownedProjects(r, m) {
			ins, _ := m.Store.Incidents(m.Scope, p, 0, 0)
			for _, n := range ins {
				found = found || n.ID == id
			}
		}
		if !found {
			writeErr(w, http.StatusForbidden, editWhy)
			return
		}
	}
	if err := m.Store.CloseIncident(m.Scope, id, s.Now().UnixMilli()); err != nil {
		s.invFail(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) ownedProjects(r *http.Request, m *inventory.Manager) []string {
	id := identityFrom(r)
	out := []string{}
	if id == nil {
		return out
	}
	all, _ := m.Store.Services(m.Scope)
	for _, v := range all {
		if strings.EqualFold(v.Owner, id.User) {
			out = append(out, v.Project)
		}
	}
	return out
}

// POST /api/v1/inventory/components/{id}/confirm {project}: count a link a repository's file or a rule proposed. For an
// administrator or the Project's owner, who must be able to read the repository. Refusing it is unassign.
func (s *Server) inventoryConfirm(w http.ResponseWriter, r *http.Request) {
	var in assignIn
	if !decode(w, r, &in) {
		return
	}
	id := r.PathValue("id")
	setAudit(r, "component/"+id, "confirmed for "+in.Project)
	if !s.unitExists(in.Project) {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("There is no Project called %s.", in.Project))
		return
	}
	m := s.inventoryManager(r)
	c, err := m.Store.Component(m.Scope, id)
	if err != nil {
		s.invFail(w, err)
		return
	}
	v, err := s.seenBy(r)
	if err != nil {
		s.fail(w, err)
		return
	}
	if !v.mayRead(c) {
		s.invFail(w, store.ErrNotFound)
		return
	}
	if !s.mayEditProject(r, in.Project) {
		writeErr(w, http.StatusForbidden, editWhy)
		return
	}
	if err := m.Confirm(id, in.Project); err != nil {
		s.invFail(w, err)
		return
	}
	got, _ := m.Store.Component(m.Scope, id)
	writeJSON(w, http.StatusOK, got)
}
