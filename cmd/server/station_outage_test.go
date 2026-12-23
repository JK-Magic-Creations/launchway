//go:build runtime

package main

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	stepcontainer "github.com/jk-magic-creations/launchway-kernel/station/container"
	"github.com/jk-magic-creations/launchway-kernel/station/flight"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
)

// line is the way from the Station to the server: a proxy that a test cuts, and points at the server that came back on another port.
type line struct {
	address string
	mu      sync.Mutex
	server  string // empty while the line is cut
	open    map[net.Conn]bool
}

func newLine(t *testing.T, server string) *line {
	t.Helper()
	at, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	l := &line{address: "http://" + at.Addr().String(), server: strings.TrimPrefix(server, "http://"), open: map[net.Conn]bool{}}
	t.Cleanup(func() { _ = at.Close(); l.point("") })
	go func() {
		for {
			from, aerr := at.Accept()
			if aerr != nil {
				return
			}
			go l.carry(from)
		}
	}()
	return l
}

// point cuts every connection, and sends the next ones to the server given, or nowhere.
func (l *line) point(server string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.server = strings.TrimPrefix(server, "http://")
	for c := range l.open {
		_ = c.Close()
	}
	clear(l.open)
}

func (l *line) carry(from net.Conn) {
	l.mu.Lock()
	server := l.server
	l.mu.Unlock()
	defer func() { _ = from.Close() }()
	if server == "" {
		return
	}
	to, err := net.DialTimeout("tcp", server, 5*time.Second)
	if err != nil {
		return
	}
	defer func() { _ = to.Close() }()
	l.mu.Lock()
	if l.server != server {
		l.mu.Unlock()
		return
	}
	l.open[from], l.open[to] = true, true
	l.mu.Unlock()
	go func() { _, _ = io.Copy(to, from); _ = to.Close() }()
	_, _ = io.Copy(from, to)
}

// outageWorld is a real server behind a line, with a real Station that runs containers, all by the real clock.
type outageWorld struct {
	flightsWorld
	line *line
	ex   *heardExecutor
	id   string
}

// Each step says once a second that it runs, for 200 seconds: longer than the cut, and than the lease of a step that is repeated.
const outageDefinition = `defaults: {image: 'docker.io/library/alpine:3.25'}
steps:
  once:
    run: 'trap "exit 9" TERM; for i in $(seq 200); do echo "once beat $(date +%s)"; sleep 1; done; echo "once done"'
  again:
    run: 'trap "exit 9" TERM; for i in $(seq 200); do echo "again beat $(date +%s)"; sleep 1; done; echo "again done"'
    retry: { times: 1, on: [infrastructure] }
`

func newOutage(t *testing.T) *outageWorld {
	t.Helper()
	f := startFlightsAt(t, clock.Real())
	f.real = clock.Real()
	w := &outageWorld{flightsWorld: f, line: newLine(t, f.r.base)}
	pool, code := f.pool(f.r, "acme", "builders", 1)
	behind := *f.r
	behind.base = w.line.address
	st := joinProgram(t, f.stationWorld, &behind, "acme", code)
	f.makePipeline(pool)
	gitProgram, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	gc, err := git.New(t.Context(), git.Config{Runner: localOrigin{path: makeOrigin(t, gitProgram, outageDefinition)}, Program: gitProgram, Scratch: filepath.Join(dir, "git"), AllowLocal: true})
	if err != nil {
		t.Fatal(err)
	}
	rt, sock := realRuntime(t)
	containers, err := stepcontainer.New(stepcontainer.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: 10 * time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	w.ex = &heardExecutor{Executor: containers}
	logs := filepath.Join(dir, "logs")
	if err = os.Mkdir(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	a, err := agent.New(agent.Config{Server: &programServer{Client: st.cl}, Client: st.cl, Clock: clock.Real(), Slots: 2, Grace: 5 * time.Second, Log: slog.New(slog.NewTextHandler(testLog{t}, nil))})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("pipelines.plan", &flight.PlanHandler{Git: gc})
	a.Register("pipelines.step", flight.NewStepHandler(w.ex, gc, nil, filepath.Join(dir, "work"), logs))
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if rerr := <-done; rerr != nil {
			t.Errorf("the Station ended with %v", rerr)
		}
		w.r.stop()
		<-w.r.done
	})
	status, text := f.start(developer, "start-outage-1", ``)
	if status != 201 {
		t.Fatalf("start: %d %s", status, text)
	}
	w.id = f.decode(text).ID
	w.await("both steps to run", 2*time.Minute, func() bool { return len(w.beats("once")) == 1 && len(w.beats("again")) == 1 })
	return w
}

// stopServer ends the server; startServer starts one on the same database, as a rollout or a restart of its machine does.
func (w *outageWorld) stopServer() {
	w.t.Helper()
	w.r.stop()
	<-w.r.done
}

func (w *outageWorld) startServer() {
	w.t.Helper()
	w.r = startOn(w.t, w.setup, w.wire)
}

func (w *outageWorld) pass(what string, d time.Duration) {
	w.t.Helper()
	if err := wait.For(w.t.Context(), what, d); err != nil {
		w.t.Fatal(err)
	}
}

func (w *outageWorld) await(what string, limit time.Duration, is func() bool) {
	w.t.Helper()
	for end := time.Now().Add(limit); !is(); {
		if time.Now().After(end) {
			w.t.Fatalf("%s did not happen in %s\nthe Flight: %s\nthe steps: %s", what, limit, w.read(""), w.read("/steps"))
		}
		w.pass(what, 2*time.Second)
	}
}

