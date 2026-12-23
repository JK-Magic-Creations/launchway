package main

import (
	"encoding/json"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/httpclient"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/flight"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
)

// The result a Station keeps on its disk, against the real server: the way from the Station to it is a proxy that answers in trouble for
// the calls a test names, so what the server itself answers about the lease, the fence and the lost item is what is judged.

const keptDefinition = `defaults: {image: 'registry.example/tool:1'}
steps:
  only: {run: build}
`

// troubledWay is a proxy in front of the server that answers 503 to the calls isTroubled names.
type troubledWay struct {
	url        string
	isTroubled atomic.Pointer[func(*http.Request) bool]
	refused    atomic.Int64
}

func (p *troubledWay) troubles(is func(*http.Request) bool) { p.isTroubled.Store(&is) }
func (p *troubledWay) recovers()                            { p.isTroubled.Store(nil) }

func newTroubledWay(t *testing.T, server string) *troubledWay {
	t.Helper()
	at, err := url.Parse(server)
	if err != nil {
		t.Fatal(err)
	}
	opts := []httpclient.Option{httpclient.WithMaxRedirects(0)}
	for _, n := range httpclient.LocalNetworks() {
		opts = append(opts, httpclient.WithAllowedRange(httpclient.Range{Name: "the test's server", Prefix: n}))
	}
	on, err := httpclient.New(time.Minute, opts...)
	if err != nil {
		t.Fatal(err)
	}
	p := &troubledWay{}
	s := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		if is := p.isTroubled.Load(); is != nil && (*is)(r) {
			p.refused.Add(1)
			// As the server says it, so that the Station takes it for the server's own word.
			rw.Header().Set("Content-Type", "application/problem+json")
			rw.WriteHeader(http.StatusServiceUnavailable)
			if _, werr := io.WriteString(rw, `{"type":"urn:launchway:problem:unavailable","code":"unavailable","status":503,"title":"Unavailable"}`); werr != nil {
				t.Log(werr)
			}
			return
		}
		carryOn(t, on, at.Host, rw, r)
	}))
	t.Cleanup(s.Close)
	p.url = s.URL
	return p
}

// carryOn sends a request of the Station on to the server, with the host the Station asked for, and answers with what the server says.
func carryOn(t *testing.T, on *httpclient.Client, server string, rw http.ResponseWriter, r *http.Request) {
	out := r.Clone(r.Context())
	out.RequestURI = ""
	out.URL.Scheme, out.URL.Host = "http", server
	resp, err := on.Do(r.Context(), out)
	if err != nil {
		rw.WriteHeader(http.StatusBadGateway)
		return
	}
	defer func() {
		if cerr := resp.Body.Close(); cerr != nil {
			t.Log(cerr)
		}
	}()
	maps.Copy(rw.Header(), resp.Header)
	rw.WriteHeader(resp.StatusCode)
	if _, err = io.Copy(rw, resp.Body); err != nil {
		t.Log(err) // the Station went away
	}
}

func isResult(r *http.Request) bool { return strings.HasSuffix(r.URL.Path, "/step-result") }

// keptWorld is a Station's disk and identity, which outlive the runs of its program.
type keptWorld struct {
	t               *testing.T
	w               *cloneWorld
	way             *troubledWay
	id              client.Config
	work, logs, git string
}

func newKeptWorld(t *testing.T) *keptWorld {
	t.Helper()
	w := newCloneWorldOn(t, newSetup(t), "-station-renew-every", "1s")
	w.repository(t, "payments", "private")
	w.pushes(t)(".launchway/pipeline.yaml", keptDefinition, "pipeline")
	status, repo := w.callAs(t, w.owner.Text, "GET", "/v1/organizations/acme/git/repositories/payments", "", "")
	if status != 200 {
		t.Fatalf("the repository: %d %v", status, repo)
	}
	id, _ := w.joinStation(t, "")
	w.register(t, textOf(t, repo, "id"))
	dir := t.TempDir()
	k := &keptWorld{t: t, w: w, way: newTroubledWay(t, w.base), id: id, work: filepath.Join(dir, "work"), logs: filepath.Join(dir, "logs"), git: filepath.Join(dir, "git")}
	k.id.Server = k.way.url
	if err := os.Mkdir(k.logs, 0o700); err != nil {
		t.Fatal(err)
	}
	return k
}

