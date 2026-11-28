package api

// What a custom widget shows: the rows or the number its source gives, read with the caller's own rights.

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway/internal/auth"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
)

// WidgetRow is one row of a widget: only what is shown, never a record.
type WidgetRow struct {
	Label  string `json:"label"`
	Detail string `json:"detail,omitempty"`
	Href   string `json:"href,omitempty"`  // a path on this server
	State  string `json:"state,omitempty"` // ok, bad, run, wait or idle
	At     int64  `json:"at,omitempty"`    // Unix ms
	Value  string `json:"value,omitempty"`
}

// SeriesPoint is one point of a chart.
type SeriesPoint struct {
	At    int64   `json:"at"`
	Value float64 `json:"value"`
}

// WidgetData is the answer of a widget's data call.
type WidgetData struct {
	View      string        `json:"view"`
	Rows      []WidgetRow   `json:"rows"`
	Count     int           `json:"count"`           // how many matched, before the rows were cut
	Value     *float64      `json:"value,omitempty"` // for a number
	Unit      string        `json:"unit,omitempty"`
	Series    []SeriesPoint `json:"series,omitempty"`
	Preparing bool          `json:"preparing,omitempty"` // a step is running to make the rows
	Note      string        `json:"note,omitempty"`
	At        int64         `json:"at"`
}

func clipText(s string) string {
	r := []rune(s)
	if len(r) > maxWidgetText {
		return string(r[:maxWidgetText])
	}
	return s
}

