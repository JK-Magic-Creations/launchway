package load

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/runner"
)

// Client makes an HTTP client for many connections to one server: no
// timeout (a lease call waits on purpose), and room for conns idle
// connections. It does not use a proxy.
func Client(conns int) *http.Client {
	tr := &http.Transport{MaxIdleConns: conns + 16, MaxIdleConnsPerHost: conns + 16, IdleConnTimeout: 90 * time.Second}
	return &http.Client{Transport: tr}
}

// Options say what to run against what.
type Options struct {
	Scenario Scenario
	Server   string // base URL of the server under test
	Token    string // API token, if the server has sign-in
	Project  string // the project to start runs of
	Ref      string // its branch; default main
	// StationToken is the shared Station token. Empty: the Stations enrol with a join token the harness
	// makes through the API, as real Stations do.
	StationToken string
	MetricsURL   string // the metrics endpoint; empty: none
	MetricsToken string
	ServerPID    int // a server process on this machine, for CPU and memory; 0: none
	Database     string
	// StartConcurrency is the most requests to start runs in flight at once.
	StartConcurrency int
}

// Run carries out one scenario and returns its report.
func Run(ctx context.Context, o Options) (*Report, error) {
	if err := o.Scenario.Validate(); err != nil {
		return nil, err
	}
	scn := o.Scenario
	o.Ref = firstNonEmpty(o.Ref, "main")
	if o.StartConcurrency <= 0 {
		o.StartConcurrency = 64
	}
	rec := NewRecorder(Client(scn.Stations).Transport)
	hc := &http.Client{Transport: rec}
	api := &API{Server: o.Server, Token: o.Token, HTTP: hc}
	if !api.Healthy(ctx) {
		return nil, fmt.Errorf("the server at %s is not ready", o.Server)
	}
	tr := NewTracker()
	rep := &Report{Scenario: scn, Target: o.Server, Database: o.Database, StartedAt: time.Now()}

	stations, err := enrol(ctx, o, api, hc, tr, rep)
	if err != nil {
		return nil, err
	}
	sc := newSampler(o)
	sc.sample(ctx)
	stationsCtx, stop := context.WithCancel(ctx)
	var wg sync.WaitGroup
	for _, s := range stations {
		wg.Add(1)
		go func() { defer wg.Done(); s.Loop(stationsCtx) }()
	}
	go sc.loop(stationsCtx)
	time.Sleep(2 * time.Second) // let every Station reach the server with its first lease call

	began := time.Now()
	var ids []string
	if scn.Name == "idle-stations" {
		sleep(ctx, scn.Duration)
	} else {
		ids = drive(ctx, o, api, tr, rep, scn)
		waitFinished(ctx, tr, int64(len(ids)*scn.Steps), scn.Timeout)
	}
	elapsed := time.Since(began)
	sc.sample(ctx)
	statuses := finalStatuses(ctx, api, ids, scn.Timeout)
	rec.Freeze()
	stop()
	wg.Wait()

	fillReport(rep, rec, tr, sc, elapsed, statuses)
	return rep, nil
}

// enrol makes the fake Stations and enrols them, a few at a time.
func enrol(ctx context.Context, o Options, api *API, hc *http.Client, tr *Tracker, rep *Report) ([]*Station, error) {
	scn := o.Scenario
	joinToken := ""
	if o.StationToken == "" {
		t, err := api.JoinToken(ctx, scn.Stations)
		if err != nil {
			return nil, fmt.Errorf("making a join token (the harness needs an API token that may manage runners): %w", err)
		}
		joinToken = t
	}
	dir, err := os.MkdirTemp("", "launchway-load-stations-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir) // the identities are only needed while enrolling; each Station keeps its key in memory
	began := time.Now()
	out := make([]*Station, scn.Stations)
	errs := make(chan error, scn.Stations)
	sem := make(chan struct{}, 16)
	var wg sync.WaitGroup
	for i := range out {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			st, err := newStation(ctx, o, hc, tr, joinToken, filepath.Join(dir, fmt.Sprint(i)), i)
			out[i] = st
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			return nil, fmt.Errorf("enrolling a Station: %w", err)
		}
	}
	rep.Stations.Enrolled = len(out)
	rep.Stations.EnrolSec = time.Since(began).Seconds()
	return out, nil
}

func newStation(ctx context.Context, o Options, hc *http.Client, tr *Tracker, joinToken, dataDir string, n int) (*Station, error) {
	name := fmt.Sprintf("load-%04d", n)
	c := newClient(o.Server, hc)
	// The features a real Station reports (see internal/runner), so that it is given every kind of step.
	features := strings.Join([]string{engine.FeatureArtifacts, engine.FeatureCoverage, engine.FeatureCustomSteps, engine.FeatureCache}, " ")
	info := engine.RunnerInfo{ID: name, Name: name, Executor: "container", Version: "load", Features: features}
	if joinToken == "" {
		c.Token = o.StationToken
	} else {
		id, err := runner.Join(ctx, hc, o.Server, joinToken, dataDir, name, runner.JoinFacts{Name: name, OS: "linux", Arch: "amd64", Version: "load", Executor: "container", Features: features})
		if err != nil {
			return nil, err
		}
		c.Auth = &runner.IdentityAuth{ID: id, HTTP: hc}
		info.ID = id.RunnerID
	}
	return &Station{Info: info, Client: c, Scn: o.Scenario, Tracker: tr}, nil
}

