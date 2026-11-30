package main

import (
	"bytes"
	"compress/gzip"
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

// The real binary: profiles are served on the metrics listener with its token, never on the API's address, and
// are refused when the listener has no token.
func TestProfilesAreOnTheMetricsListenerOnly(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the binary")
	}
	dir := t.TempDir()
	bin := filepath.Join(dir, "launchway")
	if out, err := exec.Command("go", "build", "-buildvcs=false", "-o", bin, ".").CombinedOutput(); err != nil {
		t.Fatalf("go build: %v\n%s", err, out)
	}
	start := func(name, token string) (api, metrics string) {
		api, metrics = freeAddr(t), freeAddr(t)
		cfg := filepath.Join(dir, name+".yaml")
		_ = os.WriteFile(cfg, []byte(fmt.Sprintf("listen: %s\ndata: %s\nauth:\n  mode: local\n", api, filepath.Join(dir, name))), 0o600)
		cmd := exec.Command(bin, "server", "--config", cfg)
		cmd.Env = append(os.Environ(), "LAUNCHWAY_METRICS_LISTEN="+metrics, "LAUNCHWAY_METRICS_TOKEN="+token)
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
					return api, metrics
				}
			}
			time.Sleep(200 * time.Millisecond)
		}
		t.Fatal("the server did not start")
		return
	}
	fetch := func(url, token string) (int, []byte) {
		req, _ := http.NewRequest(http.MethodGet, url, nil)
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		r, err := (&http.Client{Timeout: 30 * time.Second}).Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		b, _ := io.ReadAll(r.Body)
		return r.StatusCode, b
	}

	api, metrics := start("with", "s3cret")
	for _, tok := range []string{"", "s3cret"} {
		for _, p := range []string{"/debug/pprof/", "/debug/pprof/heap", "/debug/pprof/profile?seconds=1", "/debug/pprof/cmdline"} {
			if code, _ := fetch("http://"+api+p, tok); code != http.StatusNotFound {
				t.Errorf("the API address answered %d to %s; it must serve no profile", code, p)
			}
		}
	}
	if code, _ := fetch("http://"+metrics+"/debug/pprof/heap", "wrong"); code != http.StatusUnauthorized {
		t.Errorf("wrong token: %d", code)
	}
	code, body := fetch("http://"+metrics+"/debug/pprof/heap", "s3cret")
	if zr, err := gzip.NewReader(bytes.NewReader(body)); code != http.StatusOK || err != nil {
		t.Fatalf("heap with the token: %d, %v", code, err)
	} else if _, err := io.Copy(io.Discard, zr); err != nil {
		t.Fatal(err)
	}
	if code, body := fetch("http://"+metrics+"/debug/pprof/profile?seconds=1", "s3cret"); code != http.StatusOK || len(body) == 0 {
		t.Errorf("cpu profile: %d, %d bytes", code, len(body))
	}

	// The listener cuts a response after 20 seconds; a profile longer than that must arrive whole.
	if !testing.Short() {
		code, body := fetch("http://"+metrics+"/debug/pprof/profile?seconds=22", "s3cret")
		zr, err := gzip.NewReader(bytes.NewReader(body))
		if code != http.StatusOK || err != nil {
			t.Fatalf("22 second profile: %d, %v (%d bytes)", code, err, len(body))
		}
		if _, err := io.Copy(io.Discard, zr); err != nil {
			t.Errorf("a 22 second profile was cut short: %v", err)
		}
	}

	_, metrics2 := start("without", "")
	code, body = fetch("http://"+metrics2+"/debug/pprof/heap", "")
	if code != http.StatusForbidden || !strings.Contains(string(body), "token") {
		t.Errorf("no token configured: %d %q, want 403", code, body)
	}
}
