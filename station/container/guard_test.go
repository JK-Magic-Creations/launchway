package container_test

import (
	"archive/tar"
	"bytes"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

func guarded(t *testing.T, f *fakeEngine) *container.Executor {
	t.Helper()
	program := filepath.Join(t.TempDir(), "station")
	if err := os.WriteFile(program, []byte("the program"), 0o700); err != nil {
		t.Fatal(err)
	}
	e, err := container.New(container.Config{Runtime: "podman", Socket: f.socket, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute, GuardProgram: program, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// A guarded step joins the network of a holder that may change the network and has nothing of the step's: its image is the Station's
// own, made from the program alone, with no health check. Both are removed, the step first.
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
	if holder["Env"] != nil || host(holder)["Binds"] != nil || holder["Image"] != "sha256:guard1" || holder["Image"] == of["Image"] {
		t.Errorf("the holder has something that is not the Station's: %v", holder)
	}
	if check, ok := holder["Healthcheck"].(map[string]any); !ok || fmt.Sprint(check["Test"]) != "[NONE]" {
		t.Errorf("the holder's health check: %v", holder["Healthcheck"])
	}
	if len(f.imports) != 1 {
		t.Fatalf("%d images imported", len(f.imports))
	}
	var files []string
	for r := tar.NewReader(bytes.NewReader(f.imports[0])); ; {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, h.Name)
	}
	if !slices.Equal(files, []string{"etc/", "launchway-guard"}) {
		t.Errorf("the holder's image holds %v", files)
	}
	if got := host(holder)["CapAdd"].([]any); len(got) != 3 || got[0] != "NET_ADMIN" {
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
	if !errors.Is(err, container.ErrGuard) || !errors.Is(err, container.ErrCannotGuard) {
		t.Fatalf("the run: %v", err)
	}
	if len(f.creates) != 1 || !slices.Equal(f.removed, []string{"c1"}) {
		t.Errorf("made %d, removed %v", len(f.creates), f.removed)
	}
}

// A holder that was started again while the step started has a network without its rules: the step is ended.
func TestAHolderThatDidNotStayEndsTheStep(t *testing.T) {
	f := newFakeEngine(t)
	f.guardRestarts = true
	_, err := guarded(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, time.Minute))
	if !errors.Is(err, container.ErrGuard) {
		t.Fatalf("the run: %v", err)
	}
	if !slices.Equal(f.removed, []string{"c2", "c1"}) {
		t.Errorf("removed %v", f.removed)
	}
}

// A holder that cannot be removed does not make a finished step an error.
func TestAHolderThatStaysIsOnlyLogged(t *testing.T) {
	f := newFakeEngine(t)
	f.guardStays = true
	if _, err := guarded(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, time.Minute)); err != nil {
		t.Fatalf("the run: %v", err)
	}
}

// An image of the holders that somebody removed is made again.
func TestARemovedHolderImageIsImportedAgain(t *testing.T) {
	f := newFakeEngine(t)
	e := guarded(t, f)
	for _, gone := range []bool{false, true} {
		f.locked(func() { f.guardImageGone = gone })
		if _, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, time.Minute)); err != nil {
			t.Fatalf("the run: %v", err)
		}
	}
	if len(f.imports) != 2 {
		t.Errorf("imported %d times", len(f.imports))
	}
}
