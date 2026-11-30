package main

import (
	"log/slog"
	"os"
	"strconv"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/metrics"
	"github.com/jk-magic-creations/launchway/internal/profiling"
)

// profileMount is the profile routes as a mount of the metrics listener, and nothing else: no profile route
// is ever registered on the API's handler or on http.DefaultServeMux. record says where a taken profile is
// written down: the audit log when there is one, always the process log.
func profileMount(token string, s profiling.Settings, record func(profiling.Event), log *slog.Logger) []metrics.Mount {
	if !s.Enabled {
		return nil
	}
	s.Apply()
	if token == "" {
		log.Info("profiles are on but refused: no metrics token is configured; set one to use them")
	}
	h := profiling.Handler(profiling.Options{
		Token: token, Settings: s, Record: record,
		Refused: func(remote, profile string) {
			log.Warn("a profile request was refused: missing or wrong metrics token", "remote", remote, "profile", profile)
		},
	})
	return []metrics.Mount{{Pattern: profiling.Prefix, Handler: h}}
}

// profileRecorder writes each profile taken to the audit log (action profile.take) and the server log.
func profileRecorder(eng *engine.Engine, log *slog.Logger) func(profiling.Event) {
	return func(e profiling.Event) {
		log.Info("a profile was taken", "profile", e.Profile, "seconds", e.Seconds, "who", e.Who, "remote", e.Remote)
		if eng == nil {
			return
		}
		detail := "snapshot"
		if e.Seconds > 0 {
			detail = "seconds=" + strconv.Itoa(e.Seconds)
		}
		if err := eng.Audit(engine.AuditEntry{At: time.Now().UnixMilli(), User: e.Who, Source: e.Remote, Action: "profile.take", Target: e.Profile, Outcome: "ok", Detail: detail}); err != nil {
			log.Warn("a profile was taken but the audit log could not record it", "err", err)
		}
	}
}

// runnerProfileSettings reads a Runner's profiling settings from its environment. A bad value turns profiling
// off with a warning: a Runner never fails to start over a diagnostic.
func runnerProfileSettings() profiling.Settings {
	s, err := profiling.FromEnv(os.Getenv)
	if err != nil {
		slog.Warn("profiling is off on this runner", "err", err)
		s.Enabled = false
	}
	return s
}
