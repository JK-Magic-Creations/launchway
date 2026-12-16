package container_test

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// fakeEngine answers the calls of the executor the way a container runtime's API does, on a unix socket. Each container runs the exit
// status it was given, or waits to be killed when hang is set; its output is the stdout and stderr it was given.
type fakeEngine struct {
	mu         sync.Mutex
	socket     string
	creates    []map[string]any
	deletes    []url.Values
	kills      int
	containers map[string]*fakeContainer
	digests    []string
	nextID     int
	// pullErr is the message of a pull whose image is refused. started gets a value for each container started.
	pullErr string
	started chan struct{}
	// exit, stdout, stderr and hang are what the next container to be created does.
	exit           int
	stdout, stderr string
	hang           bool
}

type fakeContainer struct {
	id      string
	labels  map[string]string
	exit    int
	hang    bool
	stdout  string
	stderr  string
	killed  chan struct{}
	ended   bool
	deleted bool
}

// newFakeEngine serves a fake engine on a unix socket in a short directory, and returns it with its socket path.
func newFakeEngine(t *testing.T) *fakeEngine {
	t.Helper()
	dir, err := os.MkdirTemp("", "eng")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	f := &fakeEngine{socket: filepath.Join(dir, "engine.sock"), containers: map[string]*fakeContainer{}, digests: []string{"docker.io/library/alpine@sha256:1111"}, started: make(chan struct{}, 16)}
	l, err := net.Listen("unix", f.socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: f}
	go func() { _ = srv.Serve(l) }()
	t.Cleanup(func() { _ = srv.Close() })
	return f
}

func (f *fakeEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := r.URL.Path
	switch {
	case r.Method == http.MethodPost && p == "/images/create":
		f.pull(w, r)
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/images/") && strings.HasSuffix(p, "/json"):
		writeJSON(w, map[string]any{"RepoDigests": f.digests})
	case r.Method == http.MethodPost && p == "/containers/create":
		f.create(w, r)
	case r.Method == http.MethodGet && p == "/containers/json":
		f.list(w, r)
	case strings.HasPrefix(p, "/containers/"):
		id, action, _ := strings.Cut(strings.TrimPrefix(p, "/containers/"), "/")
		f.container(w, r, id, action)
	default:
		http.Error(w, "no route "+r.Method+" "+p, http.StatusNotFound)
	}
}

func (f *fakeEngine) pull(w http.ResponseWriter, r *http.Request) {
	if f.pullErr != "" {
		_ = json.NewEncoder(w).Encode(map[string]string{"error": f.pullErr})
		return
	}
	_ = json.NewEncoder(w).Encode(map[string]string{"status": "Pulled " + r.URL.Query().Get("fromImage")})
}

func (f *fakeEngine) create(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	_ = json.NewDecoder(r.Body).Decode(&body)
	f.creates = append(f.creates, body)
	f.nextID++
	id := fmt.Sprintf("c%d", f.nextID)
	labels := map[string]string{}
	if l, ok := body["Labels"].(map[string]any); ok {
		for k, v := range l {
			labels[k], _ = v.(string)
		}
	}
	f.containers[id] = &fakeContainer{id: id, labels: labels, exit: f.exit, hang: f.hang, stdout: f.stdout, stderr: f.stderr, killed: make(chan struct{})}
	w.WriteHeader(http.StatusCreated)
	writeJSON(w, map[string]any{"Id": id})
}

func (f *fakeEngine) list(w http.ResponseWriter, r *http.Request) {
	var filters map[string][]string
	_ = json.Unmarshal([]byte(r.URL.Query().Get("filters")), &filters)
	out := []map[string]string{}
	for _, c := range f.containers {
		if c.deleted {
			continue
		}
		for _, want := range filters["label"] {
			k, v, _ := strings.Cut(want, "=")
			if c.labels[k] == v {
				out = append(out, map[string]string{"Id": c.id})
			}
		}
	}
	writeJSON(w, out)
}

