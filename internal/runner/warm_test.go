package runner

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/accept"
	"github.com/jk-magic-creations/launchway/internal/executor"
)

// warmExec is an executor that keeps images ready and notes what it was asked to.
type warmExec struct {
	executor.Executor
	every time.Duration
	want  bool
	mu    sync.Mutex
	got   [][]string
}

func (w *warmExec) WarmEvery() time.Duration    { return w.every }
func (w *warmExec) WantsImageList() (bool, int) { return w.want, 7 }
func (w *warmExec) Warm(_ context.Context, images []string) {
	w.mu.Lock()
	w.got = append(w.got, images)
	w.mu.Unlock()
}
func (w *warmExec) rounds() [][]string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([][]string(nil), w.got...)
}

func runWarmLoop(t *testing.T, ex *warmExec, acc *accept.Config, h http.HandlerFunc) {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	r := &Runner{Client: NewClient(srv.URL, "token"), Exec: ex, Accept: acc, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	go func() { r.warmLoop(ctx); close(done) }()
	deadline := time.Now().Add(5 * time.Second)
	for len(ex.rounds()) == 0 && time.Now().Before(deadline) {
		time.Sleep(5 * time.Millisecond)
	}
	cancel()
	<-done
}

// The Station asks for the images with the limit its executor wants, and passes on only those its accept: section
// allows.
func TestWarmLoopPassesOnTheListFilteredByAccept(t *testing.T) {
	ex := &warmExec{every: time.Hour, want: true}
	var limit int
	runWarmLoop(t, ex, &accept.Config{Images: []string{"docker.io/library/*"}}, func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Limit int `json:"limit"`
		}
		_ = json.NewDecoder(r.Body).Decode(&in)
		limit = in.Limit
		w.Write([]byte(`{"images":[{"ref":"docker.io/library/alpine:3.22","why":"queued"},{"ref":"evil.example/x:1","why":"queued"}]}`))
	})
	got := ex.rounds()
	if limit != 7 || len(got) == 0 || len(got[0]) != 1 || got[0][0] != "docker.io/library/alpine:3.22" {
		t.Fatalf("limit %d, rounds %v", limit, got)
	}
}

// An executor that wants no list is not asked for one, and an older server that has no such call does not stop the
// executor tending what it has.
func TestWarmLoopWithoutAListOrWithAnOlderServer(t *testing.T) {
	ex := &warmExec{every: time.Hour, want: false}
	runWarmLoop(t, ex, nil, func(w http.ResponseWriter, r *http.Request) { t.Error("the server was asked") })
	if got := ex.rounds(); len(got) == 0 || len(got[0]) != 0 {
		t.Fatalf("rounds %v", got)
	}
	ex = &warmExec{every: time.Hour, want: true}
	runWarmLoop(t, ex, nil, func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	if got := ex.rounds(); len(got) == 0 || len(got[0]) != 0 {
		t.Fatalf("rounds %v", got)
	}
}

func TestWarmLoopDoesNothingWhenOff(t *testing.T) {
	ex := &warmExec{every: 0}
	r := &Runner{Exec: ex}
	done := make(chan struct{})
	go func() { r.warmLoop(t.Context()); close(done) }()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("the loop kept running with fast start off")
	}
	r = &Runner{Exec: &executor.Host{}}
	r.warmLoop(t.Context())
}
