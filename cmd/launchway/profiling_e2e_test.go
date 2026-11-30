package main

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().String()
}

func buildServer(t *testing.T, dir string) string {
	t.Helper()
	bin := filepath.Join(dir, "launchway")
	if out, err := exec.Command("go", "build", "-buildvcs=false", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	return bin
}

// startWith starts a server with the given sign-in mode, metrics token and profiling token, and returns the API
// address, the metrics address and the profiling address once all answer.
func startWith(t *testing.T, bin, dir, name, authMode, metricsToken, profilingToken string) (api, metrics, profile string) {
	t.Helper()
	api, metrics, profile = freeAddr(t), freeAddr(t), freeAddr(t)
	cfg := filepath.Join(dir, name+".yaml")
	_ = os.WriteFile(cfg, []byte(fmt.Sprintf("listen: %s\ndata: %s\nauth:\n  mode: %s\n", api, filepath.Join(dir, name), authMode)), 0o600)
	cmd := exec.Command(bin, "server", "--config", cfg)
	cmd.Env = append(os.Environ(), "LAUNCHWAY_METRICS_LISTEN="+metrics, "LAUNCHWAY_METRICS_TOKEN="+metricsToken, "LAUNCHWAY_PROFILING_TOKEN="+profilingToken, "LAUNCHWAY_PROFILING_LISTEN="+profile, "LAUNCHWAY_PROFILING_MIN_INTERVAL_SECONDS=0")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cmd.Process.Signal(syscall.SIGTERM); _, _ = cmd.Process.Wait() })
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		if r, err := http.Get("http://" + api + "/"); err == nil {
			r.Body.Close()
			if r, err := http.Get("http://" + metrics + "/nothing"); err == nil {
				r.Body.Close()
				if r, err := http.Get("http://" + profile + "/nothing"); err == nil {
					r.Body.Close()
					return api, metrics, profile
				}
			}
		}
		time.Sleep(200 * time.Millisecond)
	}
	t.Fatal("the server did not start")
	return
}

func fetchWith(t *testing.T, url, token string) (int, []byte) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, url, nil)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	r, err := (&http.Client{Timeout: 40 * time.Second}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Body.Close()
	b, _ := io.ReadAll(r.Body)
	return r.StatusCode, b
}

func wholeGzip(t *testing.T, what string, code int, body []byte) {
	t.Helper()
	zr, err := gzip.NewReader(bytes.NewReader(body))
	if code != http.StatusOK || err != nil {
		t.Fatalf("%s: %d, %v (%d bytes)", what, code, err, len(body))
	}
	if _, err := io.Copy(io.Discard, zr); err != nil {
		t.Errorf("%s was cut short: %v", what, err)
	}
}

// The real binary: profiles are served on a listener of their own with the profiling token, never on the API's
// address, never on the metrics listener, never with the metrics token, and are refused when no profiling token is set.
func TestProfilesAreOnTheirOwnListenerOnly(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	dir := t.TempDir()
	bin := buildServer(t, dir)

	api, metrics, profile := startWith(t, bin, dir, "with", "local", "metrics-tok", "profile-tok")
	paths := []string{"/debug/pprof/", "/debug/pprof/heap", "/debug/pprof/profile?seconds=1", "/debug/pprof/cmdline"}
	for _, tok := range []string{"", "profile-tok", "metrics-tok"} {
		for _, p := range paths {
			if code, _ := fetchWith(t, "http://"+api+p, tok); code != http.StatusNotFound {
				t.Errorf("the API address answered %d to %s; it must serve no profile", code, p)
			}
			if code, _ := fetchWith(t, "http://"+metrics+p, tok); code != http.StatusNotFound {
				t.Errorf("the metrics listener answered %d to %s; it must serve no profile", code, p)
			}
		}
	}
	if code, _ := fetchWith(t, "http://"+profile+"/debug/pprof/heap", "wrong"); code != http.StatusUnauthorized {
		t.Errorf("wrong token: %d", code)
	}
	if code, _ := fetchWith(t, "http://"+profile+"/debug/pprof/heap", "metrics-tok"); code != http.StatusUnauthorized {
		t.Errorf("the metrics token must not open a profile: %d", code)
	}
	if code, _ := fetchWith(t, "http://"+metrics+"/metrics", "profile-tok"); code != http.StatusUnauthorized {
		t.Errorf("the profiling token must not open the metrics: %d", code)
	}
	if code, _ := fetchWith(t, "http://"+metrics+"/metrics", "metrics-tok"); code != http.StatusOK {
		t.Errorf("the metrics token must still open the metrics: %d", code)
	}
	code, body := fetchWith(t, "http://"+profile+"/debug/pprof/heap", "profile-tok")
	wholeGzip(t, "heap", code, body)
	code, body = fetchWith(t, "http://"+profile+"/debug/pprof/profile?seconds=1", "profile-tok")
	wholeGzip(t, "cpu profile", code, body)
	// A listener's write timeout cuts a response after 20 to 30 seconds; a profile longer than that must arrive whole.
	code, body = fetchWith(t, "http://"+profile+"/debug/pprof/profile?seconds=32", "profile-tok")
	wholeGzip(t, "32 second profile", code, body)

	// A metrics token alone opens no profile: no profiling token means 403, whatever is sent.
	_, _, profile2 := startWith(t, bin, dir, "without", "local", "metrics-tok", "")
	for _, tok := range []string{"", "metrics-tok"} {
		code, body := fetchWith(t, "http://"+profile2+"/debug/pprof/heap", tok)
		if code != http.StatusForbidden || !strings.Contains(string(body), "profiling token") {
			t.Errorf("no profiling token, sent %q: %d %q, want 403", tok, code, body)
		}
	}
}

