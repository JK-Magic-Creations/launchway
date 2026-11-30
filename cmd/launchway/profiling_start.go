package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/jk-magic-creations/launchway/internal/config"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/profiling"
)

// profilingNoTokenNote is the INFO line logged at start-up when profiles are switched on but no profiling token
// is set. It is shared by the server and the Runner (both call startProfiling). It must not contain a word the
// deployment check reads as an error (internal/verify ErrorWords); profiling_start_note_test.go guards that.
const profilingNoTokenNote = "profiles are switched on but need a profiling token, and none is configured (the metrics token does not open them); set one to use them"

// startProfiling serves the profile routes on a listener of their own (default loopback), unless they are
// switched off. It is not the metrics listener: that one binds every address and step pods can reach it.
// The token is the profiling token, not the metrics token. audit writes the entries of a server; nil (a Runner
// has no audit log) records to the log only. A listener that is not loopback and has no token is an error; one
// that cannot bind is a warning, as for the metrics.
func startProfiling(ctx context.Context, s profiling.Settings, token, metricsToken string, audit func(engine.AuditEntry) error, log *slog.Logger) error {
	if !s.Enabled {
		return nil
	}
	token, metricsToken = profiling.TrimToken(token), profiling.TrimToken(metricsToken)
	if err := profiling.CheckListen(s.Listen, token, "the profiling listen address"); err != nil {
		return err
	}
	if token != "" && token == metricsToken {
		log.Warn("the profiling token is the same as the metrics token: whoever can scrape the metrics can take profiles; use two different tokens")
	}
	if token == "" {
		log.Info(profilingNoTokenNote)
	} else {
		s.Apply() // sampling costs run time, so it runs only where a profile can be read
	}
	begin, end := profileHooks(audit, log)
	addr, err := profiling.Serve(ctx, s.Listen, profiling.Options{
		Token: token, Settings: s, Begin: begin, End: end,
		Refused: func(remote, profile string, count int) {
			// Never the token that was presented.
			log.Warn("a profile request was refused: missing or wrong profiling token", "remote", remote, "profile", profile, "refused_since_last_line", count)
		},
	})
	if err != nil {
		log.Warn("the profiling listener could not start; profiles are not served", "address", s.Listen, "err", err)
		return nil
	}
	log.Info("profiles are served on their own address, not the API's and not the metrics", "address", addr, "token", token != "", "loopback", profiling.IsLoopback(addr))
	return nil
}

// profileHooks writes each profile to the log and, when there is an audit log, to it as two entries:
// profile.start before the profile begins (a crash in the middle is still recorded; if the entry cannot be
// written the profile is refused) and profile.end after, saying what happened. The log is append-only, so the
// outcome is a second entry and not an update.
func profileHooks(audit func(engine.AuditEntry) error, log *slog.Logger) (func(profiling.Event) error, func(profiling.Event, string)) {
	source := func(e profiling.Event) string { return e.Remote + " via profiling listener " + e.Listener }
	begin := func(e profiling.Event) error {
		log.Info("a profile was requested", "profile", e.Profile, "seconds", e.Seconds, "who", e.Who, "remote", e.Remote)
		if audit == nil {
			return nil
		}
		detail := "snapshot"
		if e.Seconds > 0 {
			detail = "seconds=" + strconv.Itoa(e.Seconds)
		}
		if err := audit(engine.AuditEntry{At: time.Now().UnixMilli(), User: e.Who, Source: source(e), Action: "profile.start", Target: e.Profile, Outcome: "ok", Detail: detail}); err != nil {
			log.Error("a profile was refused because the audit log could not record it", "profile", e.Profile, "err", err)
			return err
		}
		return nil
	}
	end := func(e profiling.Event, result string) {
		log.Info("a profile ended", "profile", e.Profile, "seconds", e.Seconds, "result", result, "remote", e.Remote)
		if audit == nil {
			return
		}
		outcome := "ok"
		if result != "completed" {
			outcome = "failed"
		}
		if err := audit(engine.AuditEntry{At: time.Now().UnixMilli(), User: e.Who, Source: source(e), Action: "profile.end", Target: e.Profile, Outcome: outcome, Detail: result}); err != nil {
			log.Warn("a profile ended but the audit log could not record it", "profile", e.Profile, "err", err)
		}
	}
	return begin, end
}

// serverProfileAudit writes to the engine's audit log; nil engine: none.
func serverProfileAudit(eng *engine.Engine) func(engine.AuditEntry) error {
	if eng == nil {
		return nil
	}
	return eng.Audit
}

// runnerProfileSettings reads a Runner's profiling settings from its environment. A bad value refuses to
// start the Runner with a message naming the variable, as a bad value does for the server: a setting that is
// wrong is not quietly ignored.
func runnerProfileSettings() (profiling.Settings, error) {
	s, err := profiling.FromEnv(os.Getenv)
	if err != nil {
		return s, fmt.Errorf("profiling: %w", err)
	}
	return s, nil
}

// startServerProfiling starts the server's profiling listener from its configuration.
func startServerProfiling(ctx context.Context, cfg *config.Config, eng *engine.Engine, log *slog.Logger) error {
	p := cfg.Observability.Profiling
	ps, err := p.Resolve()
	if err != nil {
		return err
	}
	return startProfiling(ctx, ps, p.Token(), cfg.Observability.Metrics.Token(), serverProfileAudit(eng), log)
}
