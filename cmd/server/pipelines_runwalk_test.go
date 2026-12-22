package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/flight"
	"github.com/jk-magic-creations/launchway-kernel/station/git"
)

// The controls of the run page, walked against the real server with a real Station: every request is sent as the page sends it, with
// the browser's session, and what the page reads of the answers is checked.

// walkSteps stands in for the containers: a step's command is its name. The step "test" fails while failTest is set, and a step
// started while hold is set runs until it is told to stop or the test releases it.
type walkSteps struct {
	failTest, hold atomic.Bool
	release        chan struct{}
}

func (*walkSteps) Pull(context.Context, string) (string, error) {
	return "sha256:" + strings.Repeat("a", 64), nil
}

func (e *walkSteps) Run(ctx context.Context, stdout, _ io.Writer, s agent.Step) (agent.Outcome, error) {
	name := strings.Join(s.Commands, "")
	if _, err := io.WriteString(stdout, "ran "+name+"\n"); err != nil {
		return agent.Outcome{}, err
	}
	if e.hold.Load() {
		select {
		case <-e.release:
		case <-s.Stop:
			return agent.Outcome{Exit: 143, Canceled: true}, nil
		case <-ctx.Done():
			return agent.Outcome{Exit: agent.NoExit}, ctx.Err()
		}
	}
	if name == "test" && e.failTest.Load() {
		return agent.Outcome{Exit: 1}, nil
	}
	return agent.Outcome{}, nil
}

func (*walkSteps) Cancel(string)                                  {}
func (*walkSteps) Cleanup(context.Context, agent.Step) error      { return nil }
func (*walkSteps) ForceCleanup(context.Context, agent.Step) error { return nil }
func (*walkSteps) EndLeft(context.Context, string) error          { return nil }

const walkDefinition = `on: {push: {}}
supersede: {default_branch: true}
defaults: {image: 'registry.example/tool:1'}
steps:
  build: {run: build}
  test: {run: test, needs: build}
  publish: {run: publish, needs: test}
`

// walkStation runs a Station of two slots, so that the Flight of a newer push is read while an older one holds a slot.
func walkStation(t *testing.T, w *cloneWorld, cl *client.Client, steps *walkSteps) {
	t.Helper()
	dir := t.TempDir()
	gc, err := git.New(t.Context(), git.Config{Runner: &stationGit{}, Program: w.binary, Scratch: filepath.Join(dir, "git"), CAFile: w.caFile})
	if err != nil {
		t.Fatal(err)
	}
	logs := filepath.Join(dir, "logs")
	if err = os.Mkdir(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	said := &lockedBuffer{}
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("the Station's log:\n%s", said.String())
		}
	})
	log := slog.New(slog.NewTextHandler(said, nil))
	a, err := agent.New(agent.Config{Server: &programServer{Client: cl}, Client: cl, Clock: gitDoorClock{}, Slots: 2, Grace: 5 * time.Second, Log: log})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("pipelines.plan", &flight.PlanHandler{Git: gc, Log: log})
	handler := flight.NewStepHandler(steps, gc, nil, filepath.Join(dir, "work"), logs)
	handler.Log = log
	a.Register("pipelines.step", handler)
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("the Station ended: %v", err)
		}
	})
}

// walk is the page's side: the browser's session on the running world.
type walk struct {
	t    *testing.T
	w    *cloneWorld
	sent int
}

// page sends a request as the page does and returns the status and the answer. A change has a key of its own.
func (p *walk) page(method, path string, body any) (int, map[string]any) {
	p.t.Helper()
	var headers []string
	if method != http.MethodGet {
		p.sent++
		headers = []string{"Idempotency-Key", fmt.Sprintf("the-page-%d", p.sent)}
	}
	status, raw := p.w.r.browse(p.w.session.cookies, method, "/v1/organizations/acme"+path, body, headers...)
	got := map[string]any{}
	if err := json.Unmarshal(raw, &got); err != nil {
		p.t.Fatalf("%s %s: %d %s", method, path, status, raw)
	}
	return status, got
}

