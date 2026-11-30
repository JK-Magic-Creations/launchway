package main

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/config"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/metrics"
	"github.com/jk-magic-creations/launchway/internal/profiling"
)

// serveProfiles starts the profiling listener on a free loopback port the way the server and the Runner do, and
// returns a function that makes a request to it.
func serveProfiles(t *testing.T, token string, audit func(engine.AuditEntry) error, log *slog.Logger) func(path, token string) int {
	t.Helper()
	s := profiling.Defaults()
	s.MinIntervalSeconds = 0
	s.Listen = "127.0.0.1:0"
	// startProfiling binds the address it is given; ask the OS for a free port first.
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	s.Listen = ln.Addr().String()
	ln.Close()
	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	if err := startProfiling(ctx, s, token, "", audit, log); err != nil {
		t.Fatal(err)
	}
	return func(path, tok string) int {
		req, _ := http.NewRequest(http.MethodGet, "http://"+s.Listen+path, nil)
		if tok != "" {
			req.Header.Set("Authorization", "Bearer "+tok)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
}

func call(h http.Handler, path, token string) int {
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w.Code
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil)) }

// The profiling token and the metrics token are two, on two listeners: neither opens the other's routes, the
// metrics listener serves no profile path at all, and without a profiling token every profile is refused
// whatever the metrics token is.
func TestMetricsTokenAndProfilingTokenOpenOnlyTheirOwn(t *testing.T) {
	m := metrics.Handler(metrics.NewRegistry(), "m-tok")
	for _, tok := range []string{"", "m-tok", "p-tok"} {
		for _, p := range []string{"/debug/pprof/", "/debug/pprof/heap", "/debug/pprof/profile?seconds=1", "/debug/pprof/trace?seconds=1", "/debug/pprof/goroutine", "/debug/pprof/cmdline"} {
			if got := call(m, p, tok); got != http.StatusNotFound {
				t.Errorf("the metrics listener answered %d to %s with %q; it must serve no profile path", got, p, tok)
			}
		}
	}
	if call(m, "/metrics", "m-tok") != 200 || call(m, "/metrics", "p-tok") != 401 {
		t.Error("the metrics token opens the metrics and the profiling token does not")
	}

	do := serveProfiles(t, "p-tok", nil, quietLog())
	for _, tc := range []struct {
		path, token string
		want        int
	}{
		{"/debug/pprof/heap", "p-tok", 200},
		{"/debug/pprof/heap", "m-tok", 401},
		{"/debug/pprof/heap", "", 401},
		{"/metrics", "p-tok", 404}, // the profiling listener serves no metrics either
	} {
		if got := do(tc.path, tc.token); got != tc.want {
			t.Errorf("profiling listener, %s with %q: %d, want %d", tc.path, tc.token, got, tc.want)
		}
	}
	none := serveProfiles(t, "", nil, quietLog())
	for _, tok := range []string{"", "m-tok", "anything"} {
		for _, p := range []string{"/debug/pprof/heap", "/debug/pprof/profile?seconds=1", "/debug/pprof/trace?seconds=1", "/debug/pprof/"} {
			if got := none(p, tok); got != http.StatusForbidden {
				t.Errorf("no profiling token, %s with %q: %d, want 403", p, tok, got)
			}
		}
	}
}

// A listener that is not loopback needs a token to start; loopback does not (it answers 403 to everything).
func TestProfilingListenerRefusesToStartOpenOnTheNetwork(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for _, addr := range []string{"0.0.0.0:0", ":0", "10.1.2.3:9103", "[::]:0", "example.com:9103"} {
		s := profiling.Defaults()
		s.Listen = addr
		err := startProfiling(ctx, s, "", "", nil, quietLog())
		if err == nil || !strings.Contains(err.Error(), "not a loopback address") || !strings.Contains(err.Error(), "LAUNCHWAY_PROFILING_TOKEN") {
			t.Errorf("%s with no token: err = %v, want a refusal naming the token variable", addr, err)
		}
	}
	for _, addr := range []string{"127.0.0.1:0", "localhost:0", "[::1]:0"} {
		s := profiling.Defaults()
		s.Listen = addr
		if err := startProfiling(ctx, s, "", "", nil, quietLog()); err != nil {
			t.Errorf("%s with no token must start: %v", addr, err)
		}
	}
	s := profiling.Defaults()
	s.Listen = "0.0.0.0:0"
	if err := startProfiling(ctx, s, "tok", "", nil, quietLog()); err != nil {
		t.Errorf("non-loopback with a token must start: %v", err)
	}
	s.Enabled = false
	if err := startProfiling(ctx, s, "", "", nil, quietLog()); err != nil {
		t.Errorf("switched off: %v", err)
	}
}

