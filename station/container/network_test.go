package container_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// ownNetwork says whether a container is on a network made for its step, not one the runtime shares out.
func ownNetwork(mode any) bool {
	name, ok := mode.(string)
	return ok && strings.HasPrefix(name, "launchway-step-")
}

// noNetworksLeft fails the test when the engine still holds a network.
func noNetworksLeft(t *testing.T, f *fakeEngine) {
	t.Helper()
	f.locked(func() {
		if len(f.networks) != 0 {
			t.Errorf("networks are left: %v", f.networks)
		}
	})
}

// Every step, guarded or not, is on a network of its own, which keeps it from every other network and is removed after its containers.
func TestEveryStepHasANetworkOfItsOwn(t *testing.T) {
	for name, made := range map[string]func(*testing.T, *fakeEngine) *container.Executor{"guarded": guarded, "not guarded": executor} {
		t.Run(name, func(t *testing.T) {
			f := newFakeEngine(t)
			e := made(t, f)
			s := step(t, time.Minute)
			for range 2 {
				if _, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s); err != nil {
					t.Fatal(err)
				}
			}
			f.locked(func() { checkStepNetworks(t, f, s.Workspace) })
			noNetworksLeft(t, f)
		})
	}
}

// checkStepNetworks checks the two networks two steps of one workspace were given, and that each step joined its own.
func checkStepNetworks(t *testing.T, f *fakeEngine, workspace string) {
	t.Helper()
	if len(f.madeNetworks) != 2 {
		t.Fatalf("%d networks made for two steps", len(f.madeNetworks))
	}
	for _, n := range f.madeNetworks {
		made, err := json.Marshal(n)
		if err != nil {
			t.Fatal(err)
		}
		want := fmt.Sprintf(`{"Driver":"bridge","Labels":{"launchway.station.workspace":%q},"Name":%q,"Options":{"isolate":"strict"}}`, workspace, n["Name"])
		if !ownNetwork(n["Name"]) || string(made) != want {
			t.Errorf("the network: %s", made)
		}
	}
	// The first container of each step is the one that joins the network itself.
	var used []any
	for _, c := range f.creates {
		if mode := hostOf(t, c)["NetworkMode"]; ownNetwork(mode) {
			used = append(used, mode)
		}
	}
	if len(used) != 2 || used[0] != f.madeNetworks[0]["Name"] || used[1] != f.madeNetworks[1]["Name"] || used[0] == used[1] {
		t.Errorf("the steps joined %v of %v", used, f.madeNetworks)
	}
}

// A runtime that gives no network gets no step, and that is not the answer that switches the guard off.
func TestAStepWithoutItsNetworkDoesNotRun(t *testing.T) {
	f := newFakeEngine(t)
	f.refuseNetworks = true
	e := guarded(t, f)
	_, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, time.Minute))
	if !errors.Is(err, container.ErrNetwork) || errors.Is(err, container.ErrCannotGuard) {
		t.Errorf("the run: %v", err)
	}
	if terr := e.TryGuard(t.Context(), t.TempDir()); !errors.Is(terr, container.ErrNetwork) || errors.Is(terr, container.ErrCannotGuard) {
		t.Errorf("the trial: %v", terr)
	}
	f.locked(func() {
		if len(f.creates) != 0 {
			t.Errorf("%d containers were made", len(f.creates))
		}
	})
}

// The network goes when the step fails, and when the trial of the guard is over.
func TestTheNetworkOfAStepThatFailedIsRemoved(t *testing.T) {
	for name, set := range map[string]func(*fakeEngine){
		"its holder": func(f *fakeEngine) { f.guardSays = "launchway-guard: no\n" },
		"its start":  func(f *fakeEngine) { f.refuse = "start" },
		"its wait":   func(f *fakeEngine) { f.refuse = "wait" },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeEngine(t)
			set(f)
			if _, err := guarded(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, time.Minute)); err == nil {
				t.Fatal("the step did not fail")
			}
			noNetworksLeft(t, f)
		})
	}
	f := newFakeEngine(t)
	if err := guarded(t, f).TryGuard(t.Context(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if len(f.madeNetworks) != 1 {
		t.Errorf("the trial made %d networks", len(f.madeNetworks))
	}
	noNetworksLeft(t, f)
}

func TestTheNetworkOfACanceledStepIsRemoved(t *testing.T) {
	f := newFakeEngine(t)
	f.hang = true
	e := guarded(t, f)
	s := step(t, time.Minute)
	task := spawn.Go(t.Context(), "a step to cancel", func(ctx context.Context) error {
		_, err := e.Run(ctx, &bytes.Buffer{}, &bytes.Buffer{}, s)
		return err
	})
	// The holder and then the step have started.
	for range 2 {
		waitForStart(t, f)
	}
	e.Cancel("enough")
	within, cancel := context.WithTimeout(t.Context(), time.Minute)
	defer cancel()
	if err := task.Wait(within); err != nil {
		t.Fatal(err)
	}
	noNetworksLeft(t, f)
}

// What a Station that stopped mid-step left is removed by the same calls that remove its containers, and no other network is.
func TestLeftNetworksAreRemovedWithLeftContainers(t *testing.T) {
	root := t.TempDir()
	workspaces := filepath.Join(root, "workspaces")
	mine := filepath.Join(workspaces, "a")
	s := step(t, 0)
	s.Workspace = mine
	for name, clean := range map[string]func(*testing.T, *container.Executor) error{
		"Sweep": func(t *testing.T, e *container.Executor) error {
			_, err := e.Sweep(t.Context(), workspaces)
			return err
		},
		"EndLeft":      func(t *testing.T, e *container.Executor) error { return e.EndLeft(t.Context(), workspaces) },
		"Cleanup":      func(t *testing.T, e *container.Executor) error { return e.Cleanup(t.Context(), s) },
		"ForceCleanup": func(t *testing.T, e *container.Executor) error { return e.ForceCleanup(t.Context(), s) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeEngine(t)
			const label = "launchway.station.workspace"
			f.locked(func() {
				f.networks["launchway-step-mine"] = map[string]string{label: mine}
				f.networks["launchway-step-theirs"] = map[string]string{label: "/elsewhere/workspaces/a"}
				f.networks["somebody-elses"] = nil
				done := make(chan struct{})
				f.containers["c"] = &fakeContainer{id: "c", labels: map[string]string{label: mine}, network: "launchway-step-mine", done: done, running: make(chan struct{})}
			})
			if err := clean(t, executor(t, f)); err != nil {
				t.Fatal(err)
			}
			f.locked(func() {
				_, left := f.networks["launchway-step-mine"]
				if left || len(f.networks) != 2 {
					t.Errorf("the networks left: %v", f.networks)
				}
			})
		})
	}
}