func (f *fakeEngine) container(w http.ResponseWriter, r *http.Request, id, action string) {
	c, ok := f.containers[id]
	if !ok {
		http.Error(w, "no such container", http.StatusNotFound)
		return
	}
	switch {
	case r.Method == http.MethodPost && action == "start":
		w.WriteHeader(http.StatusNoContent)
		f.started <- struct{}{}
	case r.Method == http.MethodPost && action == "kill":
		f.kills++
		if !c.ended {
			c.ended = true
			close(c.killed)
		}
		w.WriteHeader(http.StatusNoContent)
	case r.Method == http.MethodPost && action == "wait":
		code := c.exit
		if c.hang {
			f.mu.Unlock()
			<-c.killed
			f.mu.Lock()
			code = oomStatus
		}
		writeJSON(w, map[string]any{"StatusCode": code, "Error": nil})
	case r.Method == http.MethodGet && action == "logs":
		var buf bytes.Buffer
		frame(&buf, 1, c.stdout)
		frame(&buf, 2, c.stderr)
		_, _ = w.Write(buf.Bytes())
	case r.Method == http.MethodDelete && action == "":
		f.deletes = append(f.deletes, r.URL.Query())
		c.deleted = true
		w.WriteHeader(http.StatusNoContent)
	default:
		http.Error(w, "no route", http.StatusNotFound)
	}
}

// oomStatus is the exit status the fake engine reports for a container killed for memory, as the runtime does.
const oomStatus = 137

// frame writes one frame of a container's output: the stream, three zero bytes, the length and the payload.
func frame(buf *bytes.Buffer, stream byte, payload string) {
	if payload == "" {
		return
	}
	var h [8]byte
	h[0] = stream
	binary.BigEndian.PutUint32(h[4:], uint32(len(payload)))
	buf.Write(h[:])
	buf.WriteString(payload)
}

func writeJSON(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(v)
}

