package api

import (
	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"net/http"
	"strconv"
	"strings"
)

func (s *Server) stepLogs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	attempt, _ := strconv.Atoi(q.Get("attempt"))
	after, _ := strconv.Atoi(q.Get("after"))
	limit, _ := strconv.Atoi(q.Get("limit"))
	// ?tail=1 reads the last lines rather than the first; ?q= only lines
	// that contain it, ignoring case.
	search := q.Get("q")
	if len(search) > 200 {
		writeErr(w, http.StatusBadRequest, "the search text is longer than 200 bytes")
		return
	}
	if msg := engine.CheckLogStream(q.Get("stream"), q.Get("service")); msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	lines, att, err := s.Engine.QueryLogs(r.PathValue("id"), r.PathValue("step"),
		engine.LogQuery{Attempt: attempt, After: after, Limit: limit, Tail: q.Get("tail") == "1", Search: search, Stream: q.Get("stream"), Service: q.Get("service")})
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"attempt": att, "lines": lines})
}

func (s *Server) cancelRun(w http.ResponseWriter, r *http.Request) {
	if err := s.Engine.Cancel(r.PathValue("id"), identityFrom(r).User); err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// resumeRun resumes a failed or canceled run. Resuming a draft run runs its
// unsaved text again, so it needs the right to start draft runs, and
// whether its steps may read secrets is decided again by the current
// setting.
func (s *Server) resumeRun(w http.ResponseWriter, r *http.Request) {
	id := identityFrom(r)
	sum, err := s.Engine.Summary(r.PathValue("id"))
	if err != nil {
		s.fail(w, err)
		return
	}
	if sum.Draft {
		if !s.authorize(id, auth.RunDraft, sum.Project) {
			writeErr(w, http.StatusForbidden, s.draftRefusal(sum.Project))
			return
		}
		setAudit(r, "", "draft run, pipeline "+sum.PipelineHash)
		err = s.Engine.ResumeDraft(sum.ID, id.User, s.cur().Drafts.For(sum.Project).Secrets)
	} else {
		err = s.Engine.Resume(sum.ID, id.User)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// decide approves or rejects an approval step. The body is optional:
// {"comment": "..."}.
func (s *Server) decide(approve bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Comment string `json:"comment"`
		}
		if !decode(w, r, &in) {
			return
		}
		setAudit(r, r.PathValue("id")+"/"+r.PathValue("step"), "")
		// An approval that names a deployment needs the role on its environment too.
		if msg, err := s.environmentRefusal(identityFrom(r), r.PathValue("id"), r.PathValue("step")); err != nil {
			s.fail(w, err)
			return
		} else if msg != "" {
			writeErr(w, http.StatusForbidden, msg)
			return
		}
		id := identityFrom(r)
		d, err := s.Engine.DecideAs(r.PathValue("id"), r.PathValue("step"), approve, engine.Decider{Actor: id.User, Groups: id.Groups, Emails: emailsOf(id)}, in.Comment)
		if err != nil {
			s.fail(w, err)
			return
		}
		writeJSON(w, http.StatusOK, decisionOut{OK: true, Decision: d})
	}
}

// environmentRefusal is why the person may not decide at this step because of the environment its Launch goes to, or "".
// decide and the list of Clearances both ask it, so the list never offers what the decision would refuse.
func (s *Server) environmentRefusal(id *identity, runID, stepID string) (string, error) {
	env, err := s.Engine.EnvironmentOf(runID, stepID, "")
	if err != nil || env == "" {
		return "", err
	}
	project, err := s.Engine.RunProject(runID)
	if err != nil {
		return "", err
	}
	return s.envRefusal(id, project, env), nil
}

// decisionRights says, for one Clearance, why the person may not approve it and why they may not reject it ("" is: they
// may). It makes the checks of the web layer (the operator role, the role on the environment) and then asks
// engine.MayDecide, which runs the checks of the decision itself, so this and the decision cannot disagree.
func (s *Server) decisionRights(id *identity, a engine.Approval) (approve, reject string) {
	if !s.authorize(id, auth.Operate, a.Project) {
		const m = "You need the operator role here."
		return m, m
	}
	if msg, err := s.environmentRefusal(id, a.RunID, a.StepID); err != nil {
		return reasonOf(err), reasonOf(err)
	} else if msg != "" {
		return capital(msg), capital(msg)
	}
	ap, rj := s.Engine.MayDecide(a.RunID, a.StepID, engine.Decider{Actor: id.User, Groups: id.Groups, Emails: emailsOf(id)})
	return reasonOf(ap), reasonOf(rj)
}

// reasonOf is an error of the engine as a sentence for a person: without the word of its kind.
func reasonOf(err error) string {
	if err == nil {
		return ""
	}
	m := err.Error()
	for _, p := range []string{"not allowed: ", "conflict: ", "invalid: ", "not found: "} {
		m = strings.TrimPrefix(m, p)
	}
	return capital(m)
}

func capital(m string) string {
	if m == "" {
		return m
	}
	return strings.ToUpper(m[:1]) + m[1:]
}

// approvalRow is a Clearance as the list gives it: with whether the caller may approve it and may reject it, and why not.
type approvalRow struct {
	engine.Approval
	MayApprove bool   `json:"may_approve"`
	MayReject  bool   `json:"may_reject"`
	ApproveWhy string `json:"approve_why,omitempty"`
	RejectWhy  string `json:"reject_why,omitempty"`
	WaitsOnMe  bool   `json:"waits_on_me"`
	// Checked says the rights above were worked out for this row. Past the cap they were not: the row is listed, never as
	// something the person may decide (may_approve and may_reject are false and approve_why says so); open it to decide.
	Checked bool `json:"checked"`
}

// decisionRowsCap is how many Clearances a list checks one by one (each reads its Flight): the first, newest first.
var decisionRowsCap = 200

// listApprovals is GET /api/v1/approvals: the Clearances waiting that the caller may read, narrowed by the viewing and
// the entity of the dashboard (view, unit, project, application, environment). Each says whether it waits on the caller.
// view=mine lists the ones that wait on them: the ones they may approve.
func (s *Server) listApprovals(w http.ResponseWriter, r *http.Request) {
	f, ok := s.viewFilterOf(w, r)
	if !ok {
		return
	}
	id := identityFrom(r)
	out := []approvalRow{}
	unchecked := 0
	if !f.None() || (f.Mine && f.User != "") {
		list, err := s.Engine.Approvals()
		if err != nil {
			s.fail(w, err)
			return
		}
		protected := map[string]bool{}
		for _, e := range s.Engine.Environments() {
			protected[e.Name] = e.Protected
		}
		for _, a := range list {
			if !s.authorize(id, auth.Read, a.Project) || !f.Keeps(a.Project) {
				continue
			}
			if len(out) < decisionRowsCap {
				if env, err := s.Engine.EnvironmentOf(a.RunID, a.StepID, ""); err == nil && env != "" {
					a.Environment, a.Protected = env, protected[env]
				}
				if f.Context.Environment != "" && a.Environment != f.Context.Environment {
					continue
				}
			}
			row := approvalRow{Approval: a}
			if len(out) < decisionRowsCap {
				row.Checked = true
				row.ApproveWhy, row.RejectWhy = s.decisionRights(id, a)
				row.MayApprove, row.MayReject = row.ApproveWhy == "", row.RejectWhy == ""
				row.WaitsOnMe = row.MayApprove
			} else {
				unchecked++
				row.ApproveWhy = "Not checked: more Clearances wait than a list checks one by one. Open it to decide."
				row.RejectWhy = row.ApproveWhy
			}
			if f.Mine && !row.WaitsOnMe {
				continue
			}
			out = append(out, row)
		}
	}
	if unchecked > 0 {
		w.Header().Set("X-Launchway-Unchecked", strconv.Itoa(unchecked)) // under Mine these are left out, as they cannot be said to wait on the person
	}
	writeJSON(w, http.StatusOK, out)
}

// emailsOf is the address a person is known by, for the checks that ask whether they wrote a change.
func emailsOf(id *identity) []string {
	if id == nil || id.Profile.Email == "" {
		return nil
	}
	return []string{id.Profile.Email}
}
