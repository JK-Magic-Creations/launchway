package container_test

import (
	"bytes"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

func guarded(t *testing.T, f *fakeEngine) *container.Executor {
	t.Helper()
	e, err := container.New(container.Config{Runtime: "podman", Socket: f.socket, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute, GuardProgram: "/usr/local/bin/station"})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// A guarded step joins the network of a holder that may set routes and has nothing of the step's, and both are removed, the step first.
func TestAStepJoinsTheNetworkOfItsHolder(t *testing.T) {
	f := newFakeEngine(t)
	s := step(t, time.Minute)
	if _, err := guarded(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s); err != nil {
		t.Fatal(err)
	}
	if len(f.creates) != 2 {
		t.Fatalf("%d containers made", len(f.creates))
	}
	holder, of := f.creates[0], f.creates[1]
	host := func(c map[string]any) map[string]any {
		h, ok := c["HostConfig"].(map[string]any)
		if !ok {
			t.Fatalf("no host config in %v", c)
		}
		return h
	}
	if holder["Env"] != nil || len(host(holder)["Binds"].([]any)) != 1 || host(holder)["Binds"].([]any)[0] != "/usr/local/bin/station:/launchway-guard:ro" {
		t.Errorf("the holder has more than the program: %v", holder)
	}
	if got := host(holder)["CapAdd"].([]any); len(got) != 1 || got[0] != "NET_ADMIN" {
		t.Errorf("the holder's capabilities: %v", got)
	}
	if host(of)["NetworkMode"] != "container:c1" || host(of)["CapAdd"] != nil {
		t.Errorf("the step: %v", host(of))
	}
	if !slices.Equal(f.removed, []string{"c2", "c1"}) {
		t.Errorf("removed %v, want the step and then its holder", f.removed)
	}
}

// A holder that does not say its routes are there means the step is never made, and the holder is removed.
func TestAStepWithoutItsHolderDoesNotRun(t *testing.T) {
	f := newFakeEngine(t)
	f.guardSays = "launchway-guard: operation not permitted\n"
	_, err := guarded(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, time.Minute))
	if !errors.Is(err, container.ErrGuard) {
		t.Fatalf("the run: %v", err)
	}
	if len(f.creates) != 1 || !slices.Equal(f.removed, []string{"c1"}) {
		t.Errorf("made %d, removed %v", len(f.creates), f.removed)
	}
}