// executor makes an executor on the fake engine's socket with limits that are the ones the tests check.
func executor(t *testing.T, f *fakeEngine) *container.Executor {
	t.Helper()
	e, err := container.New(container.Config{Runtime: "podman", Socket: f.socket, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// step is a step of the tests, in a workspace of its own.
func step(t *testing.T, timeout time.Duration) agent.Step {
	t.Helper()
	return agent.Step{
		Image:     "docker.io/library/alpine@sha256:1111",
		Commands:  []string{"echo hi"},
		Env:       []string{"STEP=one"},
		Workspace: t.TempDir(),
		Timeout:   timeout,
	}
}

// TestRunStreamsOutputAndGivesTheExitStatus checks the output of a container reaches the writers of the step, by stream, and that the
// exit status of the container is the outcome.
func TestRunStreamsOutputAndGivesTheExitStatus(t *testing.T) {
	f := newFakeEngine(t)
	f.exit, f.stdout, f.stderr = 7, "hi\n", "warn\n"
	var stdout, stderr bytes.Buffer
	out, err := executor(t, f).Run(t.Context(), &stdout, &stderr, step(t, 0))
	if err != nil {
		t.Fatal(err)
	}
	if out.Exit != 7 || out.OOM || out.TimedOut {
		t.Fatalf("outcome = %+v, want exit 7 with no OOM and no timeout", out)
	}
	if stdout.String() != "hi\n" || stderr.String() != "warn\n" {
		t.Fatalf("stdout %q stderr %q", stdout.String(), stderr.String())
	}
}

// TestTheSandboxIsInTheCreateRequest checks what the container is made with: no privileges, no capabilities, no new privileges, a
// read-only root, the workspace as the only bind mount, the limits, the default bridge, and the step's environment and no more.
func TestTheSandboxIsInTheCreateRequest(t *testing.T) {
	f := newFakeEngine(t)
	s := step(t, 0)
	if _, err := executor(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s); err != nil {
		t.Fatal(err)
	}
	var body map[string]any
	f.locked(func() {
		if len(f.creates) != 1 {
			t.Fatalf("%d containers were created, want 1", len(f.creates))
		}
		body = f.creates[0]
	})
	host, _ := body["HostConfig"].(map[string]any)
	binds, _ := host["Binds"].([]any)
	if len(binds) != 1 || binds[0] != s.Workspace+":/workspace:rw" {
		t.Fatalf("binds = %v, want only the workspace", binds)
	}
	if host["Privileged"] != false || host["ReadonlyRootfs"] != true || host["NetworkMode"] != "bridge" {
		t.Fatalf("host config = %v", host)
	}
	if !slices.Equal(anyStrings(host["CapDrop"]), []string{"ALL"}) || !slices.Equal(anyStrings(host["SecurityOpt"]), []string{"no-new-privileges", "label=disable"}) {
		t.Fatalf("capabilities %v, security options %v", host["CapDrop"], host["SecurityOpt"])
	}
	if host["Memory"] != float64(64<<20) || host["NanoCpus"] != float64(500_000_000) {
		t.Fatalf("limits: memory %v, nano cpus %v", host["Memory"], host["NanoCpus"])
	}
	if !slices.Equal(anyStrings(body["Env"]), []string{"STEP=one"}) {
		t.Fatalf("env = %v, want the step's own", body["Env"])
	}
	if !slices.Equal(anyStrings(body["Entrypoint"]), []string{"/bin/sh", "-e", "-c"}) {
		t.Fatalf("entrypoint = %v", body["Entrypoint"])
	}
}

// anyStrings reads a JSON array of strings.
func anyStrings(v any) []string {
	a, _ := v.([]any)
	out := make([]string, 0, len(a))
	for _, x := range a {
		s, _ := x.(string)
		out = append(out, s)
	}
	return out
}

// TestAStepThatOutlastsItsTimeoutIsKilledAndTimedOut checks that a step past its own timeout has its container killed, and that the
// outcome says it timed out.
func TestAStepThatOutlastsItsTimeoutIsKilledAndTimedOut(t *testing.T) {
	f := newFakeEngine(t)
	f.hang = true
	out, err := executor(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, 200*time.Millisecond))
	if err != nil {
		t.Fatal(err)
	}
	if !out.TimedOut || out.OOM || out.Exit != oomStatus {
		t.Fatalf("outcome = %+v, want timed out, exit 137, no OOM", out)
	}
	f.locked(func() {
		if f.kills != 1 {
			t.Fatalf("%d kills, want 1", f.kills)
		}
	})
}

// TestAKilledForMemoryIsOOM checks that a container that exits with status 137, the status of a process the kernel killed for memory,
// is reported as out of memory and not as timed out.
func TestAKilledForMemoryIsOOM(t *testing.T) {
	f := newFakeEngine(t)
	f.exit = oomStatus
	out, err := executor(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !out.OOM || out.TimedOut || out.Exit != oomStatus {
		t.Fatalf("outcome = %+v, want OOM with exit 137", out)
	}
}

// TestCancelKillsARunningStep checks that Cancel stops a step that is running: its container is killed, Run returns the exit it ended
// with, and the step is not reported as timed out or out of memory.
func TestCancelKillsARunningStep(t *testing.T) {
	f := newFakeEngine(t)
	f.hang = true
	e := executor(t, f)
	type result struct {
		out agent.Outcome
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, 0))
		done <- result{out, err}
	}()
	waitForStart(t, f)
	e.Cancel("the station is stopping")
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.out.TimedOut || r.out.OOM {
			t.Fatalf("a cancelled step gave %+v", r.out)
		}
	case <-t.Context().Done():
		t.Fatal("Run did not return after Cancel")
	}
}

// waitForStart waits until the fake engine has started a container, so a test can cancel a step that is running.
func waitForStart(t *testing.T, f *fakeEngine) {
	t.Helper()
	select {
	case <-f.started:
	case <-t.Context().Done():
		t.Fatal("no container was created")
	}
}

// locked runs fn with the fake engine's state held, for the tests that read it while a request may still be arriving.
func (f *fakeEngine) locked(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
}

// TestCleanupRemovesTheContainersOfItsWorkspaceWithTheirVolumes checks that Cleanup removes the container of the step, with its
// anonymous volumes, and leaves the containers of other workspaces alone.
func TestCleanupRemovesTheContainersOfItsWorkspaceWithTheirVolumes(t *testing.T) {
	f := newFakeEngine(t)
	e := executor(t, f)
	mine := step(t, 0)
	if _, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, mine); err != nil {
		t.Fatal(err)
	}
	other := step(t, 0)
	if _, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, other); err != nil {
		t.Fatal(err)
	}
	if err := e.Cleanup(t.Context(), mine); err != nil {
		t.Fatal(err)
	}
	f.locked(func() {
		if len(f.deletes) != 1 || f.deletes[0].Get("force") != "1" || f.deletes[0].Get("v") != "1" {
			t.Fatalf("deletes = %v, want one forced removal with volumes", f.deletes)
		}
		if !f.containers["c1"].deleted || f.containers["c2"].deleted {
			t.Fatal("cleanup removed the wrong container")
		}
	})
}

