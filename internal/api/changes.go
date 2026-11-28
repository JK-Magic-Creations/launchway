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
	"github.com/jk-magic-creations/launchway/internal/change"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
)

func (s *Server) changeRoutes() []route {
	return []route{
		{"GET /api/v1/changes", signedIn, "", s.changesList},
		{"GET /api/v1/changes/{id}", signedIn, "", s.changeGet},
		{"POST /api/v1/changes/{id}/approve", signedIn, "change.approve", s.changeDecide(true)},
		{"POST /api/v1/changes/{id}/reject", signedIn, "change.reject", s.changeDecide(false)},
		{"POST /api/v1/changes/{id}/cancel", signedIn, "change.cancel", s.changeCancel},
		{"POST /api/v1/changes/{id}/emergency", signedIn, "change.emergency", s.changeEmergency},
		{"POST /api/v1/changes/{id}/review", signedIn, "change.review", s.changeReview},
		{"GET /api/v1/change-policy", signedIn, "", s.changePolicyGet},
		{"PUT /api/v1/change-policy", administer, "change.policy.set", s.changePolicySet},
		{"GET /api/v1/change-templates", signedIn, "", s.changeTemplatesList},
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
	if q.Get("overdue_review") == "1" {
		s.overdueReviews(w, r, only)
		return
	}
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
	approvals, err := s.Engine.Changes().Approvals(sc, id)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"change": c, "events": events, "approvals": approvals, "open": store.ChangeOpen(c.State),
		"state_text": strings.ReplaceAll(c.State, "_", " "), "needs_review": c.Type == store.ChangeTypeEmergency && c.ReviewedAt == 0})
}

// overdueReviews answers the list with the emergency changes nobody has reviewed in time.
func (s *Server) overdueReviews(w http.ResponseWriter, r *http.Request, only []string) {
	list, err := s.Engine.OverdueReviews()
	if err != nil {
		s.fail(w, err)
		return
	}
	out := []store.Change{}
	for _, c := range list {
		if only == nil || slices.Contains(only, c.Repository) {
			out = append(out, c)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// changeFor loads a change for an action on it: not found if it is not there or the caller may not read it; forbidden
// unless they may operate its Repository in its Environment. It writes the refusal and reports false.
func (s *Server) changeFor(w http.ResponseWriter, r *http.Request) (store.Change, bool) {
	id := r.PathValue("id")
	setAudit(r, "change/"+id, "")
	c, err := s.Engine.Changes().Get(s.requestScope(r), id)
	if err != nil || !s.mayReadChange(r, c) {
		if err == nil || errors.Is(err, store.ErrNotFound) {
			writeErr(w, http.StatusNotFound, "There is no change "+id+".")
		} else {
			s.fail(w, err)
		}
		return c, false
	}
	if c.Repository == "" {
		writeErr(w, http.StatusConflict, "This change is a link to a record kept elsewhere; it has no Launch to clear.")
		return c, false
	}
	if msg := s.envRefusal(identityFrom(r), c.Repository, c.Environment); msg != "" {
		writeErr(w, http.StatusForbidden, msg)
		return c, false
	}
	if !s.authorize(identityFrom(r), auth.Operate, c.Repository) {
		writeErr(w, http.StatusForbidden, "you need the operator role on "+c.Repository+" to do this")
		return c, false
	}
	return c, true
}

func deciderOf(r *http.Request) engine.ChangeDecider {
	id := identityFrom(r)
	d := engine.ChangeDecider{Actor: id.User, Groups: id.Groups}
	if id.Profile.Email != "" {
		d.Emails = []string{id.Profile.Email}
	}
	return d
}

type changeActionIn struct {
	Comment string `json:"comment"`
	Reason  string `json:"reason"`
	Note    string `json:"note"`
}

// POST /api/v1/changes/{id}/approve and /reject: a Clearance given or refused. The body is optional: {"comment"}.
func (s *Server) changeDecide(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in changeActionIn
		if !decode(w, r, &in) {
			return
		}
		c, ok := s.changeFor(w, r)
		if !ok {
			return
		}
		d, err := s.Engine.DecideChange(c.ID, approve, deciderOf(r), in.Comment)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, d)
	}
}

// POST /api/v1/changes/{id}/cancel: withdraw a change that waits for a Clearance; the Launch ends. {"reason"}.
func (s *Server) changeCancel(w http.ResponseWriter, r *http.Request) {
	var in changeActionIn
	if !decode(w, r, &in) {
		return
	}
	c, ok := s.changeFor(w, r)
	if !ok {
		return
	}
	out, err := s.Engine.CancelChange(c.ID, identityFrom(r).User, in.Reason)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// POST /api/v1/changes/{id}/emergency: make a change that waits an emergency: it goes on at once and must be reviewed
// afterwards. {"reason"} is required.
func (s *Server) changeEmergency(w http.ResponseWriter, r *http.Request) {
	var in changeActionIn
	if !decode(w, r, &in) {
		return
	}
	c, ok := s.changeFor(w, r)
	if !ok {
		return
	}
	if c.State == store.ChangeScheduled {
		if hold, err := s.Engine.ChangeHold(c); err == nil && hold != nil && hold.Kind == engine.HoldFreeze && !s.mayManage(r) {
			writeErr(w, http.StatusForbidden, "A freeze is lifted for one change only by an administrator, with a reason: "+hold.Why+".")
			return
		}
	}
	out, err := s.Engine.DeclareEmergency(c.ID, identityFrom(r).User, in.Reason)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// POST /api/v1/changes/{id}/review: the review an emergency change needs afterwards, by someone who did not make it.
// {"note"}.
func (s *Server) changeReview(w http.ResponseWriter, r *http.Request) {
	var in changeActionIn
	if !decode(w, r, &in) {
		return
	}
	c, ok := s.changeFor(w, r)
	if !ok {
		return
	}
	out, err := s.Engine.ReviewChange(c.ID, deciderOf(r), in.Note)
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, out)
}

// GET /api/v1/change-policy: the Organization's risk rules, thresholds and who clears, with the defaults filled in.
func (s *Server) changePolicyGet(w http.ResponseWriter, r *http.Request) {
	p, at, by, err := s.Engine.ChangePolicy()
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"policy": p, "updated_at": at, "updated_by": by, "default": at == 0,
		"context": change.Env.Names()})
}

// PUT /api/v1/change-policy: replace the policy. Every rule's condition is CEL and is checked before it is saved.
func (s *Server) changePolicySet(w http.ResponseWriter, r *http.Request) {
	setAudit(r, "change-policy", "")
	var p change.Policy
	if !decode(w, r, &p) {
		return
	}
	if err := s.Engine.SetChangePolicy(p, identityFrom(r).User); err != nil {
		s.fail(w, err)
		return
	}
	s.changePolicyGet(w, r)
}

// GET /api/v1/change-templates: the standard changes, as last read from Git. They are read-only here: they are changed
// by a reviewed commit.
func (s *Server) changeTemplatesList(w http.ResponseWriter, r *http.Request) {
	list, err := s.Engine.Changes().Templates(s.requestScope(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}
