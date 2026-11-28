package api

// Incidents over HTTP (docs/guide/incidents.md): opened by a failed verification or a fault found after a Launch, or declared
// by a person; tied to the change likely to have caused them; rolled back in one tap, never by themselves.

import (
	"errors"
	"net/http"
	"slices"
	"strconv"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
)

func (s *Server) incidentRoutes() []route {
	return []route{
		{"GET /api/v1/incidents", signedIn, "", s.incidentsList},
		{"POST /api/v1/incidents", signedIn, "incident.declare", s.incidentDeclare},
		{"GET /api/v1/incidents/{id}", signedIn, "", s.incidentGet},
		{"POST /api/v1/incidents/{id}/confirm", signedIn, "incident.confirm", s.incidentAct("confirm")},
		{"POST /api/v1/incidents/{id}/link", signedIn, "incident.link", s.incidentAct("link")},
		{"POST /api/v1/incidents/{id}/mitigate", signedIn, "incident.mitigate", s.incidentAct("mitigate")},
		{"POST /api/v1/incidents/{id}/resolve", signedIn, "incident.resolve", s.incidentAct("resolve")},
		{"POST /api/v1/incidents/{id}/rollback", signedIn, "incident.rollback", s.incidentAct("rollback")},
	}
}

// mayReadIncident: of a Repository, if the caller may read it; of a Project only, an administrator or its owner.
func (s *Server) mayReadIncident(r *http.Request, n store.IncidentRecord) bool {
	if n.Repository != "" {
		return s.authorize(identityFrom(r), auth.Read, n.Repository)
	}
	return s.mayManage(r) || (n.Project != "" && s.projectOwner(r, n.Project))
}

// mayActOnIncident: whoever may operate its Repository, or manage its Project.
func (s *Server) mayActOnIncident(r *http.Request, repository, project string) bool {
	if repository != "" && s.authorize(identityFrom(r), auth.Operate, repository) {
		return true
	}
	return project != "" && s.mayEditProject(r, project)
}

