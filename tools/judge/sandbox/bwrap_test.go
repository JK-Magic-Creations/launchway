package sandbox_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

const path = "PATH=/usr/bin:/bin"

func TestProbeFailsClosed(t *testing.T) {
	if _, err := sandbox.Probe(t.Context(), "/nonexistent/bwrap", t.TempDir(), &fakeLimiter{}); !errors.Is(err, sandbox.ErrMissing) {
		t.Fatalf("got %v", err)
	}
}

func TestArgs(t *testing.T) {
	spec := sandbox.Spec{Program: "make", Args: []string{"vet"}, Dir: "/judge/src",
		Mounts: []sandbox.Mount{{Source: "/h/bin", Target: "/judge/src/bin", Access: sandbox.Writable}, {Source: "/h/src", Target: "/judge/src"}},
	}
	args, err := sandbox.Args(spec)
	if err != nil {
		t.Fatal(err)
	}
	text := strings.Join(args, " ")
	for _, want := range []string{"--die-with-parent", "--unshare-pid", "--unshare-user", "--unshare-net", "--ro-bind /h/src /judge/src --bind /h/bin /judge/src/bin", "--chdir /judge/src -- make vet"} {
		if !strings.Contains(text, want) {
			t.Errorf("the arguments lack %q: %s", want, text)
		}
	}
	spec.Network = true
	if withNet, netErr := sandbox.Args(spec); netErr != nil || slices.Contains(withNet, "--unshare-net") {
		t.Error("a sandbox with the network has no network")
	}
	root := testlib.WriteTree(t, map[string]string{"usr/bin/x": "", "etc/passwd": ""})
	if err = os.Symlink("usr/bin", filepath.Join(root, "bin")); err != nil {
		t.Fatal(err)
	}
	spec.System, spec.User = root, 70
	args, err = sandbox.Args(spec)
	text = strings.Join(args, " ")
	for _, want := range []string{"--uid 70 --gid 70", "--ro-bind " + root + "/usr /usr", "--ro-bind " + root + "/etc /etc", "--symlink usr/bin /bin"} {
		if err != nil || !strings.Contains(text, want) {
			t.Errorf("another system: the arguments lack %q: %s %v", want, text, err)
		}
	}
	if strings.Contains(text, "--ro-bind /usr /usr") {
		t.Errorf("another system still sees the host's programs: %s", text)
	}
	for _, bad := range []sandbox.Spec{{Program: "x", Dir: "rel"}, {Program: "x", Dir: "/", Mounts: []sandbox.Mount{{Source: "rel", Target: "/x"}}},
		{Program: "x", Dir: "/", Overlays: []sandbox.Overlay{{Lower: "/a", Upper: "/b", Work: "/c", Target: "rel"}}}} {
		if _, err := sandbox.Args(bad); !errors.Is(err, sandbox.ErrMount) {
			t.Errorf("%+v: got %v", bad, err)
		}
	}
}

