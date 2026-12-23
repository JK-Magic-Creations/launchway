package container_test

import (
	"bytes"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/container"
	"github.com/jk-magic-creations/launchway-kernel/station/sandbox"
)

// withProgram makes an executor that is given a copy of the Station's program, by set.
func withProgram(t *testing.T, f *fakeEngine, set func(cfg *container.Config, program string)) *container.Executor {
	t.Helper()
	program := filepath.Join(t.TempDir(), "station")
	if err := os.WriteFile(program, []byte("the program"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := container.Config{Runtime: "podman", Socket: f.socket, MemoryBytes: 64 << 20, CPUs: 0.5, MaxTimeout: time.Minute, Log: slog.New(slog.DiscardHandler)}
	set(&cfg, program)
	e, err := container.New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

func installing(t *testing.T, f *fakeEngine) *container.Executor {
	t.Helper()
	return withProgram(t, f, func(cfg *container.Config, program string) { cfg.SandboxProgram = program })
}

// isBool says that a value of a request is the boolean want, and not absent.
func isBool(v any, want bool) bool {
	b, ok := v.(bool)
	return ok && b == want
}

func hostOf(t *testing.T, c map[string]any) map[string]any {
	t.Helper()
	h, ok := c["HostConfig"].(map[string]any)
	if !ok {
		t.Fatalf("no host config in %v", c)
	}
	return h
}

func texts(v any) (out []string) {
	list, ok := v.([]any)
	if !ok {
		return nil
	}
	for _, x := range list {
		if s, is := x.(string); is {
			out = append(out, s)
		}
	}
	return out
}

// A step that may install packages is root with a writable root, and only after the Station's own program, in a container of its own, has
// seen who root is on the machine.
func TestAStepThatMayInstallIsRootAfterTheMapCheck(t *testing.T) {
	f := newFakeEngine(t)
	if _, err := installing(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, step(t, time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(f.creates) != 2 {
		t.Fatalf("%d containers made", len(f.creates))
	}
	check, of := f.creates[0], f.creates[1]
	if check["Image"] == of["Image"] || !slices.Equal(texts(check["Cmd"]), []string{"sandbox-map", strconv.Itoa(os.Getuid())}) ||
		hostOf(t, check)["NetworkMode"] != "none" || hostOf(t, check)["Binds"] != nil || hostOf(t, check)["CapAdd"] != nil {
		t.Errorf("the check: %v", check)
	}
	h := hostOf(t, of)
	if of["User"] != "0:0" || !isBool(h["ReadonlyRootfs"], false) || !slices.Equal(texts(h["CapAdd"]), sandbox.Capabilities()) ||
		!slices.Equal(texts(h["CapDrop"]), []string{"ALL"}) || !slices.Contains(texts(h["SecurityOpt"]), "no-new-privileges") || !isBool(h["Privileged"], false) {
		t.Errorf("the step: %v %v", of["User"], h)
	}
}

func strictOne(t *testing.T, c map[string]any) {
	t.Helper()
	h := hostOf(t, c)
	if c["User"] != nil || !isBool(h["ReadonlyRootfs"], true) || h["CapAdd"] != nil {
		t.Errorf("the step is not strict: %v %v", c["User"], h)
	}
}

func TestAStepRunsStrictWhereRootWouldBeRootAndAFailureSaysSo(t *testing.T) {
	f := newFakeEngine(t)
	f.mapExit, f.exit = 1, 3
	var said bytes.Buffer
	out, err := installing(t, f).Run(t.Context(), &bytes.Buffer{}, &said, step(t, time.Minute))
	if err != nil || out.Exit != 3 {
		t.Fatalf("%+v %v", out, err)
	}
	strictOne(t, f.creates[len(f.creates)-1])
	if !strings.Contains(said.String(), "packages cannot be installed") || !strings.Contains(said.String(), "rootless Podman or Docker") {
		t.Errorf("the failed step says %q", said.String())
	}
}

func TestAStepToldToBeStrictIsAndASuccessSaysNothing(t *testing.T) {
	f := newFakeEngine(t)
	s := step(t, time.Minute)
	s.Strict = "the step says sandbox: strict"
	var said bytes.Buffer
	if _, err := installing(t, f).Run(t.Context(), &bytes.Buffer{}, &said, s); err != nil {
		t.Fatal(err)
	}
	if len(f.creates) != 1 || said.Len() != 0 {
		t.Fatalf("%d containers, said %q", len(f.creates), said.String())
	}
	strictOne(t, f.creates[0])
}

// What a step that was root leaves that the Station could not read or remove, or that would run as the Station for somebody else, is
// given back by a container of the Station's own image once the step's has gone.
func TestWhatARootStepLeftIsGivenBackAfterItsContainerIsGone(t *testing.T) {
	f := newFakeEngine(t)
	s := step(t, time.Minute)
	left := filepath.Join(s.Workspace, "tool")
	if err := os.WriteFile(left, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(left, 0o700|fs.ModeSetuid); err != nil {
		t.Fatal(err)
	}
	if _, err := installing(t, f).Run(t.Context(), &bytes.Buffer{}, &bytes.Buffer{}, s); err != nil {
		t.Fatal(err)
	}
	if len(f.creates) != 3 {
		t.Fatalf("%d containers made", len(f.creates))
	}
	own := f.creates[2]
	h := hostOf(t, own)
	if !slices.Equal(texts(own["Cmd"]), []string{"sandbox-own", strconv.Itoa(os.Getuid())}) || h["NetworkMode"] != "none" || !isBool(h["ReadonlyRootfs"], true) ||
		!slices.Equal(texts(h["CapAdd"]), []string{"CHOWN", "DAC_OVERRIDE", "FOWNER"}) || !slices.Equal(texts(h["Binds"]), []string{s.Workspace + ":" + container.OwnedDir + ":rw"}) {
		t.Errorf("the container that gives it back: %v", own)
	}
	if !slices.Equal(f.removed, []string{"c1", "c2", "c3"}) {
		t.Errorf("removed %v", f.removed)
	}
}

// Where the check of the user map fails, the program that gives a workspace back changes nothing, and that is no error: Cleanup,
// ForceCleanup and Sweep go on.
func TestWhereRootIsTheMachinesNothingIsGivenBack(t *testing.T) {
	f := newFakeEngine(t)
	f.mapExit, f.ownExit = 1, sandbox.ExitRootReachable
	e, s := installing(t, f), step(t, time.Minute)
	left := filepath.Join(s.Workspace, "tool")
	if err := os.WriteFile(left, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(left, 0o700|fs.ModeSetuid); err != nil {
		t.Fatal(err)
	}
	if err := e.Cleanup(t.Context(), s); err != nil {
		t.Errorf("cleanup: %v", err)
	}
	if err := e.ForceCleanup(t.Context(), s); err != nil {
		t.Errorf("force cleanup: %v", err)
	}
	if _, err := e.Sweep(t.Context(), filepath.Dir(s.Workspace)); err != nil {
		t.Errorf("sweep: %v", err)
	}
	if len(f.creates) == 0 {
		t.Error("the program that checks was not asked")
	}
}
