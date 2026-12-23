package container_test

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// fakeEngine answers the calls of the executor the way a container runtime's API does, on a unix socket. Each container writes the
// output it was given, each frame with the time the runtime would stamp it, and ends with the exit status it was given. A container
// ends when it is killed, when the test releases it (later), or at once (the default); hang holds it until it is killed.
type fakeEngine struct {
	t       *testing.T
	mu      sync.Mutex
	socket  string
	creates []map[string]any
	deletes []url.Values
	kills   int
	// absent says the runtime holds no image named by a digest; pulls counts the pulls asked for; pullStatus refuses them with it.
	absent     bool
	pulls      int
	pullStatus int
	// slowWait is how long after it is asked the runtime answers that a container has ended.
	slowWait time.Duration
	// starting, when set, is called before a start is answered: the container runs already.
	starting   func()
	waitCalls  int
	containers map[string]*fakeContainer
	digests    []string
	nextID     int
	// pullErr is the message of a pull whose image is refused.
	pullErr string
	// refuseRemoval makes every removal fail, as a runtime that cannot remove a container does.
	refuseRemoval bool
	// waitFails makes every wait request fail, as a runtime that fails while the step runs does.
	waitFails bool
	// waitGate, when set, holds a failing wait request until it is closed, so that a test can fail the runtime at a moment it chooses.
	waitGate chan struct{}
	// started gets a value for each container started; waits gets one for each wait request.
	started chan struct{}
	waits   chan struct{}
	// exit, stdout, stderr, hang and later are what the next container to be created does.
	exit           int
	stdout, stderr string
	// refuse is an action on a container that the engine answers with an error.
	refuse      string
	hang, later bool
	killExit    int
	// termExit, when set, is the status a container ends with on a TERM; without it a TERM is ignored. terms counts the TERMs asked for, and
	// termStatus is what the command that sends one ends with.
	termExit   *int
	terms      int
	termStatus int
	// endsUnasked, when set, is the status a container ends with by itself at the moment it is looked at before a TERM.
	endsUnasked *int
	// out, when set, is what the attach to the next container gives, byte for byte, and cutOutput ends that stream at once, whether or
	// not the container has ended: what a runtime does whose stream breaks.
	out       []byte
	cutOutput bool
	// guardSays is what a holder writes (empty is its ready line), and removed the containers removed, in order.
	guardSays string
	removed   []string
	// held are the images the engine lists, and untagged the names taken from them.
	held     []map[string]any
	untagged []string
	// imports are the archives of the holders' images; guardRestarts makes a holder look started again once a step has started,
	// guardStays refuses its removal, and guardImageGone answers the next holder's creation with no such image.
	imports [][]byte
	// guardOut, when set, is what the attach to a holder gives, byte for byte; guardHangs keeps a holder silent and running, and
	// guardUnseen fails the look at one.
	guardOut                                  *[]byte
	guardHangs, guardUnseen                   bool
	guardRestarts, guardStays, guardImageGone bool
	stepStarted                               bool
	// mapExit is what the Station's check of the user map ends with.
	mapExit int
	ownExit int
	// networks are the networks the engine holds, by name, and madeNetworks every request that made one.
	networks     map[string]map[string]string
	madeNetworks []map[string]any
	// networkRefusal, when set, is what a request for a network is refused with; networkWarning is the warning Docker's route answers with, and
	// noIsolation has Podman's route make a network without the option.
	networkRefusal, networkWarning string
	noIsolation                    bool
	// components are the names of the parts the engine says it is made of; with none it knows no such question.
	components []string
}

// frameOut is one frame of a container's output.
type fakeContainer struct {
	id     string
	labels map[string]string
	exit   int
	hang   bool
	later  bool
	out    []byte
	cut    bool
	// network is the NetworkMode it was made with.
	network string
	// running is closed when the container is started.
	running chan struct{}
	done    chan struct{}
	code    int
	deleted bool
}

// newFakeEngine serves a fake engine on a unix socket in a short directory, and returns it with its socket path.
func newFakeEngine(t *testing.T) *fakeEngine {
	t.Helper()
	dir, err := os.MkdirTemp("", "eng")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if rmErr := os.RemoveAll(dir); rmErr != nil {
			t.Error(rmErr)
		}
	})
	f := &fakeEngine{
		t:          t,
		socket:     filepath.Join(dir, "engine.sock"),
		containers: map[string]*fakeContainer{},
		networks:   map[string]map[string]string{},
		digests:    []string{"docker.io/library/alpine@sha256:1111"},
		started:    make(chan struct{}, 16),
		waits:      make(chan struct{}, 64),
		killExit:   oomStatus,
	}
	var lc net.ListenConfig
	l, err := lc.Listen(t.Context(), "unix", f.socket)
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: f, ReadHeaderTimeout: time.Minute}
	go func() {
		if serveErr := srv.Serve(l); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			t.Error(err)
		}
	}()
	t.Cleanup(func() {
		if err := srv.Close(); err != nil {
			t.Error(err)
		}
	})
	return f
}

func (f *fakeEngine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := r.URL.Path
	switch {
	case p == "/info" || p == "/version":
		f.about(w, p)
	case strings.HasPrefix(p, "/images/"):
		f.images(w, r)
	case p == "/networks" || strings.HasPrefix(p, "/networks/") || p == "/v4.0.0/libpod/networks/create":
		f.network(w, r)
	case r.Method == http.MethodPost && p == "/containers/create":
		f.create(w, r)
	case r.Method == http.MethodGet && p == "/containers/json":
		f.list(w, r)
	case strings.HasPrefix(p, "/exec/term-"):
		f.request(w, strings.TrimPrefix(p, "/exec/term-"))
	case strings.HasPrefix(p, "/containers/"):
		id, action, _ := strings.Cut(strings.TrimPrefix(p, "/containers/"), "/")
		if action != "" && action == f.refuse {
			http.Error(w, "refused", http.StatusInternalServerError)
			return
		}
		f.container(w, r, id, action)
	default:
		http.Error(w, "no route", http.StatusNotFound)
	}
}

// about tells where the engine keeps its containers, or what it is made of.
func (f *fakeEngine) about(w http.ResponseWriter, path string) {
	switch {
	case path == "/info":
		writeJSON(f.t, w, map[string]string{"DockerRootDir": "/var/lib/runtime"})
	case f.components == nil:
		http.Error(w, "no route", http.StatusNotFound)
	default:
		var parts []map[string]string
		for _, name := range f.components {
			parts = append(parts, map[string]string{"Name": name})
		}
		writeJSON(f.t, w, map[string]any{"Components": parts})
	}
}

