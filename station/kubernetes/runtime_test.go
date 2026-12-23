//go:build runtime

// These tests run steps in pods of a real cluster. They are built only with the tag runtime, and they fail when no cluster is named, since a
// test never passes by not running. The cluster is one made for the tests and named in LAUNCHWAY_TEST_KUBECONFIG, never the one a machine
// happens to be set up for: `kind create cluster --name steps --kubeconfig FILE`, then
// `LAUNCHWAY_TEST_KUBECONFIG=FILE go test -tags runtime ./station/kubernetes/ -run TestReal`.

package kubernetes

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// shells are images whose /bin/sh is a different program each: dash, busybox and bash. What stops a step is written in the shell of its image.
var shells = map[string]string{
	"dash":    "docker.io/library/debian:trixie-slim",
	"busybox": "docker.io/library/alpine:latest",
	"bash":    "docker.io/rockylinux/rockylinux:9-minimal",
}

// realExecutor is an executor on the cluster of LAUNCHWAY_TEST_KUBECONFIG that gives a step the time given to end.
func realExecutor(t *testing.T, grace time.Duration, log io.Writer) *Executor {
	t.Helper()
	path := os.Getenv("LAUNCHWAY_TEST_KUBECONFIG")
	if path == "" {
		t.Fatal("no cluster: name the kubeconfig of one made for the tests in LAUNCHWAY_TEST_KUBECONFIG (kind create cluster --name steps --kubeconfig FILE)")
	}
	e, err := New(Config{Station: "steps", Namespace: "default", Kubeconfig: path, CPU: "50m", Memory: "128Mi", CPULimit: "500m", EphemeralStorage: "1Gi",
		MaxTimeout: 5 * time.Minute, Clock: clock.Real(), Pacer: wait.Real(), Log: slog.New(slog.NewTextHandler(log, nil))})
	if err != nil {
		t.Fatal(err)
	}
	e.stopGrace = grace
	return e
}

// firstOutput calls then once, at the first write.
type firstOutput struct {
	then func()
	at   time.Time
}

func (f *firstOutput) Write(p []byte) (int, error) {
	if f.at.IsZero() {
		f.at = time.Now()
		f.then()
	}
	return len(p), nil
}

// stopReal runs commands in an image, has the step stopped once its first output has come, and gives how it ended, whether it left the
// file cleaned in its workspace, and how long it took from the stop.
func stopReal(t *testing.T, image string, grace time.Duration, commands ...string) (out agent.Outcome, cleaned bool, took time.Duration) {
	t.Helper()
	var log bytes.Buffer
	stop := make(chan struct{})
	s := stepOf(t, commands...)
	s.Image, s.Stop = image, stop
	stdout := &firstOutput{then: func() { close(stop) }}
	var err error
	out, err = realExecutor(t, grace, &log).Run(t.Context(), stdout, io.Discard, s)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(log.String(), "asked to end") {
		t.Errorf("the Station's log: %s", log.String())
	}
	_, serr := os.Stat(filepath.Join(s.Workspace, "cleaned"))
	return out, serr == nil, time.Since(stdout.at)
}

// A tool that is stopped has the time it was given to clean up, in the shell of every image: the TERM reaches it, and the pod goes on when the
// shell that started it, which ends at once on the TERM, is gone. The tool writes to no output of the step, which would keep the exec open for
// it. A step that ignores the TERM is killed after its time.
func TestRealToolThatIsStoppedFinishesItsCleanUp(t *testing.T) {
	tool := `/bin/sh -c "trap 'sleep 2; echo done > /workspace/cleaned; exit 0' TERM; echo began; exec > /dev/null 2>&1; while :; do sleep 0.1; done"`
	for name, image := range shells {
		t.Run(name, func(t *testing.T) {
			out, cleaned, took := stopReal(t, image, 20*time.Second, tool, "echo never")
			if !out.Canceled || out.Exit != 143 || !cleaned || took > 18*time.Second {
				t.Errorf("a tool of a script of two commands: %+v after %s, cleaned %v", out, took, cleaned)
			}
			out, cleaned, took = stopReal(t, image, 20*time.Second, "exec "+tool)
			if !out.Canceled || out.Exit != 0 || !cleaned || took > 18*time.Second {
				t.Errorf("a tool that is the whole script: %+v after %s, cleaned %v", out, took, cleaned)
			}
			if out, _, took = stopReal(t, image, 2*time.Second, "trap '' TERM", "echo began", "sleep 50"); !out.Canceled || out.Exit != oomStatus || took > 18*time.Second {
				t.Errorf("a step that ignores TERM: %+v after %s", out, took)
			}
		})
	}
}

// A step that ends by itself does not wait for what it left running in the background.
func TestRealStepThatEndsLeavesItsBackgroundBehind(t *testing.T) {
	for name, image := range shells {
		t.Run(name, func(t *testing.T) {
			s := stepOf(t, "sleep 60 >/dev/null 2>&1 &", "exit 5")
			s.Image = image
			began := time.Now()
			out, err := realExecutor(t, time.Minute, io.Discard).Run(t.Context(), io.Discard, io.Discard, s)
			if err != nil || out != (agent.Outcome{Exit: 5}) || time.Since(began) > 50*time.Second {
				t.Errorf("outcome %+v, %v after %s", out, err, time.Since(began))
			}
		})
	}
}

// cutOff is a server that hands out one item and then answers no renewal, as one the network does not reach, or says that the lease is lost.
type cutOff struct {
	item     client.Item
	answer   error
	given    atomic.Bool
	reported atomic.Int32
}