// until reads a Flight until it is as wanted.
func (p *walk) until(id, what string, is func(map[string]any) bool) map[string]any {
	p.t.Helper()
	var got map[string]any
	lookUntil(p.t, what, func() bool {
		var status int
		status, got = p.w.callAs(p.t, p.w.viewer.Text, "GET", "/v1/organizations/acme/flights/"+id, "", "")
		return status == 200 && is(got)
	})
	return got
}

func over(got map[string]any) bool {
	return got["status"] == "succeeded" || got["status"] == "failed" || got["status"] == "canceled"
}

// steps is each step of a Flight by its name.
func (p *walk) steps(id string) map[string]map[string]any {
	p.t.Helper()
	status, got := p.page("GET", "/flights/"+id+"/steps?limit=200", nil)
	items, ok := got["items"].([]any)
	if status != 200 || !ok {
		p.t.Fatalf("the steps: %d %v", status, got)
	}
	out := map[string]map[string]any{}
	for _, item := range items {
		step, is := item.(map[string]any)
		if !is {
			p.t.Fatalf("a step: %v", item)
		}
		out[fmt.Sprint(step["step"])] = step
	}
	return out
}

// runsAgain plans a repeat with the query the page builds, checks what it would run, starts it with the body the page sends, and
// waits for it: the steps it ran are its own, the others were taken over from the first.
func (p *walk) runsAgain(first, query string, body map[string]any, runs ...string) string {
	p.t.Helper()
	status, plan := p.page("GET", "/flights/"+first+"/rerun-plan"+query, nil)
	if status != 200 || fmt.Sprint(plan["runs"]) != fmt.Sprint(runs) || saidYes(plan, "reads_definition") {
		p.t.Fatalf("the plan of %q: %d %v, want to run %v", query, status, plan, runs)
	}
	status, made := p.page("POST", "/flights/"+first+"/rerun", body)
	if status != 201 || made["trigger"] != "rerun" {
		p.t.Fatalf("the repeat of %q: %d %v", query, status, made)
	}
	id := textOf(p.t, made, "id")
	got := p.until(id, "the repeat to end", over)
	if got["status"] != "succeeded" {
		p.t.Fatalf("the repeat of %q: %v", query, got)
	}
	if mapAt(got, "rerun_of")["id"] != first {
		p.t.Errorf("the repeat of %q names %v", query, got["rerun_of"])
	}
	taken := 0
	for name, step := range p.steps(id) {
		if step["taken_from"] != nil {
			taken++
			if strings.Contains(fmt.Sprint(runs), name) {
				p.t.Errorf("the repeat of %q took over %s", query, name)
			}
		}
	}
	if taken != 3-len(runs) {
		p.t.Errorf("the repeat of %q took over %d steps, want %d", query, taken, 3-len(runs))
	}
	return id
}

// mapAt is the object at a key of an answer, empty when there is none.
func mapAt(got map[string]any, key string) map[string]any {
	m, ok := got[key].(map[string]any)
	if !ok {
		return map[string]any{}
	}
	return m
}

// saidYes says whether an answer says true at a key.
func saidYes(got map[string]any, key string) bool {
	said, ok := got[key].(bool)
	return ok && said
}

func TestTheRunPagesControlsOnTheRealServerWithAStation(t *testing.T) {
	w := newCloneWorldOn(t, newSetup(t), "-station-renew-every", "1s")
	// The repository, with a working copy kept, so that a later push can be made.
	w.repository(t, "payments", "private")
	dir, _ := w.local(t)
	push := func(path, text, say string) string {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(path)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		w.must(t, dir, "", "add", "-A")
		w.must(t, dir, "", "commit", "-q", "-m", say)
		w.must(t, dir, w.owner.Text, "push", "-q", w.url("acme", "payments"), "HEAD:refs/heads/main")
		return w.must(t, dir, "", "rev-parse", "HEAD")
	}
	push(".launchway/pipeline.yaml", walkDefinition, "pipeline")
	status, repo := w.callAs(t, w.owner.Text, "GET", "/v1/organizations/acme/git/repositories/payments", "", "")
	if status != 200 {
		t.Fatalf("the repository: %d %v", status, repo)
	}
	cl, _ := w.station(t, "")
	w.register(t, textOf(t, repo, "id"))
	steps := &walkSteps{release: make(chan struct{})}
	walkStation(t, w, cl, steps)
	t.Cleanup(func() { close(steps.release) }) // before the Station is stopped
	p := &walk{t: t, w: w}

	p.runAgain(steps)
	steps.hold.Store(true)
	p.cancelARunningStep()
	p.replacedByAPush(push)
}