// image pulls an image, or tells what the engine holds of one.
func (f *fakeEngine) image(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case r.Method == http.MethodPost && p == "/images/create" && r.URL.Query().Get("fromSrc") == "-":
		archive, err := io.ReadAll(r.Body)
		if err != nil {
			f.t.Error(err)
		}
		f.imports = append(f.imports, archive)
		writeJSON(f.t, w, map[string]string{"status": "sha256:imported"})
	case r.Method == http.MethodGet && strings.HasPrefix(p, "/images/localhost/launchway-guard:"):
		writeJSON(f.t, w, map[string]any{"Id": fmt.Sprintf("sha256:guard%d", len(f.imports))})
	case r.Method == http.MethodPost && p == "/images/create":
		f.pulls++
		if f.pullStatus != 0 {
			http.Error(w, `{"message":"toomanyrequests: You have reached your pull rate limit"}`, f.pullStatus)
			return
		}
		f.pull(w, r)
	case r.Method == http.MethodGet && strings.HasSuffix(p, "/json"):
		if f.absent && strings.Contains(p, "@") {
			http.Error(w, `{"message":"no such image"}`, http.StatusNotFound)
			return
		}
		writeJSON(f.t, w, map[string]any{"RepoDigests": f.digests})
	default:
		http.Error(w, "no route", http.StatusNotFound)
	}
}

// request starts the command that sends a TERM to the step in a container, or tells how it ended.
func (f *fakeEngine) request(w http.ResponseWriter, path string) {
	id, action, _ := strings.Cut(path, "/")
	if action == "json" {
		writeJSON(f.t, w, map[string]any{"ExitCode": f.termStatus, "Running": false})
		return
	}
	f.terms++
	if c := f.containers[id]; c != nil && f.termExit != nil {
		finish(c, *f.termExit)
	}
	if f.termStatus != 0 {
		if _, err := io.WriteString(w, "kill: a refusal"); err != nil {
			f.t.Error(err)
		}
	}
}

// images answers what the engine is asked about its images.
func (f *fakeEngine) images(w http.ResponseWriter, r *http.Request) {
	p := r.URL.Path
	switch {
	case r.Method == http.MethodGet && p == "/images/json":
		writeJSON(f.t, w, f.held)
	case r.Method == http.MethodDelete:
		f.untagged = append(f.untagged, strings.TrimPrefix(p, "/images/"))
	default:
		f.image(w, r)
	}
}

// inspect tells whether a container has ended.
func (f *fakeEngine) inspect(w http.ResponseWriter, c *fakeContainer) {
	if f.endsUnasked != nil {
		finish(c, *f.endsUnasked)
	}
	state := map[string]any{"Status": "running", "ExitCode": 0}
	select {
	case <-c.done:
		state = map[string]any{"Status": "exited", "ExitCode": c.code}
	default:
	}
	if c.labels["launchway.station.guard"] != "" {
		if f.guardUnseen {
			http.Error(w, "the runtime is restarting", http.StatusInternalServerError)
			return
		}
		state = map[string]any{"Running": true, "StartedAt": "first"}
		if f.guardRestarts && f.stepStarted {
			state["StartedAt"] = "second"
		}
	}
	writeJSON(f.t, w, map[string]any{"State": state})
}

func (f *fakeEngine) pull(w http.ResponseWriter, r *http.Request) {
	if f.pullErr != "" {
		writeJSON(f.t, w, map[string]string{"error": f.pullErr})
		return
	}
	writeJSON(f.t, w, map[string]string{"status": "Pulled " + r.URL.Query().Get("fromImage")})
}

func (f *fakeEngine) create(w http.ResponseWriter, r *http.Request) {
	var body map[string]any
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		f.t.Error(err)
	}
	if labels, ok := body["Labels"].(map[string]any); ok && labels["launchway.station.guard"] != nil && f.guardImageGone {
		f.guardImageGone = false
		http.Error(w, `{"message":"no such image"}`, http.StatusNotFound)
		return
	}
	f.creates = append(f.creates, body)
	f.nextID++
	id := fmt.Sprintf("c%d", f.nextID)
	labels := map[string]string{}
	if l, ok := body["Labels"].(map[string]any); ok {
		for k, v := range l {
			s, isText := v.(string)
			if !isText {
				f.t.Errorf("label %s is not text", k)
			}
			labels[k] = s
		}
	}
	c := &fakeContainer{id: id, labels: labels, exit: f.exit, hang: f.hang, later: f.later, done: make(chan struct{}), running: make(chan struct{})}
	c.network = networkModeOf(body)
	var said bytes.Buffer
	frame(f.t, &said, 1, f.stdout)
	frame(f.t, &said, 2, f.stderr)
	c.out = said.Bytes()
	if f.out != nil {
		c.out = f.out
	}
	c.cut = f.cutOutput
	if labels["launchway.station.guard"] != "" {
		var heard bytes.Buffer
		frame(f.t, &heard, 1, cmp.Or(f.guardSays, container.GuardReady+"\n"))
		// A holder that does not say it is ready has ended, so its stream ends.
		c.out, c.cut, c.exit, c.hang, c.later = heard.Bytes(), f.guardSays != "" || f.guardOut != nil, 0, false, false
		if f.guardOut != nil {
			c.out = *f.guardOut
		}
		if f.guardHangs {
			c.out, c.cut, c.hang = nil, false, true
		}
	}
	if helper := labels["launchway.station.helper"]; helper != "" {
		c.out, c.cut, c.exit, c.hang, c.later = nil, false, 0, false, false
		c.exit = f.helperExit(helper)
	}
	f.containers[id] = c
	w.WriteHeader(http.StatusCreated)
	writeJSON(f.t, w, map[string]any{"Id": id})
}

// network makes, lists and removes networks. One that a container is still on is not removed, as no runtime removes it.
func (f *fakeEngine) network(w http.ResponseWriter, r *http.Request) {
	switch name := strings.TrimPrefix(r.URL.Path, "/networks/"); {
	case r.Method == http.MethodPost:
		f.makeNetwork(w, r)
	case r.Method == http.MethodGet && r.URL.Path == "/networks":
		out := []map[string]any{}
		for n, labels := range f.networks {
			out = append(out, map[string]any{"Id": n, "Name": n, "Labels": labels})
		}
		writeJSON(f.t, w, out)
	case r.Method == http.MethodDelete:
		f.removeNetwork(w, name)
	default:
		http.Error(w, "no route", http.StatusNotFound)
	}
}

