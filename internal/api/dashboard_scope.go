package api

// One widget system at every level. Home is the first level (everything the person can see); a Project, an Application,
// one environment of an Application, a Repository and a Pipeline are the others. A widget lists the levels it supports
// and, at a narrower level, shows more detail; a layout is kept for a person at each level (and a default for each role
// at each level) under a level, kind and id: GET/PUT/DELETE /api/v1/me/dashboard?level=project&id=web, and
// GET /api/v1/dashboard/widgets?level=project lists what that level can hold. Home is level=home (or none).

import (
	"encoding/json"
	"net/http"
	"regexp"
	"slices"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/auth"
)

// The levels, widest first.
var dashLevels = []string{"home", "project", "application", "environment", "repository", "pipeline"}

const (
	scopedUserKind = "scoped"      // owner: user|level|id
	scopedRoleKind = "scoped-role" // owner: role|level
)

var scopeIDRe = regexp.MustCompile(`^[A-Za-z0-9._/@:+ -]{1,200}$`)

// scopeRef is where a layout lives: a level and, below Home, the thing it is about.
type scopeRef struct{ Level, ID string }

func (c scopeRef) home() bool { return c.Level == "" || c.Level == "home" }

// readScope reads and checks ?level= and ?id=; it answers false (after writing the error) when they are not fit.
func (s *Server) readScope(w http.ResponseWriter, r *http.Request, id *identity, withID bool) (scopeRef, bool) {
	q := r.URL.Query()
	if q.Has("scope") {
		writeErr(w, http.StatusBadRequest, "scope is not a parameter any more: use level")
		return scopeRef{}, false
	}
	c := scopeRef{Level: q.Get("level"), ID: q.Get("id")}
	if c.home() {
		return scopeRef{Level: "home"}, true
	}
	if !slices.Contains(dashLevels, c.Level) {
		writeErr(w, http.StatusBadRequest, "the level is one of "+strings.Join(dashLevels, ", "))
		return c, false
	}
	if !withID {
		return scopeRef{Level: c.Level}, true // a role's default is for the level, not for one thing in it
	}
	if !scopeIDRe.MatchString(c.ID) {
		writeErr(w, http.StatusBadRequest, "name what the layout is for with id, such as ?level=project&id=web")
		return c, false
	}
	first, _, _ := strings.Cut(c.ID, "/")
	if !s.authorize(id, auth.Read, c.ID) && !s.authorize(id, auth.Read, first) {
		writeErr(w, http.StatusNotFound, "there is nothing called "+quote(c.ID)+" that you can see")
		return c, false
	}
	return c, true
}

func supportsLevel(d *WidgetDef, level string) bool {
	return level == "home" && len(d.Levels) == 0 || slices.Contains(d.Levels, level)
}

// defaultAtLevel is the built-in layout of a level: the widgets that say most about one thing.
func defaultAtLevel(level string) DashboardLayout {
	ids := map[string][]string{
		"project":     {"metrics", "needs", "running", "launches"},
		"application": {"metrics", "launches"},
		"environment": {"metrics", "launches"},
		"repository":  {"running", "finished"},
		"pipeline":    {"running", "finished"},
	}[level]
	l := DashboardLayout{Widgets: []DashboardItem{}}
	for _, id := range ids {
		d := widgetDef(id)
		if d == nil || !supportsLevel(d, level) {
			continue
		}
		it := DashboardItem{ID: id, Size: "m"}
		if id == "metrics" {
			it.Size = "l"
		}
		l.Widgets = append(l.Widgets, it)
	}
	return l
}

// checkAtLevel checks a layout for a level: the usual rules, and only widgets that level supports.
func (s *Server) checkAtLevel(id *identity, level string, l DashboardLayout) (DashboardLayout, string) {
	out, bad := s.checkDashboardFor(id, l)
	if bad != "" {
		return out, bad
	}
	res := s.resolverFor(id)
	for _, it := range out.Widgets {
		if d := defFor(it.ID, res); d != nil && d.Custom == nil && !supportsLevel(d, level) {
			return out, "the widget " + quote(it.ID) + " is not for the level " + level + "; GET /api/v1/dashboard/widgets?level=" + level + " lists what is"
		}
	}
	return out, ""
}

func scopedOwner(user string, c scopeRef) string { return user + "|" + c.Level + "|" + c.ID }

