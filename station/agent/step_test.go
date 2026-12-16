package agent

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// fakeExecutor runs no container. Pull gives digest; Run records the step, writes output and gives the outcome and error it was
// given. Run returns when it is cancelled, with exit 137, when block is set.
type fakeExecutor struct {
	mu       sync.Mutex
	digest   string
	output   string
	outcome  Outcome
	runErr   error
	block    bool
	cancelCh chan struct{}
	started  chan struct{}
	steps    []Step
	cleanups []Step
}

func newFakeExecutor() *fakeExecutor {
	return &fakeExecutor{digest: "sha256:abc", cancelCh: make(chan struct{}), started: make(chan struct{}, 4)}
}

func (f *fakeExecutor) Pull(_ context.Context, image string) (string, error) {
	return f.digest, nil
}

func (f *fakeExecutor) Run(ctx context.Context, stdout, _ io.Writer, s Step) (Outcome, error) {
	f.mu.Lock()
	f.steps = append(f.steps, s)
	f.mu.Unlock()
	if _, err := io.WriteString(stdout, f.output); err != nil {
		return Outcome{}, err
	}
	if f.runErr != nil {
		return Outcome{}, f.runErr
	}
	if f.block {
		f.started <- struct{}{}
		select {
		case <-f.cancelCh:
			return Outcome{Exit: 137}, nil
		case <-ctx.Done():
			return Outcome{}, ctx.Err()
		}
	}
	return f.outcome, nil
}

func (f *fakeExecutor) Cancel(string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	select {
	case <-f.cancelCh:
	default:
		close(f.cancelCh)
	}
}

func (f *fakeExecutor) Cleanup(_ context.Context, s Step) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleanups = append(f.cleanups, s)
	return nil
}

// stepHandler makes a handler over the fake executor, with a workspace and a log directory of the test's own.
func stepHandler(t *testing.T, ex Executor) StepHandler {
	t.Helper()
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	return StepHandler{
		Exec: ex,
		Plan: func(Work) (Step, error) {
			return Step{Image: "docker.io/library/alpine:3.20", Commands: []string{"echo hi"}, Env: []string{"A=1"}}, nil
		},
		Workspaces: filepath.Join(dir, "work"),
		LogDir:     logs,
	}
}

// TestAStepRunsTheImageAtItsDigestAndReportsIt checks that the step runs the image at the digest Pull resolved, in a workspace of its
// own, that its output lands in the item's log, and that the result carries the digest and the exit status.
func TestAStepRunsTheImageAtItsDigestAndReportsIt(t *testing.T) {
	ex := newFakeExecutor()
	ex.output = "hi\n"
	h := stepHandler(t, ex)
	w := work(t)
	res, err := h.Handle(t.Context(), w)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != "succeeded" || res.Code != "exit_0" || res.Digest != "sha256:abc" {
		t.Fatalf("result = %+v", res)
	}
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if len(ex.steps) != 1 || ex.steps[0].Image != "docker.io/library/alpine@sha256:abc" {
		t.Fatalf("the step ran %+v, want the image at its digest", ex.steps)
	}
	if want := filepath.Join(h.Workspaces, w.Item.String()); ex.steps[0].Workspace != want {
		t.Fatalf("workspace = %q, want %q", ex.steps[0].Workspace, want)
	}
	info, err := os.Stat(ex.steps[0].Workspace)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("workspace mode = %v, %v; want 0700", info, err)
	}
	logged, err := os.ReadFile(filepath.Join(h.LogDir, w.Item.String()+".log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), "image docker.io/library/alpine@sha256:abc") || !strings.Contains(string(logged), "hi\n") {
		t.Fatalf("log = %q", logged)
	}
}

// work is an item of the tests, held under a fence, with the test's own context as the agent's lifetime.
func work(t *testing.T) Work {
	return Work{Item: uuid.New(), Subject: uuid.New(), Kind: "test.step", Fence: 1, Attempt: 1, Lifetime: t.Context()}
}

