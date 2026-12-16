//go:build runtime

// These tests run steps in a real container runtime. They are built only with the tag runtime, so the lane without a runtime does
// not compile them, and they fail when no socket answers, since a test never passes by not running: start one with
// `podman system service --time=0 unix://$XDG_RUNTIME_DIR/podman/podman.sock` or use /var/run/docker.sock, then
// `go test -tags runtime ./station/container/`.

package container_test

import (
	"bytes"
	"encoding/json"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// alpine is the image of the runtime tests. Its digest is taken from the runtime by Prepare, so no test names a digest it did not see.
const alpine = "docker.io/library/alpine:latest"

// runtimeSocket returns the runtime and the socket of the first one that answers: podman's rootless socket, then Docker's.
func runtimeSocket(t *testing.T) (string, string) {
	t.Helper()
	candidates := []struct{ runtime, path string }{
		{"podman", "/run/user/" + strconv.Itoa(os.Getuid()) + "/podman/podman.sock"},
		{"docker", "/var/run/docker.sock"},
	}
	for _, c := range candidates {
		conn, err := net.DialTimeout("unix", c.path, time.Second)
		if err == nil {
			_ = conn.Close()
			return c.runtime, c.path
		}
	}
	t.Fatal("no container runtime answers: start podman's socket (podman system service --time=0 unix://$XDG_RUNTIME_DIR/podman/podman.sock) or run Docker")
	return "", ""
}

// realExecutor makes an executor on the runtime that answers, with the limits given and the default poll window.
func realExecutor(t *testing.T, memory int64, maxTimeout time.Duration) *container.Executor {
	t.Helper()
	return realExecutorPolling(t, memory, maxTimeout, 0)
}

// realExecutorPolling is realExecutor with a poll window of the given length (zero is the default).
func realExecutorPolling(t *testing.T, memory int64, maxTimeout, poll time.Duration) *container.Executor {
	t.Helper()
	rt, sock := runtimeSocket(t)
	e, err := container.New(container.Config{Runtime: rt, Socket: sock, MemoryBytes: memory, CPUs: 0.5, MaxTimeout: maxTimeout, Poll: poll})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// runStep prepares the image and runs a step of the given commands in a workspace of its own, and returns the outcome and the output.
func runStep(t *testing.T, e *container.Executor, workspace string, timeout time.Duration, commands ...string) (agent.Outcome, string, string) {
	t.Helper()
	digest, err := e.Pull(t.Context(), alpine)
	if err != nil {
		t.Fatal(err)
	}
	s := agent.Step{Image: "docker.io/library/alpine@" + digest, Commands: commands, Workspace: workspace, Timeout: timeout, Lifetime: t.Context()}
	var stdout, stderr bytes.Buffer
	out, err := e.Run(t.Context(), &stdout, &stderr, s)
	if err != nil {
		t.Fatal(err)
	}
	if err := e.Cleanup(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	return out, stdout.String(), stderr.String()
}

// TestRealEchoHasItsOutputAndExitZero runs `echo hi` in the image and checks the output and the exit status.
func TestRealEchoHasItsOutputAndExitZero(t *testing.T) {
	e := realExecutor(t, 64<<20, time.Minute)
	out, stdout, _ := runStep(t, e, t.TempDir(), 0, "echo hi")
	if out.Exit != 0 || out.OOM || out.TimedOut || stdout != "hi\n" {
		t.Fatalf("outcome %+v, stdout %q", out, stdout)
	}
}

// TestRealStepLongerThanOnePollCompletes runs a step that outlasts the poll window, so its wait and its output are asked for again, and
// checks that the output arrives once and the exit status is the outcome.
func TestRealStepLongerThanOnePollCompletes(t *testing.T) {
	e := realExecutorPolling(t, 64<<20, time.Minute, time.Second)
	out, stdout, _ := runStep(t, e, t.TempDir(), 0, "sleep 3", "echo late")
	if out.Exit != 0 || out.TimedOut || stdout != "late\n" {
		t.Fatalf("outcome %+v, stdout %q", out, stdout)
	}
}

// TestRealExitStatusIsReported runs a command that exits 7 and checks the exit status is the outcome.
func TestRealExitStatusIsReported(t *testing.T) {
	e := realExecutor(t, 64<<20, time.Minute)
	out, _, _ := runStep(t, e, t.TempDir(), 0, "exit 7")
	if out.Exit != 7 {
		t.Fatalf("exit %d, want 7", out.Exit)
	}
}

// TestRealOutOfMemoryIsOOM runs a command that holds more memory than the step's limit and checks the step is reported as out of memory.
func TestRealOutOfMemoryIsOOM(t *testing.T) {
	e := realExecutor(t, 6<<20, time.Minute)
	out, _, _ := runStep(t, e, t.TempDir(), 0, "x=$(head -c 200000000 /dev/zero | tr '\\0' a); echo ${#x}")
	if !out.OOM || out.Exit != 137 {
		t.Fatalf("outcome %+v, want out of memory with exit 137", out)
	}
}

// TestRealTimeoutKillsTheStep runs a command that sleeps past the step's timeout and checks that the step is timed out and killed.
func TestRealTimeoutKillsTheStep(t *testing.T) {
	e := realExecutor(t, 64<<20, time.Minute)
	out, _, _ := runStep(t, e, t.TempDir(), 2*time.Second, "sleep 60")
	if !out.TimedOut {
		t.Fatalf("outcome %+v, want timed out", out)
	}
}

// TestRealWorkspaceFileIsVisibleInTheStep writes a file into the workspace and checks the step reads it.
func TestRealWorkspaceFileIsVisibleInTheStep(t *testing.T) {
	e := realExecutor(t, 64<<20, time.Minute)
	ws := t.TempDir()
	if err := os.WriteFile(filepath.Join(ws, "in.txt"), []byte("from the station\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, stdout, stderr := runStep(t, e, ws, 0, "cat /workspace/in.txt")
	if stdout != "from the station\n" {
		t.Fatalf("the step read %q, stderr %q", stdout, stderr)
	}
}

// TestRealNoHostPathIsVisibleOutsideTheWorkspace checks that a file beside the workspace, on the Station's disk, cannot be seen from the
// step: the workspace is the only mount.
func TestRealNoHostPathIsVisibleOutsideTheWorkspace(t *testing.T) {
	e := realExecutor(t, 64<<20, time.Minute)
	parent := t.TempDir()
	sentinel := filepath.Join(parent, "outside.txt")
	if err := os.WriteFile(sentinel, []byte("secret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	ws := filepath.Join(parent, "workspace")
	if err := os.Mkdir(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	_, stdout, _ := runStep(t, e, ws, 0, "test -e "+sentinel+" && echo visible || echo absent", "test -e /var/home && echo visible || echo absent")
	if strings.Count(stdout, "absent") != 2 || strings.Contains(stdout, "visible") {
		t.Fatalf("the step saw host paths: %q", stdout)
	}
}

// TestRealCleanupRemovesTheContainer runs a step, cleans it up and checks no container of its workspace is left.
func TestRealCleanupRemovesTheContainer(t *testing.T) {
	e := realExecutor(t, 64<<20, time.Minute)
	ws := t.TempDir()
	runStep(t, e, ws, 0, "echo done")
	if n := containersOf(t, ws); n != 0 {
		t.Fatalf("%d containers of the workspace are left after cleanup", n)
	}
}

// containersOf counts the containers, stopped or not, that the executor made for a workspace, by asking the runtime directly.
func containersOf(t *testing.T, ws string) int {
	t.Helper()
	_, sock := runtimeSocket(t)
	c, err := httpclient.New(time.Minute, httpclient.WithUnixSocket(sock))
	if err != nil {
		t.Fatal(err)
	}
	filters, _ := json.Marshal(map[string][]string{"label": {"launchway.station.workspace=" + ws}})
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://engine/containers/json?all=1&filters="+url.QueryEscape(string(filters)), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = resp.Body.Close() }()
	var list []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	return len(list)
}
