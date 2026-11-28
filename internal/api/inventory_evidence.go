package api

// The evidence pack of a Project: what an auditor asks for over a period, in one file (docs/guide/projects.md). It is
// written as it is read: every source is read a page at a time to its end, so no row is left out because a list had a
// limit, and a source that cannot be read to the end says so in the manifest instead of looking whole.

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"path"
	"sort"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/inventory"
	"github.com/jk-magic-creations/launchway/internal/settings"
	"github.com/jk-magic-creations/launchway/internal/store"
)

const (
	evidenceMaxSpan = 400 * 24 * time.Hour
	evidencePage    = 500
)

// GET /api/v1/units/{name}/evidence?from=&to=&format=zip|ndjson: for an administrator or the Project's owner, and only
// of what they may read: a pack holds the repositories the caller reads and nothing of the others. The period is the last
// 90 days unless given.
func (s *Server) unitEvidence(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	setAudit(r, "unit/"+name, "evidence pack")
	if !s.unitExists(name) {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("There is no Project called %s.", name))
		return
	}
	if !s.mayEditProject(r, name) {
		writeErr(w, http.StatusForbidden, "An evidence pack is for an administrator or the Project's owner. Ask one of them.")
		return
	}
	q := r.URL.Query()
	to, from := s.Now().UnixMilli(), s.Now().AddDate(0, 0, -90).UnixMilli()
	var err error
	if v := q.Get("from"); v != "" {
		if from, err = parseHistoryTime("from", v); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
	}
	if v := q.Get("to"); v != "" {
		if to, err = parseHistoryTime("to", v); err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		if len(v) == 10 {
			to += 24 * 3600 * 1000 // a date as the end of the period names the whole day
		}
	}
	if to <= from || time.Duration(to-from)*time.Millisecond > evidenceMaxSpan {
		writeErr(w, http.StatusBadRequest, "The period must end after it starts and be at most 400 days. Export one audit period at a time.")
		return
	}
	format := q.Get("format")
	if format != "" && format != "zip" && format != "ndjson" {
		writeErr(w, http.StatusBadRequest, "The format is zip (the default) or ndjson.")
		return
	}
	pack, err := s.buildEvidence(r, name, from, to)
	if err != nil {
		s.fail(w, err)
		return
	}
	if format == "ndjson" {
		w.Header().Set("Content-Type", "application/x-ndjson")
		w.Header().Set("Content-Disposition", `attachment; filename="`+pack.Filename("ndjson")+`"`)
		_ = pack.WriteNDJSON(w)
		return
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Disposition", `attachment; filename="`+pack.Filename("zip")+`"`)
	_ = pack.WriteZip(w)
}

// changeRow is a change record as the pack states it: what the person recorded about its approval is a note by them.
type changeRow struct {
	store.ChangeLink
	ApprovalNote string `json:"approval_note,omitempty"`
}

func (s *Server) buildEvidence(r *http.Request, project string, from, to int64) (*inventory.Pack, error) {
	m := s.inventoryManager(r)
	ctx := r.Context()
	v, err := s.seenBy(r)
	if err != nil {
		return nil, err
	}
	view, err := m.View(project)
	if err != nil {
		return nil, err
	}
	comps := []store.Component{}
	flightSet := map[string]bool{}
	for _, c := range view.Components {
		if !v.mayRead(c) {
			continue
		}
		comps = append(comps, c)
		if c.Flight != "" {
			flightSet[c.Flight] = true
		}
	}
	flights := make([]string, 0, len(flightSet))
	for f := range flightSet {
		flights = append(flights, f)
	}
	sort.Strings(flights)
	who := identityFrom(r).User
	pack := &inventory.Pack{Project: project, From: from, To: to, GeneratedAt: s.Now().UnixMilli(), GeneratedBy: who,
		Visible: "the repositories the person who exported it may read"}
	rules, _ := m.Store.Rules(m.Scope)

	pack.Add("inventory", append([]any{map[string]any{"kind": "service", "service": view.Service}}, componentRows(comps, rules, project)...)...)
	runs := map[string]bool{}
	pack.Sections = append(pack.Sections,
		inventory.Section{Name: "launches", Rows: func(emit inventory.Emit) error {
			var at int64
			var id string
			for {
				page, err := m.Store.LaunchesPage(flights, from, to, at, id, evidencePage)
				if err != nil {
					return err
				}
				for _, l := range page {
					runs[l.RunID] = true
					if err := emit(l); err != nil {
						return err
					}
					at, id = l.OpenedAt, l.ID
				}
				if len(page) < evidencePage {
					return nil
				}
			}
		}},
		inventory.Section{Name: "approvals", Rows: func(emit inventory.Emit) error { return s.approvalRows(runs, emit) }},
		inventory.Section{Name: "changes", Rows: func(emit inventory.Emit) error {
			list, err := m.Store.Changes(m.Scope, project, from, to)
			for _, c := range list {
				row := changeRow{ChangeLink: c}
				if c.ApprovedBy != "" {
					row.ApprovalNote = "recorded by " + nzs(c.CreatedBy, "someone") + ": " + c.ApprovedBy
				}
				row.ApprovedBy = ""
				if e := emit(row); e != nil {
					return e
				}
			}
			return err
		}},
		inventory.Section{Name: "incidents", Rows: func(emit inventory.Emit) error {
			list, err := m.Store.Incidents(m.Scope, project, from, to)
			for _, n := range list {
				if e := emit(n); e != nil {
					return e
				}
			}
			return err
		}},
		inventory.Section{Name: "access", Rows: func(emit inventory.Emit) error {
			var at int64
			var id string
			for {
				page, err := m.Store.SessionsPage(flights, from, to, at, id, evidencePage)
				if err != nil {
					return err
				}
				for _, ss := range page {
					ss.Params = "" // what was typed or forwarded is not evidence of the grant
					if err := emit(ss); err != nil {
						return err
					}
					at, id = ss.CreatedAt, ss.ID
				}
				if len(page) < evidencePage {
					return nil
				}
			}
		}},
		inventory.Section{Name: "grants", Rows: func(emit inventory.Emit) error { return s.grantRows(ctx, project, flights, emit) }},
		inventory.Section{Name: "audit", Rows: func(emit inventory.Emit) error { return s.auditRows(ctx, project, flights, from, to, emit) }},
	)
	pack.AuditVerify = func() (json.RawMessage, error) {
		check, err := s.Engine.VerifyAudit(ctx)
		if err != nil {
			return nil, err
		}
		return json.Marshal(check)
	}
	return pack, nil
}