// makeNetwork answers Docker's route and Podman's own, each as its runtime does.
func (f *fakeEngine) makeNetwork(w http.ResponseWriter, r *http.Request) {
	var made map[string]any
	if err := json.NewDecoder(r.Body).Decode(&made); err != nil {
		f.t.Error(err)
	}
	if f.networkRefusal != "" {
		w.WriteHeader(http.StatusInternalServerError)
		writeJSON(f.t, w, map[string]string{"message": f.networkRefusal})
		return
	}
	docker := r.URL.Path == "/networks/create"
	nameKey, labelsKey := "name", "labels"
	if docker {
		nameKey, labelsKey = "Name", "Labels"
	}
	name, named := made[nameKey].(string)
	given, labelled := made[labelsKey].(map[string]any)
	if !named || !labelled {
		f.t.Errorf("a network with no name or labels: %v", made)
	}
	labels := map[string]string{}
	for k, v := range given {
		labels[k] = fmt.Sprint(v)
	}
	f.madeNetworks = append(f.madeNetworks, made)
	f.networks[name] = labels
	w.WriteHeader(http.StatusCreated)
	switch {
	case docker:
		writeJSON(f.t, w, map[string]string{"Id": name, "Warning": f.networkWarning})
	case f.noIsolation:
		writeJSON(f.t, w, map[string]any{"name": name})
	default:
		writeJSON(f.t, w, map[string]any{"name": name, "options": made["options"]})
	}
}

func (f *fakeEngine) removeNetwork(w http.ResponseWriter, name string) {
	if _, ok := f.networks[name]; !ok {
		http.Error(w, `{"message":"no such network"}`, http.StatusNotFound)
		return
	}
	for _, c := range f.containers {
		if !c.deleted && c.network == name {
			http.Error(w, `{"message":"network has active endpoints"}`, http.StatusForbidden)
			return
		}
	}
	delete(f.networks, name)
	w.WriteHeader(http.StatusNoContent)
}

// networkModeOf is the network a container is asked to be on, "" when the request says none.
func networkModeOf(body map[string]any) string {
	host, ok := body["HostConfig"].(map[string]any)
	if !ok {
		return ""
	}
	mode, ok := host["NetworkMode"].(string)
	if !ok {
		return ""
	}
	return mode
}

// helperExit is how the Station's own program ends in its container: the check of the user map, or the giving back.
func (f *fakeEngine) helperExit(helper string) int {
	switch helper {
	case "map":
		return f.mapExit
	case "own":
		return f.ownExit
	}
	return 0
}

func (f *fakeEngine) list(w http.ResponseWriter, r *http.Request) {
	var filters map[string][]string
	if err := json.Unmarshal([]byte(r.URL.Query().Get("filters")), &filters); err != nil {
		f.t.Error(err)
	}
	out := []map[string]any{}
	for _, c := range f.containers {
		if c.deleted {
			continue
		}
		for _, want := range filters["label"] {
			k, v, valued := strings.Cut(want, "=")
			if got, has := c.labels[k]; has && (!valued || got == v) {
				out = append(out, map[string]any{"Id": c.id, "Labels": c.labels})
			}
		}
	}
	writeJSON(f.t, w, out)
}

// finish ends a container with a status, once.
func finish(c *fakeContainer, code int) {
	select {
	case <-c.done:
	default:
		c.code = code
		close(c.done)
	}
}

// releaseAll ends every container that is running with its own status, as a step that has run its course does.
func (f *fakeEngine) releaseAll() {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, c := range f.containers {
		finish(c, c.exit)
	}
}

func (f *fakeEngine) container(w http.ResponseWriter, r *http.Request, id, action string) {
	c, ok := f.containers[id]
	if !ok {
		http.Error(w, "no such container", http.StatusNotFound)
		return
	}
	switch r.Method + " " + action {
	case "POST start":
		f.start(w, c)
	case "POST exec", "POST kill":
		f.signal(w, c, action)
	case "POST wait":
		f.wait(w, r, c)
	case "GET json":
		f.inspect(w, c)
	case "POST attach":
		f.attach(w, r, c)
	case "GET logs":
		if _, err := w.Write(c.out); err != nil {
			f.t.Error(err)
		}
	case "DELETE ":
		f.remove(w, r, c)
	default:
		http.Error(w, "no route", http.StatusNotFound)
	}
}

// start starts a container.
func (f *fakeEngine) start(w http.ResponseWriter, c *fakeContainer) {
	close(c.running)
	f.stepStarted = f.stepStarted || c.labels["launchway.station.guard"] == ""
	if f.starting != nil {
		f.starting()
	}
	w.WriteHeader(http.StatusNoContent)
	f.started <- struct{}{}
}

// remove removes a container, unless the engine was told to refuse it.
func (f *fakeEngine) remove(w http.ResponseWriter, r *http.Request, c *fakeContainer) {
	if f.guardStays && c.labels["launchway.station.guard"] != "" {
		http.Error(w, `{"message":"busy"}`, http.StatusInternalServerError)
		return
	}
	if f.refuseRemoval {
		http.Error(w, "removal refused", http.StatusInternalServerError)
		return
	}
	f.deletes = append(f.deletes, r.URL.Query())
	c.deleted = true
	f.removed = append(f.removed, c.id)
	w.WriteHeader(http.StatusNoContent)
}

// signal makes the command that sends a TERM, which runs when it is started, or kills the container.
func (f *fakeEngine) signal(w http.ResponseWriter, c *fakeContainer, action string) {
	if action == "exec" {
		w.WriteHeader(http.StatusCreated)
		writeJSON(f.t, w, map[string]string{"Id": "term-" + c.id})
		return
	}
	f.kills++
	finish(c, f.killExit)
	w.WriteHeader(http.StatusNoContent)
}

// wait answers a wait request with the container's status. A container that is held (hang or later) keeps the request until it ends
// or the client gives up, as the runtime does.
func (f *fakeEngine) wait(w http.ResponseWriter, r *http.Request, c *fakeContainer) {
	f.waitCalls++
	if f.waitFails {
		if f.waitGate != nil {
			f.mu.Unlock()
			select {
			case <-f.waitGate:
			case <-r.Context().Done():
			}
			f.mu.Lock()
		}
		http.Error(w, "the runtime failed", http.StatusInternalServerError)
		return
	}
	select {
	case f.waits <- struct{}{}:
	default:
	}
	if f.slowWait > 0 {
		f.mu.Unlock()
		late, cancel := context.WithTimeout(r.Context(), f.slowWait)
		<-late.Done()
		cancel()
		f.mu.Lock()
	}
	if !c.hang && !c.later {
		finish(c, c.exit)
	} else {
		f.mu.Unlock()
		select {
		case <-c.done:
		case <-r.Context().Done():
		}
		f.mu.Lock()
		if r.Context().Err() != nil {
			return
		}
	}
	writeJSON(f.t, w, map[string]any{"StatusCode": c.code, "Error": nil})
}