// TestTheResultCodesOfAStep checks the outcome and code of each way a step can end.
func TestTheResultCodesOfAStep(t *testing.T) {
	cases := map[string]struct {
		o             Outcome
		outcome, code string
	}{
		"success":   {Outcome{Exit: 0}, "succeeded", "exit_0"},
		"exit 7":    {Outcome{Exit: 7}, "failed", "exit_7"},
		"timed out": {Outcome{Exit: 137, TimedOut: true}, "failed", "timed_out"},
		"memory":    {Outcome{Exit: 137, OOM: true}, "failed", "out_of_memory"},
	}
	for name, c := range cases {
		ex := newFakeExecutor()
		ex.outcome = c.o
		res, err := stepHandler(t, ex).Handle(t.Context(), work(t))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.Outcome != c.outcome || res.Code != c.code {
			t.Errorf("%s: result %q %q, want %q %q", name, res.Outcome, res.Code, c.outcome, c.code)
		}
	}
}

// TestCleanupRunsWhenTheRunFails checks that a step whose run failed is still cleaned up, and that its error is the handler's.
func TestCleanupRunsWhenTheRunFails(t *testing.T) {
	ex := newFakeExecutor()
	ex.runErr = errors.New("the socket is gone")
	h := stepHandler(t, ex)
	if _, err := h.Handle(t.Context(), work(t)); err == nil {
		t.Fatal("a failed run gave no error")
	}
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if len(ex.cleanups) != 1 {
		t.Fatalf("%d cleanups after a failed run, want 1", len(ex.cleanups))
	}
}

// TestCancelStopsARunningStep checks that Cancel stops a step that is running: the run returns the exit it ended with, the handler
// gives its result, and the step is cleaned up.
func TestCancelStopsARunningStep(t *testing.T) {
	ex := newFakeExecutor()
	ex.block = true
	h := stepHandler(t, ex)
	type result struct {
		res Result
		err error
	}
	done := make(chan result, 1)
	go func() {
		res, err := h.Handle(t.Context(), work(t))
		done <- result{res, err}
	}()
	<-ex.started
	ex.Cancel("the station is stopping")
	select {
	case r := <-done:
		if r.err != nil || r.res.Code != "exit_137" {
			t.Fatalf("a cancelled step gave %+v, %v", r.res, r.err)
		}
	case <-t.Context().Done():
		t.Fatal("the handler did not return after Cancel")
	}
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if len(ex.cleanups) != 1 {
		t.Fatalf("%d cleanups, want 1", len(ex.cleanups))
	}
}

// TestTheImageOfADigestReplacesItsTag checks the reference the step runs: the name of the image with the digest in place of the tag,
// with a registry port and a path kept.
func TestTheImageOfADigestReplacesItsTag(t *testing.T) {
	cases := map[string]string{
		"alpine:3.20":                       "alpine@sha256:d",
		"docker.io/library/alpine":          "docker.io/library/alpine@sha256:d",
		"registry:5000/team/app:v2":         "registry:5000/team/app@sha256:d",
		"registry:5000/team/app@sha256:old": "registry:5000/team/app@sha256:d",
	}
	for in, want := range cases {
		if got := imageAt(in, "sha256:d"); got != want {
			t.Errorf("imageAt(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestAHandlerRunsNoStepWithoutAPlan checks that a plan's error stops the handler before anything runs.
func TestAHandlerRunsNoStepWithoutAPlan(t *testing.T) {
	ex := newFakeExecutor()
	h := stepHandler(t, ex)
	h.Plan = func(Work) (Step, error) { return Step{}, client.ErrRefused }
	if _, err := h.Handle(t.Context(), work(t)); !errors.Is(err, client.ErrRefused) {
		t.Fatalf("a plan error gave %v", err)
	}
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if len(ex.steps) != 0 {
		t.Fatal("a step ran with no plan")
	}
}
