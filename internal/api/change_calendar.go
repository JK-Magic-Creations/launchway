package api

// The change calendar, and the freezes on it (docs/guide/changes.md): changes by Environment and day, scheduled and past,
// with the windows and the freezes that hold Launches.

import (
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
)

func (s *Server) calendarRoutes() []route {
	return []route{
		{"GET /api/v1/change-calendar", signedIn, "", s.changeCalendar},
		{"GET /api/v1/change-freezes", signedIn, "", s.freezesList},
		{"POST /api/v1/change-freezes", administer, "change.freeze.add", s.freezeAdd},
		{"DELETE /api/v1/change-freezes/{id}", administer, "change.freeze.delete", s.freezeDelete},
	}
}

// parseChangeTime reads a time as milliseconds, an RFC 3339 time or a date (taken as midnight UTC).
func parseChangeTime(v string) (int64, bool) {
	v = strings.TrimSpace(v)
	if n, err := strconv.ParseInt(v, 10, 64); err == nil && n > 1e11 {
		return n, true
	}
	for _, layout := range []string{time.RFC3339, "2006-01-02"} {
		if t, err := time.Parse(layout, v); err == nil {
			return t.UnixMilli(), true
		}
	}
	return 0, false
}

// GET /api/v1/change-calendar: from and to (default the next 30 days and the last 7), environment and project narrow it. It
// holds the Environments with their windows and whether a Launch could go now, the freezes that overlap, and the changes made
// in the span or still going on, of Repositories the caller may read.
func (s *Server) changeCalendar(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	now := s.Now()
	from, to := now.AddDate(0, 0, -7).UnixMilli(), now.AddDate(0, 0, 30).UnixMilli()
	if v := q.Get("from"); v != "" {
		t, ok := parseChangeTime(v)
		if !ok {
			writeErr(w, http.StatusBadRequest, "from is a date such as 2026-12-01 or a time such as 2026-12-01T09:00:00Z")
			return
		}
		from = t
	}
	if v := q.Get("to"); v != "" {
		t, ok := parseChangeTime(v)
		if !ok {
			writeErr(w, http.StatusBadRequest, "to is a date such as 2026-12-31 or a time such as 2026-12-31T09:00:00Z")
			return
		}
		to = t
	}
	if to <= from || to-from > 400*24*60*60*1000 {
		writeErr(w, http.StatusBadRequest, "to must be after from, within 400 days")
		return
	}
	only, err := s.visibleProjects(identityFrom(r))
	if err != nil {
		s.fail(w, err)
		return
	}
	sc, cs := s.requestScope(r), s.Engine.Changes()
	f := store.ChangeListFilter{Project: q.Get("project"), Environment: q.Get("environment"), Repositories: only, Since: from, Until: to, Limit: 500}
	inSpan, err := cs.List(sc, f)
	if err != nil {
		s.fail(w, err)
		return
	}
	f.Since, f.Until, f.Open = 0, 0, true
	open, err := cs.List(sc, f)
	if err != nil {
		s.fail(w, err)
		return
	}
	seen := map[string]bool{}
	changes := []store.Change{}
	for _, c := range append(inSpan, open...) {
		if !seen[c.ID] && c.Source == store.ChangeSourceLaunch {
			seen[c.ID] = true
			changes = append(changes, c)
		}
	}
	slices.SortFunc(changes, func(a, b store.Change) int { return int(a.CreatedAt - b.CreatedAt) })
	freezes, err := cs.Freezes(sc, from)
	if err != nil {
		s.fail(w, err)
		return
	}
	inRange := freezes[:0]
	for _, fz := range freezes {
		if fz.StartsAt < to && (q.Get("environment") == "" || fz.Environment == "" || fz.Environment == q.Get("environment")) {
			inRange = append(inRange, fz)
		}
	}
	envs := s.Engine.EnvironmentChanges()
	if e := q.Get("environment"); e != "" {
		envs = slices.DeleteFunc(envs, func(v engine.EnvironmentChangeView) bool { return v.Name != e })
	}
	writeJSON(w, http.StatusOK, map[string]any{"from": from, "to": to, "environments": envs, "freezes": inRange, "changes": changes})
}

// GET /api/v1/change-freezes: the freezes that have not ended.
func (s *Server) freezesList(w http.ResponseWriter, r *http.Request) {
	list, err := s.Engine.Changes().Freezes(s.requestScope(r), s.Now().UnixMilli())
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

type freezeIn struct {
	Environment string `json:"environment"`
	StartsAt    string `json:"starts_at"`
	EndsAt      string `json:"ends_at"`
	Reason      string `json:"reason"`
}

// POST /api/v1/change-freezes: {"environment" (empty: every one), "starts_at", "ends_at", "reason"}. Launches to the
// Environment wait while it lasts; only an emergency declared by an administrator goes through.
func (s *Server) freezeAdd(w http.ResponseWriter, r *http.Request) {
	var in freezeIn
	if !decode(w, r, &in) {
		return
	}
	setAudit(r, "freeze", in.Reason)
	from, ok1 := parseChangeTime(in.StartsAt)
	to, ok2 := parseChangeTime(in.EndsAt)
	if !ok1 || !ok2 {
		writeErr(w, http.StatusBadRequest, "starts_at and ends_at are dates such as 2026-12-20 or times such as 2026-12-20T00:00:00Z")
		return
	}
	f, err := s.Engine.AddFreeze(engine.FreezeRequest{Environment: in.Environment, StartsAt: from, EndsAt: to, Reason: in.Reason, Actor: identityFrom(r).User})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, f)
}

// DELETE /api/v1/change-freezes/{id}: lift a freeze; the Launches it held go on at once.
func (s *Server) freezeDelete(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	setAudit(r, "freeze/"+id, "")
	if err := s.Engine.DeleteFreeze(id); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}
