package sandbox_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

const path = "PATH=/usr/bin:/bin"

func bwrap(t *testing.T) sandbox.Bwrap {
	t.Helper()
	testlib.NeedTool(t, "bwrap")
	b, err := sandbox.Probe(t.Context(), "bwrap", t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// run runs a program in a sandbox with dir mounted at /w (writable) and fails the test on a sandbox error.
func run(t *testing.T, spec sandbox.Spec) sandbox.Result {
	t.Helper()
	if spec.Timeout == 0 {
		spec.Timeout = time.Hour
	}
	if spec.Env == nil {
		spec.Env = []string{path}
	}
	if spec.Dir == "" {
		spec.Dir = "/"
	}
	res, err := bwrap(t).Run(t.Context(), spec)
	if err != nil {
		t.Fatalf("%v: %v\n%s", spec.Args, err, res.Stderr)
	}
	return res
}

func TestProbeFailsClosed(t *testing.T) {
	if _, err := sandbox.Probe(t.Context(), "/nonexistent/bwrap", t.TempDir()); !errors.Is(err, sandbox.ErrMissing) {
		t.Fatalf("got %v", err)
	}
	bwrap(t)
}

func TestNothingOutlivesTheCommand(t *testing.T) {
	// Each recipe leaves processes behind that hold the output open for ten minutes: one in a session of its own, one
	// orphaned by a double fork. Run returns without an error only when every holder of the output has ended.
	dir := testlib.WriteTree(t, map[string]string{"Makefile": "all:\n\tsetsid sleep 600 &\n\t( sleep 600 & ) ; echo started\n"})
	res := run(t, sandbox.Spec{Program: "make", Args: []string{"-s"}, Dir: "/w", Mounts: []sandbox.Mount{{Source: dir, Target: "/w", Access: sandbox.ReadOnly}}})
	if res.ExitCode != 0 || string(res.Stdout) != "started\n" {
		t.Fatalf("got %+v", res)
	}
}

func TestATimeoutEndsEverything(t *testing.T) {
	dir := testlib.WriteTree(t, map[string]string{"Makefile": "all:\n\tsetsid sleep 600 & sleep 600\n"})
	spec := sandbox.Spec{Program: "make", Args: []string{"-s"}, Dir: "/w", Env: []string{path}, Timeout: 2 * time.Second,
		Mounts: []sandbox.Mount{{Source: dir, Target: "/w", Access: sandbox.ReadOnly}}}
	_, err := bwrap(t).Run(t.Context(), spec)
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, sandbox.ErrEscaped) {
		t.Fatalf("got %v", err)
	}
}

// interfaces lists the network interfaces the sandbox sees.
func interfaces(t *testing.T, network bool) []string {
	t.Helper()
	res := run(t, sandbox.Spec{Program: "cat", Args: []string{"/proc/net/dev"}, Network: network})
	var names []string
	for _, l := range strings.Split(string(res.Stdout), "\n") {
		if name, _, ok := strings.Cut(l, ":"); ok {
			names = append(names, strings.TrimSpace(name))
		}
	}
	return names
}

func TestNoNetwork(t *testing.T) {
	if got := interfaces(t, false); !slices.Equal(got, []string{"lo"}) {
		t.Fatalf("a sandbox without the network sees %q", got)
	}
	if got := interfaces(t, true); len(got) < 2 {
		t.Fatalf("a sandbox with the network sees only %q", got)
	}
}

// A sandbox with the network resolves names as the host does: it reads the host's resolver configuration, wherever
// /etc/resolv.conf leads.
func TestTheNetworkHasTheHostsResolver(t *testing.T) {
	host, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		t.Fatalf("this machine has no resolver configuration: %v", err)
	}
	res := run(t, sandbox.Spec{Program: "cat", Args: []string{"/etc/resolv.conf"}, Network: true})
	if res.ExitCode != 0 || string(res.Stdout) != string(host) {
		t.Fatalf("the sandbox reads %q (exit %d), the host %q", res.Stdout, res.ExitCode, host)
	}
}