func (w *outageWorld) read(part string) string {
	w.t.Helper()
	_, text, _ := w.r.call("GET", "/v1/organizations/acme/flights/"+w.id+part, viewer, "")
	return strings.ReplaceAll(text, " ", "")
}

// beats are the times each attempt of a step said that it ran, by what its container wrote on the Station's machine, as the executor heard
// it: the first and the last, the attempts in the order they began. It is what happened, whatever the server says.
func (w *outageWorld) beats(step string) (out [][2]int64) {
	pattern := regexp.MustCompile(step + ` beat (\d+)`)
	for _, said := range w.ex.heard() {
		if all := pattern.FindAllStringSubmatch(said, -1); len(all) > 0 {
			first, _ := strconv.ParseInt(all[0][1], 10, 64)
			last, _ := strconv.ParseInt(all[len(all)-1][1], 10, 64)
			out = append(out, [2]int64{first, last})
		}
	}
	slices.SortFunc(out, func(a, b [2]int64) int { return int(a[0] - b[0]) })
	return out
}

// wantBoth checks how an outage of three minutes ends: the step nothing repeats ran once, through it, and succeeded with its whole log; the
// step that is repeated was ended, and its second attempt began after the first one was over.
func (w *outageWorld) wantBoth() {
	w.t.Helper()
	w.await("the Flight to succeed", 8*time.Minute, func() bool { return strings.Contains(w.read(""), `"status":"succeeded"`) })
	once, again := w.beats("once"), w.beats("again")
	w.t.Logf("once ran %v, again ran %v", once, again)
	if len(once) != 1 || once[0][1]-once[0][0] < 195 {
		w.t.Errorf("the step that nothing repeats ran %v, want once and to its end", once)
	}
	if len(again) != 2 || again[0][1] >= again[1][0] || again[0][1]-again[0][0] > 150 {
		w.t.Errorf("the step that is repeated ran %v, want an attempt that was ended and another after it", again)
	}
	for _, step := range []string{"once", "again"} {
		_, log, _ := w.r.call("GET", "/v1/organizations/acme/flights/"+w.id+"/steps/"+step+"/log", viewer, "")
		if !strings.Contains(log, step+" done") {
			w.t.Errorf("the log of %s does not have its end: %d bytes", step, len(log))
		}
	}
}

const outage = 3 * time.Minute

// The server is away for three minutes while a step of each kind runs.
func TestRealOutageOfTheServer(t *testing.T) {
	t.Parallel()
	w := newOutage(t)
	w.stopServer()
	w.pass("the outage", outage)
	w.startServer()
	w.line.point(w.r.base)
	w.wantBoth()
}

// The line between a Station and the server is cut for three minutes: the server runs on, says that the Station is silent, and calls lost only
// the step that is repeated.
func TestRealOutageOfTheLine(t *testing.T) {
	t.Parallel()
	w := newOutage(t)
	w.line.point("")
	w.pass("the cut to be noticed", time.Minute)
	if steps := w.read("/steps"); strings.Count(steps, "station_silent_since") != 2 {
		t.Errorf("a minute into the cut the steps are %s", steps)
	}
	w.pass("the outage", outage-time.Minute)
	w.line.point(w.r.base)
	w.wantBoth()
}

// Both at once: the line is cut, and the server goes away during the cut and comes back before the line does.
func TestRealOutageOfTheServerAndTheLine(t *testing.T) {
	t.Parallel()
	w := newOutage(t)
	w.line.point("")
	w.pass("the server to go away", 30*time.Second)
	w.stopServer()
	w.pass("the server to come back", 2*time.Minute)
	w.startServer()
	w.pass("the line to come back", 30*time.Second)
	w.line.point(w.r.base)
	w.wantBoth()
}

// A Flight is canceled while the line is cut: it goes on stopping, and says so, for as long as the step runs; when the line is back the
// Station hears of it, and nothing runs once the Flight is canceled.
func TestRealCancelDuringACut(t *testing.T) {
	t.Parallel()
	w := newOutage(t)
	w.line.point("")
	w.pass("the cut to be noticed", 40*time.Second)
	if status, text, _ := w.r.call("POST", "/v1/organizations/acme/flights/"+w.id+"/cancel", developer, `{}`, "Idempotency-Key", "cancel-outage-1"); status != 200 {
		t.Fatalf("the cancel: %d %s", status, text)
	}
	w.pass("more than the time an answering Station has", 125*time.Second)
	if f, steps := w.read(""), w.read("/steps"); !strings.Contains(f, `"stopping":true`) || !strings.Contains(steps, "station_silent_since") {
		t.Errorf("during the cut the Flight is %s and its steps %s", f, steps)
	}
	if once := w.beats("once"); len(once) != 1 || time.Now().Unix()-once[0][1] > 10 {
		t.Errorf("the step nothing repeats beat %v, and is said to run", once)
	}
	w.line.point(w.r.base)
	w.await("the cancel", time.Minute, func() bool { return strings.Contains(w.read(""), `"status":"canceled"`) })
	at := time.Now().Unix()
	w.pass("anything that still runs to show", 5*time.Second)
	for _, step := range []string{"once", "again"} {
		if ran := w.beats(step); len(ran) != 1 || ran[0][1] > at {
			t.Errorf("%s ran %v, want one attempt that ended before the Flight did, at %d", step, ran, at)
		}
	}
	// What the step wrote during the cut is in the log the server has, to the last beat.
	ran := w.beats("once")
	if log := w.stepLog(w.id, "once"); len(ran) != 1 || !strings.Contains(log, fmt.Sprintf("once beat %d", ran[0][1])) {
		t.Errorf("the log of the canceled step ends %q, and the step beat %v", log[max(0, len(log)-200):], ran)
	}
}