func (s *Server) customData(w http.ResponseWriter, r *http.Request) {
	id := identityFrom(r)
	cur := s.customByID(id, r.PathValue("id"))
	if cur == nil {
		writeErr(w, http.StatusNotFound, "there is no custom widget "+quote(r.PathValue("id"))+" that you can see")
		return
	}
	d := &WidgetData{View: cur.View, Rows: []WidgetRow{}, At: s.Now().UnixMilli()}
	var err error
	switch cur.Source.Kind {
	case "query":
		err = s.queryData(id, cur.Source.Query, d)
	case "insights":
		err = s.insightsData(id, cur.Source.Insights, d)
	case "code":
		err = s.codeData(r.Context(), id, cur, d)
	}
	if err != nil {
		s.fail(w, err)
		return
	}
	d.Unit = firstNonEmpty(cur.Settings["unit"], d.Unit)
	if d.Note == "" && d.Count == 0 && len(d.Rows) == 0 && !d.Preparing && d.Value == nil && len(d.Series) == 0 {
		d.Note = cur.Settings["empty"]
	}
	writeJSON(w, http.StatusOK, d)
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func (s *Server) queryData(id *identity, q *WidgetQuery, d *WidgetData) error {
	if q == nil {
		return fmt.Errorf("%w: the widget has no query", engine.ErrInvalid)
	}
	only, err := s.visibleProjects(id)
	if err != nil {
		return err
	}
	project := q.Filters["project"]
	if project != "" && !s.authorize(id, auth.Read, project) {
		return nil // nothing the caller may see
	}
	limit := min(max(q.Limit, 1), maxWidgetRows)
	finish := func(rows []WidgetRow) {
		d.Count = len(rows)
		if q.Sort == "oldest" {
			sort.SliceStable(rows, func(i, j int) bool { return rows[i].At < rows[j].At })
		}
		if len(rows) > limit {
			rows = rows[:limit]
		}
		d.Rows = rows
	}
	switch q.Entity {
	case "runs", "findings", "tests":
		f := engine.RunFilter{Project: project, Branch: q.Filters["branch"], Status: q.Filters["status"], Limit: 200, OnlyProjects: only}
		if a := q.Filters["actor"]; a == "me" {
			f.Actor = id.User
		} else {
			f.Actor = a
		}
		if h, _ := strconv.Atoi(q.Filters["within_hours"]); h > 0 {
			f.From = s.Now().Add(-time.Duration(h) * time.Hour).UnixMilli()
		}
		runs, err := s.Engine.ListRuns(f)
		if err != nil {
			return err
		}
		var rows []WidgetRow
		for _, r := range runs {
			row := WidgetRow{Label: fmt.Sprintf("%s #%d", r.Project, r.Number), Href: "/runs/" + r.ID, At: r.CreatedAt, State: runState(r)}
			switch q.Entity {
			case "runs":
				row.Detail = strings.TrimSpace(string(r.Status) + " " + r.Branch)
			case "findings":
				if r.Findings == nil || r.Findings.Total == 0 || !atLeast(r.Findings, q.Filters["min_severity"]) {
					continue
				}
				row.Detail = fmt.Sprintf("%d critical, %d high, %d medium, %d low", r.Findings.Critical, r.Findings.High, r.Findings.Medium, r.Findings.Low)
				row.Value = strconv.Itoa(r.Findings.Total)
				row.State = "bad"
			case "tests":
				if r.Tests == nil || (q.Filters["failing"] == "true" && r.Tests.Failed+r.Tests.Errored == 0) {
					continue
				}
				row.Detail = fmt.Sprintf("%d passed, %d failed", r.Tests.Passed, r.Tests.Failed+r.Tests.Errored)
				row.Value = strconv.Itoa(r.Tests.Total)
			}
			row.Detail = clipText(row.Detail)
			rows = append(rows, row)
		}
		finish(rows)
	case "launches":
		list, err := s.Engine.Deployments(engine.DeploymentFilter{Project: project, Environment: q.Filters["environment"], Limit: 200, OnlyProjects: only})
		if err != nil {
			return err
		}
		var rows []WidgetRow
		for _, v := range list {
			if want := q.Filters["verdict"]; want != "" && v.Verdict != want {
				continue
			}
			st := "run"
			switch {
			case v.Verdict == "failed":
				st = "bad"
			case v.ClosedAt > 0:
				st = "ok"
			}
			rows = append(rows, WidgetRow{Label: v.Project + " → " + v.Environment, Detail: clipText(strings.TrimSpace(v.Version + " " + v.Phase)), Href: "/runs/" + v.RunID, At: v.OpenedAt, State: st})
		}
		finish(rows)
	case "clearances":
		list, err := s.Engine.Approvals()
		if err != nil {
			return err
		}
		var rows []WidgetRow
		for _, a := range list {
			if (project != "" && a.Project != project) || !s.authorize(id, auth.Read, a.Project) || (q.Filters["mine"] == "true" && a.StartedBy == id.User) {
				continue
			}
			rows = append(rows, WidgetRow{Label: fmt.Sprintf("%s #%d", a.Project, a.RunNumber), Detail: clipText(firstNonEmpty(a.Message, a.CommitSubject)), Href: "/runs/" + a.RunID, At: a.WaitingSince, State: "wait"})
		}
		finish(rows)
	}
	return nil
}

func runState(r *engine.RunSummary) string {
	switch r.Status {
	case engine.RunSucceeded:
		return "ok"
	case engine.RunFailed:
		return "bad"
	case engine.RunCanceled:
		return "idle"
	}
	if len(r.Waiting) > 0 {
		return "wait"
	}
	return "run"
}

func atLeast(f *engine.FindingCounts, min string) bool {
	switch min {
	case "critical":
		return f.Critical > 0
	case "high":
		return f.Critical+f.High > 0
	case "medium":
		return f.Critical+f.High+f.Medium > 0
	}
	return f.Total > 0
}

func (s *Server) insightsData(id *identity, in *InsightsSource, d *WidgetData) error {
	if in == nil {
		return fmt.Errorf("%w: the widget has no metric", engine.ErrInvalid)
	}
	q := engine.InsightsQuery{To: s.Now(), From: s.Now().Add(-time.Duration(in.Days) * 24 * time.Hour)}
	if in.Project != "" {
		if !s.authorize(id, auth.Read, in.Project) {
			return nil
		}
		q.Projects = []string{in.Project}
	} else {
		only, err := s.visibleProjects(id)
		if err != nil {
			return err
		}
		q.Projects = only
	}
	out, err := s.Engine.Insights(q)
	if err != nil {
		return err
	}
	var v float64
	var series []SeriesPoint
	pts := func(f func(p engine.InsightPoint) float64) {
		for _, p := range out.Series {
			series = append(series, SeriesPoint{At: p.At, Value: f(p)})
		}
	}
	dpts := func(f func(p engine.InsightDeliveryPoint) float64) {
		if out.Delivery != nil {
			for _, p := range out.Delivery.Series {
				series = append(series, SeriesPoint{At: p.At, Value: f(p)})
			}
		}
	}
	del := func(f func(x *engine.InsightsDelivery) float64) float64 {
		if out.Delivery == nil {
			return 0
		}
		return f(out.Delivery)
	}
	switch in.Metric {
	case "runs":
		v, d.Unit = float64(out.Runs), "Flights"
		pts(func(p engine.InsightPoint) float64 { return float64(p.Runs) })
	case "success_rate":
		v, d.Unit = out.SuccessRate*100, "%"
		pts(func(p engine.InsightPoint) float64 { return p.SuccessRate * 100 })
	case "duration_p50_s":
		v, d.Unit = out.DurationP50, "s"
		pts(func(p engine.InsightPoint) float64 { return p.DurationP50 })
	case "queue_wait_p50_s":
		v, d.Unit = out.QueueWaitP50, "s"
		pts(func(p engine.InsightPoint) float64 { return p.QueueWaitP50 })
	case "tests_failed":
		v = float64(out.TestsFailed)
		pts(func(p engine.InsightPoint) float64 { return float64(p.TestsFailed) })
	case "launches":
		v = del(func(x *engine.InsightsDelivery) float64 { return float64(x.Launches) })
		dpts(func(p engine.InsightDeliveryPoint) float64 { return float64(p.Launches) })
	case "deploys_per_week":
		v, d.Unit = del(func(x *engine.InsightsDelivery) float64 { return x.FrequencyPerWeek }), "a week"
	case "lead_time_median_s":
		v, d.Unit = del(func(x *engine.InsightsDelivery) float64 { return x.LeadTimeMedianSec }), "s"
		dpts(func(p engine.InsightDeliveryPoint) float64 { return p.LeadTimeMedianSec })
	case "change_failure_rate":
		v, d.Unit = del(func(x *engine.InsightsDelivery) float64 { return x.ChangeFailureRate * 100 }), "%"
	}
	d.Value, d.Series, d.Count = &v, series, 1
	return nil
}

// codeData shows what a lookup step made. Running the step needs the operator role on its Repository, like a form's
// lookup, with the same caps; anyone else sees the last list that was made, if any, and is told when there is none.
// The step gets no secrets (a lookup Flight never does), and what it writes is cut to the same size a form's lookup is
// held to, then to rows of short text.
func (s *Server) codeData(ctx context.Context, id *identity, w *CustomWidget, d *WidgetData) error {
	c := w.Source.Code
	if c == nil || s.Projects == nil {
		return fmt.Errorf("%w: this server cannot run code for a widget", engine.ErrInvalid)
	}
	// What a Repository's step made is for those who may read the Repository, whoever made the widget or shares it.
	if !s.authorize(id, auth.Read, c.Project) {
		return nil
	}
	key := "widget\x00" + w.ID
	f := s.fs()
	mayRun := s.authorize(id, auth.Operate, c.Project)
	now := time.Now()
	f.mu.Lock()
	if f.lookups == nil {
		f.lookups, f.lastStart = map[string]*lookupRun{}, map[string]time.Time{}
	}
	f.sweep(now)
	lr := f.lookups[key]
	if lr == nil || (lr.done && now.Sub(lr.started) > codeWidgetFreshFor) {
		// Nothing fresh: one reader starts the step. The entry is reserved before the lock is let go, so a second reader
		// finds it and waits for it (single flight).
		if !mayRun {
			f.mu.Unlock()
			d.Note = "No one has opened this widget lately. It shows data once a person with the operator role on " + c.Project + " opens it."
			return nil
		}
		flight, person := f.open(now, c.Project, id.User)
		switch {
		case flight >= maxLookupsPerFlight:
			f.mu.Unlock()
			d.Preparing, d.Note = true, "Too many lists of this Repository are being prepared; trying again."
			return nil
		case person >= maxLookupsPerPerson, now.Sub(f.lastStart[id.User]) < lookupEvery:
			f.mu.Unlock()
			d.Preparing = true
			return nil
		}
		mine := &lookupRun{started: now, scope: c.Project, user: id.User}
		f.lookups[key] = mine
		f.lastStart[id.User] = now
		f.mu.Unlock()
		run, err := s.Projects.StartLookup(ctx, c.Project, "", c.File, c.Step, id.User, map[string]string{})
		f.mu.Lock()
		defer f.mu.Unlock()
		if err != nil {
			if f.lookups[key] == mine {
				delete(f.lookups, key)
			}
			return err
		}
		mine.runID = run
		d.Preparing = true
		return nil
	}
	done, runID := lr.done, lr.runID
	f.mu.Unlock()
	if !done {
		if runID == "" {
			d.Preparing = true
			return nil
		}
		run, err := s.Engine.GetRun(runID)
		if err != nil {
			return err
		}
		if !run.Status.Terminal() {
			d.Preparing = true
			return nil
		}
		var rows []WidgetRow
		bad := ""
		for i := range run.StepList {
			st := &run.StepList[i]
			if st.ID != c.Step {
				continue
			}
			if st.Status != engine.StepSucceeded {
				bad = "the step did not succeed: " + clipText(st.Error)
				break
			}
			opts, err := pipeline.ParseLookupOutput(st.Outputs[pipeline.LookupOutput])
			if err != nil {
				bad = clipText(err.Error())
				break
			}
			for _, o := range opts {
				rows = append(rows, WidgetRow{Label: clipText(firstNonEmpty(o.Label, o.Value)), Detail: clipText(o.Description), Value: clipText(o.Value)})
			}
		}
		f.mu.Lock()
		if !lr.done { // two readers may both have seen the end; the first one keeps it
			lr.done, lr.started, lr.rows, lr.err = true, now, rows, bad
		}
		f.mu.Unlock()
	}
	f.mu.Lock()
	rows, bad := lr.rows, lr.err
	f.mu.Unlock()
	if bad != "" {
		d.Note = bad
		return nil
	}
	d.Count = len(rows)
	d.Rows = rows[:min(len(rows), maxWidgetRows)]
	return nil
}
