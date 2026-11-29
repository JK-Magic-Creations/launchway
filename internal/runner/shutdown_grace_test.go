package runner_test

import (
	"context"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/api"
	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/executor"
	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/runner"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// stopStation starts a Station with the given grace on a step that sleeps, stops it once the step runs,
// and returns how the step ended, how long Run took to return and the busy changes it announced.
func stopStation(t *testing.T, grace time.Duration, sleep string) (engine.RunStatus, int, time.Duration, []bool) {
	t.Helper()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	eng, err := engine.Open(engine.Options{Database: testdb.New(t), LeaseTTL: 3 * time.Second, Logger: quiet})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer((&api.Server{Engine: eng, RunnerToken: "secret", Actor: "tester", Log: quiet}).Handler())
	t.Cleanup(func() { srv.Close(); eng.Close() })
	dir := t.TempDir()
	var mu sync.Mutex
	var changes []bool
	r := &runner.Runner{Client: runner.NewClient(srv.URL, "secret"), Exec: &executor.Host{},
		Info: engine.RunnerInfo{ID: "grace", Name: "grace"}, DataDir: filepath.Join(dir, "g"), Concurrency: 1, Log: quiet,
		ShutdownGrace: grace, BusyChange: func(b bool) { mu.Lock(); changes = append(changes, b); mu.Unlock() }}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); r.Run(ctx) }()
	t.Cleanup(func() { cancel(); <-done })

	p, err := pipeline.Parse([]byte("pipeline: g\nsteps:\n  slow:\n    image: x\n    run: |\n      sleep " + sleep + "\n"))
	if err != nil {
		t.Fatal(err)
	}
	run, err := eng.CreateRun(eng.LiveScope(), engine.NewRun{Project: "demo", Pipeline: p, Trigger: engine.Trigger{Event: "manual"}, Source: engine.Source{Kind: "dir", Path: dir}})
	if err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(time.Minute); ; time.Sleep(50 * time.Millisecond) {
		d, _ := eng.GetRun(run.ID)
		if d != nil && len(d.StepList) > 0 && d.StepList[0].Status == "running" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the step never started")
		}
	}
	start := time.Now()
	cancel()
	select {
	case <-done:
	case <-time.After(time.Minute):
		t.Fatal("Run did not return")
	}
	took := time.Since(start)
	d, _ := eng.GetRun(run.ID)
	mu.Lock()
	defer mu.Unlock()
	return d.Status, d.StepList[0].Attempt, took, append([]bool(nil), changes...)
}

// On a stop with a grace, a Station takes no more steps but lets the running one finish and report.
func TestStopWithGraceLetsARunningStepFinish(t *testing.T) {
	status, attempt, took, changes := stopStation(t, 30*time.Second, "3")
	if status != engine.RunSucceeded || attempt != 1 {
		t.Fatalf("the step was cut off: run %s, attempt %d", status, attempt)
	}
	if took < time.Second {
		t.Fatalf("Run returned after %v, before the step could finish", took)
	}
	if len(changes) != 2 || !changes[0] || changes[1] {
		t.Fatalf("busy changes = %v, want [true false]", changes)
	}
}

// At the end of the grace the step is stopped and handed back.
func TestStopStopsAStepAtTheEndOfTheGrace(t *testing.T) {
	status, _, took, _ := stopStation(t, time.Second, "60")
	if took > 20*time.Second {
		t.Fatalf("Run took %v with a grace of 1s", took)
	}
	if status == engine.RunSucceeded {
		t.Fatal("a step that was cut off cannot have succeeded")
	}
}
