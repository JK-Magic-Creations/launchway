//go:build runtime

// These tests run steps in pods of a real cluster. They are built only with the tag runtime, and they fail when no cluster is named, since a
// test never passes by not running. The cluster is one made for the tests and named in LAUNCHWAY_TEST_KUBECONFIG, never the one a machine
// happens to be set up for: `kind create cluster --name steps --kubeconfig FILE`, then
// `LAUNCHWAY_TEST_KUBECONFIG=FILE go test -tags runtime ./station/kubernetes/ -run TestReal`.

package kubernetes

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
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