// attach answers at once, writes the container's output when it is started, and holds the answer until it ends or the client gives
// up, as the runtime does for an attached stream.
func (f *fakeEngine) attach(w http.ResponseWriter, r *http.Request, c *fakeContainer) {
	flusher, ok := w.(http.Flusher)
	if !ok {
		f.t.Error("the answer cannot be flushed")
		return
	}
	w.WriteHeader(http.StatusOK)
	flusher.Flush()
	f.mu.Unlock()
	defer f.mu.Lock()
	select {
	case <-c.running:
	case <-r.Context().Done():
		return
	}
	if _, err := w.Write(c.out); err != nil {
		return // the client took no more
	}
	flusher.Flush()
	if c.cut {
		return
	}
	select {
	case <-c.done:
	case <-r.Context().Done():
	}
}

// oomStatus is the exit status the fake engine reports for a container killed for memory, as the runtime does.
const oomStatus = 137

// frame writes one frame of a container's output: the stream, three zero bytes, the length and the payload. A frame with no payload is
// written as nothing. A payload longer than a frame can carry is a mistake of the test.
func frame(t *testing.T, buf *bytes.Buffer, stream byte, payload string) {
	if payload == "" {
		return
	}
	n, ok := frameLength(len(payload))
	if !ok {
		t.Fatalf("a frame of %d bytes cannot be written", len(payload))
	}
	var h [8]byte
	h[0] = stream
	binary.BigEndian.PutUint32(h[4:], n)
	buf.Write(h[:])
	buf.WriteString(payload)
}

// frameLength is the length a frame header carries, and whether the length fits in one.
func frameLength(n int) (uint32, bool) {
	if n < 0 || n > math.MaxUint32 {
		return 0, false
	}
	return uint32(n), true
}

func writeJSON(t *testing.T, w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(v); err != nil {
		t.Error(err)
	}
}

// executor makes an executor on the fake engine's socket with limits that are the ones the tests check.
func executor(t *testing.T, f *fakeEngine) *container.Executor {
	t.Helper()
	return executorPolling(t, f, 0)
}

// executorPolling makes an executor whose requests to the engine last for the poll window given (zero is the default).
func executorPolling(t *testing.T, f *fakeEngine, poll time.Duration) *container.Executor {
	t.Helper()
	e, err := container.New(container.Config{Runtime: "podman", Socket: f.socket, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute, Poll: poll, StopGrace: 100 * time.Millisecond})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// step is a step of the tests, in a workspace of its own, with the test's context as the agent's lifetime.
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

// A stream that breaks, between two writes or inside one, or that the Station cannot take, ends the step with an error: a log is never
// cut in silence.
func TestAnOutputThatIsNotWholeFailsTheStep(t *testing.T) {
	var whole bytes.Buffer
	frame(t, &whole, 1, "one\n")
	for name, tc := range map[string]struct {
		out []byte
		cut bool
		to  io.Writer
	}{
		"between two writes":      {out: whole.Bytes(), cut: true, to: &bytes.Buffer{}},
		"inside a write":          {out: whole.Bytes()[:10], cut: true, to: &bytes.Buffer{}},
		"an error of the runtime": {out: []byte{3, 0, 0, 0, 0, 0, 0, 2, 'n', 'o'}, to: &bytes.Buffer{}},
		"a full disk":             {out: whole.Bytes(), to: noRoom{}},
	} {
		f := newFakeEngine(t)
		f.out, f.cutOutput, f.hang = tc.out, tc.cut, true
		out, err := executor(t, f).Run(t.Context(), tc.to, &bytes.Buffer{}, step(t, 0))
		var kills int
		f.locked(func() { kills = f.kills })
		if err == nil || out.OOM || kills == 0 {
			t.Errorf("%s: outcome %+v, error %v, %d kills", name, out, err, kills)
		}
	}
}

// The Station stops between the end of a container and the end of its output: the copy ends without an error then, and it may have left something
// out. The step is not one that ended well with a whole log, whether the copy ended before that was looked at or not.
func TestAStepWhoseOutputIsLeftBehindByAStopIsNotASuccess(t *testing.T) {
	stopped, stop := context.WithCancel(t.Context())
	stop()
	gone := spawn.Go(t.Context(), "a copy that ended", func(context.Context) error { return nil })
	if err := gone.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	for range 20 { // the wait for the copy sees either of the two first
		out, err := container.Ended(stopped, executor(t, newFakeEngine(t)), gone, agent.Outcome{}, io.Discard)
		if !errors.Is(err, agent.ErrBegun) || !errors.Is(err, context.Canceled) || errors.Is(err, agent.ErrOutput) {
			t.Fatalf("%+v, %v: want the step begun and its end not known", out, err)
		}
	}
}

type noRoom struct{}

func (noRoom) Write([]byte) (int, error) { return 0, syscall.ENOSPC }

// What an earlier run of this Station left is removed; a container of another Station is not.
func TestSweepRemovesOnlyThisStationsContainers(t *testing.T) {
	f := newFakeEngine(t)
	workspaces := filepath.Join(t.TempDir(), "workspaces")
	f.locked(func() {
		for id, workspace := range map[string]string{"mine": filepath.Join(workspaces, "a"), "theirs": "/elsewhere/workspaces/a", "near": workspaces + "-2/a"} {
			f.containers[id] = &fakeContainer{id: id, labels: map[string]string{"launchway.station.workspace": workspace}, done: make(chan struct{}), running: make(chan struct{})}
		}
	})
	e := executor(t, f)
	removed, err := e.Sweep(t.Context(), workspaces)
	if err != nil || removed != 1 {
		t.Fatalf("removed %d, %v", removed, err)
	}
	f.locked(func() {
		if !f.containers["mine"].deleted || f.containers["theirs"].deleted || f.containers["near"].deleted {
			t.Error("the wrong containers were removed")
		}
	})
	if _, err := e.Sweep(t.Context(), "workspaces"); err == nil {
		t.Error("a relative directory was taken")
	}
}

// TestTheSandboxIsInTheCreateRequest checks what the container is made with: no privileges, no capabilities, no new privileges, a
// read-only root, the workspace as the only bind mount, the limits, a network of its own, and the step's environment and no more.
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
	checkSandbox(t, s, body)
}