// fakeBwrap writes a stand-in for bubblewrap: it prints version, and otherwise runs what follows "--" on the host
// (with no isolation: the real sandbox is tested by the daily end-to-end tests), or fails as bubblewrap does.
func fakeBwrap(t *testing.T, version string, fails bool) string {
	t.Helper()
	script := "#!/bin/sh\nif [ \"$1\" = --version ]; then echo '" + version + "'; exit 0; fi\n"
	if fails {
		script += "echo 'bwrap: cannot mount proc' >&2; exit 1\n"
	}
	script += "while [ \"$#\" -gt 0 ] && [ \"$1\" != -- ]; do shift; done\nshift\nexec \"$@\"\n"
	p := filepath.Join(t.TempDir(), "bwrap")
	if err := os.WriteFile(p, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(p, info.Mode().Perm()|0o100); err != nil {
		t.Fatal(err)
	}
	return p
}

// The probe refuses a bubblewrap that prints no version, one too old for overlays, and one that cannot run a command;
// it accepts one that can.
func TestTheProbe(t *testing.T) {
	cases := []struct {
		version string
		fails   bool
		ok      bool
	}{
		{"bubblewrap 0.11.0", false, true},
		{"bubblewrap 0.7.0", false, false},
		{"something else", false, false},
		{"bubblewrap 0.11.0", true, false},
	}
	for _, c := range cases {
		b, err := sandbox.Probe(t.Context(), fakeBwrap(t, c.version, c.fails), testlib.MemoryDir(t), &fakeLimiter{})
		if (err == nil) != c.ok || err != nil && !errors.Is(err, sandbox.ErrMissing) {
			t.Errorf("%q fails=%v: %v", c.version, c.fails, err)
		}
		if c.ok && b.Program == "" {
			t.Errorf("%q: no program", c.version)
		}
	}
}

// A command's exit status is its result; a sandbox that could not start it, a mount it cannot make and a timeout
// are errors.
func TestRunReportsHowTheCommandEnded(t *testing.T) {
	b := sandbox.Bwrap{Program: fakeBwrap(t, "bubblewrap 0.11.0", false), Limiter: &fakeLimiter{}}
	res, err := b.Run(t.Context(), sandbox.Spec{Program: "sh", Args: []string{"-c", "echo out; echo err >&2; exit 3"}, Env: []string{path}, Dir: "/", Timeout: time.Minute, Limits: someLimits})
	if err != nil || res.ExitCode != 3 || string(res.Stdout) != "out\n" || string(res.Stderr) != "err\n" {
		t.Fatalf("%+v %v", res, err)
	}
	broken := sandbox.Bwrap{Program: fakeBwrap(t, "bubblewrap 0.11.0", true), Limiter: &fakeLimiter{}}
	if _, err = broken.Run(t.Context(), sandbox.Spec{Program: "true", Env: []string{path}, Dir: "/", Timeout: time.Minute, Limits: someLimits}); !errors.Is(err, sandbox.ErrSandbox) {
		t.Fatalf("a sandbox that cannot start: %v", err)
	}
	if _, err = b.Run(t.Context(), sandbox.Spec{Program: "true", Dir: "rel", Limits: someLimits}); !errors.Is(err, sandbox.ErrMount) {
		t.Fatalf("a bad spec: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = b.Run(ctx, sandbox.Spec{Program: "true", Env: []string{path}, Dir: "/", Timeout: time.Minute, Limits: someLimits}); err == nil {
		t.Fatal("a run whose context had ended succeeded")
	}
}

// A mount inside another gets its mount point made in the parent's host directory; RemoveAll removes what a
// command left with no permissions.
func TestMountPointsAndRemoval(t *testing.T) {
	src, bin := t.TempDir(), t.TempDir()
	spec := sandbox.Spec{Program: "x", Dir: "/", Mounts: []sandbox.Mount{{Source: bin, Target: "/s/bin/tools"}, {Source: src, Target: "/s"}}}
	if err := sandbox.MakeMountPoints(spec); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(src, "bin", "tools")); err != nil || !info.IsDir() {
		t.Fatalf("the mount point: %v", err)
	}
	if err := os.Chmod(filepath.Join(src, "bin"), 0); err != nil {
		t.Fatal(err)
	}
	if err := sandbox.RemoveAll(src); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("still there: %v", err)
	}
	if err := sandbox.RemoveAll(filepath.Join(src, "gone")); err != nil {
		t.Fatalf("a directory that is not there: %v", err)
	}
	if err := sandbox.MakeMountPoints(sandbox.Spec{Program: "x", Dir: "/", Mounts: []sandbox.Mount{{Source: "rel", Target: "/x"}}}); !errors.Is(err, sandbox.ErrMount) {
		t.Fatalf("a bad mount: %v", err)
	}
}

// fakeLimiter hands out places that hold nothing: Kill writes to a FIFO, when there is one, which a command waits on.
type fakeLimiter struct {
	breach string
	fifo   string
	held   *fakeHeld
}

func (f *fakeLimiter) Hold(l sandbox.Limits) (sandbox.Held, error) {
	f.held = &fakeHeld{limits: l, breach: f.breach, fifo: f.fifo}
	return f.held, nil
}

type fakeHeld struct {
	mu       sync.Mutex
	limits   sandbox.Limits
	breach   string
	fifo     string
	killed   int
	released bool
}

func (*fakeHeld) Cgroup() string { return "" }

func (h *fakeHeld) Kill() error {
	h.mu.Lock()
	h.killed++
	first := h.killed == 1
	h.mu.Unlock()
	if !first || h.fifo == "" {
		return nil
	}
	root, err := os.OpenRoot(filepath.Dir(h.fifo))
	if err != nil {
		return err
	}
	return errors.Join(root.WriteFile(filepath.Base(h.fifo), []byte("killed\n"), 0o600), root.Close())
}

