package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

const outputsDefinition = `defaults: {image: 'registry.example/tool:1'}
steps:
  build: {run: build, outputs: {dist: {type: directory, path: out/dist}}}
  keep: {run: keep}
  deploy: {run: deploy, needs: build}
`

// oneStation is the containers of one Station: each command is a function on the workspace.
type oneStation struct {
	walkSteps
	does map[string]func(workspace string) error
}

func (e *oneStation) Run(ctx context.Context, stdout, _ io.Writer, s agent.Step) (agent.Outcome, error) {
	do, ok := e.does[strings.Join(s.Commands, "")]
	if !ok {
		return agent.Outcome{Exit: 99}, nil
	}
	if err := do(s.Workspace); err != nil {
		slog.New(slog.NewTextHandler(stdout, nil)).Error("the command failed", "error", err)
		return agent.Outcome{Exit: 1}, ctx.Err()
	}
	return agent.Outcome{}, nil
}

// One pipeline, two Stations that never speak to each other: the first builds and is then kept busy, the second deploys what the first built,
// which it got from the server. The part of the Flight that failed runs again, on whichever of them takes it, with the same files.
func TestAFlightRunsOnTwoStationsAndTheFilesGoWithIt(t *testing.T) {
	w := newCloneWorldOn(t, newSetup(t), "-station-renew-every", "1s")
	w.repository(t, "payments", "private")
	w.pushes(t)(".launchway/pipeline.yaml", outputsDefinition, "pipeline")
	status, repo := w.callAs(t, w.owner.Text, "GET", "/v1/organizations/acme/git/repositories/payments", "", "")
	if status != 200 {
		t.Fatalf("the repository: %d %v", status, repo)
	}
	office, pool := w.station(t, "")
	w.register(t, textOf(t, repo, "id"))
	page := strings.Repeat("<p>built in the office</p>\n", 60000) // 1.6 MB: more than one answer of the ordinary routes
	busy, free := make(chan struct{}), make(chan struct{})
	var deploys atomic.Int32
	deploy := func(dir string) error {
		root, err := os.OpenRoot(dir)
		if err != nil {
			return err
		}
		got, rerr := root.ReadFile("out/dist/index.html")
		err = errors.Join(rerr, root.Close())
		n := deploys.Add(1)
		if err != nil || string(got) != page {
			return fmt.Errorf("the page has %d bytes, want %d: %w", len(got), len(page), err)
		}
		if n == 1 {
			return errors.New("the first deploy fails")
		}
		return nil
	}
	walkStation(t, w, office, &oneStation{does: map[string]func(string) error{
		"build": func(dir string) error {
			return errors.Join(os.MkdirAll(filepath.Join(dir, "out/dist"), 0o700), os.WriteFile(filepath.Join(dir, "out/dist/index.html"), []byte(page), 0o600))
		},
		"keep":   func(string) error { close(busy); <-free; return nil },
		"deploy": deploy,
	}}, 1)
	p := &walk{t: t, w: w}
	id := w.start(t)
	<-busy
	cloud, _ := w.station(t, pool)
	walkStation(t, w, cloud, &oneStation{does: map[string]func(string) error{
		"deploy": deploy,
	}}, 1)
	lookUntil(t, "the deploy to end", func() bool { return p.steps(id)["deploy"]["status"] == "failed" })
	close(free)
	first := p.until(id, "the Flight to end", over)
	steps := p.steps(id)
	if first["status"] != "failed" || steps["build"]["station_id"] == steps["deploy"]["station_id"] || steps["deploy"]["cause"] != "script_exit" {
		t.Fatalf("the Flight: %v; build %v; deploy %v", first, steps["build"], steps["deploy"])
	}
	status, made := p.page("POST", "/flights/"+id+"/rerun", map[string]any{"failed": true})
	if status != 201 {
		t.Fatalf("the repeat: %d %v", status, made)
	}
	again := textOf(t, made, "id")
	if got := p.until(again, "the repeat to end", over); got["status"] != "succeeded" || deploys.Load() != 2 {
		t.Errorf("the repeat: %v, after %d deploys", got, deploys.Load())
	}
}