// checkSandbox checks the sandbox of a create request against the step it was made for.
func checkSandbox(t *testing.T, s agent.Step, body map[string]any) {
	t.Helper()
	host, ok := body["HostConfig"].(map[string]any)
	if !ok {
		t.Fatalf("no host config in %v", body)
	}
	binds := anyStrings(host["Binds"])
	if len(binds) != 1 || binds[0] != s.Workspace+":/workspace:rw" {
		t.Fatalf("binds = %v, want only the workspace", host["Binds"])
	}
	privileged, isBool := host["Privileged"].(bool)
	readOnly, isBool2 := host["ReadonlyRootfs"].(bool)
	if !isBool || !isBool2 || privileged || !readOnly || !ownNetwork(host["NetworkMode"]) {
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
	checkLogConfig(t, host)
	checkEntrypoint(t, anyStrings(body["Entrypoint"]))
}

// checkLogConfig checks that the output is kept nowhere by the runtime, which would hold it unmasked.
func checkLogConfig(t *testing.T, host map[string]any) {
	t.Helper()
	if logs, isObject := host["LogConfig"].(map[string]any); !isObject || logs["Type"] != "none" {
		t.Fatalf("log config = %v, want none", host["LogConfig"])
	}
}

// checkEntrypoint checks that the container starts the shell that keeps the step's own shell as its child, which is what a TERM is sent to.
func checkEntrypoint(t *testing.T, got []string) {
	t.Helper()
	if len(got) != 3 || got[0] != "/bin/sh" || got[1] != "-c" || !strings.Contains(got[2], `{ /bin/sh -e -c "$0"; LAUNCHWAY_EXIT=$?; }`) {
		t.Fatalf("entrypoint = %v", got)
	}
}

// anyStrings reads a JSON array of strings. An element that is not text is left out, so the comparison that uses it fails.
func anyStrings(v any) []string {
	a, ok := v.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(a))
	for _, x := range a {
		if s, isText := x.(string); isText {
			out = append(out, s)
		}
	}
	return out
}

// locked runs fn with the fake engine's state held, for the tests that read it while a request may still be arriving.
func (f *fakeEngine) locked(fn func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	fn()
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

// A step past its timeout is asked to end before it is killed: one that ends on the TERM is never killed, and has the exit status it chose;
// one that does not is killed once, after the grace. Both timed out.
func TestAStepIsAskedToEndBeforeItIsKilled(t *testing.T) {
	cleaned := 3
	for name, c := range map[string]struct {
		termExit    *int
		exit, kills int
	}{"it ends on the TERM": {&cleaned, cleaned, 0}, "it ignores the TERM": {nil, oomStatus, 1}} {
		t.Run(name, func(t *testing.T) {
			f := newFakeEngine(t)
			f.hang, f.termExit = true, c.termExit
			out, err := executor(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, 200*time.Millisecond))
			if err != nil {
				t.Fatal(err)
			}
			if !out.TimedOut || out.OOM || out.Exit != c.exit {
				t.Errorf("outcome = %+v, want timed out with exit %d", out, c.exit)
			}
			f.locked(func() {
				if f.terms != 1 || f.kills != c.kills {
					t.Errorf("%d TERMs and %d kills, want 1 and %d", f.terms, f.kills, c.kills)
				}
			})
		})
	}
}

// TestAKilledForMemoryIsOOM checks that a container that exits with status 137, the status of a process the kernel killed for memory,
// is reported as out of memory and not as timed out.
func TestAKilledForMemoryIsOOM(t *testing.T) {
	f := newFakeEngine(t)
	f.exit = oomStatus
	var said bytes.Buffer
	out, err := executor(t, f).Run(t.Context(), &bytes.Buffer{}, &said, step(t, 0))
	if err != nil {
		t.Fatal(err)
	}
	if !out.OOM || out.TimedOut || out.Exit != oomStatus {
		t.Fatalf("outcome = %+v, want OOM with exit 137", out)
	}
	if !strings.Contains(said.String(), "--step-memory-mib") {
		t.Errorf("the step's log does not name the setting to raise: %q", said.String())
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
		if !r.out.Canceled {
			t.Fatalf("a cancelled step gave %+v, want Canceled", r.out)
		}
	case <-t.Context().Done():
		t.Fatal("Run did not return after Cancel")
	}
}

// A step stopped before its start was answered has its output attached and may be running: it is asked to end, as a running one is,
// and keeps what it ended with. It is not killed with its clean-up undone.
func TestAStopDuringTheStartLetsTheStepCleanUp(t *testing.T) {
	f := newFakeEngine(t)
	cleaned := 0
	f.hang, f.termExit = true, &cleaned
	e := executor(t, f)
	f.starting = func() { e.Cancel("stopped while it starts") }
	out, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, 0))
	if err != nil || out != (agent.Outcome{Canceled: true}) {
		t.Errorf("outcome = %+v, %v, want canceled with exit 0", out, err)
	}
	f.locked(func() {
		if f.terms != 1 || f.kills != 0 {
			t.Errorf("%d TERMs and %d kills, want 1 and 0", f.terms, f.kills)
		}
	})
}

// A runtime that says a container has ended long after its output has ended, as a loaded machine does, has not cut the output: the step
// keeps its result.
func TestAnEndSeenLateIsNotACutOutput(t *testing.T) {
	f := newFakeEngine(t)
	f.stdout, f.slowWait = "done\n", 10*time.Second
	var stdout bytes.Buffer
	out, err := executor(t, f).Run(t.Context(), &stdout, &bytes.Buffer{}, step(t, 0))
	if err != nil || out != (agent.Outcome{}) || stdout.String() != "done\n" {
		t.Errorf("outcome = %+v, %v, stdout %q, want success", out, err, stdout.String())
	}
}

// TestAStopEndsItsStepAlone checks that a step whose Stop closes is asked to end and is canceled, while another one of the same executor goes on.
func TestAStopEndsItsStepAlone(t *testing.T) {
	f := newFakeEngine(t)
	f.hang = true
	e := executor(t, f)
	stop := make(chan struct{})
	stopped, other := step(t, 0), step(t, 0)
	stopped.Stop = stop
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first, second := make(chan agent.Outcome, 1), make(chan struct{})
	go func() {
		out, err := e.Run(ctx, &bytes.Buffer{}, &bytes.Buffer{}, stopped)
		if err != nil {
			t.Error(err)
		}
		first <- out
	}()
	waitForStart(t, f)
	go func() {
		defer close(second)
		if _, err := e.Run(ctx, &bytes.Buffer{}, &bytes.Buffer{}, other); err == nil {
			t.Error("the other step ended by itself")
		}
	}()
	close(stop)
	if out := <-first; !out.Canceled || out.TimedOut || out.OOM {
		t.Errorf("the stopped step gave %+v", out)
	}
	select {
	case <-second:
		t.Error("the stop of one step ended the other")
	default:
	}
	cancel()
	<-second
}