func TestSourceIsReadOnly(t *testing.T) {
	src := testlib.WriteTree(t, map[string]string{"a.txt": "base\n"})
	out := t.TempDir()
	mounts := []sandbox.Mount{{Source: src, Target: "/judge/src", Access: sandbox.ReadOnly}, {Source: out, Target: "/judge/src/bin", Access: sandbox.Writable}}
	if res := run(t, sandbox.Spec{Program: "touch", Args: []string{"/judge/src/a.txt"}, Mounts: mounts}); res.ExitCode == 0 {
		t.Fatal("the read-only source was written")
	}
	if res := run(t, sandbox.Spec{Program: "touch", Args: []string{"/judge/src/bin/x"}, Mounts: mounts}); res.ExitCode != 0 {
		t.Fatalf("the writable mount inside it: %s", res.Stderr)
	}
	if _, err := os.Stat(filepath.Join(out, "x")); err != nil {
		t.Fatalf("the write did not reach the host directory: %v", err)
	}
}

func TestAnOverlayLeavesTheLowerUnchanged(t *testing.T) {
	lower := testlib.WriteTree(t, map[string]string{"cache/a": "warm\n"})
	upper, work := t.TempDir(), t.TempDir()
	t.Cleanup(func() {
		if err := sandbox.RemoveAll(work); err != nil {
			t.Error(err)
		}
	})
	res := run(t, sandbox.Spec{Program: "rm", Args: []string{"-r", "/c/cache"}, Overlays: []sandbox.Overlay{{Lower: lower, Upper: upper, Work: work, Target: "/c"}}})
	if res.ExitCode != 0 {
		t.Fatalf("the overlay is not writable: %s", res.Stderr)
	}
	if _, err := os.Stat(filepath.Join(lower, "cache", "a")); err != nil {
		t.Fatalf("the lower directory changed: %v", err)
	}
}

func TestTheEnvironmentIsTheSpecs(t *testing.T) {
	env := []string{path, "HOME=/judge/home", "LAUNCHWAY_JUDGE=1"}
	res := run(t, sandbox.Spec{Program: "printenv", Env: env})
	got := strings.Split(strings.TrimSpace(string(res.Stdout)), "\n")
	slices.Sort(got)
	want := slices.Sorted(slices.Values(append(env, "PWD=/")))
	if !slices.Equal(got, want) {
		t.Fatalf("the environment is %q, want %q", got, want)
	}
}

func TestTheHostIsNotVisible(t *testing.T) {
	host := t.TempDir()
	for _, p := range []string{host, "/var", "/home"} {
		if res := run(t, sandbox.Spec{Program: "stat", Args: []string{p}}); res.ExitCode == 0 {
			t.Errorf("the sandbox sees the host's %s", p)
		}
	}
}

func TestAFailingCommandIsAResult(t *testing.T) {
	res := run(t, sandbox.Spec{Program: "false"})
	if res.ExitCode != 1 {
		t.Fatalf("got %+v", res)
	}
	if _, err := bwrap(t).Run(t.Context(), sandbox.Spec{Program: "true", Env: []string{path}, Dir: "/", Timeout: time.Hour,
		Mounts: []sandbox.Mount{{Source: "/nonexistent", Target: "/x"}}}); !errors.Is(err, sandbox.ErrSandbox) {
		t.Fatalf("a sandbox that cannot start: %v", err)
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
	if args, err := sandbox.Args(spec); err != nil || slices.Contains(args, "--unshare-net") {
		t.Error("a sandbox with the network has no network")
	}
	for _, bad := range []sandbox.Spec{{Program: "x", Dir: "rel"}, {Program: "x", Dir: "/", Mounts: []sandbox.Mount{{Source: "rel", Target: "/x"}}},
		{Program: "x", Dir: "/", Overlays: []sandbox.Overlay{{Lower: "/a", Upper: "/b", Work: "/c", Target: "rel"}}}} {
		if _, err := sandbox.Args(bad); !errors.Is(err, sandbox.ErrMount) {
			t.Errorf("%+v: got %v", bad, err)
		}
	}
}
