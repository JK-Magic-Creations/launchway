//go:build runtime

// These tests run steps in a real container runtime. They are built only with the tag runtime, so the lane without a runtime does
// not compile them, and they fail when no socket answers, since a test never passes by not running: start one with
// `podman system service --time=0 unix://$XDG_RUNTIME_DIR/podman/podman.sock` or use /var/run/docker.sock, then
// `go test -tags runtime ./station/container/`.

package container_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// alpine is the image of the runtime tests. Its digest is taken from the runtime by Pull, so no test names a digest it did not see.
const alpine = "public.ecr.aws/docker/library/alpine:latest"

// runtimeSocket returns the runtime and the socket of the first one that answers: podman's rootless socket, then Docker's.
func runtimeSocket(t *testing.T) (string, string) {
	t.Helper()
	candidates := []struct{ runtime, path string }{
		{"podman", "/run/user/" + strconv.Itoa(os.Getuid()) + "/podman/podman.sock"},
		{"docker", "/var/run/docker.sock"},
	}
	only := os.Getenv("LAUNCHWAY_TEST_RUNTIME") // docker or podman, on a machine with both
	for _, c := range candidates {
		if only != "" && only != c.runtime {
			continue
		}
		conn, err := (&net.Dialer{Timeout: time.Second}).DialContext(t.Context(), "unix", c.path)
		if err == nil {
			if cerr := conn.Close(); cerr != nil {
				t.Fatal(cerr)
			}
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
	s := agent.Step{Image: localAlpine(t), Commands: commands, Workspace: workspace, Timeout: timeout}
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

// A step that is stopped can clean up: its script, waiting for a command of its own, traps the TERM, writes a file and ends, well within the
// grace. A step that ignores it is killed after the grace.
func TestRealStepThatIsStoppedCanCleanUp(t *testing.T) {
	rt, sock := runtimeSocket(t)
	e, err := container.New(container.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute, StopGrace: 20 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	ws, began := t.TempDir(), time.Now()
	out, stdout, _ := runStep(t, e, ws, 3*time.Second, "trap 'echo cleaned; echo done > /workspace/end; exit 4' TERM", "sleep 50", "echo never")
	if !out.TimedOut || out.Exit != 4 || stdout != "cleaned\n" || time.Since(began) > 20*time.Second {
		t.Errorf("outcome %+v after %s, stdout %q", out, time.Since(began), stdout)
	}
	if _, err = os.Stat(ws + "/end"); err != nil {
		t.Error(err)
	}
	if e, err = container.New(container.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute, StopGrace: 2 * time.Second}); err != nil {
		t.Fatal(err)
	}
	if out, _, _ = runStep(t, e, t.TempDir(), 2*time.Second, "trap '' TERM", "sleep 50"); !out.TimedOut || out.Exit != 137 {
		t.Errorf("a step that ignores TERM: %+v", out)
	}
}

// shells are images whose /bin/sh is a different program each: dash, busybox and bash. A stop is written in the shell of the step's image, and
// they do not agree on how a signal is sent.
var shells = map[string]string{
	"dash":    "docker.io/library/debian:trixie-slim",
	"busybox": alpine,
	"bash":    "docker.io/rockylinux/rockylinux:9-minimal",
}

// stopReal runs commands in an image, has the step stopped once its first output has come, and gives how it ended, its output and how long
// it took from the stop.
func stopReal(t *testing.T, image string, grace time.Duration, commands ...string) (agent.Outcome, string, time.Duration) {
	t.Helper()
	rt, sock := runtimeSocket(t)
	var log bytes.Buffer
	e, err := container.New(container.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute, StopGrace: grace, Log: slog.New(slog.NewTextHandler(&log, nil))})
	if err != nil {
		t.Fatal(err)
	}
	digest, err := e.Pull(t.Context(), image)
	if err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	s := agent.Step{Image: image[:strings.LastIndex(image, ":")] + "@" + digest, Commands: commands, Workspace: t.TempDir(), Stop: stop}
	stdout := &firstOutput{then: func() { close(stop) }}
	out, err := e.Run(t.Context(), stdout, io.Discard, s)
	if err != nil {
		t.Fatal(err)
	}
	if log.Len() > 0 {
		t.Errorf("the Station's log: %s", log.String())
	}
	return out, stdout.text.String(), time.Since(stdout.at)
}

// firstOutput keeps what is written and calls then once, at the first write.
type firstOutput struct {
	text bytes.Buffer
	then func()
	at   time.Time
}

func (f *firstOutput) Write(p []byte) (int, error) {
	if f.at.IsZero() {
		f.at = time.Now()
		f.then()
	}
	return f.text.Write(p)
}

// A tool that is stopped has the time it was given to clean up, in the shell of every image: the TERM reaches it, and the container goes on
// when the shell that started it, which ends at once on the TERM, is gone. The step has the status that shell ended with.
func TestRealToolThatIsStoppedFinishesItsCleanUp(t *testing.T) {
	tool := `/bin/sh -c "trap 'sleep 2; echo cleaned; exit 0' TERM; echo began; while :; do sleep 0.1; done"`
	for name, image := range shells {
		t.Run(name, func(t *testing.T) {
			out, stdout, took := stopReal(t, image, 20*time.Second, tool, "echo never")
			if !out.Canceled || out.Exit != 143 || stdout != "began\ncleaned\n" || took > 15*time.Second {
				t.Errorf("a tool of a script of two commands: %+v after %s, stdout %q", out, took, stdout)
			}
			out, stdout, took = stopReal(t, image, 20*time.Second, "exec "+tool)
			if !out.Canceled || out.Exit != 0 || stdout != "began\ncleaned\n" || took > 15*time.Second {
				t.Errorf("a tool that is the whole script: %+v after %s, stdout %q", out, took, stdout)
			}
			if out, _, took = stopReal(t, image, 2*time.Second, "trap '' TERM", "echo began", "sleep 50"); !out.Canceled || out.Exit != 137 || took > 15*time.Second {
				t.Errorf("a step that ignores TERM: %+v after %s", out, took)
			}
		})
	}
}

// A step that ends by itself does not wait for what it left running in the background.
func TestRealStepThatEndsLeavesItsBackgroundBehind(t *testing.T) {
	for name, image := range shells {
		t.Run(name, func(t *testing.T) {
			rt, sock := runtimeSocket(t)
			e, err := container.New(container.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute})
			if err != nil {
				t.Fatal(err)
			}
			if _, err = e.Pull(t.Context(), image); err != nil {
				t.Fatal(err)
			}
			began := time.Now()
			out, err := e.Run(t.Context(), io.Discard, io.Discard, agent.Step{Image: image, Commands: []string{"sleep 40 &", "exit 5"}, Workspace: t.TempDir()})
			if err != nil || out != (agent.Outcome{Exit: 5}) || time.Since(began) > 20*time.Second {
				t.Errorf("outcome %+v, %v after %s", out, err, time.Since(began))
			}
		})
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
	filters, err := json.Marshal(map[string][]string{"label": {"launchway.station.workspace=" + ws}})
	if err != nil {
		t.Fatal(err)
	}
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "http://engine/containers/json?all=1&filters="+url.QueryEscape(string(filters)), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := c.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	var list []map[string]any
	if err := json.NewDecoder(resp.Body).Decode(&list); err != nil {
		t.Fatal(err)
	}
	return len(list)
}

// oneItem is a server for the runtime tests of a shutdown: it hands the agent one item and then no more, and it takes the agent's
// answers as they come.
type oneItem struct {
	item  client.Item
	given bool
}

func (o *oneItem) Claim(ctx context.Context, _, _ int) ([]client.Item, error) {
	if !o.given {
		o.given = true
		return []client.Item{o.item}, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (*oneItem) Renew(context.Context, uuid.UUID, int64) (client.Lease, error) {
	return client.Lease{}, nil
}

func (*oneItem) Finish(context.Context, uuid.UUID, int64, string, string) (bool, error) {
	return false, nil
}

func (*oneItem) Drop(context.Context, uuid.UUID, int64) error { return nil }

func (*oneItem) DropEarlier(context.Context, bool) error { return nil }

func (*oneItem) Release(context.Context, uuid.UUID, int64) error {
	return nil
}

// TestRealStopEndsTheContainerOfARunningStep runs an agent with a step that is running, stops the agent, and checks that the container
// is gone once the agent has returned: the shutdown ended it under its own context.
func TestRealStopEndsTheContainerOfARunningStep(t *testing.T) {
	e := realExecutor(t, 64<<20, time.Minute)
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	if err := os.Mkdir(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	workspaces := filepath.Join(dir, "work")
	item := client.Item{Item: uuid.New(), Kind: "test.step", Subject: uuid.New(), Fence: 1, Attempt: 1, LeaseExpiresAt: clock.Real().Now().Add(time.Hour)}
	plan := func(agent.Work) (agent.Step, error) {
		return agent.Step{Image: alpine, Commands: []string{"touch /workspace/started", "sleep 60"}}, nil
	}
	h := agent.NewStepHandler(e, plan, workspaces, logs)
	a, err := agent.New(agent.Config{Server: &oneItem{item: item}, Clock: clock.Real(), Slots: 1, Grace: 50 * time.Millisecond, Pacer: wait.Real()})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("test.step", h)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	started := filepath.Join(workspaces, item.Item.String(), "started")
	for {
		if _, err := os.Stat(started); err == nil {
			break
		}
		if t.Context().Err() != nil {
			t.Fatal("the step did not start")
		}
		runtime.Gosched()
	}
	a.Stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("the shutdown returned %v", err)
		}
	case <-t.Context().Done():
		t.Fatal("the agent did not return after its stop")
	}
	if n := containersOf(t, filepath.Join(workspaces, item.Item.String())); n != 0 {
		t.Fatalf("%d containers of the stopped step are left", n)
	}
}

// cutOff is a server that hands out one item and then answers no renewal, as one the network does not reach, or says that the lease is lost.
type cutOff struct {
	item     client.Item
	answer   error
	given    atomic.Bool
	reported atomic.Int32
}

func (o *cutOff) Claim(ctx context.Context, _, _ int) ([]client.Item, error) {
	if o.given.CompareAndSwap(false, true) {
		return []client.Item{o.item}, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (o *cutOff) Renew(ctx context.Context, _ uuid.UUID, _ int64) (client.Lease, error) {
	if o.answer != nil {
		return client.Lease{}, o.answer
	}
	<-ctx.Done() // nothing comes back
	return client.Lease{}, ctx.Err()
}

func (o *cutOff) Finish(context.Context, uuid.UUID, int64, string, string) (bool, error) {
	o.reported.Add(1)
	return false, nil
}

func (*cutOff) Drop(context.Context, uuid.UUID, int64) error { return nil }

func (*cutOff) DropEarlier(context.Context, bool) error { return nil }

func (o *cutOff) Release(context.Context, uuid.UUID, int64) error {
	o.reported.Add(1)
	return nil
}

// begunSteps are steps whose work the server has begun, as those of a Flight are: such a one is never handed back.
type begunSteps struct{ *agent.StepHandler }

func (h begunSteps) Handle(ctx context.Context, w agent.Work) (agent.Result, error) {
	res, err := h.StepHandler.Handle(ctx, w)
	res.Started = true
	return res, err
}

// TestRealStepIsEndedWithItsLease: a step that ignores TERM is gone before the lease of a Station that is cut off ends, and at once when the
// server says that the lease is lost or that it no longer knows the Station. Nothing is reported for it.
func TestRealStepIsEndedWithItsLease(t *testing.T) {
	const lease = 24
	for name, c := range map[string]struct {
		answer error
		within time.Duration
		ends   error
	}{
		"cut off":         {nil, lease * time.Second, nil},
		"told it is lost": {&client.Error{Status: http.StatusConflict, Code: "conflict"}, 15 * time.Second, nil},
		"revoked":         {&client.Error{Status: http.StatusUnauthorized, Code: "unauthenticated"}, 20 * time.Second, client.ErrRefused},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			workspaces := filepath.Join(dir, "work")
			srv := &cutOff{answer: c.answer, item: client.Item{Item: uuid.New(), Kind: "test.step", Subject: uuid.New(), Fence: 1, Attempt: 1, LeaseSeconds: lease, RenewInSeconds: 8}}
			e := realExecutor(t, 64<<20, 10*time.Minute)
			if _, err := e.Pull(t.Context(), alpine); err != nil {
				t.Fatal(err)
			}
			plan := func(agent.Work) (agent.Step, error) {
				return agent.Step{Image: alpine, Commands: []string{"trap '' TERM", "touch /workspace/started", "sleep 300"}}, nil
			}
			a, err := agent.New(agent.Config{Server: srv, Clock: clock.Real(), Slots: 1, Grace: time.Second, Pacer: wait.Real()})
			if err != nil {
				t.Fatal(err)
			}
			a.Register("test.step", begunSteps{agent.NewStepHandler(e, plan, workspaces, filepath.Join(dir, "logs"))})
			done := make(chan error, 1)
			began := time.Now()
			go func() { done <- a.Run(t.Context()) }()
			ws := filepath.Join(workspaces, srv.item.Item.String())
			awaitReal(t, "the step to start", began.Add(lease*time.Second), func() bool { _, err := os.Stat(filepath.Join(ws, "started")); return err == nil })
			awaitReal(t, "the container to be gone", began.Add(c.within), func() bool { return containersOf(t, ws) == 0 })
			t.Logf("gone %s after the claim", time.Since(began).Round(time.Second))
			a.Stop()
			if err := <-done; !errors.Is(err, c.ends) || srv.reported.Load() != 0 {
				t.Errorf("the agent ended with %v, and reported %d times", err, srv.reported.Load())
			}
		})
	}
}

// TestRealContainersOfAnEarlierRunAreEnded: a new executor ends the container that another one, as an earlier run of the program, left running.
func TestRealContainersOfAnEarlierRunAreEnded(t *testing.T) {
	workspaces := t.TempDir()
	ws := filepath.Join(workspaces, "one")
	if err := os.Mkdir(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	old := realExecutor(t, 64<<20, 10*time.Minute)
	image := localAlpine(t)
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		// How the step that is taken from under it ends is not what is tested here.
		if _, err := old.Run(t.Context(), io.Discard, io.Discard, agent.Step{Image: image, Commands: []string{"touch /workspace/started", "sleep 300"}, Workspace: ws, Timeout: 5 * time.Minute}); err != nil {
			t.Log(err)
		}
	}()
	limit := time.Now().Add(time.Minute)
	awaitReal(t, "the step to start", limit, func() bool { _, err := os.Stat(filepath.Join(ws, "started")); return err == nil })
	if err := realExecutor(t, 64<<20, time.Minute).EndLeft(t.Context(), filepath.Join(workspaces, "another")); err != nil || containersOf(t, ws) != 1 {
		t.Fatalf("another work directory: %v, %d containers", err, containersOf(t, ws))
	}
	if err := realExecutor(t, 64<<20, time.Minute).EndLeft(t.Context(), workspaces); err != nil {
		t.Fatal(err)
	}
	if n := containersOf(t, ws); n != 0 {
		t.Errorf("%d containers are left", n)
	}
	<-ended
}

// awaitReal waits until a thing is so, at the latest until the time given.
func awaitReal(t *testing.T, what string, limit time.Time, is func() bool) {
	t.Helper()
	for !is() {
		if time.Now().After(limit) {
			t.Fatalf("waited too long for %s", what)
		}
		if err := wait.For(t.Context(), what, 100*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
}

// TestRealOutputIsWhole runs steps against the runtime and counts every byte they print: two hundred MiB printed as fast as the step
// can, both streams at once, a writer slower than the step, and thirty short steps that print just before they end. The images are
// the ones already on the machine once pulled: a registry limits how often it is asked.
func TestRealOutputIsWhole(t *testing.T) {
	image := localAlpine(t)
	run := func(t *testing.T, stdout, stderr io.Writer, commands ...string) {
		t.Helper()
		e := realExecutor(t, 64<<20, 4*time.Minute)
		out, err := e.Run(t.Context(), stdout, stderr, agent.Step{Image: image, Workspace: t.TempDir(), Commands: commands})
		if err != nil || out.Exit != 0 {
			t.Fatalf("outcome %+v, %v", out, err)
		}
	}
	// A line of 100 bytes and its end.
	lines := func(n int) string { return fmt.Sprintf("yes %s | head -n %d", strings.Repeat("0123456789", 10), n) }
	t.Run("200 MiB", func(t *testing.T) {
		const n = 200 << 20 / 101
		var got counter
		run(t, &got, io.Discard, lines(n))
		if got.n != n*101 || got.lines != n {
			t.Errorf("%d bytes and %d lines of %d and %d", got.n, got.lines, n*101, n)
		}
	})
	t.Run("both streams", func(t *testing.T) {
		var stdout, stderr counter
		run(t, &stdout, &stderr, "("+lines(100000)+") & ("+lines(100000)+") >&2; wait")
		if stdout.n != 100000*101 || stderr.n != 100000*101 {
			t.Errorf("stdout %d and stderr %d bytes, want %d each", stdout.n, stderr.n, 100000*101)
		}
	})
	t.Run("a slow writer", func(t *testing.T) {
		got := counter{slow: time.Millisecond}
		run(t, &got, io.Discard, lines(100000))
		if got.n != 100000*101 {
			t.Errorf("%d bytes, want %d", got.n, 100000*101)
		}
	})
	t.Run("30 short steps", func(t *testing.T) {
		for i := range 30 {
			var stdout bytes.Buffer
			run(t, &stdout, io.Discard, "i=0; while [ $i -lt 200 ]; do echo line $i; i=$((i+1)); done", "echo step a ended")
			if got := stdout.String(); strings.Count(got, "\n") != 201 || !strings.HasSuffix(got, "step a ended\n") {
				t.Fatalf("step %d: %d of 201 lines", i, strings.Count(got, "\n"))
			}
		}
	})
}

// counter counts what it is given, and takes slow for each write.
type counter struct {
	n, lines int
	slow     time.Duration
}

func (c *counter) Write(p []byte) (int, error) {
	if c.slow > 0 {
		slow, stop := context.WithTimeout(context.Background(), c.slow)
		defer stop()
		<-slow.Done()
	}
	c.n += len(p)
	c.lines += bytes.Count(p, []byte("\n"))
	return len(p), nil
}

// localAlpine is the image already on the machine, by digest; it is pulled only when it is not there.
func localAlpine(t *testing.T) string {
	t.Helper()
	if local := os.Getenv("LAUNCHWAY_TEST_IMAGE"); local != "" {
		return local
	}
	digest, err := realExecutor(t, 64<<20, time.Minute).Pull(t.Context(), alpine)
	if err != nil {
		t.Fatal(err)
	}
	return "public.ecr.aws/docker/library/alpine@" + digest
}

// An image the runtime holds is given by its digest without a pull, and one it does not hold is asked of its registry.
func TestRealHeldDigestAndAbsentDigest(t *testing.T) {
	e := realExecutor(t, 64<<20, time.Minute)
	held := localAlpine(t)
	digest, err := e.Pull(t.Context(), held)
	if err != nil || !strings.HasSuffix(held, digest) {
		t.Errorf("a held image %s: %q, %v", held, digest, err)
	}
	absent := "registry.invalid/none@sha256:" + strings.Repeat("0", 64)
	if _, err := e.Pull(t.Context(), absent); !errors.Is(err, container.ErrPull) {
		t.Errorf("an image that is nowhere: %v, want ErrPull", err)
	}
}

// The commands of a part of a divided step read its items on standard input, from the file of the workspace that the Station's first line opens for
// all of them. An item with what a shell would act on stays the text it is.
func TestRealCommandsReadTheItemsOfTheirPart(t *testing.T) {
	ws := t.TempDir()
	if err := os.WriteFile(ws+"/part", []byte("a;touch $(echo x)\nb\nc\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	e := realExecutor(t, 64<<20, time.Minute)
	s := agent.Step{Image: localAlpine(t), Workspace: ws, Env: []string{"LAUNCHWAY_PART_FILE=/workspace/part"},
		Commands: []string{`exec <"$LAUNCHWAY_PART_FILE"`, "read -r first", `echo "first $first"`, "cat"}}
	var stdout, stderr bytes.Buffer
	out, err := e.Run(t.Context(), &stdout, &stderr, s)
	if err = errors.Join(err, e.Cleanup(t.Context(), s)); err != nil || out.Exit != 0 || stdout.String() != "first a;touch $(echo x)\nb\nc\n" {
		t.Errorf("%+v, %v: %q, %q", out, err, stdout.String(), stderr.String())
	}
}
