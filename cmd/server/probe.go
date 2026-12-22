package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// The probe port (-probe-listen) is for the installation's own monitoring, never for the public: it answers GET /ready with what
// the public readiness check (/v1/ready) leaves out, because it would tell a stranger about the installation: each check by name,
// the versions of the schema (what is ahead of this build, what waits for the run after the rollout) and how far ahead the months
// of the ledger run. Its status is that of /v1/ready: 200 when every check passes, 503 when one fails. The months of the ledger do
// not decide it: every server of the cell would go unready at once, which is an outage, so a short horizon is reported, and logged
// by the daily check, for the operator to act on.

// probeTimeout bounds one answer of the probe port.
const probeTimeout = 5 * time.Second

// probeAnswer is the body of GET /ready on the probe port.
type probeAnswer struct {
	// Status is "ready" or "unavailable", as on /v1/ready.
	Status string       `json:"status"`
	Checks []probeCheck `json:"checks"`
	Schema probeSchema  `json:"schema"`
	// Horizon is absent when the catalogue could not be read.
	Horizon *probeHorizon `json:"horizon,omitempty"`
	// TrailIndexes names the indexes of the trails that were not valid at the last reading: their reads are refused.
	TrailIndexes []string `json:"trail_indexes"`
	// GitBundles is the status of the schedule that copies the Git repositories into bundles; absent when the schedule is off. It
	// reports; it does not make the server unready, since a backup that is late is the backup's alarm, not a reason to stop serving.
	GitBundles *probeBundles `json:"git_bundles,omitempty"`
}

type probeBundles struct {
	Running bool `json:"running"`
	// Started, Finished and LastSuccess are the times of the latest run; each is absent until there has been one.
	Started      *time.Time `json:"started,omitempty"`
	Finished     *time.Time `json:"finished,omitempty"`
	LastSuccess  *time.Time `json:"last_success,omitempty"`
	Repositories int        `json:"repositories"`
	Bundled      int        `json:"bundled"`
	Reused       int        `json:"reused"`
	Failed       int        `json:"failed"`
	// LastRunFailed says the latest run ended in an error; the log says which.
	LastRunFailed bool `json:"last_run_failed"`
}

func bundlesOf(s role.BundleStatus) *probeBundles {
	at := func(t time.Time) *time.Time {
		if t.IsZero() {
			return nil
		}
		return &t
	}
	return &probeBundles{Running: s.Running, Started: at(s.Started), Finished: at(s.Finished), LastSuccess: at(s.LastSuccess),
		Repositories: s.Repositories, Bundled: s.Bundled, Reused: s.Reused, Failed: s.Failed, LastRunFailed: s.Err != nil}
}

type probeCheck struct {
	Name string `json:"name"`
	OK   bool   `json:"ok"`
}

type probeSchema struct {
	// Versions are, by source, the newest migration this build has and the newest the database holds.
	Versions []probeVersion `json:"versions"`
	// Ahead are the expanding migrations a newer build applied, as source/NNNN_name.
	Ahead []string `json:"ahead"`
	// Waiting are this build's removing migrations the database does not hold yet.
	Waiting []string `json:"waiting"`
}

type probeVersion struct {
	Source   string `json:"source"`
	Build    int32  `json:"build"`
	Database int32  `json:"database"`
}

type probeHorizon struct {
	// End is the first moment a table of the ledger has no month for a row; Table is that table.
	End   time.Time `json:"end"`
	Table string    `json:"table"`
	// Warn: fewer than six months are left. Short: fewer than three, and a server would not start.
	Warn  bool `json:"warn"`
	Short bool `json:"short"`
}

// probePort answers the probe port.
type probePort struct {
	checks []api.ReadyCheck
	schema *schemaWatch
	rec    *records.Recorder
	watch  *records.SearchWatch
	// bundles is the status of the schedule of Git bundles; nil when it is off.
	bundles *bundleLink
	log     *slog.Logger
}

func (p probePort) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.URL.Path != "/ready" {
		http.NotFound(w, r)
		return
	}
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), probeTimeout)
	defer cancel()
	answer := p.answer(ctx)
	w.Header().Set("Content-Type", "application/json")
	if answer.Status != "ready" {
		w.WriteHeader(http.StatusServiceUnavailable)
	}
	if err := json.NewEncoder(w).Encode(answer); err != nil {
		p.log.LogAttrs(ctx, slog.LevelDebug, "the probe's answer was not written", slog.Any("error", err))
	}
}

func (p probePort) answer(ctx context.Context) probeAnswer {
	a := probeAnswer{Status: "ready", Checks: []probeCheck{}}
	for _, c := range p.checks {
		ok := c.Check(ctx) == nil
		if !ok {
			a.Status = "unavailable"
		}
		a.Checks = append(a.Checks, probeCheck{Name: c.Name, OK: ok})
	}
	if state, err := p.schema.read(ctx); err == nil || errors.Is(err, data.ErrBehind) || errors.Is(err, data.ErrAhead) {
		a.Schema = schemaOf(state)
	}
	h, err := p.rec.CheckHorizon(ctx)
	if err == nil || errors.Is(err, records.ErrHorizon) {
		a.Horizon = &probeHorizon{End: h.End, Table: h.Table, Warn: h.Warn, Short: err != nil}
	}
	a.TrailIndexes = p.watch.Searches().Missing()
	if st, ok := p.bundles.status(); ok {
		a.GitBundles = bundlesOf(st)
	}
	return a
}

func schemaOf(s data.SchemaState) probeSchema {
	out := probeSchema{Versions: []probeVersion{}, Ahead: append([]string{}, s.Ahead...), Waiting: append([]string{}, s.Waiting...)}
	for _, v := range s.Versions {
		out.Versions = append(out.Versions, probeVersion{Source: v.Source, Build: v.Build, Database: v.Database})
	}
	return out
}

// startProbe listens on addr and answers with the probe until the returned stop is called. An empty addr is no probe port.
func startProbe(ctx context.Context, log *slog.Logger, addr string, p probePort, listening func(string)) (func(context.Context) error, error) {
	if addr == "" {
		return func(context.Context) error { return nil }, nil
	}
	var lc net.ListenConfig
	ln, err := lc.Listen(ctx, "tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("listen on the probe port: %w", err)
	}
	srv := &http.Server{Handler: p, ReadHeaderTimeout: probeTimeout, WriteTimeout: 2 * probeTimeout, IdleTimeout: time.Minute, ErrorLog: serverErrorLog(log)}
	task := spawn.Go(ctx, "probe", func(context.Context) error { return srv.Serve(ln) })
	log.LogAttrs(ctx, slog.LevelInfo, "the probe port is listening", slog.String("address", ln.Addr().String()))
	if listening != nil {
		listening(ln.Addr().String())
	}
	return func(grace context.Context) error {
		if err := srv.Shutdown(grace); err != nil {
			return err
		}
		if err := task.Wait(grace); err != nil && !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	}, nil
}