// TestACancelledStepThatExitsZeroIsNotASuccess checks that a step stopped by a Cancel is cancelled, whatever its exit status says.
func TestACancelledStepThatExitsZeroIsNotASuccess(t *testing.T) {
	f := newFakeEngine(t)
	f.hang = true
	f.killExit = 0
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
		if !r.out.Canceled || r.out.TimedOut || r.out.OOM || r.out.Exit != 0 {
			t.Fatalf("outcome = %+v, want canceled with exit 0 and nothing else", r.out)
		}
	case <-t.Context().Done():
		t.Fatal("Run did not return after Cancel")
	}
}

// stopsWith runs a step of the engine, asks for it to be stopped once its end is waited for, and gives how it ended.
func stopsWith(t *testing.T, f *fakeEngine, e *container.Executor) agent.Outcome {
	t.Helper()
	stop := make(chan struct{})
	s := step(t, 0)
	s.Stop = stop
	go func() {
		<-f.waits
		close(stop)
	}()
	out, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A step that had ended by itself when it was to be asked to end keeps its own result, whatever it is: it is not canceled. One that ended
// after it was asked is canceled, with the status it ended with, also when that is zero.
func TestAStepIsCanceledOnlyWhenItEndedAfterItWasAsked(t *testing.T) {
	zero, two := 0, 2
	for name, c := range map[string]struct {
		unasked, onTerm *int
		status          int
		want            agent.Outcome
	}{
		"ended with 0 before":            {&zero, nil, 0, agent.Outcome{}},
		"ended with 2 before":            {&two, nil, 0, agent.Outcome{Exit: 2}},
		"ended as it was to be asked":    {nil, &zero, 3, agent.Outcome{}},
		"ended with 0 after it was told": {nil, &zero, 0, agent.Outcome{Canceled: true}},
		"ended with 2 after it was told": {nil, &two, 0, agent.Outcome{Exit: 2, Canceled: true}},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeEngine(t)
			f.hang, f.endsUnasked, f.termExit, f.termStatus = true, c.unasked, c.onTerm, c.status
			if out := stopsWith(t, f, executor(t, f)); out != c.want {
				t.Errorf("outcome = %+v, want %+v", out, c.want)
			}
		})
	}
}

// A request to end that fails in the container is told in the Station's log, with what it said, and the step is killed after its time.
func TestAStepThatCouldNotBeAskedToEndIsToldInTheLog(t *testing.T) {
	f := newFakeEngine(t)
	f.hang, f.termStatus = true, 2
	var said bytes.Buffer
	e, err := container.New(container.Config{Runtime: "podman", Socket: f.socket, MemoryBytes: 64 << 20, CPUs: 1, MaxTimeout: time.Minute,
		StopGrace: 50 * time.Millisecond, Log: slog.New(slog.NewTextHandler(&said, nil))})
	if err != nil {
		t.Fatal(err)
	}
	if out := stopsWith(t, f, e); !out.Canceled || out.Exit != oomStatus {
		t.Errorf("outcome = %+v, want canceled with exit 137", out)
	}
	if got := said.String(); !strings.Contains(got, "could not be asked to end") || !strings.Contains(got, "status 2") || !strings.Contains(got, "kill: a refusal") {
		t.Errorf("the Station's log: %q", got)
	}
}

// TestAStepThatLastsLongerThanOnePollCompletes checks that a step outlasting the poll window is waited for across several requests: the
// wait and the output are asked for again each window, and the output arrives once, with its exit status.
func TestAStepThatLastsLongerThanOnePollCompletes(t *testing.T) {
	f := newFakeEngine(t)
	f.later = true
	f.stdout, f.stderr = "a\n", "b\n"
	e := executorPolling(t, f, 50*time.Millisecond)
	var stdout, stderr bytes.Buffer
	type result struct {
		out agent.Outcome
		err error
	}
	done := make(chan result, 1)
	go func() {
		out, err := e.Run(t.Context(), &stdout, &stderr, step(t, 0))
		done <- result{out, err}
	}()
	var early *result
	for range 3 {
		select {
		case <-f.waits:
		case r := <-done:
			early = &r
		case <-t.Context().Done():
			t.Fatal("the wait was not made again")
		}
		if early != nil {
			break
		}
	}
	if early != nil {
		t.Fatalf("the step ended after one window: outcome %+v, error %v", early.out, early.err)
	}
	f.releaseAll()
	select {
	case r := <-done:
		if r.err != nil {
			t.Fatal(r.err)
		}
		if r.out.Exit != 0 || r.out.TimedOut {
			t.Fatalf("outcome = %+v, want exit 0", r.out)
		}
	case <-t.Context().Done():
		t.Fatal("the step did not complete")
	}
	if stdout.String() != "a\n" || stderr.String() != "b\n" {
		t.Fatalf("output across the windows: stdout %q stderr %q, want each once", stdout.String(), stderr.String())
	}
	f.locked(func() {
		if f.waitCalls < 3 {
			t.Fatalf("%d wait requests, want at least 3", f.waitCalls)
		}
	})
}

// waitForStart waits until the fake engine has started a container, so a test can cancel a step that is running.
func waitForStart(t *testing.T, f *fakeEngine) {
	t.Helper()
	select {
	case <-f.started:
	case <-t.Context().Done():
		t.Fatal("no container was started")
	}
}

// TestRunRemovesItsContainerWithItsVolumes checks that Run removes the container it made, forcibly and with its anonymous volumes, before
// it returns, and that the container of another step is not touched.
func TestRunRemovesItsContainerWithItsVolumes(t *testing.T) {
	f := newFakeEngine(t)
	e := executor(t, f)
	if _, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, 0)); err != nil {
		t.Fatal(err)
	}
	f.locked(func() {
		if len(f.deletes) != 1 || f.deletes[0].Get("force") != "1" || f.deletes[0].Get("v") != "1" {
			t.Fatalf("deletes = %v, want one forced removal with volumes", f.deletes)
		}
		if !f.containers["c1"].deleted {
			t.Fatal("Run returned with its container still there")
		}
	})
}