// scopedRoleDefault is the default of a role at a level: an administrator's, else the built-in one.
func (s *Server) scopedRoleDefault(role string, c scopeRef) (DashboardLayout, bool) {
	if doc, ok, err := s.Engine.DashboardGet(scopedRoleKind, role+"|"+c.Level); err == nil && ok {
		var l DashboardLayout
		if json.Unmarshal([]byte(doc), &l) == nil {
			if v, bad := checkLayout(dropUnknownWith(l, s.orgResolver()), s.orgResolver()); bad == "" {
				return v, true
			}
		}
	}
	return defaultAtLevel(c.Level), false
}

func (s *Server) scopedAnswer(w http.ResponseWriter, id *identity, c scopeRef, role string) {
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
	def, _ := s.scopedRoleDefault(role, c)
	out := map[string]any{"role": role, "level": c.Level, "id": c.ID, "default": def, "layout": def, "customized": false}
	if doc, ok, err := s.Engine.DashboardGet(scopedUserKind, scopedOwner(id.User, c)); err != nil {
		s.fail(w, err)
		return
	} else if ok {
		var l DashboardLayout
		res := s.resolverFor(id)
		if json.Unmarshal([]byte(doc), &l) == nil {
			if l.Widgets == nil { // only a viewing or a period was chosen: the default arrangement, with these
				d := def
				d.Viewing, d.Period = nzs(l.Viewing, d.Viewing), nz(l.Period, d.Period)
				out["layout"] = d
			} else if v, bad := checkLayout(dropUnknownWith(l, res), res); bad == "" {
				out["layout"], out["customized"] = v, true
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// scopedMine serves the layouts of a person below Home.
func (s *Server) scopedMine(w http.ResponseWriter, r *http.Request, id *identity, c scopeRef) {
	role := r.URL.Query().Get("role")
	switch r.Method {
	case http.MethodPut:
		var in DashboardLayout
		if !decodeSmall(w, r, &in) {
			return
		}
		var prev DashboardLayout
		if doc, ok, err := s.Engine.DashboardGet(scopedUserKind, scopedOwner(id.User, c)); err == nil && ok {
			_ = json.Unmarshal([]byte(doc), &prev)
		}
		var l DashboardLayout
		if in.Widgets == nil { // only a viewing or a period: the arrangement stays as it was, like Home's
			if bad := checkPrefs(in); bad != "" {
				writeErr(w, http.StatusBadRequest, bad)
				return
			}
			l = DashboardLayout{Widgets: prev.Widgets}
		} else {
			var bad string
			if l, bad = s.checkAtLevel(id, c.Level, in); bad != "" {
				writeErr(w, http.StatusBadRequest, bad)
				return
			}
		}
		l.Viewing, l.Period = nzs(in.Viewing, prev.Viewing), nz(in.Period, prev.Period)
		b, _ := json.Marshal(l)
		if err := s.Engine.DashboardPut(scopedUserKind, scopedOwner(id.User, c), string(b), id.User); err != nil {
			s.fail(w, err)
			return
		}
	case http.MethodDelete:
		if err := s.Engine.DashboardDelete(scopedUserKind, scopedOwner(id.User, c)); err != nil {
			s.fail(w, err)
			return
		}
	}
	s.scopedAnswer(w, id, c, role)
}

// scopedRole serves the default of a role at a level (administrators).
func (s *Server) scopedRole(w http.ResponseWriter, r *http.Request, role string, c scopeRef) {
	switch r.Method {
	case http.MethodPut:
		var in DashboardLayout
		if !decodeSmall(w, r, &in) {
			return
		}
		if in.Widgets == nil {
			writeErr(w, http.StatusBadRequest, "the default of a role at a level needs widgets")
			return
		}
		l, bad := checkLayout(in, s.orgResolver())
		if bad == "" {
			for _, it := range l.Widgets {
				if d := defFor(it.ID, s.orgResolver()); d != nil && d.Custom == nil && !supportsLevel(d, c.Level) {
					bad = "the widget " + quote(it.ID) + " is not for the level " + c.Level
				}
			}
		}
		if bad != "" {
			writeErr(w, http.StatusBadRequest, bad)
			return
		}
		setAudit(r, role, c.Level)
		b, _ := json.Marshal(l)
		if err := s.Engine.DashboardPut(scopedRoleKind, role+"|"+c.Level, string(b), identityFrom(r).User); err != nil {
			s.fail(w, err)
			return
		}
	case http.MethodDelete:
		setAudit(r, role, c.Level)
		if err := s.Engine.DashboardDelete(scopedRoleKind, role+"|"+c.Level); err != nil {
			s.fail(w, err)
			return
		}
	}
	l, custom := s.scopedRoleDefault(role, c)
	writeJSON(w, http.StatusOK, map[string]any{"role": role, "level": c.Level, "layout": l, "customized": custom, "built_in": defaultAtLevel(c.Level)})
}