func (h *fakeHeld) Breach() (string, error) { return h.breach, nil }

func (h *fakeHeld) Release(context.Context) error {
	h.mu.Lock()
	h.released = true
	h.mu.Unlock()
	return nil
}

var someLimits = sandbox.Limits{Memory: 1 << 30, Processes: 100}

// Every sandbox has its three limits, and a Bwrap with no way to hold it to them runs nothing.
func TestEverySandboxHasItsLimits(t *testing.T) {
	spec := sandbox.Spec{Program: "true", Env: []string{path}, Dir: "/", Timeout: time.Minute}
	b := sandbox.Bwrap{Program: fakeBwrap(t, "bubblewrap 0.11.0", false), Limiter: &fakeLimiter{}}
	for _, l := range []sandbox.Limits{{}, {Memory: 1}, {Processes: 1}} {
		spec.Limits = l
		if _, err := b.Run(t.Context(), spec); !errors.Is(err, sandbox.ErrNoLimits) {
			t.Errorf("%+v: %v", l, err)
		}
	}
	spec.Limits = someLimits
	b.Limiter = nil
	if _, err := b.Run(t.Context(), spec); !errors.Is(err, sandbox.ErrNoCgroup) {
		t.Errorf("no limiter: %v", err)
	}
}

// A command that went past a limit has the breach as its result, not an error, whatever its exit status; its place is
// released after the run.
func TestABreachIsTheResult(t *testing.T) {
	l := &fakeLimiter{breach: sandbox.BreachMemory}
	b := sandbox.Bwrap{Program: fakeBwrap(t, "bubblewrap 0.11.0", false), Limiter: l}
	res, err := b.Run(t.Context(), sandbox.Spec{Program: "true", Env: []string{path}, Dir: "/", Timeout: time.Minute, Limits: someLimits})
	if err != nil || res.Breach != sandbox.BreachMemory {
		t.Fatalf("%+v %v", res, err)
	}
	if l.held == nil || l.held.limits != someLimits || !l.held.released {
		t.Fatalf("the place of the sandbox: %+v", l.held)
	}
}

// Every place a sandbox may write is on a tmpfs, so that what it writes counts against its memory limit: a writable
// mount, an overlay's upper or work directory anywhere else is refused before anything runs.
func TestEveryWritablePlaceIsInMemory(t *testing.T) {
	l := &fakeLimiter{}
	b := sandbox.Bwrap{Program: fakeBwrap(t, "bubblewrap 0.11.0", false), Limiter: l}
	mem := testlib.MemoryDir(t)
	good := sandbox.Spec{Program: "true", Env: []string{path}, Dir: "/", Timeout: time.Minute, Limits: someLimits,
		Mounts:   []sandbox.Mount{{Source: mem, Target: "/out", Access: sandbox.Writable}, {Source: "/proc", Target: "/in"}},
		Overlays: []sandbox.Overlay{{Lower: "/proc", Upper: mem, Work: mem, Target: "/o"}}}
	if _, err := b.Run(t.Context(), good); err != nil {
		t.Fatalf("writable places on a tmpfs, read-only ones anywhere: %v", err)
	}
	for name, edit := range map[string]func(*sandbox.Spec){
		"a writable mount":          func(s *sandbox.Spec) { s.Mounts[0].Source = "/proc" },
		"an overlay's upper":        func(s *sandbox.Spec) { s.Overlays[0].Upper = "/proc" },
		"an overlay's work":         func(s *sandbox.Spec) { s.Overlays[0].Work = "/proc" },
		"a place that is not there": func(s *sandbox.Spec) { s.Mounts[0].Source = filepath.Join(mem, "none") },
	} {
		spec := good
		spec.Mounts, spec.Overlays = slices.Clone(good.Mounts), slices.Clone(good.Overlays)
		edit(&spec)
		l.held = nil
		if _, err := b.Run(t.Context(), spec); !errors.Is(err, sandbox.ErrNotMemory) || l.held != nil {
			t.Errorf("%s not on a tmpfs: %v (a cgroup was made: %v)", name, err, l.held != nil)
		}
	}
}
