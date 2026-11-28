package api

// The evidence pack of a Project: what an auditor asks for over a period, in one file (docs/guide/projects.md).

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/inventory"
)

const (
	evidenceMaxSpan  = 400 * 24 * time.Hour
	evidenceAuditCap = 20000
)

// GET /api/v1/units/{name}/evidence?from=&to=&format=zip|ndjson: for an administrator or the Project's owner. The
// period is the last 90 days unless given. The pack holds the inventory, the Launches with their Clearances, the
// change records, the incidents, the dev access given on its Repositories, its audit entries and the result of checking
// the audit hash chain.
func (s *Server) unitEvidence(w http.ResponseWriter, r *http.Request) {
	name := r.PathValue("name")
	setAudit(r, "unit/"+name, "evidence pack")
	if !s.unitExists(name) {
		writeErr(w, http.StatusNotFound, fmt.Sprintf("There is no Project called %s.", name))
		return
	}
	if !s.mayEditProject(r, name) {
		writeErr(w, http.StatusForbidden, "An evidence pack is for an administrator or the Project's owner (its ATC). Ask one of them.")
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

func (s *Server) buildEvidence(r *http.Request, project string, from, to int64) (*inventory.Pack, error) {
	m := s.inventoryManager()
	pack := &inventory.Pack{Project: project, From: from, To: to, GeneratedAt: s.Now().UnixMilli(), GeneratedBy: identityFrom(r).User}
	view, err := m.View(project)
	if err != nil {
		return nil, err
	}
	rules, _ := m.Store.Rules(m.Scope)
	_ = pack.Add("inventory", map[string]any{"kind": "service", "service": view.Service})
	for _, c := range view.Components {
		_ = pack.Add("inventory", map[string]any{"kind": "component", "component": c})
	}
	for _, rule := range rules {
		if rule.Project == project {
			_ = pack.Add("inventory", map[string]any{"kind": "rule", "rule": rule})
		}
	}
	flights := map[string]bool{}
	for _, c := range view.Components {
		if c.Flight != "" {
			flights[c.Flight] = true
		}
	}
	runs := map[string]bool{}
	for f := range flights {
		deps, err := s.Engine.Deployments(engine.DeploymentFilter{Project: f, Limit: 200})
		if err != nil {
			return nil, err
		}
		for _, d := range deps {
			if t := nz64(d.OpenedAt, d.DeployedAt); t >= from && t < to {
				d.Snapshot = nil // a snapshot of the live object is large and is not evidence of the change
				_ = pack.Add("launches", d)
				runs[d.RunID] = true
			}
		}
	}
	for id := range runs {
		s.addApprovals(pack, id)
	}
	changes, _ := m.Store.Changes(m.Scope, project, from, to)
	for _, c := range changes {
		_ = pack.Add("changes", c)
	}
	incidents, _ := m.Store.Incidents(m.Scope, project, from, to)
	for _, n := range incidents {
		_ = pack.Add("incidents", n)
	}
	sessions, err := s.Engine.Sessions("", 200)
	if err == nil {
		for _, ss := range sessions {
			if flights[ss.Project] && ss.StartedAt >= from && ss.StartedAt < to {
				ss.Params = nil
				_ = pack.Add("access", ss)
			}
		}
	}
	if err := s.addAudit(pack, project, flights, from, to); err != nil {
		return nil, err
	}
	if rows, err := s.Engine.AuditActivity(r.Context(), []string{"unit/" + project}, nil, "", to, 500); err == nil {
		for _, a := range rows {
			if a.At >= from && a.At < to {
				_ = pack.Add("audit", a)
			}
		}
	}
	check, err := s.Engine.VerifyAudit(r.Context())
	if err != nil {
		return nil, err
	}
	pack.AuditVerify, _ = json.Marshal(check)
	return pack, nil
}

// addApprovals adds, for each approval step of a Flight that a Launch came from, who decided and when.
func (s *Server) addApprovals(pack *inventory.Pack, runID string) {
	d, err := s.Engine.GetRun(runID)
	if err != nil {
		return
	}
	for _, st := range d.StepList {
		if st.DecidedBy == "" && len(st.Approvals) == 0 {
			continue
		}
		_ = pack.Add("approvals", map[string]any{"run_id": runID, "project": d.Project, "run_number": d.Number, "step": st.ID, "status": st.Status,
			"message": st.Message, "decided_by": st.DecidedBy, "decided_at": st.DecidedAt, "approvals": st.Approvals, "needed": st.ApprovalsNeeded})
	}
}

// addAudit adds the audit entries about the Project and its Repositories in the period, newest first, up to a bound.
func (s *Server) addAudit(pack *inventory.Pack, project string, flights map[string]bool, from, to int64) error {
	seen := map[int64]bool{}
	scopes := []string{}
	for f := range flights {
		scopes = append(scopes, f)
	}
	for _, p := range scopes {
		var before int64
		for n := 0; n < evidenceAuditCap/500; n++ {
			page, err := s.Engine.AuditLog(engine.AuditFilter{Project: p, From: from, To: to, Before: before, Limit: 500})
			if err != nil {
				return err
			}
			for _, e := range page {
				if !seen[e.ID] {
					seen[e.ID] = true
					_ = pack.Add("audit", e)
				}
			}
			if len(page) < 500 {
				break
			}
			before = page[len(page)-1].ID
		}
	}
	return nil
}
