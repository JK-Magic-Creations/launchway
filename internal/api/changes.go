package api

// Change records over HTTP (docs/guide/changes.md): the record every Launch to a protected Environment makes, with its
// timeline. The records are made by the engine at a Launch; people read them here and, from the next slice, clear them.

import (
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/store"
)

func (s *Server) changeRoutes() []route {
	return []route{
		{"GET /api/v1/changes", signedIn, "", s.changesList},
		{"GET /api/v1/changes/{id}", signedIn, "", s.changeGet},
	}
}

// mayReadChange says whether the caller may see a change: of a Launch, if they may read its Repository; of a link
// somebody recorded, only if they manage the installation or own the Project.
func (s *Server) mayReadChange(r *http.Request, c store.Change) bool {
	id := identityFrom(r)
	if c.Repository != "" {
		return s.authorize(id, auth.Read, c.Repository)
	}
	return s.mayManage(r) || (c.Project != "" && s.projectOwner(r, c.Project))
}

// GET /api/v1/changes: change records, newest first. project, repository, environment, state, open=1 and limit narrow
// the list; from and to (milliseconds) bound when they were made.
func (s *Server) changesList(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	f := store.ChangeFilter{Project: q.Get("project"), Environment: q.Get("environment"), State: q.Get("state"),
		Open: q.Get("open") == "1" || q.Get("open") == "true"}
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
			writeJSON(w, http.StatusOK, []store.Change{})
			return
		}
		f.Repositories = []string{repo}
	}
	list, err := s.Engine.Changes().List(s.requestScope(r), f)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

// GET /api/v1/changes/{id}: one change with its timeline. A change that is not there, or that the caller may not see,
// is not found.
func (s *Server) changeGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	setAudit(r, "change/"+id, "")
	sc := s.requestScope(r)
	c, err := s.Engine.Changes().Get(sc, id)
	if err != nil || !s.mayReadChange(r, c) {
		if err == nil || errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "There is no change "+id+".")
			return
		}
		s.fail(w, err)
		return
	}
	events, err := s.Engine.Changes().Events(sc, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"change": c, "events": events, "open": store.ChangeOpen(c.State), "state_text": strings.ReplaceAll(c.State, "_", " ")})
}
