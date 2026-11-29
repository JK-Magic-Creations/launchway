package testlib

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// NoPrompt makes every Git or ssh client a test starts unable to ask a person
// for anything. Git falls back to SSH_ASKPASS for HTTP credentials even with
// GIT_TERMINAL_PROMPT=0, and ssh does the same for passwords and key
// passphrases when it has no terminal; on a desktop session either is a
// graphical dialog. So SSH_ASKPASS goes (and SSH_ASKPASS_REQUIRE=never keeps
// ssh from using one), DISPLAY and WAYLAND_DISPLAY go so no program can open a
// window, GIT_ASKPASS refuses, the ssh agent is not reachable, Git's own ssh
// runs in batch mode, and the user's and the system's Git configuration
// (credential helpers among it) are not read.
//
// Hiding the configuration must not break a checkout that belongs to another
// user, which is how a Runner step finds its workspace (the step's own
// .gitconfig is what marks it safe there). So safe.directory=* is given
// through the environment (GIT_CONFIG_COUNT and friends, which Git treats as
// command-line configuration and needs no file). It is for tests and the
// scripts that check this repository only, never for product code: Git runs
// there through internal/gitexec, which keeps its own strict handling. What it
// allows is Git running in a repository somebody else owns, here the checkout
// under test and repositories a test made; nothing else of a hostile global
// configuration is read, since the file is not. Call it first thing from
// TestMain of every package whose tests can run a Git or ssh client; the
// architecture test in internal/archtest fails when one does not.
//
// A test that needs an ssh agent, its own GIT_SSH_COMMAND or an askpass of its
// own sets it explicitly on the command it starts.
func NoPrompt() {
	os.Unsetenv("SSH_ASKPASS")
	os.Setenv("SSH_ASKPASS_REQUIRE", "never")
	os.Unsetenv("DISPLAY")
	os.Unsetenv("WAYLAND_DISPLAY")
	os.Unsetenv("SSH_AUTH_SOCK")
	os.Setenv("GIT_ASKPASS", "/bin/false")
	os.Setenv("GIT_TERMINAL_PROMPT", "0")
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	if !strings.Contains(os.Getenv("GIT_SSH_COMMAND"), "BatchMode=yes") {
		os.Setenv("GIT_SSH_COMMAND", "ssh -oBatchMode=yes")
	}
	addConfig("safe.directory", "*")
}

// addConfig adds one setting to the process's GIT_CONFIG_COUNT list, after
// any already there, unless the same key and value are in it.
func addConfig(key, value string) {
	n, _ := strconv.Atoi(os.Getenv("GIT_CONFIG_COUNT"))
	for i := 0; i < n; i++ {
		if os.Getenv("GIT_CONFIG_KEY_"+strconv.Itoa(i)) == key && os.Getenv("GIT_CONFIG_VALUE_"+strconv.Itoa(i)) == value {
			return
		}
	}
	os.Setenv("GIT_CONFIG_KEY_"+strconv.Itoa(n), key)
	os.Setenv("GIT_CONFIG_VALUE_"+strconv.Itoa(n), value)
	os.Setenv("GIT_CONFIG_COUNT", strconv.Itoa(n+1))
}

// GitEnv is a complete environment for a Git client run by a test through
// exec.Cmd.Env: the process's own, but with nothing that can prompt, no
// credential helper, no system or global configuration, and a temporary HOME.
func GitEnv(t testing.TB, extra ...string) []string {
	t.Helper()
	var env []string
	for _, kv := range os.Environ() {
		k := kv
		for i := 0; i < len(kv); i++ {
			if kv[i] == '=' {
				k = kv[:i]
				break
			}
		}
		switch k {
		case "SSH_ASKPASS", "SSH_ASKPASS_REQUIRE", "DISPLAY", "WAYLAND_DISPLAY", "SSH_AUTH_SOCK", "GIT_SSH_COMMAND", "GIT_ASKPASS", "GIT_TERMINAL_PROMPT", "GIT_CONFIG_NOSYSTEM", "GIT_CONFIG_GLOBAL", "HOME",
			"GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0", "GIT_CONFIG_KEY_1", "GIT_CONFIG_VALUE_1", "GIT_CONFIG_KEY_2", "GIT_CONFIG_VALUE_2":
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "HOME="+filepath.Join(t.TempDir(), "home"), "SSH_ASKPASS_REQUIRE=never", "GIT_SSH_COMMAND=ssh -oBatchMode=yes", "GIT_ASKPASS=/bin/false", "GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+os.DevNull,
		"GIT_CONFIG_COUNT=3", "GIT_CONFIG_KEY_0=core.askPass", "GIT_CONFIG_VALUE_0=",
		"GIT_CONFIG_KEY_1=credential.helper", "GIT_CONFIG_VALUE_1=",
		"GIT_CONFIG_KEY_2=safe.directory", "GIT_CONFIG_VALUE_2=*")
	return append(env, extra...)
}
