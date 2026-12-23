package flight

import (
	"context"
	"io"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// idleServer gives no work: its claim waits for the loop to end.
type idleServer struct{ told chan struct{} } // told is closed when the server is told that an earlier run ended

func (idleServer) Claim(ctx context.Context, _, _ int) ([]client.Item, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}
func (idleServer) Renew(context.Context, uuid.UUID, int64) (client.Lease, error) {
	return client.Lease{}, nil
}
func (idleServer) Finish(context.Context, uuid.UUID, int64, string, string) (bool, error) {
	return false, nil
}
func (idleServer) Release(context.Context, uuid.UUID, int64) error { return nil }
func (idleServer) Drop(context.Context, uuid.UUID, int64) error    { return nil }
func (s idleServer) DropEarlier(_ context.Context, own bool) error {
	if !own {
		close(s.told)
	}
	return nil
}

// A Station that is never started again still keeps nothing past keptFor: the loop that tries again ages it.
func TestAKeptResultExpiresInAStationThatRunsOn(t *testing.T) {
	r, objs, _, disk := endedRun(t, 1, 3)
	r.m.failure = map[string]error{"step-result": &client.Error{Status: http.StatusServiceUnavailable}}
	h := r.startedAgain(disk, objs, io.Discard)
	clk := clock.NewFake(endedAt)
	var mu sync.Mutex
	var tried []time.Duration // how long after the step ended each wait began
	server := idleServer{told: make(chan struct{})}
	a, err := agent.New(agent.Config{Server: server, Clock: clk, Slots: 1, Wait: func(ctx context.Context, reason string, d time.Duration) error {
		if reason != "the next try to send what was kept" {
			return context.DeadlineExceeded // the try ends at its send limit
		}
		mu.Lock()
		defer mu.Unlock()
		tried = append(tried, clk.Since(endedAt))
		clk.Advance(d)
		if len(tried) > 1000 {
			<-ctx.Done()
		}
		return ctx.Err()
	}})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("pipelines.step", h)
	done := make(chan error, 1)
	go func() { done <- a.Run(t.Context()) }()
	within, end := context.WithTimeout(t.Context(), 30*time.Second)
	defer end()
	select {
	case <-server.told: // said only once nothing is kept
	case <-within.Done():
		t.Error("the result is still kept")
	}
	a.Stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(tried) < 100 || slices.Max(tried) > keptFor+5*time.Minute {
		t.Errorf("%d waits, the last %s after the step ended", len(tried), slices.Max(tried))
	}
	if left := onDisk(t, disk); len(left) != 0 || hasKept(h) {
		t.Errorf("left on the disk: %v", left)
	}
}

// A step and the sending of what was kept never hold the files of one item at once, and an item the server gives again keeps nothing of the
// attempt before.
func TestAKeptItemIsNotSentWhileItRunsNorUsedAgain(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 3)
	h := r.startedAgain(disk, objs, io.Discard)
	if err := h.begins(t.Context(), w.Item); err != nil {
		t.Fatal(err)
	}
	calls := len(r.m.calls)
	if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil || hasKept(h) || len(r.m.calls) != calls {
		t.Fatalf("while the item runs: %v, kept %v, %d calls", err, hasKept(h), len(r.m.calls)-calls)
	}
	h.ends(w.Item)
	sent, ok := h.sending(w.Item.String())
	if !ok || !hasKept(h) {
		t.Fatalf("ok %v, kept %v", ok, hasKept(h))
	}
	ctx, stop := context.WithCancel(t.Context())
	stop()
	if err := h.begins(ctx, w.Item); err == nil {
		t.Fatal("a step began while what was kept of its item is sent")
	}
	sent()
	again := w
	again.Fence, again.Secrets = w.Fence+1, r.layer()
	if _, err := h.Handle(t.Context(), again); err != nil {
		t.Fatal(err)
	}
	if got := r.lastResult(); got.Fence != again.Fence || hasKept(h) || len(onDisk(t, disk)) != 0 {
		t.Errorf("the result has fence %d, kept %v, left %v", got.Fence, hasKept(h), onDisk(t, disk))
	}
}

// Each try takes the log up again, and the line that says the Station was started again is written once, however many tries there are.
func TestTheLogSaysOnceThatTheStationWasStartedAgain(t *testing.T) {
	r, objs, w, disk := endedRun(t, 1, 3)
	objs.failFor = func(s sent) error {
		if s.kind == "commit" && s.name == logName {
			return &client.Error{Status: http.StatusServiceUnavailable}
		}
		return nil
	}
	h := r.startedAgain(disk, objs, io.Discard)
	for range 3 {
		if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil || !hasKept(h) {
			t.Fatalf("%v, kept %v", err, hasKept(h))
		}
	}
	objs.failFor = nil
	if err := h.Deliver(t.Context(), agent.Work{Clock: w.Clock}); err != nil || hasKept(h) {
		t.Fatalf("%v, kept %v", err, hasKept(h))
	}
	if log := string(objs.object(logName)); strings.Count(log, "The Station was started again") != 1 {
		t.Errorf("the log: %s", log)
	}
}