// runAgain runs a run again: what failed, every step, and from one step.
func (p *walk) runAgain(steps *walkSteps) {
	p.t.Helper()
	steps.failTest.Store(true)
	first := p.w.start(p.t)
	if got := p.until(first, "the first Flight to end", over); got["status"] != "failed" || got["commit"] == nil {
		p.t.Fatalf("the first Flight: %v", got)
	}
	steps.failTest.Store(false)
	p.runsAgain(first, "?failed=true", map[string]any{"failed": true}, "test", "publish")
	all := p.runsAgain(first, "", map[string]any{}, "build", "test", "publish")
	p.runsAgain(first, "?steps=test", map[string]any{"steps": []string{"test"}}, "test", "publish")
	// From a step after the one that failed is refused, and the dialog shows why; from the same step of a run that passed it runs.
	status, plan := p.page("GET", "/flights/"+first+"/rerun-plan?steps=publish", nil)
	if status != 409 || !strings.Contains(fmt.Sprint(plan["detail"]), `the step "test" failed`) {
		p.t.Errorf("the plan from a step past the failure: %d %v", status, plan)
	}
	p.runsAgain(all, "?steps=publish", map[string]any{"steps": []string{"publish"}}, "publish")
}

// cancelARunningStep starts a run, cancels it while its first step runs, with a reason, and reads what the page then shows.
func (p *walk) cancelARunningStep() {
	p.t.Helper()
	status, started := p.page("POST", "/pipelines/payments/flights", map[string]any{})
	if status != 201 {
		p.t.Fatalf("start: %d %v", status, started)
	}
	open := textOf(p.t, started, "id")
	lookUntil(p.t, "the step to run", func() bool { return p.steps(open)["build"]["status"] == "running" })
	status, asked := p.page("POST", "/flights/"+open+"/cancel", map[string]any{"reason": "wrong branch"})
	if status != 200 || !saidYes(asked, "cancel_requested") {
		p.t.Fatalf("cancel: %d %v", status, asked)
	}
	ended := p.until(open, "the canceled Flight to end", over)
	said := fmt.Sprint(ended["status"], ", ", ended["cancel_reason"], ", ", ended["cancel_cause"], ", by a ", mapAt(ended, "canceled_by")["kind"])
	if said != "canceled, wrong branch, canceled, by a person" || ended["cancel_requested_at"] == nil {
		p.t.Errorf("the canceled Flight: %v", ended)
	}
	if build := p.steps(open)["build"]; build["status"] != "canceled" || build["exit_code"] != float64(143) {
		p.t.Errorf("the step that was stopped: %v", build)
	}
}

// replacedByAPush pushes twice to the branch, so that the newer push replaces the Flight of the older one, and then archives the
// pipeline while the newer one is open.
func (p *walk) replacedByAPush(push func(path, text, say string) string) {
	p.t.Helper()
	older := p.pushed(push("hello.txt", "one\n", "one"))
	lookUntil(p.t, "the older push's step to run", func() bool { return p.steps(older)["build"]["status"] == "running" })
	newer := p.pushed(push("hello.txt", "two\n", "two"))
	replaced := p.until(older, "the older Flight to be replaced", over)
	if replaced["status"] != "canceled" || replaced["cancel_cause"] != "replaced" || mapAt(replaced, "replaced_by")["id"] != newer {
		p.t.Errorf("the replaced Flight: %v", replaced)
	}
	p.cancelOfAnArchivedPipeline(newer)
}

