package load

import (
	"fmt"
	"io"
	"sort"
	"strings"
	"time"
)

// Report is the result of one run of the harness. It is written as JSON, and
// Summary writes the short text form.
type Report struct {
	Scenario   Scenario  `json:"scenario"`
	Target     string    `json:"target"`
	Database   string    `json:"database,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	ElapsedSec float64   `json:"elapsed_seconds"`

	Stations StationReport `json:"stations"`
	Runs     RunReport     `json:"runs"`
	Steps    StepReport    `json:"steps"`
	Logs     LogReport     `json:"logs"`
	HTTP     HTTPReport    `json:"http"`
	Server   *ServerReport `json:"server,omitempty"`
	Notes    []string      `json:"notes,omitempty"`
}

// StationReport is about the fake Stations.
type StationReport struct {
	Enrolled   int     `json:"enrolled"`
	EnrolSec   float64 `json:"enrol_seconds"`
	LeaseCalls int     `json:"lease_calls"`
	EmptyPolls int     `json:"lease_calls_without_work"`
	PollsPerS  float64 `json:"lease_calls_per_second"`
}

// RunReport is about the runs.
type RunReport struct {
	Asked       int     `json:"asked"`
	Started     int     `json:"started"`
	StartErrors int     `json:"start_errors"`
	StartedPerS float64 `json:"started_per_second"`
	// StartToFirstLease is from sending the request that starts a run to a Station leasing its first step.
	StartToFirstLease Dist           `json:"start_to_first_lease"`
	Succeeded         int            `json:"succeeded"`
	OtherStatus       int            `json:"other_status"`
	ByStatus          map[string]int `json:"by_status,omitempty"`
	StillOpen         int            `json:"still_open"`
}

// StepReport is about the steps.
type StepReport struct {
	Leased    int64 `json:"leased"`
	Finished  int64 `json:"finished"`
	Failures  int64 `json:"failures"`
	LeaseLost int64 `json:"lease_lost"`
	// QueueWait is, for steps after the first of a run, from the step before finishing to this one being leased.
	QueueWait Dist `json:"queue_wait"`
}

// LogReport is about log lines.
type LogReport struct {
	LinesAccepted int64   `json:"lines_accepted"`
	LinesPerS     float64 `json:"lines_per_second"`
	Batch         Dist    `json:"batch_latency"`
}

// HTTPReport is about every request the harness made.
type HTTPReport struct {
	Requests  int                    `json:"requests"`
	PerSecond float64                `json:"requests_per_second"`
	Errors    int                    `json:"errors"`
	ErrorRate float64                `json:"error_rate"`
	Routes    map[string]RouteReport `json:"routes"`
}

// ServerReport is what the server's metrics endpoint and process said.
type ServerReport struct {
	RunsStarted      float64            `json:"runs_started"`
	StepsStarted     float64            `json:"steps_started"`
	DBStatements     map[string]float64 `json:"db_statements"` // by family, during the test
	DBInsertsPerS    float64            `json:"db_inserts_per_second"`
	DBPerStep        float64            `json:"db_statements_per_step"`
	DBMeanMs         map[string]float64 `json:"db_mean_ms"`
	DBPoolWaitSec    float64            `json:"db_pool_wait_seconds"`
	QueueWaitMeanMs  float64            `json:"queue_wait_mean_ms"`
	StationsOnline   float64            `json:"stations_online_peak"`
	LeasesActive     float64            `json:"leases_active_peak"`
	HeapPeakMB       float64            `json:"heap_peak_mb"`
	GoroutinesPeak   float64            `json:"goroutines_peak"`
	CPUSeconds       float64            `json:"cpu_seconds,omitempty"`
	CPUPercentOfCore float64            `json:"cpu_percent_of_one_core,omitempty"`
	RSSPeakMB        float64            `json:"rss_peak_mb,omitempty"`
}

// Summary writes the report as a few lines of text.
func (r *Report) Summary(w io.Writer) {
	p := func(f string, a ...any) { fmt.Fprintf(w, f+"\n", a...) }
	s := r.Scenario
	p("Load test %q against %s%s", s.Name, r.Target, strings.TrimPrefix(" ("+r.Database+")", " ()"))
	p("  %d Stations, %d runs of %d steps, %d lines/s per step, step time %s, ran %.0fs", s.Stations, r.Runs.Asked, s.Steps, s.Lines, s.StepTime, r.ElapsedSec)
	p("  Stations: %d enrolled in %.1fs; %d lease calls (%.1f/s), %d of them without work", r.Stations.Enrolled, r.Stations.EnrolSec, r.Stations.LeaseCalls, r.Stations.PollsPerS, r.Stations.EmptyPolls)
	p("  Runs: %d started (%.1f/s), %d start errors; %d succeeded, %d other, %d still open", r.Runs.Started, r.Runs.StartedPerS, r.Runs.StartErrors, r.Runs.Succeeded, r.Runs.OtherStatus, r.Runs.StillOpen)
	p("  Start to first step leased (ms): %s", dist(r.Runs.StartToFirstLease))
	p("  Queue wait of later steps (ms):  %s", dist(r.Steps.QueueWait))
	p("  Steps: %d leased, %d finished, %d failed calls, %d lease losses", r.Steps.Leased, r.Steps.Finished, r.Steps.Failures, r.Steps.LeaseLost)
	p("  Log lines accepted: %d (%.0f/s); batch latency (ms): %s", r.Logs.LinesAccepted, r.Logs.LinesPerS, dist(r.Logs.Batch))
	p("  HTTP: %d requests (%.0f/s), %d errors (%.2f%%)", r.HTTP.Requests, r.HTTP.PerSecond, r.HTTP.Errors, r.HTTP.ErrorRate*100)
	for _, n := range RouteNames(r.HTTP.Routes) {
		rt := r.HTTP.Routes[n]
		p("    %-28s %7d  err %-5d %s", n, rt.Count, rt.Errors, routeLatency(rt))
	}
	if sv := r.Server; sv != nil {
		p("  Server: db statements per step %.0f, db inserts %.0f/s, db pool wait %.1fs, heap peak %.0f MB, goroutines peak %.0f, stations online peak %.0f", sv.DBPerStep, sv.DBInsertsPerS, sv.DBPoolWaitSec, sv.HeapPeakMB, sv.GoroutinesPeak, sv.StationsOnline)
		if sv.RSSPeakMB > 0 {
			p("  Server process: CPU %.0fs (%.0f%% of one core), RSS peak %.0f MB", sv.CPUSeconds, sv.CPUPercentOfCore, sv.RSSPeakMB)
		}
		fams := make([]string, 0, len(sv.DBMeanMs))
		for f := range sv.DBMeanMs {
			fams = append(fams, f)
		}
		sort.Strings(fams)
		for _, f := range fams {
			p("    db %-8s %8.0f statements, mean %.2f ms", f, sv.DBStatements[f], sv.DBMeanMs[f])
		}
	}
	for _, n := range r.Notes {
		p("  Note: %s", n)
	}
}

func dist(d Dist) string {
	if d.Count == 0 {
		return "no samples"
	}
	return fmt.Sprintf("p50 %.0f  p95 %.0f  p99 %.0f  max %.0f  (n=%d)", d.P50, d.P95, d.P99, d.Max, d.Count)
}

func routeLatency(r RouteReport) string {
	if r.Latency.Count == 0 {
		return "(long poll)"
	}
	return fmt.Sprintf("p50 %.0f  p95 %.0f  p99 %.0f ms", r.Latency.P50, r.Latency.P95, r.Latency.P99)
}
