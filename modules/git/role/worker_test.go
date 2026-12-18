package role

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type panicAfterHandoff struct{}

func (panicAfterHandoff) Run(_ context.Context, p Process) error {
	if strings.Contains(strings.Join(p.Args, " "), "receive-pack --stateless-rpc") {
		panic("runner failed after the push was handed off")
	}
	return nil
}

func heldTestJob(t *testing.T, h *harness) *pushJob {
	t.Helper()
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	l, err := h.storage.acquire(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(l.release)
	f, err := os.CreateTemp(t.TempDir(), "held-push")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := unstage(f); err != nil {
			t.Errorf("removing the held push: %v", err)
		}
	})
	w := &respWriter{ResponseWriter: httptest.NewRecorder()}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodPost, h.url(org, repo)+"/git-receive-pack", nil)
	u := RefUpdate{Ref: "refs/heads/main", Old: zeroID, New: strings.Repeat("a", 40)}
	c := &call{req: request{org: org, repo: repo, service: receivePack}, caller: "alice", out: new(atomic.Int64),
		rc: http.NewResponseController(w), abs: h.srv.clock.Now().Add(time.Minute)}
	job := &pushJob{w: w, r: r, c: c, l: l, held: &heldPush{file: f, req: pushRequest{updates: []RefUpdate{u}}}, done: make(chan struct{})}
	if !h.srv.audits.begin(h.srv.stopped, 1) {
		t.Fatal("could not reserve the job's audit")
	}
	job.audit = &h.srv.audits
	return job
}

func TestARunnerPanicAfterHandoffCompletesTheJobAsUnknown(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Limits.MaxConcurrent, c.Limits.MaxPerCaller, c.Limits.MaxPending = 1, 1, 1 })
	job := heldTestJob(t, h)
	c, u := job.c, job.held.req.updates[0]
	h.storage.git.runner = panicAfterHandoff{}
	if !h.srv.callbacks.begin(h.srv.stopped, 1) {
		t.Fatal("could not occupy generic callback capacity")
	}
	defer h.srv.callbacks.done()
	h.srv.pushes <- job
	waitCtx, cancelWait := context.WithTimeout(t.Context(), 500*time.Millisecond)
	defer cancelWait()
	select {
	case <-job.done:
	case <-waitCtx.Done():
		close(job.done) // Let the old worker's abandoned handler, if any, finish during cleanup.
		t.Fatal("the job was not completed after its runner panicked")
	}
	if c.push != PushUnknown || c.outcome != OutcomeUnknown {
		t.Fatalf("the panicking push was recorded as %s with outcome %s, want unknown", c.push, c.outcome)
	}
	notices := h.rec.received()
	if len(notices) != 1 || notices[0].State != PushUnknown || len(notices[0].Unknown) != 1 || notices[0].Unknown[0] != u {
		t.Fatalf("the conservative notice is %+v, want one unknown command", notices)
	}
	checkNoAudit(t, h.srv)
}