// drive starts the runs of the scenario and returns their IDs.
func drive(ctx context.Context, o Options, api *API, tr *Tracker, rep *Report, scn Scenario) []string {
	var (
		mu   sync.Mutex
		ids  []string
		errs int
		wg   sync.WaitGroup
	)
	sem := make(chan struct{}, o.StartConcurrency)
	begin := time.Now()
	start := func() {
		defer wg.Done()
		defer func() { <-sem }()
		asked := time.Now()
		id, err := api.StartRun(ctx, o.Project, o.Ref)
		mu.Lock()
		defer mu.Unlock()
		if err != nil {
			errs++
			return
		}
		ids = append(ids, id)
		tr.Asked(id, asked)
	}
	launch := func() bool {
		select {
		case sem <- struct{}{}:
			rep.Runs.Asked++
			wg.Add(1)
			go start()
			return true
		case <-ctx.Done():
			return false
		}
	}
	switch {
	case scn.Name == "steady":
		tick := time.NewTicker(time.Duration(float64(time.Second) / scn.Rate))
		defer tick.Stop()
		end := time.NewTimer(scn.Duration)
		defer end.Stop()
	loop:
		for scn.Runs == 0 || rep.Runs.Asked < scn.Runs {
			select {
			case <-tick.C:
				if !launch() {
					break loop
				}
			case <-end.C:
				break loop
			case <-ctx.Done():
				break loop
			}
		}
	case scn.Rate > 0:
		tick := time.NewTicker(time.Duration(float64(time.Second) / scn.Rate))
		defer tick.Stop()
		for rep.Runs.Asked < scn.Runs {
			select {
			case <-tick.C:
				launch()
			case <-ctx.Done():
				return ids
			}
		}
	default:
		for rep.Runs.Asked < scn.Runs && launch() {
		}
	}
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	rep.Runs.Started, rep.Runs.StartErrors = len(ids), errs
	rep.Runs.StartedPerS = Rate(float64(len(ids)), time.Since(begin))
	return append([]string(nil), ids...)
}

// waitFinished waits until Stations have finished want steps, or the timeout.
func waitFinished(ctx context.Context, tr *Tracker, want int64, timeout time.Duration) {
	deadline := time.Now().Add(timeout)
	for tr.StepsFinished.Load() < want && time.Now().Before(deadline) && ctx.Err() == nil {
		time.Sleep(200 * time.Millisecond)
	}
}

func sleep(ctx context.Context, d time.Duration) {
	select {
	case <-ctx.Done():
	case <-time.After(d):
	}
}

// finalStatuses asks the server how each run ended. The server adds steps of its own to a run (the
// standing checks), and closes a run a moment after its last step, so it asks again, every two
// seconds for up to wait, while any run is open.
func finalStatuses(ctx context.Context, api *API, ids []string, wait time.Duration) map[string]int {
	deadline := time.Now().Add(max(wait, 20*time.Second))
	for {
		out := askStatuses(ctx, api, ids)
		if out["running"]+out["queued"]+out["pending"] == 0 || time.Now().After(deadline) || ctx.Err() != nil {
			return out
		}
		time.Sleep(2 * time.Second)
	}
}

func askStatuses(ctx context.Context, api *API, ids []string) map[string]int {
	out := map[string]int{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 16)
	for _, id := range ids {
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			st, err := api.RunStatus(ctx, id)
			if err != nil {
				st = "unknown"
			}
			mu.Lock()
			out[st]++
			mu.Unlock()
		}()
	}
	wg.Wait()
	return out
}

func fillReport(rep *Report, rec *Recorder, tr *Tracker, sc *sampler, elapsed time.Duration, statuses map[string]int) {
	rep.ElapsedSec = elapsed.Seconds()
	rep.Runs.StartToFirstLease = tr.FirstLease.Dist()
	rep.Runs.ByStatus = statuses
	for st, n := range statuses {
		switch st {
		case "succeeded":
			rep.Runs.Succeeded += n
		case "running", "queued", "pending":
			rep.Runs.StillOpen += n
		default:
			rep.Runs.OtherStatus += n
		}
	}
	rep.Steps = StepReport{Leased: tr.StepsLeased.Load(), Finished: tr.StepsFinished.Load(), Failures: tr.StepFailures.Load(),
		LeaseLost: tr.LeaseLost.Load(), QueueWait: tr.QueueWait.Dist()}
	rep.Logs = LogReport{LinesAccepted: tr.LinesSent.Load(), LinesPerS: Rate(float64(tr.LinesSent.Load()), elapsed), Batch: tr.LogBatch.Dist()}
	routes, total, errs := rec.Routes()
	rep.HTTP = HTTPReport{Requests: total, PerSecond: Rate(float64(total), time.Since(rep.StartedAt)), Errors: errs, Routes: routes}
	if total > 0 {
		rep.HTTP.ErrorRate = float64(errs) / float64(total)
	}
	lease := routes["v1/lease"]
	rep.Stations.LeaseCalls = lease.Count
	rep.Stations.EmptyPolls = lease.Status[http.StatusNoContent]
	rep.Stations.PollsPerS = Rate(float64(lease.Count), time.Since(rep.StartedAt))
	rep.Server = sc.report(elapsed)
	if rep.Server != nil && rep.Steps.Finished > 0 {
		var all float64
		for _, n := range rep.Server.DBStatements {
			all += n
		}
		rep.Server.DBPerStep = all / float64(rep.Steps.Finished)
	}
	if rep.Runs.StartErrors > 0 {
		rep.Notes = append(rep.Notes, fmt.Sprintf("%d requests to start a run failed; see the route api/start-run", rep.Runs.StartErrors))
	}
	if rep.Runs.StillOpen > 0 {
		rep.Notes = append(rep.Notes, "some runs had not finished when the timeout ended; the numbers for them are partial")
	}
	if rep.Server == nil && !strings.Contains(strings.Join(rep.Notes, " "), "metrics") {
		rep.Notes = append(rep.Notes, "no server metrics: the metrics endpoint was not given or could not be read")
	}
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
