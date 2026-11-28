package api

// Shared layouts: a person with the admin role on a Project (its owner or lead) shares their arrangement of Home with
// that Project. A member who can read the Project sees it offered, and either adopts it (a copy of their own, from then
// on only theirs) or follows it (they see the Project's layout, kept in sync, until they arrange their own). Stored in
// the dashboards table: kind project holds the shared layout, kind follow holds who follows which Project.

import (
	"encoding/json"
	"net/http"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/store"
)

const maxSharedOffers = 50

// SharedLayout is a Project's shared arrangement.
type SharedLayout struct {
	Project string          `json:"project"`
	Name    string          `json:"name"`
	By      string          `json:"by"`
	At      int64           `json:"at"`
	Layout  DashboardLayout `json:"layout"`
}

type sharedDoc struct {
	Name   string          `json:"name"`
	Layout DashboardLayout `json:"layout"`
}

func (s *Server) sharedFor(project string, res resolver) (*SharedLayout, error) {
	rows, err := s.Engine.DashboardList(store.DashboardProject, project, 5)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.Owner != project {
			continue
		}
		var d sharedDoc
		if json.Unmarshal([]byte(r.Doc), &d) != nil {
			return nil, nil
		}
		c, bad := checkLayout(dropUnknownWith(d.Layout, res), res)
		if bad != "" {
			return nil, nil
		}
		return &SharedLayout{Project: project, Name: d.Name, By: r.By, At: r.At, Layout: c}, nil
	}
	return nil, nil
}

// sharedOffers lists the shared layouts of the Projects the person may read.
func (s *Server) sharedOffers(id *identity) []SharedLayout {
	rows, err := s.Engine.DashboardList(store.DashboardProject, "", 500)
	out := []SharedLayout{}
	if err != nil {
		return out
	}
	for _, r := range rows {
		if len(out) >= maxSharedOffers || !s.authorize(id, auth.Read, r.Owner) {
			continue
		}
		var d sharedDoc
		if json.Unmarshal([]byte(r.Doc), &d) != nil {
			continue
		}
		out = append(out, SharedLayout{Project: r.Owner, Name: d.Name, By: r.By, At: r.At, Layout: DashboardLayout{Widgets: []DashboardItem{}}})
	}
	return out
}

// following is the Project's shared layout the person follows, if it still exists and they may still read it.
func (s *Server) following(id *identity, res resolver) *SharedLayout {
	doc, ok, err := s.Engine.DashboardGet(store.DashboardFollow, id.User)
	if err != nil || !ok {
		return nil
	}
	var f struct {
		Project string `json:"project"`
	}
	if json.Unmarshal([]byte(doc), &f) != nil || f.Project == "" || !s.authorize(id, auth.Read, f.Project) {
		return nil
	}
	sh, _ := s.sharedFor(f.Project, res)
	return sh
}

func (s *Server) sharedRoutes() []route {
	return []route{
		{"GET /api/v1/projects/{name}/dashboard", projectRead, "", s.sharedGet},
		{"PUT /api/v1/projects/{name}/dashboard", projectRead, "dashboard.project.share", s.sharedSet},
		{"DELETE /api/v1/projects/{name}/dashboard", projectRead, "dashboard.project.unshare", s.sharedDelete},
		{"POST /api/v1/me/dashboard/shared", signedIn, "prefs.dashboard.adopt", s.sharedUse},
		{"DELETE /api/v1/me/dashboard/shared", signedIn, "prefs.dashboard.unfollow", s.sharedUnfollow},
	}
}

func (s *Server) sharedGet(w http.ResponseWriter, r *http.Request) {
	sh, err := s.sharedFor(r.PathValue("name"), s.resolverFor(identityFrom(r)))
	if err != nil {
		s.fail(w, err)
		return
	}
	id := identityFrom(r)
	writeJSON(w, http.StatusOK, map[string]any{"project": r.PathValue("name"), "shared": sh, "may_share": s.authorize(id, auth.AdministerProject, r.PathValue("name"))})
}

