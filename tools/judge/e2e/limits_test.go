package e2e_test

// The limits of a sandbox, with the real cgroups of this machine: memory, processes and disk.

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/cleanup"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// userSystemd is how the tests reach the user's systemd: its runtime directory and bus.
func userSystemd(t *testing.T) []string {
	t.Helper()
	env := []string{"PATH=" + os.Getenv("PATH")}
	for _, k := range []string{"XDG_RUNTIME_DIR", "DBUS_SESSION_BUS_ADDRESS"} {
		if v := os.Getenv(k); v != "" {
			env = append(env, k+"="+v)
		}
	}
	return env
}

func systemd(t *testing.T, program string, args ...string) string {
	t.Helper()
	res, err := proc.Run(t.Context(), proc.Command{Program: program, Args: args, Env: userSystemd(t), Timeout: time.Minute})
	if err != nil {
		t.Fatalf("%s %v: %v\n%s", program, args, err, res.Stderr)
	}
	return strings.TrimSpace(string(res.Stdout))
}

// delegated is a cgroup the test may manage: a transient service of the user's systemd with Delegate=yes, whose one
// process (it only waits) moves into a leaf so that the service's cgroup can give its children controllers. The
// service is stopped, its cgroups with it, when the test ends. The test fails where there is no systemd of the user.
func delegated(t *testing.T) sandbox.Cgroups {
	t.Helper()
	testlib.NeedTool(t, "systemd-run")
	testlib.NeedTool(t, "systemctl")
	b := make([]byte, 6)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	unit := "judge-e2e-" + hex.EncodeToString(b) + ".service"
	systemd(t, "systemd-run", "--user", "--quiet", "--unit="+unit, "-p", "Delegate=yes", "-p", "RuntimeMaxSec=7200", "--", "sleep", "infinity")
	t.Cleanup(func() {
		ctx, cancel := cleanup.Context()
		defer cancel()
		res, err := proc.Run(ctx, proc.Command{Program: "systemctl", Args: []string{"--user", "stop", unit}, Env: userSystemd(t), Timeout: time.Minute})
		if err != nil {
			t.Errorf("systemctl stop %s: %v\n%s", unit, err, res.Stderr)
		}
	})
	group := strings.TrimPrefix(systemd(t, "systemctl", "--user", "show", "-p", "ControlGroup", "--value", unit), "/")
	pid := systemd(t, "systemctl", "--user", "show", "-p", "MainPID", "--value", unit)
	dir := filepath.Join("/sys/fs/cgroup", group)
	if err := os.Mkdir(filepath.Join(dir, "hold"), 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(filepath.Join(dir, "hold"))
	if err != nil {
		t.Fatal(err)
	}
	f, err := root.OpenFile("cgroup.procs", os.O_WRONLY, 0)
	if err == nil {
		_, err = f.WriteString(pid)
		err = errors.Join(err, f.Close())
	}
	if err = errors.Join(err, root.Close()); err != nil {
		t.Fatalf("moving the service's process into a leaf: %v", err)
	}
	c, err := sandbox.Delegated(dir)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

// A command that goes past its memory limit is ended with every process of its sandbox, and the result says so.
func TestSandboxMemoryLimit(t *testing.T) {
	res := inSandbox(t, sandbox.Spec{Program: "sh", Args: []string{"-c", "head -c 400M /dev/zero | tail -c 400M > /dev/null; echo survived"},
		Limits: sandbox.Limits{Memory: 64 << 20, Processes: 64}})
	if res.Breach != sandbox.BreachMemory || strings.Contains(string(res.Stdout), "survived") {
		t.Fatalf("%+v", res)
	}
}

// A command that tries to have more tasks at once than its limit is refused them, and the result says so whatever
// the command did about it.
func TestSandboxProcessLimit(t *testing.T) {
	testlib.NeedTool(t, "xz")
	res := inSandbox(t, sandbox.Spec{Program: "sh", Args: []string{"-c", "head -c 32M /dev/zero | xz -1 -T 64 --block-size=65536 > /dev/null; exit 0"},
		Limits: sandbox.Limits{Memory: 2 << 30, Processes: 16}})
	if res.Breach != sandbox.BreachProcesses {
		t.Fatalf("%+v", res)
	}
}

// writeLimits are small limits for the tests of writes: 64 MiB of memory, which holds what the sandbox writes, far
// below what each case writes.
func writeLimits() sandbox.Limits {
	return sandbox.Limits{Memory: 64 << 20, Processes: 64}
}

// Whatever way a command writes, what it writes is held to its limits: it is ended, and the result names the limit.
// Each script writes far more than the limit and then waits; one that is not ended reaches the sandbox's deadline,
// which is an error.
func TestSandboxWritesAreHeldToTheLimits(t *testing.T) {
	cases := map[string]string{
		"a plain file":         "head -c 200M /dev/zero > /out/x",
		"an unlinked file":     "exec 3>/out/x; rm /out/x; head -c 200M /dev/zero >&3",
		"an unreadable dir":    "mkdir /out/d; exec 3>/out/d/x; chmod 000 /out/d; head -c 200M /dev/zero >&3",
		"a filled sparse file": "dd if=/dev/null of=/out/s bs=1M seek=1048576 status=none; head -c 200M /dev/zero | dd of=/out/s bs=1M seek=4096 conv=notrunc status=none",
		"a hard link":          "mkdir /out/d; : > /out/d/x; ln /out/d/x /out/y; exec 3>>/out/y; chmod 000 /out/d; rm /out/y; head -c 200M /dev/zero >&3",
		"many small files":     "seq 1 400000 | sed 's|^|/out/f|' | xargs touch",
		"an open descriptor":   "exec 3>/out/x; mkdir /out/d; mv /out/x /out/d/x; chmod 000 /out/d; head -c 200M /dev/zero >&3",
	}
	for name, script := range cases {
		t.Run(name, func(t *testing.T) {
			res, err := realBwrap(t).Run(t.Context(), sandbox.Spec{Program: "sh", Args: []string{"-c", script + "; exec sleep 600"},
				Env: []string{sandboxPath}, Dir: "/", Timeout: time.Minute, Limits: writeLimits(),
				Mounts: []sandbox.Mount{{Source: writable(t), Target: "/out", Access: sandbox.Writable}}})
			if err != nil || res.Breach == "" {
				t.Fatalf("a command that wrote past its limits was not ended for it: %+v %v", res, err)
			}
		})
	}
}

// What is written counts once: a file linked under many names, or a sparse file, holds only what was written.
func TestSandboxWritesCountOnce(t *testing.T) {
	res := inSandbox(t, sandbox.Spec{Program: "sh", Args: []string{"-c", "head -c 16M /dev/zero > /out/a; for i in $(seq 1 64); do ln /out/a /out/a$i; done; dd if=/dev/null of=/out/s bs=1M seek=1048576 status=none; echo done"},
		Limits: writeLimits(), Mounts: []sandbox.Mount{{Source: writable(t), Target: "/out", Access: sandbox.Writable}}})
	if res.Breach != "" || strings.TrimSpace(string(res.Stdout)) != "done" {
		t.Fatalf("%+v", res)
	}
}

// Within its limits a command is not touched.
func TestSandboxWithinItsLimits(t *testing.T) {
	res := inSandbox(t, sandbox.Spec{Program: "sh", Args: []string{"-c", "head -c 1M /dev/zero | tail -c 1M | wc -c"}})
	if res.Breach != "" || strings.TrimSpace(string(res.Stdout)) != "1048576" {
		t.Fatalf("%+v", res)
	}
}

// A command that makes more files than its limit of inodes is ended and the result names the limit, whatever memory
// it has left: the inodes of a tmpfs are shared by everything on it, and the memory of an empty file is small.
func TestSandboxInodeLimit(t *testing.T) {
	res, err := realBwrap(t).Run(t.Context(), sandbox.Spec{Program: "sh", Args: []string{"-c", "cd /out && seq 1 20000 | xargs touch; exec sleep 600"},
		Env: []string{sandboxPath}, Dir: "/", Timeout: time.Minute, Limits: sandbox.Limits{Memory: 2 << 30, Processes: 64, Inodes: 1000},
		Mounts: []sandbox.Mount{{Source: writable(t), Target: "/out", Access: sandbox.Writable}}})
	if err != nil || res.Breach != sandbox.BreachInodes {
		t.Fatalf("a command that made 20000 files past a limit of 1000 inodes: %+v %v", res, err)
	}
}