func componentRows(comps []store.Component, rules []store.Rule, project string) []any {
	out := []any{}
	for _, c := range comps {
		out = append(out, map[string]any{"kind": "component", "component": c})
	}
	for _, rule := range rules {
		if rule.Project == project {
			out = append(out, map[string]any{"kind": "rule", "rule": rule})
		}
	}
	return out
}

// approvalRows reads, for each Sortie a Launch came from, who decided and when. The runs are those the launches section
// found, so it runs after it.
func (s *Server) approvalRows(runs map[string]bool, emit inventory.Emit) error {
	ids := make([]string, 0, len(runs))
	for id := range runs {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		d, err := s.Engine.GetRun(id)
		if err != nil {
			continue // a Sortie pruned since is not an approval to show
		}
		for _, st := range d.StepList {
			if st.DecidedBy == "" && len(st.Approvals) == 0 {
				continue
			}
			if err := emit(map[string]any{"run_id": id, "project": d.Project, "run_number": d.Number, "step": st.ID, "status": st.Status,
				"message": st.Message, "decided_by": st.DecidedBy, "decided_at": st.DecidedAt, "approvals": st.Approvals, "needed": st.ApprovalsNeeded}); err != nil {
				return err
			}
		}
	}
	return nil
}

// grantRows lists the role bindings that cover the Project: its own, and those of the installation whose patterns match
// one of its repositories.
func (s *Server) grantRows(_ context.Context, project string, flights []string, emit inventory.Emit) error {
	if s.Settings == nil || !s.Settings.Available() {
		return nil
	}
	k := roleBindingKind()
	if k == nil {
		return nil
	}
	objs, err := s.Settings.List(s.Engine.LiveScope(), k, false)
	if err != nil {
		return err
	}
	for _, o := range objs {
		var b struct {
			User, Group, Role string
			Projects          []string
		}
		_ = json.Unmarshal(o.Spec, &b)
		covers := o.Unit == project
		if o.Unit == "" {
			covers = len(b.Projects) == 0
			for _, pat := range b.Projects {
				for _, f := range flights {
					if ok, _ := path.Match(pat, f); ok {
						covers = true
					}
				}
			}
		}
		if !covers {
			continue
		}
		if err := emit(map[string]any{"grant": "role", "name": o.Name, "unit": o.Unit, "user": b.User, "group": b.Group, "role": b.Role, "projects": b.Projects}); err != nil {
			return err
		}
	}
	return nil
}

// auditRows reads the Logbook entries about the Project's repositories, and about the Project itself, to the end.
func (s *Server) auditRows(ctx context.Context, project string, flights []string, from, to int64, emit inventory.Emit) error {
	seen := map[int64]bool{}
	for _, f := range flights {
		var before int64
		for {
			page, err := s.Engine.AuditLog(engine.AuditFilter{Project: f, From: from, To: to, Before: before, Limit: 500})
			if err != nil {
				return err
			}
			for _, e := range page {
				if !seen[e.ID] {
					seen[e.ID] = true
					if err := emit(e); err != nil {
						return err
					}
				}
			}
			if len(page) < 500 {
				break
			}
			before = page[len(page)-1].ID
		}
	}
	until := to
	for {
		rows, err := s.Engine.AuditActivity(ctx, []string{"unit/" + project}, nil, "", until, 500)
		if err != nil {
			return err
		}
		for _, a := range rows {
			if a.At >= from && a.At < to {
				if err := emit(a); err != nil {
					return err
				}
			}
		}
		if len(rows) == 0 {
			return nil
		}
		last := rows[len(rows)-1].At
		if len(rows) < 500 || last < from || last >= until {
			return nil
		}
		until = last
	}
}

func roleBindingKind() *settings.Kind { return settings.KindByPath("role-bindings") }