func (o *cutOff) Claim(ctx context.Context, _, _ int) ([]client.Item, error) {
	if o.given.CompareAndSwap(false, true) {
		return []client.Item{o.item}, nil
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func (o *cutOff) Renew(ctx context.Context, _ uuid.UUID, _ int64) (client.Lease, error) {
	if o.answer != nil {
		return client.Lease{}, o.answer
	}
	<-ctx.Done() // nothing comes back
	return client.Lease{}, ctx.Err()
}

func (o *cutOff) Finish(context.Context, uuid.UUID, int64, string, string) (bool, error) {
	o.reported.Add(1)
	return false, nil
}

func (*cutOff) Drop(context.Context, uuid.UUID, int64) error { return nil }

func (*cutOff) DropEarlier(context.Context, bool) error { return nil }

func (o *cutOff) Release(context.Context, uuid.UUID, int64) error {
	o.reported.Add(1)
	return nil
}

// podsOf counts the pods of the tests' Station that are still there.
func podsOf(t *testing.T, e *Executor) int {
	t.Helper()
	list, err := e.client.CoreV1().Pods("default").List(t.Context(), metav1.ListOptions{LabelSelector: e.stationSelector()})
	if err != nil {
		t.Fatal(err)
	}
	return len(list.Items)
}

// awaitReal waits until a thing is so, at the latest until the time given.
func awaitReal(t *testing.T, what string, limit time.Time, is func() bool) {
	t.Helper()
	for !is() {
		if time.Now().After(limit) {
			t.Fatalf("waited too long for %s", what)
		}
		if err := wait.For(t.Context(), what, 200*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
}

// The pod of a step that ignores TERM is gone before the lease of a Station that is cut off ends, and nothing is reported for it.
func TestRealPodIsEndedWithItsLease(t *testing.T) { podIsEnded(t, nil, nil) }

// The pod of a step is gone, too, when the server no longer knows the Station.
func TestRealPodIsEndedWhenItsStationIsRevoked(t *testing.T) {
	podIsEnded(t, &client.Error{Status: http.StatusUnauthorized, Code: "unauthenticated"}, client.ErrRefused)
}

// begunSteps are steps whose work the server has begun, as those of a Flight are: such a one is never handed back.
type begunSteps struct{ *agent.StepHandler }

func (h begunSteps) Handle(ctx context.Context, w agent.Work) (agent.Result, error) {
	res, err := h.StepHandler.Handle(ctx, w)
	res.Started = true
	return res, err
}

// podIsEnded runs a step on a Station whose renewals get the answer given (none when it is nil), and checks that the pod is gone before the
// lease ends, that the agent ends with the error given and that nothing was reported.
func podIsEnded(t *testing.T, answer, ends error) {
	t.Helper()
	const lease = 60
	dir := t.TempDir()
	e := realExecutor(t, time.Minute, io.Discard)
	srv := &cutOff{answer: answer, item: client.Item{Item: uuid.New(), Kind: "test.step", Subject: uuid.New(), Fence: 1, Attempt: 1, LeaseSeconds: lease, RenewInSeconds: 10}}
	h := agent.NewStepHandler(e, func(agent.Work) (agent.Step, error) {
		return agent.Step{Image: shells["busybox"], Commands: []string{"trap '' TERM", "echo began", "sleep 300"}}, nil
	}, filepath.Join(dir, "work"), filepath.Join(dir, "logs"))
	a, err := agent.New(agent.Config{Server: srv, Clock: clock.Real(), Slots: 1, Grace: time.Second, Pacer: wait.Real()})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("test.step", begunSteps{h})
	done := make(chan error, 1)
	claimed := time.Now()
	go func() { done <- a.Run(t.Context()) }()
	awaitReal(t, "the step to begin", claimed.Add(lease/2*time.Second), func() bool {
		log, err := os.ReadFile(filepath.Clean(filepath.Join(dir, "logs", srv.item.Item.String()+".log")))
		return err == nil && strings.Contains(string(log), "began")
	})
	if n := podsOf(t, e); n != 1 {
		t.Fatalf("%d pods while the step runs", n)
	}
	awaitReal(t, "the pod to be gone", claimed.Add(lease*time.Second), func() bool { return podsOf(t, e) == 0 })
	t.Logf("gone %s after the claim", time.Since(claimed).Round(time.Second))
	a.Stop()
	if err := <-done; !errors.Is(err, ends) || srv.reported.Load() != 0 {
		t.Errorf("the agent ended with %v, and reported %d times", err, srv.reported.Load())
	}
}

// A new executor ends the pod that another one, as an earlier run of the program, left running.
func TestRealPodsOfAnEarlierRunAreEnded(t *testing.T) {
	began, ended := make(chan struct{}), make(chan struct{})
	s := stepOf(t, "echo began", "sleep 300")
	s.Image = shells["busybox"]
	old := realExecutor(t, time.Minute, io.Discard)
	go func() {
		defer close(ended)
		// How the step that is taken from under it ends is not what is tested here.
		if _, err := old.Run(t.Context(), &firstOutput{then: func() { close(began) }}, io.Discard, s); err != nil {
			t.Log(err)
		}
	}()
	select {
	case <-began:
	case <-ended:
		t.Fatal("the step did not run")
	}
	e := realExecutor(t, time.Minute, io.Discard)
	if err := e.EndLeft(t.Context(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	awaitReal(t, "the pod to be gone", time.Now().Add(30*time.Second), func() bool { return podsOf(t, e) == 0 })
	<-ended
}