// GET /api/v1/incidents: incidents, newest first. project, repository, state, open=1, drafts=1, from, to and limit narrow it.
func (s *Server) incidentsList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.IncidentFilter{Project: q.Get("project"), State: q.Get("state"), Open: q.Get("open") == "1", Drafts: q.Get("drafts") == "1"}
	f.Limit, _ = strconv.Atoi(q.Get("limit"))
	f.Since, _ = strconv.ParseInt(q.Get("from"), 10, 64)
	f.Until, _ = strconv.ParseInt(q.Get("to"), 10, 64)
	only, err := s.visibleProjects(identityFrom(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	f.Repositories = only
	if repo := q.Get("repository"); repo != "" {
		if only != nil && !slices.Contains(only, repo) {
			writeJSON(w, http.StatusOK, []store.IncidentRecord{})
			return
		}
		f.Repositories = []string{repo}
	}
	list, err := s.Engine.Incidents().List(s.requestScope(r), f)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

type incidentDeclareIn struct {
	Project     string `json:"project"`
	Repository  string `json:"repository"`
	Environment string `json:"environment"`
	Title       string `json:"title"`
	Detail      string `json:"detail"`
	Severity    string `json:"severity"`
	ComponentID string `json:"component_id"`
}

// POST /api/v1/incidents: declare an incident about a Project or a Repository. Its likely cause is looked for at once.
func (s *Server) incidentDeclare(w http.ResponseWriter, r *http.Request) {
	var in incidentDeclareIn
	if !decode(w, r, &in) {
		return
	}
	setAudit(r, "incident", in.Title)
	if in.Project != "" && !s.unitExists(in.Project) {
		writeErr(w, http.StatusNotFound, "There is no Project called "+in.Project+".")
		return
	}
	if !s.mayActOnIncident(r, in.Repository, in.Project) {
		writeErr(w, http.StatusForbidden, "You need the operator role on the Repository, or to own the Project (or be an administrator), to declare an incident.")
		return
	}
	n, err := s.Engine.DeclareIncident(engineDeclaration(in, identityFrom(r).User))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, n)
}

// GET /api/v1/incidents/{id}: one incident with its timeline, the changes suggested or tied as its cause, and what one tap of
// "Roll back" would do.
func (s *Server) incidentGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	setAudit(r, "incident/"+id, "")
	sc := s.requestScope(r)
	n, err := s.Engine.Incidents().Get(sc, id)
	if err != nil || !s.mayReadIncident(r, n) {
		if err == nil || errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "There is no incident "+id+".")
		} else {
			s.fail(w, err)
		}
		return
	}
	events, err := s.Engine.Incidents().Events(sc, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	links, err := s.Engine.Incidents().Links(sc, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	resp := map[string]any{"incident": n, "events": events, "causes": links}
	if n.State != store.IncidentResolved {
		resp["rollback"] = s.Engine.IncidentRollback(n)
	}
	if n.ResolvedAt > 0 {
		resp["minutes_to_restore"] = float64(n.ResolvedAt-n.OpenedAt) / 60000
	}
	writeJSON(w, http.StatusOK, resp)
}

type incidentActIn struct {
	Change string `json:"change"`
	Note   string `json:"note"`
}

// incidentAct is confirm, link, mitigate, resolve and rollback: each needs the operator role on the incident's Repository (or
// the Project's owner), and a rollback needs it on the Environment too.
func (s *Server) incidentAct(what string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in incidentActIn
		if !decode(w, r, &in) {
			return
		}
		id := r.PathValue("id")
		setAudit(r, "incident/"+id, what)
		n, err := s.Engine.Incidents().Get(s.requestScope(r), id)
		if err != nil || !s.mayReadIncident(r, n) {
			if err == nil || errors.Is(err, store.ErrNotFound) {
				writeErr(w, http.StatusNotFound, "There is no incident "+id+".")
			} else {
				s.fail(w, err)
			}
			return
		}
		if !s.mayActOnIncident(r, n.Repository, n.Project) {
			writeErr(w, http.StatusForbidden, "You need the operator role on the Repository, or to own the Project (or be an administrator), to do this.")
			return
		}
		who := identityFrom(r).User
		var out any
		switch what {
		case "confirm":
			out, err = s.Engine.ConfirmIncident(id, who)
		case "link":
			if in.Change == "" {
				writeErr(w, http.StatusBadRequest, "say which change: {\"change\": \"chg_...\"}")
				return
			}
			id0 := identityFrom(r)
			out, err = s.Engine.LinkIncident(id, in.Change, who, func(repo string) bool { return repo == "" || s.authorize(id0, auth.Read, repo) })
		case "mitigate":
			out, err = s.Engine.MitigateIncident(id, who)
		case "resolve":
			out, err = s.Engine.ResolveIncident(id, who, in.Note)
		case "rollback":
			if n.Repository != "" && n.Environment != "" {
				if msg := s.envRefusal(identityFrom(r), n.Repository, n.Environment); msg != "" {
					writeErr(w, http.StatusForbidden, msg)
					return
				}
			}
			id0 := identityFrom(r)
			// The change it rolls back may be of another Repository or Environment than the incident names: the role is
			// needed on that one.
			out, err = s.Engine.RollBackIncident(id, who, func(repo, env string) bool {
				return s.authorize(id0, auth.Operate, repo) && s.envRefusal(id0, repo, env) == ""
			})
		}
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, out)
	}
}

func engineDeclaration(in incidentDeclareIn, actor string) engine.IncidentDeclaration {
	return engine.IncidentDeclaration{Project: in.Project, Repository: in.Repository, Environment: in.Environment, Title: in.Title, Detail: in.Detail,
		Severity: in.Severity, ComponentID: in.ComponentID, Actor: actor}
}
