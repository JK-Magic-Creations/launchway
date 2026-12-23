package container_test

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

func guarded(t *testing.T, f *fakeEngine) *container.Executor {
	t.Helper()
	return withProgram(t, f, func(cfg *container.Config, program string) { cfg.GuardProgram = program })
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
	checkHolder(t, holder, of["Image"])
	if len(f.imports) != 1 {
		t.Fatalf("%d images imported", len(f.imports))
	}
	files := namesIn(t, f.imports[0])
	if !slices.Equal(files, []string{"etc/", "launchway-guard"}) {
		t.Errorf("the holder's image holds %v", files)
	}
	if hostConfigOf(t, of)["NetworkMode"] != "container:c1" || hostConfigOf(t, of)["CapAdd"] != nil {
		t.Errorf("the step: %v", hostConfigOf(t, of))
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

// A step's files are shown to it read-only, from beside its workspace, and are gone once it ran.
func TestAStepsFilesAreBoundReadOnlyAndRemoved(t *testing.T) {
	f := newFakeEngine(t)
	e := guarded(t, f)
	s := step(t, time.Minute)
	s.Files = []agent.StepFiles{{Name: "ECR", Files: map[string]string{"config.json": "{}"}}}
	if _, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s); err != nil {
		t.Fatal(err)
	}
	of := f.creates[len(f.creates)-1]
	host, ok := of["HostConfig"].(map[string]any)
	if !ok {
		t.Fatal("no host config")
	}
	dir := filepath.Join(filepath.Dir(s.Workspace), ".files-"+filepath.Base(s.Workspace))
	if got := fmt.Sprint(host["Binds"]); got != fmt.Sprint([]string{s.Workspace + ":/workspace:rw", dir + "/ECR:/run/launchway/files/ECR:ro"}) {
		t.Errorf("binds %s", got)
	}
	if _, err := os.Stat(dir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the files are still there: %v", err)
	}
	s.Files[0].Name = "../x"
	if _, err := e.Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s); !errors.Is(err, container.ErrStep) {
		t.Errorf("a name that climbs: %v", err)
	}
}

// namesIn is what a tar archive holds.
func namesIn(t *testing.T, archive []byte) []string {
	t.Helper()
	var names []string
	for r := tar.NewReader(bytes.NewReader(archive)); ; {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return names
		}
		if err != nil {
			t.Fatal(err)
		}
		names = append(names, h.Name)
	}
}

// hostConfigOf is the HostConfig a container was asked for with.
func hostConfigOf(t *testing.T, c map[string]any) map[string]any {
	t.Helper()
	h, ok := c["HostConfig"].(map[string]any)
	if !ok {
		t.Fatalf("no host config in %v", c)
	}
	return h
}

// checkHolder is what a holder is, and is not, asked for with.
func checkHolder(t *testing.T, holder map[string]any, stepImage any) {
	t.Helper()
	if holder["Env"] != nil || hostConfigOf(t, holder)["Binds"] != nil || holder["Image"] != "sha256:guard1" || holder["Image"] == stepImage {
		t.Errorf("the holder has something that is not the Station's: %v", holder)
	}
	if check, ok := holder["Healthcheck"].(map[string]any); !ok || fmt.Sprint(check["Test"]) != "[NONE]" {
		t.Errorf("the holder's health check: %v", holder["Healthcheck"])
	}
	if got, ok := hostConfigOf(t, holder)["CapAdd"].([]any); !ok || len(got) != 3 || got[0] != "NET_ADMIN" {
		t.Errorf("the holder's capabilities: %v", got)
	}
}

// A Station's start removes the holders' images of earlier programs, and no other image.
func TestOlderImagesOfTheHoldersAreRemoved(t *testing.T) {
	f := newFakeEngine(t)
	image := func(id string, created int, tags ...string) map[string]any {
		return map[string]any{"Id": id, "Created": created, "RepoTags": tags}
	}
	f.held = []map[string]any{
		image("sha256:guard1", 200, "localhost/launchway-guard:now"),
		image("sha256:old", 100, "localhost/launchway-guard:before", "localhost/other:kept"),
		image("sha256:newer", 300, "localhost/launchway-guard:after"),
		image("sha256:else", 50, "docker.io/library/alpine:3"),
	}
	if err := guarded(t, f).TryGuard(t.Context(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(f.untagged, []string{"localhost/launchway-guard:before"}) {
		t.Errorf("removed %v", f.untagged)
	}
}

// Only a runtime's refusal, or a holder that ended and said why, shows that no holder can run here: that is what keeps a Station from
// starting (--block-metadata). A passing fault does not.
func TestOnlyARefusalOrAHolderThatSaidWhyMeansItCannotGuard(t *testing.T) {
	broken, silent := []byte{1, 0, 0}, []byte{}
	for name, c := range map[string]struct {
		arrange func(*fakeEngine)
		cannot  bool
	}{
		"it said why":          {func(f *fakeEngine) { f.guardSays = "launchway-guard: operation not permitted\n" }, true},
		"the runtime refused":  {func(f *fakeEngine) { f.refuse = "start" }, true},
		"it said nothing":      {func(f *fakeEngine) { f.guardOut = &silent }, false},
		"the stream broke":     {func(f *fakeEngine) { f.guardOut = &broken }, false},
		"no word in time":      {func(f *fakeEngine) { f.guardHangs = true }, false},
		"it could not be seen": {func(f *fakeEngine) { f.guardUnseen = true }, false},
	} {
		t.Run(name, func(t *testing.T) {
			f := newFakeEngine(t)
			c.arrange(f)
			within, cancel := context.WithTimeout(t.Context(), 2*time.Second)
			defer cancel()
			err := guarded(t, f).TryGuard(within, t.TempDir())
			if !errors.Is(err, container.ErrGuard) || errors.Is(err, container.ErrCannotGuard) != c.cannot {
				t.Errorf("%v: want ErrCannotGuard %v", err, c.cannot)
			}
			// A program that said why did run: that it must be a static one is no help there.
			if line := logged(err); name == "it said why" && (!strings.HasSuffix(line, "cannot run here: operation not permitted\"\n") || strings.Contains(line, "static")) {
				t.Errorf("the refusal: %v", err)
			}
		})
	}
}