// A profile that begins is recorded twice, before and after; a refused or failed audit write refuses the profile.
func TestProfileAuditEntriesAndFailClosed(t *testing.T) {
	var mu sync.Mutex
	var written []engine.AuditEntry
	entries := func() []engine.AuditEntry {
		mu.Lock()
		defer mu.Unlock()
		return append([]engine.AuditEntry(nil), written...)
	}
	h := serveProfiles(t, "p", func(a engine.AuditEntry) error { mu.Lock(); written = append(written, a); mu.Unlock(); return nil }, quietLog())
	if h("/debug/pprof/heap", "p") != 200 || h("/debug/pprof/profile?seconds=9999", "p") != 400 {
		t.Fatal("unexpected answers")
	}
	// The end entry is written just after the response is complete.
	for i := 0; i < 100 && len(entries()) < 2; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	got := entries()
	if len(got) != 2 || got[0].Action != "profile.start" || got[0].Target != "heap" || got[1].Action != "profile.end" || got[1].Detail != "completed" || got[1].Outcome != "ok" {
		t.Fatalf("entries = %+v, want one start and one end for the heap profile and none for the refused request", got)
	}

	if !strings.Contains(got[0].Source, "via profiling listener 127.0.0.1:") {
		t.Errorf("the entry must say which listener was used: source %q", got[0].Source)
	}
	failing := serveProfiles(t, "p", func(engine.AuditEntry) error { return errors.New("database is read-only") }, quietLog())
	for _, p := range []string{"/debug/pprof/heap", "/debug/pprof/profile?seconds=1"} {
		if code := failing(p, "p"); code != http.StatusServiceUnavailable {
			t.Errorf("%s with a failing audit log: %d, want 503", p, code)
		}
	}
}

// The log of a refused request holds the address and the route and never the token that was presented.
func TestRefusalLogHoldsNoToken(t *testing.T) {
	var buf bytes.Buffer
	h := serveProfiles(t, "right-token", nil, slog.New(slog.NewTextHandler(&buf, nil)))
	for i := 0; i < 5; i++ {
		h("/debug/pprof/heap", "guess-secret-123")
	}
	out := buf.String()
	if !strings.Contains(out, "level=WARN") || !strings.Contains(out, "refused") {
		t.Fatalf("no warning logged:\n%s", out)
	}
	for _, secret := range []string{"guess-secret-123", "right-token"} {
		if strings.Contains(out, secret) {
			t.Errorf("the log holds %q:\n%s", secret, out)
		}
	}
	if n := strings.Count(out, "level=WARN"); n != 1 {
		t.Errorf("%d warnings for 5 refusals in a row, want the first only:\n%s", n, out)
	}
}

// A Runner refuses to start on a bad LAUNCHWAY_PROFILING_* value, naming the variable, as a server does, and on a
// profiling address that is not loopback with no token.
func TestRunnerRefusesABadProfilingValue(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	t.Setenv("LAUNCHWAY_PROFILING_TOKEN", "")
	t.Setenv("LAUNCHWAY_PROFILING_MAX_SECONDS", "banana")
	err := startRunnerMetrics(ctx, &runnerOptions{ProfileListen: "127.0.0.1:0"})
	if err == nil || !strings.Contains(err.Error(), "LAUNCHWAY_PROFILING_MAX_SECONDS") {
		t.Fatalf("err = %v, want a refusal naming the variable", err)
	}
	t.Setenv("LAUNCHWAY_PROFILING_MAX_SECONDS", "")
	if err := startRunnerMetrics(ctx, &runnerOptions{ProfileListen: "127.0.0.1:0"}); err != nil {
		t.Errorf("good settings: %v", err)
	}
	err = startRunnerMetrics(ctx, &runnerOptions{ProfileListen: "0.0.0.0:0"})
	if err == nil || !strings.Contains(err.Error(), "not a loopback address") {
		t.Errorf("non-loopback with no token: err = %v, want a refusal", err)
	}
	t.Setenv("LAUNCHWAY_PROFILING_LISTEN", "nonsense")
	if err := startRunnerMetrics(ctx, &runnerOptions{}); err == nil || !strings.Contains(err.Error(), "LAUNCHWAY_PROFILING_LISTEN") {
		t.Errorf("a bad address in the environment: err = %v, want a refusal naming the variable", err)
	}
}

