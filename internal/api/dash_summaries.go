package api

import (
	"net/http"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/store"
)

// The two small summaries the Security findings and Queue and Runners widgets read, each narrowed by the same viewing
// and entity parameters as every other list (see view.go).

func (s *Server) summaryRoutes() []route {
	return []route{
		{"GET /api/v1/findings/summary", signedIn, "", s.findingsSummary},
		{"GET /api/v1/runners/summary", signedIn, "", s.runnersSummary},
	}
}

// findingsAnswer counts the findings of the newest Flight of each pipeline the filter lets through.
// findingsCap is the most pipelines one summary counts (the newest ones, by when their latest Flight began).
const findingsCap = 500

type findingsAnswer struct {
	Critical int `json:"critical"`
	High     int `json:"high"`
	Medium   int `json:"medium"`
	Low      int `json:"low"`
	Total    int `json:"total"`
	Flights  int `json:"flights"` // how many Flights were counted
	// Truncated says the list of pipelines was cut at findingsCap: the counts are of the newest ones only.
	Truncated bool `json:"truncated"`
}

func (s *Server) findingsSummary(w http.ResponseWriter, r *http.Request) {
	f, ok := s.viewFilterPipeline(w, r, false)
	if !ok {
		return
	}
	out := findingsAnswer{}
	if !f.None() {
		cond, args := f.RunCond("project", "actor", "author")
		rf := engine.RunFilter{Cond: store.WhereLatestPerPipeline(), Limit: findingsCap}
		if cond != "" {
			rf.Cond, rf.CondArgs = rf.Cond+" AND "+cond, args
		}
		if f.Context.Pipeline != "" {
			rf.PipelineFile = f.Context.Pipeline
		}
		runs, err := s.Engine.ListRuns(rf)
		if err != nil {
			s.fail(w, err)
			return
		}
		out.Truncated = len(runs) >= findingsCap
		for _, r := range runs {
			if r.Findings == nil {
				continue
			}
			out.Flights++
			out.Critical, out.High, out.Medium = out.Critical+r.Findings.Critical, out.High+r.Findings.High, out.Medium+r.Findings.Medium
			out.Low, out.Total = out.Low+r.Findings.Low, out.Total+r.Findings.Total
		}
	}
	writeJSON(w, http.StatusOK, out)
}

// runnersAnswer is the waiting Flights (narrowed by the viewing) and the Runners answering of all (the installation's).
type runnersAnswer struct {
	Waiting int  `json:"waiting"`
	Online  int  `json:"online"`
	Total   int  `json:"total"`
	May     bool `json:"may_see_runners"`
}

func (s *Server) runnersSummary(w http.ResponseWriter, r *http.Request) {
	f, ok := s.viewFilterOf(w, r)
	if !ok {
		return
	}
	id := identityFrom(r)
	out := runnersAnswer{}
	if !f.None() {
		wait, wargs := store.WhereIn("status", []string{string(engine.RunQueued)})
		conds, args := []string{wait}, wargs
		if c, a := f.RunCond("project", "actor", "author"); c != "" {
			conds, args = append(conds, c), append(args, a...)
		}
		n, err := s.Engine.CountRuns(strings.Join(conds, " AND "), args)
		if err != nil {
			s.fail(w, err)
			return
		}
		out.Waiting = n
	}
	// The Runners are shared: whoever may list them is told how many answer; the count does not follow the viewing.
	if out.May = s.authorize(id, auth.ReadAny, ""); out.May {
		rs, err := s.Engine.Runners()
		if err != nil {
			s.fail(w, err)
			return
		}
		out.Total = len(rs)
		for _, x := range rs {
			if x.Online {
				out.Online++
			}
		}
	}
	writeJSON(w, http.StatusOK, out)
}
