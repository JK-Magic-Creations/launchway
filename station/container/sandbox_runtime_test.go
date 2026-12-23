//go:build runtime

package container_test

import (
	"bytes"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/station/agent"
	"github.com/jk-magic-creations/launchway-kernel/station/container"
)

// On a rootless runtime a step installs a package, the Station can remove everything it left, and as root it still cannot mount, make a
// device, change the kernel, hold more than what a package manager needs or take the guard's route away. LAUNCHWAY_TEST_STATION_BINARY is a static build of
// cmd/station.
func TestRealStepInstallsAPackageAndReachesNoFurther(t *testing.T) {
	program := os.Getenv("LAUNCHWAY_TEST_STATION_BINARY")
	if program == "" {
		t.Skip("LAUNCHWAY_TEST_STATION_BINARY is not set")
	}
	rt, sock := runtimeSocket(t)
	image := localAlpine(t)
	e, err := container.New(container.Config{Runtime: rt, Socket: sock, MemoryBytes: 256 << 20, CPUs: 1, MaxTimeout: 2 * time.Minute,
		SandboxProgram: program, GuardProgram: program, Log: slog.New(slog.DiscardHandler)})
	if err != nil {
		t.Fatal(err)
	}
	workspace := filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	script := []string{
		"id -u",
		"apk add --no-cache make >/dev/null && make --version | head -1",
		"mount -t tmpfs none /mnt 2>/dev/null && echo MOUNTED || echo no-mount",
		"mknod /tmp/disk b 8 0 2>/dev/null && echo DEVICE || echo no-device",
		"echo 1 2>/dev/null >/proc/sys/kernel/sysrq && echo SYSCTL || echo no-sysctl",
		"grep CapEff /proc/self/status",
		"ip route del unreachable 169.254.169.254 2>/dev/null && echo DELETED || echo cannot-delete",
		"mkdir -m 700 theirs && touch theirs/file tool && chown -R 1234:1234 theirs && chmod u+s tool && echo left",
	}
	var stdout, stderr bytes.Buffer
	out, err := e.Run(t.Context(), &stdout, &stderr, agent.Step{Image: image, Commands: script, Workspace: workspace})
	want := []string{"0", "GNU Make", "no-mount", "no-device", "no-sysctl", "CapEff:\t00000000000000eb", "cannot-delete", "left"}
	got := strings.Split(strings.TrimSpace(stdout.String()), "\n")
	if err != nil || out.Exit != 0 || len(got) != len(want) {
		t.Fatalf("outcome %+v, %v\nstdout %q\nstderr %q", out, err, stdout.String(), stderr.String())
	}
	for i := range want {
		if !strings.HasPrefix(got[i], want[i]) {
			t.Errorf("line %d is %q, want %q", i, got[i], want[i])
		}
	}
	info, err := os.Stat(filepath.Join(workspace, "tool"))
	if err != nil || info.Mode()&fs.ModeSetuid != 0 {
		t.Errorf("the file the step made set-id: %v %v", info, err)
	}
	if err := os.RemoveAll(workspace); err != nil {
		t.Errorf("the workspace cannot be removed: %v", err)
	}

	// Told to be strict, the same machine installs nothing and says why.
	stdout.Reset()
	stderr.Reset()
	out, err = e.Run(t.Context(), &stdout, &stderr, agent.Step{Image: image, Commands: []string{"apk add --no-cache make"}, Workspace: t.TempDir(), Strict: "the step says sandbox: strict"})
	if err != nil || out.Exit == 0 || !strings.Contains(stderr.String(), "sandbox: strict") {
		t.Errorf("outcome %+v, %v\nstderr %q", out, err, stderr.String())
	}
}
