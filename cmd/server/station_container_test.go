//go:build runtime

package main

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	stepcontainer "github.com/jk-magic-creations/launchway-kernel/station/container"
)

// The container tests run a Station's step in a real container runtime and need one: they are built with the tag runtime and fail when
// no socket answers (see station/container/runtime_test.go for how to start one).

// realRuntime returns the runtime and the socket of the first one that answers: podman's rootless socket, then Docker's.
func realRuntime(t *testing.T) (string, string) {
	t.Helper()
	for _, c := range []struct{ runtime, path string }{
		{"podman", "/run/user/" + strconv.Itoa(os.Getuid()) + "/podman/podman.sock"},
		{"docker", "/var/run/docker.sock"},
	} {
		if conn, err := net.DialTimeout("unix", c.path, time.Second); err == nil {
			_ = conn.Close()
			return c.runtime, c.path
		}
	}
	t.Fatal("no container runtime answers: start podman's socket or run Docker")
	return "", ""
}

// TestAStationRunsAContainerStepAndFinishesItWithItsExitOnTheRealServer queues a step of the test kind on the real server, has a Station
// of the pool claim it, runs `echo hi` in a container through the step handler, and checks that the server records the finish with
// the exit status and that the output is in the item's log.
func TestAStationRunsAContainerStepAndFinishesItWithItsExitOnTheRealServer(t *testing.T) {
	w, servers := startStations(t, 1)
	r := servers[0]
	pool, code := w.pool(r, "acme", "builders", 1)
	st := joinProgram(t, w, r, "acme", code)
	item := w.stationQueue(0, "acme", pool, "linux")

	rt, sock := realRuntime(t)
	ex, err := stepcontainer.New(stepcontainer.Config{Runtime: rt, Socket: sock, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute})
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs")
	if err := os.Mkdir(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	handler := agent.StepHandler{
		Exec: ex,
		Plan: func(agent.Work) (agent.Step, error) {
			return agent.Step{Image: "docker.io/library/alpine:latest", Commands: []string{"echo hi"}}, nil
		},
		Workspaces: filepath.Join(dir, "work"),
		LogDir:     logs,
	}

	pacer := wait.NewFakePacer()
	a, err := agent.New(agent.Config{Server: &programServer{Client: st.cl}, Client: st.cl, Clock: w.clk, Slots: 1, Grace: time.Second, Pacer: pacer})
	if err != nil {
		t.Fatal(err)
	}
	a.Register("test.step", handler)
	done := make(chan error, 1)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	go func() { done <- a.Run(ctx) }()

	eventually(t, "the step to finish", func() bool { return w.item(0, "acme", item).State == "succeeded" })
	if got := w.item(0, "acme", item).ResultCode; got != "exit_0" {
		t.Fatalf("the result code is %q, want exit_0", got)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatalf("the program ended with %v", err)
	}
	logged, err := os.ReadFile(filepath.Join(logs, item.String()+".log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), "hi\n") || !strings.Contains(string(logged), "image docker.io/library/alpine@sha256:") {
		t.Fatalf("the log is %q", logged)
	}
}