// TestCleanupRemovesWhatRunCouldNot checks that a container Run could not remove leaves the outcome of its commands as it was, and that
// Cleanup removes it once the runtime accepts removals again.
func TestCleanupRemovesWhatRunCouldNot(t *testing.T) {
	f := newFakeEngine(t)
	f.locked(func() { f.refuseRemoval = true })
	e := executor(t, f)
	s := step(t, 0)
	if out, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s); err != nil || out != (agent.Outcome{}) {
		t.Fatalf("commands that ended with 0, whose container could not be removed: %+v, %v", out, err)
	}
	if err := e.Cleanup(t.Context(), s); err == nil {
		t.Fatal("a clean-up that removed nothing gave no error")
	}
	f.locked(func() { f.refuseRemoval = false })
	if err := e.Cleanup(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	f.locked(func() {
		if !f.containers["c1"].deleted {
			t.Fatal("cleanup left the container")
		}
	})
}

// TestAFailureAfterTheCommandsBeganSaysSo: a runtime that stops answering while the step runs leaves its end unknown, which is not the same as
// a step that could not run; one that refuses to start the container is.
func TestAFailureAfterTheCommandsBeganSaysSo(t *testing.T) {
	for action, begun := range map[string]bool{"start": false, "wait": true} {
		f := newFakeEngine(t)
		f.locked(func() { f.refuse = action })
		_, err := executor(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, 0))
		if err == nil || errors.Is(err, agent.ErrBegun) != begun {
			t.Errorf("a refused %s: %v, want it to say that the step had begun: %v", action, err, begun)
		}
	}
}

// TestTheContainersAnEarlierRunLeftAreEnded: only those of this Station's work directory, and all of them.
func TestTheContainersAnEarlierRunLeftAreEnded(t *testing.T) {
	f := newFakeEngine(t)
	const label = "launchway.station.workspace"
	f.locked(func() {
		for id, workspace := range map[string]string{"a": "/work/one", "b": "/work/two", "other": "/elsewhere/one", "deeper": "/work/one/in", "none": ""} {
			f.containers[id] = &fakeContainer{id: id, labels: map[string]string{label: workspace}, done: make(chan struct{})}
		}
		delete(f.containers["none"].labels, label)
	})
	if err := executor(t, f).EndLeft(t.Context(), "/work/"); err != nil {
		t.Fatal(err)
	}
	f.locked(func() {
		for id, want := range map[string]bool{"a": true, "b": true, "other": false, "deeper": false, "none": false} {
			if f.containers[id].deleted != want {
				t.Errorf("container %s was removed: %v, want %v", id, !want, want)
			}
		}
		f.refuseRemoval = true
		f.containers["a"].deleted = false
	})
	if err := executor(t, f).EndLeft(t.Context(), "/work"); err == nil {
		t.Error("a container that could not be removed was not told")
	}
}

// TestPullReturnsTheDigest checks that a tag is resolved to the digest the runtime holds for it, and that an image given with a digest
// is that digest.
func TestPullReturnsTheDigest(t *testing.T) {
	f := newFakeEngine(t)
	e := executor(t, f)
	digest, err := e.Pull(t.Context(), "docker.io/library/alpine:3.20")
	if err != nil {
		t.Fatal(err)
	}
	if digest != "sha256:1111" {
		t.Fatalf("digest = %q, want sha256:1111", digest)
	}
	digest, err = e.Pull(t.Context(), "docker.io/library/alpine@sha256:2222")
	if err != nil {
		t.Fatal(err)
	}
	if digest != "sha256:2222" {
		t.Fatalf("a digest reference gave %q", digest)
	}
}

// An image named by a digest the runtime holds is not asked of its registry; a tag is, and so is a digest it does not hold.
func TestAHeldDigestAsksNoRegistry(t *testing.T) {
	f := newFakeEngine(t)
	e := executor(t, f)
	for _, c := range []struct {
		image  string
		absent bool
		pulls  int
	}{{"docker.io/library/alpine@sha256:2222", false, 0}, {"docker.io/library/alpine:3.20", false, 1}, {"docker.io/library/alpine@sha256:3333", true, 2}} {
		f.locked(func() { f.absent = c.absent })
		if _, err := e.Pull(t.Context(), c.image); err != nil {
			t.Fatal(err)
		}
		f.locked(func() {
			if f.pulls != c.pulls {
				t.Errorf("after %s: %d pulls, want %d", c.image, f.pulls, c.pulls)
			}
		})
	}
}

// logged is the line the Station writes in its log of an error: what a person reads of it.
func logged(err error) string {
	var line bytes.Buffer
	slog.New(slog.NewTextHandler(&line, nil)).Info("failed", "error", err)
	return line.String()
}

// A refused pull names the registry, and for a pull limit says so and what to do.
func TestARefusedPullNamesTheRegistry(t *testing.T) {
	f := newFakeEngine(t)
	f.pullStatus = http.StatusTooManyRequests
	_, err := executor(t, f).Pull(t.Context(), "registry.example.test/team/tool:1")
	if !errors.Is(err, container.ErrPull) {
		t.Fatalf("got %v, want ErrPull", err)
	}
	line := logged(err)
	for _, want := range []string{"registry.example.test", "pull limit", "toomanyrequests"} {
		if !strings.Contains(line, want) {
			t.Errorf("the refusal %v does not say %q", err, want)
		}
	}
}

// TestPullRefusesAFailedPull checks that a pull the runtime reports as failed is an error of the pull kind.
func TestPullRefusesAFailedPull(t *testing.T) {
	f := newFakeEngine(t)
	f.pullErr = "manifest unknown"
	_, err := executor(t, f).Pull(t.Context(), "example.test/missing:1")
	if !errors.Is(err, container.ErrPull) {
		t.Fatalf("a failed pull gave %v, want ErrPull", err)
	}
}

// TestNewRefusesABadConfiguration checks each limit New checks.
func TestNewRefusesABadConfiguration(t *testing.T) {
	good := container.Config{Runtime: "docker", Socket: "/run/x.sock", MemoryBytes: 8 << 20, CPUs: 1, MaxTimeout: time.Minute}
	cases := map[string]func(c *container.Config){
		"an unknown runtime":                func(c *container.Config) { c.Runtime = "lxc" },
		"a socket that is not absolute":     func(c *container.Config) { c.Socket = "x.sock" },
		"too little memory":                 func(c *container.Config) { c.MemoryBytes = 4 << 20 },
		"no CPU":                            func(c *container.Config) { c.CPUs = 0 },
		"a longer cap than a day":           func(c *container.Config) { c.MaxTimeout = 25 * time.Hour },
		"a poll window at the client's cap": func(c *container.Config) { c.Poll = httpclient.MaxTimeout },
		"a negative poll window":            func(c *container.Config) { c.Poll = -time.Second },
	}
	for name, change := range cases {
		c := good
		change(&c)
		if _, err := container.New(c); !errors.Is(err, container.ErrConfig) {
			t.Errorf("%s: New gave %v, want ErrConfig", name, err)
		}
	}
	long := good
	long.MaxTimeout = 3 * time.Hour
	if _, err := container.New(long); err != nil {
		t.Fatalf("a step of three hours gave %v", err)
	}
	if _, err := container.New(good); err != nil {
		t.Fatalf("a good configuration gave %v", err)
	}
}