// cancelOfAnArchivedPipeline archives the pipeline while a run of it is open: the run can still be canceled, though can.run says
// no and the answer has no word of its own for canceling.
func (p *walk) cancelOfAnArchivedPipeline(open string) {
	p.t.Helper()
	tag := p.etag("/v1/organizations/acme/pipelines/payments")
	status, archived := p.page("POST", "/pipelines/payments/archive", nil)
	if status == 428 || status == 412 {
		status, archived = p.ifMatch("/pipelines/payments/archive", tag)
	}
	if status != 200 {
		p.t.Fatalf("archive: %d %v", status, archived)
	}
	if can := mapAt(archived, "can"); saidYes(can, "run") || len(can) != 1 {
		p.t.Errorf("what an archived pipeline may be asked: %v", archived["can"])
	}
	if status, got := p.page("GET", "/flights/"+open, nil); status != 200 || over(got) {
		p.t.Fatalf("the newer Flight is not open after the pipeline was archived: %d %v", status, got)
	}
	if status, got := p.page("POST", "/flights/"+open+"/cancel", map[string]any{}); status != 200 || !saidYes(got, "cancel_requested") {
		p.t.Errorf("cancel a run of an archived pipeline: %d %v", status, got)
	}
	p.until(open, "the run of the archived pipeline to end", over)
}

// pushed waits for the Flight the push of a commit started and returns its id. It is found by the commit: the push that put the
// pipeline's file there, made before the pipeline was, may still be delivered after it and start a Flight of its own.
func (p *walk) pushed(commit string) string {
	p.t.Helper()
	var id string
	lookUntil(p.t, "the Flight of the push of "+commit, func() bool {
		status, got := p.w.callAs(p.t, p.w.viewer.Text, "GET", paymentsFlights, "", "")
		items, listed := got["items"].([]any)
		if !listed {
			return false
		}
		for _, item := range items {
			if f, ok := item.(map[string]any); ok && f["trigger"] == "push" && f["commit"] == commit {
				id = fmt.Sprint(f["id"])
			}
		}
		return status == 200 && id != ""
	})
	return id
}

func (p *walk) etag(path string) string {
	p.t.Helper()
	req, err := http.NewRequestWithContext(p.t.Context(), http.MethodGet, p.w.base+path, nil)
	if err != nil {
		p.t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+p.w.owner.Text)
	res, err := p.w.client.Do(p.t.Context(), req)
	if err != nil {
		p.t.Fatal(err)
	}
	if err := res.Body.Close(); err != nil {
		p.t.Fatal(err)
	}
	return res.Header.Get("ETag")
}

func (p *walk) ifMatch(path, tag string) (int, map[string]any) {
	p.t.Helper()
	status, raw := p.w.r.browse(p.w.session.cookies, "POST", "/v1/organizations/acme"+path, nil, "If-Match", tag, "Idempotency-Key", "the-page-archives")
	got := map[string]any{}
	if err := json.Unmarshal(raw, &got); err != nil {
		p.t.Fatalf("%s: %d %s", path, status, raw)
	}
	return status, got
}

// A server in the middle of an upgrade, with servers of the older release still allowed for, refuses to run a Flight again with 409
// and says what to wait for: the page shows those words. Canceling works all the same.
func TestTheRunPageIsToldWhyNoRunIsRepeatedBeforeTheUpgradeIsFinished(t *testing.T) {
	s := setupOn(t, testlib.DatabaseURLBeforeNamed(t, "pipelines", "contract_reruns", moduleSources(t)...))
	w := newCloneWorldOn(t, s)
	repo := w.hosted(t, "payments", walkDefinition)
	w.station(t, "")
	w.register(t, repo)
	p := &walk{t: t, w: w}
	status, started := p.page("POST", "/pipelines/payments/flights", map[string]any{})
	if status != 201 {
		t.Fatalf("start: %d %v", status, started)
	}
	id := textOf(t, started, "id")
	if status, got := p.page("POST", "/flights/"+id+"/cancel", map[string]any{}); status != 200 || got["status"] != "canceled" {
		t.Fatalf("cancel: %d %v", status, got)
	}
	for what, request := range map[string]func() (int, map[string]any){
		"the plan":   func() (int, map[string]any) { return p.page("GET", "/flights/"+id+"/rerun-plan", nil) },
		"the repeat": func() (int, map[string]any) { return p.page("POST", "/flights/"+id+"/rerun", map[string]any{}) },
	} {
		if status, got := request(); status != 409 || !strings.Contains(fmt.Sprint(got["detail"]), "removing migrations") {
			t.Errorf("%s: %d %v", what, status, got)
		}
	}
}