// A token of only blanks is no token: an open address with one refuses to start, in a Runner too.
func TestBlankTokenDoesNotLetAnOpenListenerStart(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := profiling.Defaults()
	s.Listen = "0.0.0.0:0"
	if err := startProfiling(ctx, s, " ", "", nil, quietLog()); err == nil || !strings.Contains(err.Error(), "not a loopback address") {
		t.Errorf("a blank token: err = %v", err)
	}
	t.Setenv("LAUNCHWAY_PROFILING_TOKEN", " ")
	t.Setenv("LAUNCHWAY_PROFILING_MAX_SECONDS", "")
	if err := startRunnerMetrics(ctx, &runnerOptions{ProfileListen: "0.0.0.0:0"}); err == nil || !strings.Contains(err.Error(), "not a loopback address") {
		t.Errorf("a Runner with LAUNCHWAY_PROFILING_TOKEN=\" \": err = %v", err)
	}
}

// The same token for both is allowed but warned about, without printing it.
func TestSameTokenForBothIsWarnedAbout(t *testing.T) {
	var buf bytes.Buffer
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	s := profiling.Defaults()
	s.Listen = "127.0.0.1:0"
	if err := startProfiling(ctx, s, "shared-secret", " shared-secret\n", nil, slog.New(slog.NewTextHandler(&buf, nil))); err != nil {
		t.Fatal(err)
	}
	if out := buf.String(); !strings.Contains(out, "level=WARN") || !strings.Contains(out, "same as the metrics token") || strings.Contains(out, "shared-secret") {
		t.Errorf("log:\n%s", out)
	}
	buf.Reset()
	if err := startProfiling(ctx, s, "one", "two", nil, slog.New(slog.NewTextHandler(&buf, nil))); err != nil || strings.Contains(buf.String(), "same as") {
		t.Errorf("different tokens must not warn: %v\n%s", err, buf.String())
	}
}

// What the metrics listener, wired by the server and by the Runner, serves: the metrics with the metrics token, no
// profile route at all, and never the profiling token. These run without the binary, so `go test -short` has them.
func TestMetricsListenerWiringServesNoProfileAndIgnoresTheProfilingToken(t *testing.T) {
	check := func(t *testing.T, addr string) {
		t.Helper()
		for _, tc := range []struct {
			path, token string
			want        int
		}{
			{"/metrics", "m-tok", 200},
			{"/metrics", "p-tok", 401},
			{"/debug/pprof/heap", "p-tok", 404},
			{"/debug/pprof/heap", "m-tok", 404},
			{"/debug/pprof/profile?seconds=1", "p-tok", 404},
			{"/debug/pprof/", "p-tok", 404},
		} {
			req, _ := http.NewRequest(http.MethodGet, "http://"+addr+tc.path, nil)
			req.Header.Set("Authorization", "Bearer "+tc.token)
			var resp *http.Response
			var err error
			for i := 0; i < 50; i++ { // the listener starts in the background
				if resp, err = http.DefaultClient.Do(req); err == nil {
					break
				}
				time.Sleep(50 * time.Millisecond)
			}
			if err != nil {
				t.Fatal(err)
			}
			resp.Body.Close()
			if resp.StatusCode != tc.want {
				t.Errorf("%s with %q: %d, want %d", tc.path, tc.token, resp.StatusCode, tc.want)
			}
		}
	}
	free := func() string {
		ln, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		defer ln.Close()
		return ln.Addr().String()
	}
	t.Setenv("LAUNCHWAY_METRICS_TOKEN", "m-tok")
	t.Setenv("LAUNCHWAY_PROFILING_TOKEN", "p-tok")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	cfg := &config.Config{Data: t.TempDir()}
	cfg.Observability.Metrics.Listen = free()
	startMetrics(ctx, cfg, nil, "test", quietLog())
	check(t, cfg.Observability.Metrics.Listen)

	addr := free()
	t.Setenv("LAUNCHWAY_PROFILING_LISTEN", free())
	if err := startRunnerMetrics(ctx, &runnerOptions{MetricsListen: addr}); err != nil {
		t.Fatal(err)
	}
	check(t, addr)
}