// TestRunRefusesAStepThatIsNotWellFormed checks the steps the executor will not run: no commands, no lifetime context, a workspace
// with a colon, and an environment entry that is not KEY=value. None reaches the runtime.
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

// TestAStepWhoseContextEndedBeforeItRansIsRefused checks that a step whose context ended before the runtime answers gives an error, so
// the agent can hand the item back.
func TestAStepWhoseContextEndedBeforeItRansIsRefused(t *testing.T) {
	f := newFakeEngine(t)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := executor(t, f).Run(ctx, &bytes.Buffer{}, &bytes.Buffer{}, step(t, 0)); err == nil {
		t.Fatal("a step with a context that had ended ran")
	}
}

// TestForceCleanupEndsARunningStepAndItsRunReturns checks that ForceCleanup ends a container that is running, killing it and removing it,
// and that the run of that step returns once the container is gone.
func TestForceCleanupEndsARunningStepAndItsRunReturns(t *testing.T) {
	f := newFakeEngine(t)
	f.hang = true
	e := executor(t, f)
	s := step(t, 0)
	done := make(chan error, 1)
	go func() {
		_, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s)
		done <- err
	}()
	waitForStart(t, f)
	if err := e.ForceCleanup(t.Context(), s); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-t.Context().Done():
		t.Fatal("the run did not return after ForceCleanup")
	}
	f.locked(func() {
		if !f.containers["c1"].deleted {
			t.Fatal("ForceCleanup left the container")
		}
		if f.kills < 1 {
			t.Fatal("ForceCleanup did not kill the container")
		}
	})
}

// TestAStepTheStationEndsIsNotTakenForAMemoryKill: the runtime says the same of a step that the Station killed as of one the kernel did, 137, so a
// step that ends while the Station stops has no result.
func TestAStepTheStationEndsIsNotTakenForAMemoryKill(t *testing.T) {
	f := newFakeEngine(t)
	f.hang = true
	h := agent.NewStepHandler(executor(t, f), func(agent.Work) (agent.Step, error) { return step(t, 0), nil }, t.TempDir(), filepath.Join(t.TempDir(), "logs"))
	h.Ran = func(_ agent.Work, res agent.Result) { t.Errorf("it has the result %+v", res) }
	done := make(chan error, 1)
	go func() {
		_, err := h.Handle(t.Context(), agent.Work{Item: uuid.New(), Subject: uuid.New(), Kind: "test.step", Fence: 1, Attempt: 1})
		done <- err
	}()
	waitForStart(t, f)
	if err := h.StopAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, agent.ErrStopping) {
		t.Errorf("the step ended with %v, want ErrStopping", err)
	}
}

// TestTheLogOfAContainerStepHidesItsSecrets runs a step through the agent's handler, which writes the log: the container prints its
// secret on both streams, and the log holds *** where the secret was.
func TestTheLogOfAContainerStepHidesItsSecrets(t *testing.T) {
	const secret = "test-only-not-a-secret"
	f := newFakeEngine(t)
	f.exit, f.stdout, f.stderr = 0, "out "+secret+"\n", "err "+secret+"\n"
	logs := filepath.Join(t.TempDir(), "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	plan := func(agent.Work) (agent.Step, error) {
		s := step(t, 0)
		s.Env = append(s.Env, "TOKEN="+secret)
		s.Secrets = []string{secret}
		return s, nil
	}
	h := agent.NewStepHandler(executor(t, f), plan, t.TempDir(), logs)
	w := agent.Work{Item: uuid.New(), Subject: uuid.New(), Kind: "test.step", Fence: 1, Attempt: 1}
	if _, err := h.Handle(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	logged, err := fs.ReadFile(os.DirFS(logs), w.Item.String()+".log")
	if err != nil {
		t.Fatal(err)
	}
	// Each stream has a masking writer of its own and holds back the end of its last line, so the lines of the two streams may come out
	// in another order than they were written.
	if strings.Contains(string(logged), secret) || strings.Count(string(logged), "***\n") != 2 || !strings.Contains(string(logged), "out ") || !strings.Contains(string(logged), "err ") {
		t.Fatalf("log %q: want the secret masked on both streams", logged)
	}
}

// gatedWriter holds each write until the test opens it, and counts the writes that have finished.
type gatedWriter struct {
	open     chan struct{}
	started  chan struct{}
	finished atomic.Int64
}

func (g *gatedWriter) Write(p []byte) (int, error) {
	select {
	case g.started <- struct{}{}:
	default:
	}
	<-g.open
	g.finished.Add(1)
	return len(p), nil
}

// TestRunDoesNotReturnWhileTheOutputCopyIsStillWriting: when the runtime fails while the step runs, Run returns an error, and it does
// so only after the copy of the output has ended, so that no write to the caller's writers follows it.
func TestRunDoesNotReturnWhileTheOutputCopyIsStillWriting(t *testing.T) {
	f := newFakeEngine(t)
	f.stdout, f.waitFails = "hi\n", true
	// The runtime fails only once the output copy is inside its first write: a failure that came first would stop the copy before it had
	// read anything, as Run stops it whenever it returns, and there would be no write to wait for.
	f.waitGate = make(chan struct{})
	g := &gatedWriter{open: make(chan struct{}), started: make(chan struct{}, 1)}
	returned := make(chan error, 1)
	limit, stopLimit := context.WithTimeout(t.Context(), 10*time.Second)
	defer stopLimit()
	go func() {
		_, err := executor(t, f).Run(t.Context(), g, &bytes.Buffer{}, step(t, 0))
		returned <- err
	}()
	select {
	case <-g.started:
	case <-limit.Done():
		t.Fatal("the output was never written")
	}
	close(f.waitGate)
	quiet, stopQuiet := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer stopQuiet()
	select {
	case err := <-returned:
		t.Fatalf("Run returned (%v) while a write of the output copy was still going", err)
	case <-quiet.Done():
	}
	stopQuiet()
	close(g.open)
	select {
	case err := <-returned:
		if err == nil {
			t.Fatal("a runtime that failed gave no error")
		}
		if g.finished.Load() == 0 {
			t.Fatal("Run returned before the write ended")
		}
	case <-limit.Done():
		t.Fatal("Run did not return after the write ended")
	}
}
