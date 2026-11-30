package testlib_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testlib"
)

// The Runner's step containers run as an ordinary user in a workspace that
// user does not own; Git works there only because the step's home holds a
// .gitconfig that marks the workspace as safe (internal/executor writes
// "[safe] directory = /workspace" to $HOME/.gitconfig). A test process in that
// condition, after NoPrompt hides the home's Git configuration, must still be
// able to use the checkout: Git in it, and go build stamping version control
// information into a binary. Git's own switch for "this repository belongs to
// somebody else" (GIT_TEST_ASSUME_DIFFERENT_OWNER, the one its own tests use)
// reproduces the condition on any machine, in or out of a container.
func TestACheckoutOfAnotherOwnerStaysUsable(t *testing.T) {
	// A small module in a repository, made as the test user would.
	repo := testlib.New(t, t.TempDir(), map[string]string{
		"go.mod":  "module example.invalid/probe\n\ngo 1.21\n",
		"main.go": "package main\n\nfunc main() {}\n",
	})
	checkout := repo.Work

	// The Runner's condition: a home whose .gitconfig marks the workspace safe,
	// read by Git, and nothing from NoPrompt in place yet.
	home := t.TempDir()
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte("[safe]\n\tdirectory = "+checkout+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, k := range []string{"GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0",
		"GIT_ASKPASS", "GIT_TERMINAL_PROMPT", "GIT_SSH_COMMAND", "SSH_ASKPASS_REQUIRE", "SSH_ASKPASS", "DISPLAY", "WAYLAND_DISPLAY",
		"SSH_AUTH_SOCK", "XDG_CONFIG_HOME"} {
		t.Setenv(k, "x")
		os.Unsetenv(k)
	}
	t.Setenv("HOME", home)
	t.Setenv("GIT_TEST_ASSUME_DIFFERENT_OWNER", "1")
	t.Setenv("GOFLAGS", "-buildvcs=true")
	t.Setenv("GOTOOLCHAIN", "local")
	t.Setenv("GOCACHE", t.TempDir())

	run := func(name string, arg ...string) string {
		t.Helper()
		cmd := exec.Command(name, arg...)
		cmd.Dir = checkout
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("%s %s: %v\n%s", name, strings.Join(arg, " "), err, out)
		}
		return string(out)
	}
	run("git", "status", "--porcelain") // the control: the Runner's condition works
	run("go", "build", "-o", os.DevNull, ".")

	testlib.NoPrompt()

	run("git", "status", "--porcelain")
	run("go", "build", "-o", os.DevNull, ".")
	// ... and the global safe.directory was not what made it work: nothing of
	// the home's configuration is read any more.
	if got := strings.TrimSpace(run("git", "config", "--get-all", "safe.directory")); got == checkout {
		t.Errorf("the home's configuration is still read: safe.directory = %q", got)
	}
}