// TestPrepareReturnsTheDigest checks that a tag is resolved to the digest the runtime holds for it, and that an image given with a
// digest is that digest.
func TestPrepareReturnsTheDigest(t *testing.T) {
	f := newFakeEngine(t)
	e := executor(t, f)
	digest, err := e.Prepare(t.Context(), "docker.io/library/alpine:3.20")
	if err != nil {
		t.Fatal(err)
	}
	if digest != "sha256:1111" {
		t.Fatalf("digest = %q, want sha256:1111", digest)
	}
	digest, err = e.Prepare(t.Context(), "docker.io/library/alpine@sha256:2222")
	if err != nil {
		t.Fatal(err)
	}
	if digest != "sha256:2222" {
		t.Fatalf("a digest reference gave %q", digest)
	}
}

// TestPrepareRefusesAFailedPull checks that a pull the runtime reports as failed is an error, with the runtime's message.
func TestPrepareRefusesAFailedPull(t *testing.T) {
	f := newFakeEngine(t)
	f.pullErr = "manifest unknown"
	_, err := executor(t, f).Prepare(t.Context(), "example.test/missing:1")
	if err == nil || !strings.Contains(err.Error(), "manifest unknown") {
		t.Fatalf("a failed pull gave %v", err)
	}
}

// TestNewRefusesABadConfiguration checks each limit New checks.
func TestNewRefusesABadConfiguration(t *testing.T) {
	good := container.Config{Runtime: "docker", Socket: "/run/x.sock", MemoryBytes: 8 << 20, CPUs: 1, MaxTimeout: time.Minute}
	cases := map[string]func(c *container.Config){
		"an unknown runtime":                  func(c *container.Config) { c.Runtime = "lxc" },
		"a socket that is not absolute":       func(c *container.Config) { c.Socket = "x.sock" },
		"too little memory":                   func(c *container.Config) { c.MemoryBytes = 1 << 20 },
		"no CPU":                              func(c *container.Config) { c.CPUs = 0 },
		"a longer cap than the client allows": func(c *container.Config) { c.MaxTimeout = httpclient.MaxTimeout + time.Second },
	}
	for name, change := range cases {
		c := good
		change(&c)
		if _, err := container.New(c); !errors.Is(err, container.ErrConfig) {
			t.Errorf("%s: New gave %v, want ErrConfig", name, err)
		}
	}
	if _, err := container.New(good); err != nil {
		t.Fatalf("a good configuration gave %v", err)
	}
}

// TestRunRefusesAStepThatIsNotWellFormed checks the steps the executor will not run: no commands, a workspace with a colon, and an
// environment entry that is not KEY=value. None reaches the runtime.
func TestRunRefusesAStepThatIsNotWellFormed(t *testing.T) {
	f := newFakeEngine(t)
	e := executor(t, f)
	good := step(t, 0)
	bad := map[string]func(s *agent.Step){
		"no commands":              func(s *agent.Step) { s.Commands = nil },
		"a colon in the workspace": func(s *agent.Step) { s.Workspace = "/x:y" },
		"a bad environment entry":  func(s *agent.Step) { s.Env = []string{"NOEQUALS"} },
	}
	for name, change := range bad {
		s := good
		change(&s)
		if _, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s); !errors.Is(err, container.ErrStep) {
			t.Errorf("%s: Run gave %v, want ErrStep", name, err)
		}
	}
	f.locked(func() {
		if len(f.creates) != 0 {
			t.Fatalf("%d containers were created for refused steps", len(f.creates))
		}
	})
}

// TestAStepWhoseContextEndedBeforeItRansIsRefused checks that a step whose context ended before the runtime answers gives that context's
// error, so the agent can hand the item back.
func TestTheRequestsOfAContextThatEndedAreRefused(t *testing.T) {
	f := newFakeEngine(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := executor(t, f).Run(ctx, &bytes.Buffer{}, &bytes.Buffer{}, step(t, 0)); err == nil {
		t.Fatal("a step with a context that had ended ran")
	}
}
