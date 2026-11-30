package testlib

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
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
// .gitconfig is what marks it safe there). So safe.directory=* is given by
// the one configuration file that replaces the user's (safeConfigFile). That
// is for tests and the scripts that check this repository only, never for
// product code: Git runs there through internal/gitexec, which keeps its own
// strict handling. What it allows is Git running in a repository somebody
// else owns, here the checkout under test and repositories a test made;
// nothing of a hostile global configuration is read, since that file is not. Call it first thing from
// TestMain of every package whose tests can run a Git or ssh client; the
// architecture test in internal/archtest fails when one does not.
//
// A test that needs an ssh agent, its own GIT_SSH_COMMAND or an askpass of its
// own sets it explicitly on the command it starts.
//
// NoPrompt returns a function that removes the one small directory it made in
// the temporary directory; TestMain calls it after m.Run(). A process that is
// killed, or a helper the tests start from the same binary, leaves it (a file
// of a few bytes) behind, and the next NoPrompt of the same user removes it
// once the process that made it is gone.
func NoPrompt() (cleanup func()) {
	os.Unsetenv("SSH_ASKPASS")
	os.Setenv("SSH_ASKPASS_REQUIRE", "never")
	os.Unsetenv("DISPLAY")
	os.Unsetenv("WAYLAND_DISPLAY")
	os.Unsetenv("SSH_AUTH_SOCK")
	os.Setenv("GIT_ASKPASS", "/bin/false")
	os.Setenv("GIT_TERMINAL_PROMPT", "0")
	os.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	os.Setenv("GIT_CONFIG_GLOBAL", safeConfigFile())
	if !strings.Contains(os.Getenv("GIT_SSH_COMMAND"), "BatchMode=yes") {
		os.Setenv("GIT_SSH_COMMAND", "ssh -oBatchMode=yes")
	}
	removeStaleConfigDirs()
	return func() {
		if configDir != "" {
			os.RemoveAll(configDir)
		}
	}
}

var (
	configOnce sync.Once
	configPath string
	configDir  string
)

// safeConfigFile is the one Git configuration file tests read instead of the
// user's: it holds safe.directory=* and nothing else that matters (an empty
// credential helper and askpass besides). It is a file, not GIT_CONFIG_COUNT
// variables, so the variables stay free for the code under test, which reads
// and tests them.
//
// A Git client trusts this file without question, so nobody else may be able
// to make or change it: it is made once per process in a directory from
// os.MkdirTemp (mode 0700, a name nobody can predict), and nothing at a
// predictable path is ever read. Child processes get the path through
// GIT_CONFIG_GLOBAL. Where the file cannot be made, /dev/null is used: nothing
// can prompt, and a checkout owned by another user is then refused.
func safeConfigFile() string {
	configOnce.Do(func() {
		configPath = os.DevNull
		dir, err := os.MkdirTemp("", "launchway-test-git-"+strconv.Itoa(os.Getpid())+"-")
		if err != nil {
			return
		}
		path := filepath.Join(dir, "gitconfig")
		const content = "[safe]\n\tdirectory = *\n[credential]\n\thelper =\n[core]\n\taskPass =\n"
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			os.RemoveAll(dir)
			return
		}
		configDir, configPath = dir, path
	})
	return configPath
}

// removeStaleConfigDirs removes the directories of earlier test processes of
// this user that are gone (a killed process, or a helper the tests started
// that exited without a chance to clean up): the process number in the name
// is no longer running. A process still running is never touched.
func removeStaleConfigDirs() {
	old, err := filepath.Glob(filepath.Join(os.TempDir(), "launchway-test-git-*"))
	if err != nil {
		return
	}
	for _, d := range old {
		rest := strings.TrimPrefix(filepath.Base(d), "launchway-test-git-")
		pid, err := strconv.Atoi(strings.SplitN(rest, "-", 2)[0])
		if err != nil || pid == os.Getpid() {
			continue
		}
		if err := syscall.Kill(pid, 0); err != syscall.ESRCH {
			continue
		}
		fi, err := os.Lstat(d)
		if err != nil || !fi.IsDir() {
			continue
		}
		if st, ok := fi.Sys().(*syscall.Stat_t); ok && int(st.Uid) != os.Getuid() {
			continue
		}
		os.RemoveAll(d)
	}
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
			"GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0", "GIT_CONFIG_KEY_1", "GIT_CONFIG_VALUE_1":
			continue
		}
		env = append(env, kv)
	}
	env = append(env, "HOME="+filepath.Join(t.TempDir(), "home"), "SSH_ASKPASS_REQUIRE=never", "GIT_SSH_COMMAND=ssh -oBatchMode=yes", "GIT_ASKPASS=/bin/false", "GIT_TERMINAL_PROMPT=0",
		"GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL="+safeConfigFile(),
		"GIT_CONFIG_COUNT=2", "GIT_CONFIG_KEY_0=core.askPass", "GIT_CONFIG_VALUE_0=",
		"GIT_CONFIG_KEY_1=credential.helper", "GIT_CONFIG_VALUE_1=")
	return append(env, extra...)
}