// sharedSet shares the caller's layout (or the one in the body) with the Project: only its admins may.
func (s *Server) sharedSet(w http.ResponseWriter, r *http.Request) {
	id, project := identityFrom(r), r.PathValue("name")
	if !s.authorize(id, auth.AdministerProject, project) {
		writeErr(w, http.StatusForbidden, "only an owner or lead of "+project+" (the admin role on it) may share a layout with it")
		return
	}
	var in struct {
		Name   string           `json:"name"`
		Layout *DashboardLayout `json:"layout"`
	}
	if !decodeSmall(w, r, &in) {
		return
	}
	var l DashboardLayout
	if in.Layout != nil {
		l = *in.Layout
	} else if doc, ok, err := s.Engine.DashboardGet(dashUserKind, id.User); err != nil {
		s.fail(w, err)
		return
	} else if ok {
		_ = json.Unmarshal([]byte(doc), &l)
		l = dropUnknownWith(l, s.resolverFor(id)) // what the catalog forgot is left out of the copy
	} else {
		l = defaultDashboard("developer")
	}
	c, bad := s.checkDashboardFor(id, l)
	if bad != "" {
		writeErr(w, http.StatusBadRequest, bad)
		return
	}
	if bad := s.shareable(id, project, c); bad != "" {
		writeErr(w, http.StatusBadRequest, bad)
		return
	}
	name := strings.TrimSpace(in.Name)
	if len([]rune(name)) > 60 {
		writeErr(w, http.StatusBadRequest, "the name of a shared layout is at most 60 characters")
		return
	}
	if name == "" {
		name = id.User + "'s layout"
	}
	setAudit(r, project, name)
	b, _ := json.Marshal(sharedDoc{Name: name, Layout: c})
	if err := s.Engine.DashboardPut(store.DashboardProject, project, string(b), id.User); err != nil {
		s.fail(w, err)
		return
	}
	s.sharedGet(w, r)
}

func (s *Server) sharedDelete(w http.ResponseWriter, r *http.Request) {
	id, project := identityFrom(r), r.PathValue("name")
	if !s.authorize(id, auth.AdministerProject, project) {
		writeErr(w, http.StatusForbidden, "only an owner or lead of "+project+" may stop sharing its layout")
		return
	}
	setAudit(r, project, "")
	if err := s.Engine.DashboardDelete(store.DashboardProject, project); err != nil {
		s.fail(w, err)
		return
	}
	s.sharedGet(w, r)
}

// sharedUse adopts a Project's layout (copies it into the caller's own) or follows it.
func (s *Server) sharedUse(w http.ResponseWriter, r *http.Request) {
	id := identityFrom(r)
	var in struct {
		Project string `json:"project"`
		Mode    string `json:"mode"` // adopt or follow
	}
	if !decodeSmall(w, r, &in) {
		return
	}
	if in.Mode != "adopt" && in.Mode != "follow" {
		writeErr(w, http.StatusBadRequest, "the mode is adopt (a copy of your own) or follow (kept in sync until you arrange your own)")
		return
	}
	sh, err := s.sharedFor(in.Project, s.resolverFor(id))
	if err != nil {
		s.fail(w, err)
		return
	}
	if sh == nil || !s.authorize(id, auth.Read, in.Project) {
		writeErr(w, http.StatusNotFound, "there is no shared layout for "+quote(in.Project)+" that you can see")
		return
	}
	setAudit(r, in.Project, in.Mode)
	if in.Mode == "adopt" {
		b, _ := json.Marshal(sh.Layout)
		if err := s.Engine.DashboardPut(dashUserKind, id.User, string(b), id.User); err != nil {
			s.fail(w, err)
			return
		}
		_ = s.Engine.DashboardDelete(store.DashboardFollow, id.User)
	} else {
		b, _ := json.Marshal(map[string]string{"project": in.Project})
		if err := s.Engine.DashboardPut(store.DashboardFollow, id.User, string(b), id.User); err != nil {
			s.fail(w, err)
			return
		}
		if err := s.Engine.DashboardDelete(dashUserKind, id.User); err != nil { // following means no layout of their own
			s.fail(w, err)
			return
		}
	}
	s.dashboardAnswer(w, id, r.URL.Query().Get("role"))
}

// sharedUnfollow stops following: what the person sees now stays, as their own layout.
func (s *Server) sharedUnfollow(w http.ResponseWriter, r *http.Request) {
	id := identityFrom(r)
	if sh := s.following(id, s.resolverFor(id)); sh != nil {
		b, _ := json.Marshal(sh.Layout)
		if err := s.Engine.DashboardPut(dashUserKind, id.User, string(b), id.User); err != nil {
			s.fail(w, err)
			return
		}
	}
	setAudit(r, "", "")
	if err := s.Engine.DashboardDelete(store.DashboardFollow, id.User); err != nil {
		s.fail(w, err)
		return
	}
	s.dashboardAnswer(w, id, r.URL.Query().Get("role"))
}
