package main

import (
	"encoding/json"
	"fmt"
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

// insteadOf is what the proxy says in place of the server.
type insteadOf struct {
	is                func(*http.Request) bool
	status            int
	contentType, body string
}

// troubledWay is a proxy in front of the server that answers in the server's place the calls a test names.
type troubledWay struct {
	url     string
	instead atomic.Pointer[insteadOf]
	refused atomic.Int64
}

func (p *troubledWay) answers(is func(*http.Request) bool, status int, contentType, body string) {
	p.instead.Store(&insteadOf{is: is, status: status, contentType: contentType, body: body})
}

// troubles answers 503 as the server says it, so that the Station takes it for the server's own word.
func (p *troubledWay) troubles(is func(*http.Request) bool) {
	p.answers(is, http.StatusServiceUnavailable, "application/problem+json", `{"type":"urn:launchway:problem:unavailable","code":"unavailable","status":503,"title":"Unavailable"}`)
}

func (p *troubledWay) recovers() { p.instead.Store(nil) }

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
		if a := p.instead.Load(); a != nil && a.is(r) {
			p.refused.Add(1)
			rw.Header().Set("Content-Type", a.contentType)
			rw.WriteHeader(a.status)
			if _, werr := io.WriteString(rw, a.body); werr != nil {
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
	root := untilStopped()
	go func() { done <- a.Run(root) }()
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

// rewrite changes the one kept result on the disk, and returns what it holds then.
func (k *keptWorld) rewrite(change func(map[string]any)) map[string]any {
	t := k.t
	t.Helper()
	names := k.kept()
	if len(names) != 1 {
		t.Fatalf("kept: %v", names)
	}
	raw, err := os.ReadFile(names[0])
	if err != nil {
		t.Fatal(err)
	}
	said := map[string]any{}
	if err = json.Unmarshal(raw, &said); err != nil {
		t.Fatal(err)
	}
	change(said)
	if raw, err = json.Marshal(said); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(names[0], raw, 0o600); err != nil {
		t.Fatal(err)
	}
	return said
}

// held is the item and the fence of the one kept result.
func (k *keptWorld) held() (uuid.UUID, int64) {
	k.t.Helper()
	said := k.rewrite(func(map[string]any) {})
	fence, ok := said["fence"].(float64)
	if !ok {
		k.t.Fatalf("the kept result: %v", said)
	}
	return uuid.MustParse(textOf(k.t, said, "item")), int64(fence)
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
	said := k.rewrite(func(said map[string]any) {
		said["until"] = said["ended_at"] // so that a try ends after the send limit, not after the lease the step had
	})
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

// A result the server does not take while the step's own run of the program goes on is kept and sent in that run: the Organization
// is suspended for a while, or something on the way answers a page with 200.
func TestAResultNotTakenDuringARunIsDeliveredInThatRun(t *testing.T) {
	for name, answer := range map[string]struct {
		status            int
		contentType, body string
	}{
		"the Organization is suspended": {http.StatusForbidden, "application/problem+json", `{"type":"urn:launchway:problem:organization_suspended","code":"organization_suspended","status":403,"title":"Suspended"}`},
		"a page with 200":               {http.StatusOK, "text/html", "<html><body>Sign in</body></html>"},
	} {
		t.Run(name, func(t *testing.T) {
			k := newKeptWorld(t)
			k.way.answers(isResult, answer.status, answer.contentType, answer.body)
			k.run()
			id := k.w.start(t)
			lookUntil(t, "the result to be sent twice and not taken", func() bool { return k.way.refused.Load() >= 2 })
			if got := k.status(id); got != "running" {
				t.Fatalf("the Flight while its result is not taken: %s", got)
			}
			k.way.recovers()
			lookUntil(t, "nothing to be left", func() bool { return len(k.left()) == 0 })
			lookUntil(t, "the Flight to end", func() bool { return k.status(id) != "running" })
			if got := k.status(id); got != "succeeded" {
				t.Fatalf("the Flight: %s", got)
			}
		})
	}
}

// The server takes the item away while its result is being sent: nothing of the step stays on the disk.
func TestAStepTakenAwayWhileItsResultIsSentLeavesNothing(t *testing.T) {
	k := newKeptWorld(t)
	k.way.troubles(isResult)
	k.run()
	id := k.w.start(t)
	lookUntil(t, "the result to be sent and not taken", func() bool { return k.way.refused.Load() > 0 && len(k.kept()) == 1 })
	item, fence := k.held()
	direct := k.id
	direct.Server = k.w.base
	other, err := client.New(direct)
	if err != nil {
		t.Fatal(err)
	}
	if err = other.Drop(t.Context(), item, fence); err != nil {
		t.Fatal(err)
	}
	lookUntil(t, "everything of the step to be removed", func() bool { return len(k.left()) == 0 })
	k.way.recovers()
	if got := k.status(id); got == "succeeded" {
		t.Fatalf("the Flight: %s", got)
	}
}

// The log of a kept result that cannot be sent is waited for one hour after the step ended; then the result is sent, and the Flight
// says that the log was not kept.
func TestAResultWhoseLogCannotBeSentGoesWithoutItAfterAnHour(t *testing.T) {
	k := newKeptWorld(t)
	old, _, _ := k.endedUnreported()
	k.rewrite(func(said map[string]any) {
		at := time.Now().Add(-2 * time.Hour).Format(time.RFC3339Nano)
		said["ended_at"], said["until"], said["is_log_ended"] = at, at, false
	})
	k.way.troubles(func(r *http.Request) bool { return strings.Contains(r.URL.Path, "/objects") })
	k.run()
	lookUntil(t, "the result to be delivered", func() bool { return len(k.kept()) == 0 })
	lookUntil(t, "the Flight to end", func() bool { return k.status(old) != "running" })
	status, got := k.w.callAs(t, k.w.viewer.Text, "GET", "/v1/organizations/acme/flights/"+old, "", "")
	if status != http.StatusOK || got["status"] != "succeeded" || !strings.Contains(fmt.Sprint(got["problems"]), "was not kept") {
		t.Fatalf("the Flight: %d %v", status, got)
	}
}