// run is one run of the Station's program; what it returns ends it.
func (k *keptWorld) run() (stop func()) {
	t := k.t
	t.Helper()
	cfg := k.id
	var err error
	if cfg.Start, err = uuid.NewV7(); err != nil {
		t.Fatal(err)
	}
	cl, err := client.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	gc, err := git.New(t.Context(), git.Config{Runner: &stationGit{}, Program: k.w.binary, Scratch: k.git, CAFile: k.w.caFile})
	if err != nil {
		t.Fatal(err)
	}
	said := &lockedBuffer{}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the log of a run of the Station:\n%s", said.String())
		}
	})
	log := slog.New(slog.NewTextHandler(said, nil))
	a, err := agent.New(agent.Config{Server: &programServer{Client: cl}, Client: cl, Clock: gitDoorClock{}, Slots: 2, Grace: 100 * time.Millisecond, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("pipelines.plan", &flight.PlanHandler{Git: gc, Log: log})
	h := flight.NewStepHandler(&walkSteps{release: make(chan struct{})}, gc, nil, k.work, k.logs)
	h.Log, h.SendLimit = log, time.Second
	a.Register("pipelines.step", h)
	done := make(chan error, 1)
	go func() { done <- a.Run(t.Context()) }()
	var isStopped bool
	stop = func() {
		if isStopped {
			return
		}
		isStopped = true
		a.Stop()
		if err := <-done; err != nil {
			t.Errorf("the Station ended: %v", err)
		}
	}
	t.Cleanup(stop)
	return stop
}

func (k *keptWorld) kept() []string {
	k.t.Helper()
	names, err := filepath.Glob(filepath.Join(k.logs, "*.result.json"))
	if err != nil {
		k.t.Fatal(err)
	}
	return names
}

// left is every file of items on the Station's disk: results, logs and workspaces.
func (k *keptWorld) left() []string {
	k.t.Helper()
	var out []string
	for _, dir := range []string{k.logs, k.work} {
		entries, err := os.ReadDir(dir)
		if err != nil && !os.IsNotExist(err) {
			k.t.Fatal(err)
		}
		for _, e := range entries {
			out = append(out, e.Name())
		}
	}
	return out
}

// status is the status of a Flight, waited for while the server has had too many requests of the test.
func (k *keptWorld) status(id string) (said string) {
	k.t.Helper()
	lookUntil(k.t, "the Flight to be read", func() bool {
		status, got := k.w.callAs(k.t, k.w.viewer.Text, "GET", "/v1/organizations/acme/flights/"+id, "", "")
		if status == http.StatusOK {
			said = textOf(k.t, got, "status")
		}
		return status == http.StatusOK
	})
	return said
}

// endedUnreported runs a step on a first run of the program whose result the server does not take, and stops the program: the result
// stays on the disk, with the lease the Station had gone by its own clock. It returns the Flight and the item.
func (k *keptWorld) endedUnreported() (flightID string, item uuid.UUID, fence int64) {
	t := k.t
	t.Helper()
	k.way.troubles(isResult)
	stop := k.run()
	flightID = k.w.start(t)
	lookUntil(t, "the result to be sent and not taken", func() bool { return k.way.refused.Load() > 0 && len(k.kept()) == 1 })
	stop()
	names := k.kept()
	if len(names) != 1 {
		t.Fatalf("kept after the first run: %v", names)
	}
	raw, err := os.ReadFile(names[0])
	if err != nil {
		t.Fatal(err)
	}
	said := map[string]any{}
	if err = json.Unmarshal(raw, &said); err != nil {
		t.Fatal(err)
	}
	said["until"] = said["ended_at"] // so that a try ends after the send limit, not after the lease the step had
	if raw, err = json.Marshal(said); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(names[0], raw, 0o600); err != nil {
		t.Fatal(err)
	}
	at, ok := said["fence"].(float64)
	if !ok {
		t.Fatalf("the kept result: %v", said)
	}
	return flightID, uuid.MustParse(textOf(t, said, "item")), int64(at)
}

// The server is in trouble for longer than one try when the program starts again, and recovers: the step ends with its own result in
// the same run, and new work is taken meanwhile.
func TestAKeptResultIsDeliveredInTheSameRunOnceTheServerRecovers(t *testing.T) {
	k := newKeptWorld(t)
	old, item, _ := k.endedUnreported()
	k.way.refused.Store(0)
	k.way.troubles(func(r *http.Request) bool { return isResult(r) && strings.Contains(r.URL.Path, item.String()) })
	k.run()
	status, started := k.w.callAs(t, k.w.owner.Text, "POST", paymentsFlights, "", "start-payments-2")
	if status != http.StatusCreated {
		t.Fatalf("start the second Flight: %d %v", status, started)
	}
	other := textOf(t, started, "id")
	lookUntil(t, "new work to be done while a result is kept", func() bool { return k.status(other) == "succeeded" })
	lookUntil(t, "a second try", func() bool { return k.way.refused.Load() >= 6 })
	if got := k.status(old); got != "running" {
		t.Fatalf("the step whose result is kept: %s", got)
	}
	k.way.recovers()
	lookUntil(t, "the kept result to be delivered", func() bool { return len(k.kept()) == 0 })
	lookUntil(t, "the Flight to end", func() bool { return k.status(old) != "running" })
	if got := k.status(old); got != "succeeded" {
		t.Fatalf("the Flight of the kept result: %s", got)
	}
}

// Nothing of the server answers when the program starts again.
func TestAKeptResultOutlastsAServerThatAnswersNothingAtTheStart(t *testing.T) {
	k := newKeptWorld(t)
	old, _, _ := k.endedUnreported()
	k.way.refused.Store(0)
	k.way.troubles(func(*http.Request) bool { return true })
	k.run()
	lookUntil(t, "several tries", func() bool { return k.way.refused.Load() >= 8 })
	k.way.recovers()
	lookUntil(t, "the Flight to end", func() bool { return k.status(old) != "running" })
	if got := k.status(old); got != "succeeded" || len(k.kept()) != 0 {
		t.Fatalf("the Flight of the kept result: %s, kept %v", got, k.kept())
	}
}

// The server no longer counts the item as the Station's: the refusal is final, everything of the step goes, and the step keeps the end the
// server gave it.
func TestAKeptResultOfAnItemTheServerTookAwayIsRemoved(t *testing.T) {
	k := newKeptWorld(t)
	old, item, fence := k.endedUnreported()
	other, err := client.New(func() client.Config { c := k.id; c.Server = k.w.base; return c }())
	if err != nil {
		t.Fatal(err)
	}
	if err = other.Drop(t.Context(), item, fence); err != nil {
		t.Fatal(err)
	}
	k.way.recovers()
	k.run()
	lookUntil(t, "everything of the step to be removed", func() bool { return len(k.left()) == 0 })
	if got := k.status(old); got == "succeeded" {
		t.Fatalf("the Flight of a result the server took no more: %s", got)
	}
}