// The server refuses to start with a profiling address that is not loopback and no profiling token.
func TestServerRefusesAnOpenProfilingListener(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	dir := t.TempDir()
	bin := buildServer(t, dir)
	cfg := filepath.Join(dir, "c.yaml")
	_ = os.WriteFile(cfg, []byte(fmt.Sprintf("listen: %s\ndata: %s\nauth:\n  mode: none\nobservability:\n  profiling:\n    listen: 0.0.0.0:9103\n", freeAddr(t), filepath.Join(dir, "d"))), 0o600)
	cmd := exec.Command(bin, "server", "--config", cfg)
	cmd.Env = append(os.Environ(), "LAUNCHWAY_PROFILING_TOKEN=")
	out, err := cmd.CombinedOutput()
	if err == nil || !strings.Contains(string(out), "not a loopback address") || !strings.Contains(string(out), "LAUNCHWAY_PROFILING_TOKEN") {
		t.Fatalf("err = %v, output:\n%s\nwant a refusal to start that names the token", err, out)
	}
}

// Taking a profile writes two audit entries: profile.start before it begins and profile.end saying how it ended.
func TestTakingAProfileIsInTheAuditLog(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	dir := t.TempDir()
	bin := buildServer(t, dir)
	api, _, profile := startWith(t, bin, dir, "audit", "none", "", "profile-tok")
	code, body := fetchWith(t, "http://"+profile+"/debug/pprof/heap", "profile-tok")
	wholeGzip(t, "heap", code, body)
	if code, _ := fetchWith(t, "http://"+profile+"/debug/pprof/profile?seconds=1", "profile-tok"); code != http.StatusOK {
		t.Fatalf("cpu profile: %d", code)
	}
	// Refused and malformed requests leave no entry that reads as a taken profile.
	fetchWith(t, "http://"+profile+"/debug/pprof/profile?seconds=9999", "profile-tok")
	fetchWith(t, "http://"+profile+"/debug/pprof/heap", "wrong")

	entries := func(action string) []map[string]any {
		code, b := fetchWith(t, "http://"+api+"/api/v1/audit?action="+action, "")
		if code != http.StatusOK {
			t.Fatalf("audit query %s: %d %s", action, code, b)
		}
		var out struct{ Entries []map[string]any }
		if err := json.Unmarshal(b, &out); err != nil {
			t.Fatal(err)
		}
		return out.Entries
	}
	starts, ends := entries("profile.start"), entries("profile.end")
	if len(starts) != 2 || len(ends) != 2 {
		t.Fatalf("want 2 starts and 2 ends (heap and cpu), got %d and %d: %v %v", len(starts), len(ends), starts, ends)
	}
	targets := map[string]bool{}
	for _, e := range ends {
		targets[fmt.Sprint(e["target"])] = true
		if e["outcome"] != "ok" || e["detail"] != "completed" || e["user"] != "profiling token" {
			t.Errorf("end entry = %v", e)
		}
	}
	if !targets["heap"] || !targets["profile"] {
		t.Errorf("end entries are for %v, want heap and profile", targets)
	}
	for _, e := range starts {
		if e["outcome"] != "ok" || !strings.Contains(fmt.Sprint(e["source"]), "via profiling listener "+profile) {
			t.Errorf("start entry = %v", e)
		}
	}
}
