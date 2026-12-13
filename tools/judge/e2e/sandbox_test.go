package e2e_test

// The sandbox, tested with the real bubblewrap: what it keeps out, and that nothing of a command outlives it.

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

const sandboxPath = "PATH=/usr/bin:/bin"

// roomy are limits no test command comes near.
var roomy = sandbox.Limits{Memory: 2 << 30, Processes: 1024}

func realBwrap(t *testing.T) sandbox.Bwrap {
	t.Helper()
	testlib.NeedTool(t, "bwrap")
	b, err := sandbox.Probe(t.Context(), "bwrap", writable(t), delegated(t))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// writable is a new directory on a tmpfs for a sandbox to write, removed when the test ends whatever modes the
// sandbox left in it.
func writable(t *testing.T) string {
	t.Helper()
	dir := testlib.MemoryDir(t)
	t.Cleanup(func() {
		if err := sandbox.RemoveAll(dir); err != nil {
			t.Error(err)
		}
	})
	return dir
}

// run runs a program in a sandbox with dir mounted at /w (writable) and fails the test on a sandbox error.
func inSandbox(t *testing.T, spec sandbox.Spec) sandbox.Result {
	t.Helper()
	if spec.Timeout == 0 {
		spec.Timeout = time.Hour
	}
	if spec.Env == nil {
		spec.Env = []string{sandboxPath}
	}
	if spec.Dir == "" {
		spec.Dir = "/"
	}
	if spec.Limits == (sandbox.Limits{}) {
		spec.Limits = roomy
	}
	res, err := realBwrap(t).Run(t.Context(), spec)
	if err != nil {
		t.Fatalf("%v: %v\n%s", spec.Args, err, res.Stderr)
	}
	return res
}

// The real bubblewrap of this machine passes the probe.
func TestSandboxProbePasses(t *testing.T) {
	realBwrap(t)
}

func TestSandboxNothingOutlivesTheCommand(t *testing.T) {
	// Each recipe leaves processes behind that hold the output open for ten minutes: one in a session of its own, one
	// orphaned by a double fork. Run returns without an error only when every holder of the output has ended.
	dir := testlib.WriteTree(t, map[string]string{"Makefile": "all:\n\tsetsid sleep 600 &\n\t( sleep 600 & ) ; echo started\n"})
	res := inSandbox(t, sandbox.Spec{Program: "make", Args: []string{"-s"}, Dir: "/w", Mounts: []sandbox.Mount{{Source: dir, Target: "/w", Access: sandbox.ReadOnly}}})
	if res.ExitCode != 0 || string(res.Stdout) != "started\n" {
		t.Fatalf("got %+v", res)
	}
}

func TestSandboxATimeoutEndsEverything(t *testing.T) {
	dir := testlib.WriteTree(t, map[string]string{"Makefile": "all:\n\tsetsid sleep 600 & sleep 600\n"})
	spec := sandbox.Spec{Program: "make", Args: []string{"-s"}, Dir: "/w", Env: []string{sandboxPath}, Timeout: 2 * time.Second, Limits: roomy,
		Mounts: []sandbox.Mount{{Source: dir, Target: "/w", Access: sandbox.ReadOnly}}}
	_, err := realBwrap(t).Run(t.Context(), spec)
	if !errors.Is(err, context.DeadlineExceeded) || errors.Is(err, sandbox.ErrEscaped) {
		t.Fatalf("got %v", err)
	}
}

// interfaces lists the network interfaces the sandbox sees.
func interfacesIn(t *testing.T, network bool) []string {
	t.Helper()
	res := inSandbox(t, sandbox.Spec{Program: "cat", Args: []string{"/proc/net/dev"}, Network: network})
	var names []string
	for _, l := range strings.Split(string(res.Stdout), "\n") {
		if name, _, ok := strings.Cut(l, ":"); ok {
			names = append(names, strings.TrimSpace(name))
		}
	}
	return names
}

func TestSandboxNoNetwork(t *testing.T) {
	if got := interfacesIn(t, false); !slices.Equal(got, []string{"lo"}) {
		t.Fatalf("a sandbox without the network sees %q", got)
	}
	if got := interfacesIn(t, true); len(got) < 2 {
		t.Fatalf("a sandbox with the network sees only %q", got)
	}
}

// A sandbox with the network resolves names as the host does: it reads the host's resolver configuration, wherever
// /etc/resolv.conf leads.
func TestSandboxTheNetworkHasTheHostsResolver(t *testing.T) {
	host, err := os.ReadFile("/etc/resolv.conf")
	if err != nil {
		t.Fatalf("this machine has no resolver configuration: %v", err)
	}
	res := inSandbox(t, sandbox.Spec{Program: "cat", Args: []string{"/etc/resolv.conf"}, Network: true})
	if res.ExitCode != 0 || string(res.Stdout) != string(host) {
		t.Fatalf("the sandbox reads %q (exit %d), the host %q", res.Stdout, res.ExitCode, host)
	}
}

func TestSandboxSourceIsReadOnly(t *testing.T) {
	src := testlib.WriteTree(t, map[string]string{"a.txt": "base\n"})
	out := writable(t)
	mounts := []sandbox.Mount{{Source: src, Target: "/judge/src", Access: sandbox.ReadOnly}, {Source: out, Target: "/judge/src/bin", Access: sandbox.Writable}}
	if res := inSandbox(t, sandbox.Spec{Program: "touch", Args: []string{"/judge/src/a.txt"}, Mounts: mounts}); res.ExitCode == 0 {
		t.Fatal("the read-only source was written")
	}
	if res := inSandbox(t, sandbox.Spec{Program: "touch", Args: []string{"/judge/src/bin/x"}, Mounts: mounts}); res.ExitCode != 0 {
		t.Fatalf("the writable mount inside it: %s", res.Stderr)
	}
	if _, err := os.Stat(filepath.Join(out, "x")); err != nil {
		t.Fatalf("the write did not reach the host directory: %v", err)
	}
}

func TestSandboxAnOverlayLeavesTheLowerUnchanged(t *testing.T) {
	lower := testlib.WriteTree(t, map[string]string{"cache/a": "warm\n"})
	upper, work := writable(t), writable(t)
	t.Cleanup(func() {
		if err := sandbox.RemoveAll(work); err != nil {
			t.Error(err)
		}
	})
	res := inSandbox(t, sandbox.Spec{Program: "rm", Args: []string{"-r", "/c/cache"}, Overlays: []sandbox.Overlay{{Lower: lower, Upper: upper, Work: work, Target: "/c"}}})
	if res.ExitCode != 0 {
		t.Fatalf("the overlay is not writable: %s", res.Stderr)
	}
	if _, err := os.Stat(filepath.Join(lower, "cache", "a")); err != nil {
		t.Fatalf("the lower directory changed: %v", err)
	}
}

func TestSandboxTheEnvironmentIsTheSpecs(t *testing.T) {
	env := []string{sandboxPath, "HOME=/judge/home", "LAUNCHWAY_JUDGE=1"}
	res := inSandbox(t, sandbox.Spec{Program: "printenv", Env: env})
	got := strings.Split(strings.TrimSpace(string(res.Stdout)), "\n")
	slices.Sort(got)
	want := slices.Sorted(slices.Values(append(env, "PWD=/")))
	if !slices.Equal(got, want) {
		t.Fatalf("the environment is %q, want %q", got, want)
	}
}

func TestSandboxTheHostIsNotVisible(t *testing.T) {
	host := t.TempDir()
	for _, p := range []string{host, "/var", "/home"} {
		if res := inSandbox(t, sandbox.Spec{Program: "stat", Args: []string{p}}); res.ExitCode == 0 {
			t.Errorf("the sandbox sees the host's %s", p)
		}
	}
}

func TestSandboxAFailingCommandIsAResult(t *testing.T) {
	res := inSandbox(t, sandbox.Spec{Program: "false"})
	if res.ExitCode != 1 {
		t.Fatalf("got %+v", res)
	}
	if _, err := realBwrap(t).Run(t.Context(), sandbox.Spec{Program: "true", Env: []string{sandboxPath}, Dir: "/", Timeout: time.Hour, Limits: roomy,
		Mounts: []sandbox.Mount{{Source: "/nonexistent", Target: "/x"}}}); !errors.Is(err, sandbox.ErrSandbox) {
		t.Fatalf("a sandbox that cannot start: %v", err)
	}
}

// A command cannot make a namespace of its own inside the sandbox, nor mount anything: a nested user namespace
// would give it the capabilities to remount what the sandbox holds read-only or hides.
func TestSandboxNoNestedNamespaceOrMount(t *testing.T) {
	for name, script := range map[string]string{
		"a user namespace":        "unshare --user --map-root-user true",
		"a mount namespace":       "unshare --mount true",
		"a mount":                 "mount -t tmpfs none /tmp",
		"a mount in a new userns": "unshare --user --map-root-user --mount mount -t tmpfs none /tmp",
	} {
		t.Run(name, func(t *testing.T) {
			res := inSandbox(t, sandbox.Spec{Program: "sh", Args: []string{"-c", script}})
			if res.ExitCode == 0 {
				t.Fatalf("%s succeeded in the sandbox", script)
			}
		})
	}
	if res := inSandbox(t, sandbox.Spec{Program: "unshare", Args: []string{"--help"}}); res.ExitCode != 0 {
		t.Fatalf("unshare is not in the sandbox, so the test proves nothing: %s", res.Stderr)
	}
}
