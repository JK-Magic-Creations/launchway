package container_test

import (
	"bytes"
	"errors"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

func withServices(t *testing.T) agent.Step {
	t.Helper()
	s := step(t, 0)
	s.Services = []agent.Service{
		{Name: "db", Image: "registry.example/postgres@sha256:2222"},
		{Name: "queue", Image: "registry.example/queue@sha256:3333"},
	}
	return s
}

// behindTheHolder checks that the holder was made first and that every other container made joins its network and none may change it.
func behindTheHolder(t *testing.T, creates []map[string]any) {
	t.Helper()
	if creates[0]["Entrypoint"] == nil || !ownNetwork(hostConfigOf(t, creates[0])["NetworkMode"]) {
		t.Fatalf("the first container is not the holder: %v", creates[0])
	}
	for _, c := range creates[1:] {
		host := hostConfigOf(t, c)
		if host["NetworkMode"] != "container:c1" {
			t.Errorf("%v is on the network %v, not the holder's", c["Image"], host["NetworkMode"])
		}
		for _, capability := range anyStrings(host["CapAdd"]) {
			if strings.HasPrefix(capability, "NET_") || capability == "SYS_ADMIN" {
				t.Errorf("%v has %s, with which it could take the rules away", c["Image"], capability)
			}
		}
	}
}

// Every service of a guarded step, and the step, join the holder's network, which is there before the first of them; all are removed,
// the holder last. A step that is run again is guarded again.
func TestTheServicesOfAGuardedStepAreBehindItsHolder(t *testing.T) {
	f := newFakeEngine(t)
	e, s := guarded(t, f), withServices(t)
	s.Files = []agent.StepFiles{{Name: "registry", Files: map[string]string{"config.json": "{}"}}}
	for attempt := range 2 {
		if _, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s); err != nil {
			t.Fatal(err)
		}
		f.locked(func() {
			if len(f.creates) != 4*(attempt+1) {
				t.Fatalf("attempt %d: %d containers made", attempt+1, len(f.creates))
			}
		})
	}
	f.locked(func() {
		behindTheHolder(t, f.creates[:4])
		for _, c := range f.creates[1:3] {
			if binds := hostConfigOf(t, c)["Binds"]; binds != nil {
				t.Errorf("a service sees the step's files or workspace: %v", binds)
			}
		}
		if binds := anyStrings(hostConfigOf(t, f.creates[3])["Binds"]); len(binds) != 2 || !strings.HasSuffix(binds[1], "/registry:ro") {
			t.Errorf("the step's binds %v", binds)
		}
		if !slices.Equal(f.removed[:4], []string{"c4", "c3", "c2", "c1"}) {
			t.Errorf("removed %v, want the holder last", f.removed[:4])
		}
		if holder := hostConfigOf(t, f.creates[4]); !ownNetwork(holder["NetworkMode"]) || holder["NetworkMode"] == hostConfigOf(t, f.creates[0])["NetworkMode"] || hostConfigOf(t, f.creates[5])["NetworkMode"] != "container:c5" {
			t.Errorf("the second attempt is not behind a holder of its own")
		}
	})
}

// When the holder cannot be had, no service and no step is made.
func TestNoServiceStartsWithoutTheHolder(t *testing.T) {
	f := newFakeEngine(t)
	f.guardSays = "launchway-guard: operation not permitted\n"
	_, err := guarded(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, withServices(t))
	if !errors.Is(err, container.ErrGuard) {
		t.Fatalf("the run: %v", err)
	}
	f.locked(func() {
		if len(f.creates) != 1 || !slices.Equal(f.removed, []string{"c1"}) {
			t.Errorf("made %d, removed %v", len(f.creates), f.removed)
		}
	})
}

// A holder that was started again while a service started ends the run there: nothing more of the step starts.
func TestAHolderThatDidNotStayWhileAServiceStartedStartsNothingMore(t *testing.T) {
	f := newFakeEngine(t)
	f.guardRestarts = true
	_, err := guarded(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, withServices(t))
	if !errors.Is(err, container.ErrGuard) || errors.Is(err, agent.ErrBegun) {
		t.Fatalf("the run: %v", err)
	}
	f.locked(func() {
		if len(f.creates) != 2 || !slices.Equal(f.removed, []string{"c2", "c1"}) {
			t.Errorf("made %d, removed %v", len(f.creates), f.removed)
		}
	})
}

// What a killed Station left of a guarded step with services is removed, the holder last, by every way of cleaning up.
func TestWhatIsLeftOfAGuardedStepIsRemovedTheHolderLast(t *testing.T) {
	for name, clean := range map[string]func(*container.Executor, agent.Step) error{
		"end left": func(e *container.Executor, s agent.Step) error {
			return e.EndLeft(t.Context(), filepath.Dir(s.Workspace))
		},
		"clean up":       func(e *container.Executor, s agent.Step) error { return e.Cleanup(t.Context(), s) },
		"force clean up": func(e *container.Executor, s agent.Step) error { return e.ForceCleanup(t.Context(), s) },
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeEngine(t)
			e, s := guarded(t, f), withServices(t)
			f.locked(func() { f.refuseRemoval = true })
			if _, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s); err != nil {
				t.Fatal(err)
			}
			f.locked(func() { f.refuseRemoval = false })
			if err := clean(e, s); err != nil {
				t.Fatal(err)
			}
			f.locked(func() {
				if len(f.removed) != 4 || f.removed[3] != "c1" {
					t.Errorf("removed %v, want all four and the holder last", f.removed)
				}
			})
		})
	}
}
