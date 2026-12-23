package gitimport

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// fakeGit puts a script named git first on the search path.
func fakeGit(t *testing.T, script string) string {
	t.Helper()
	dir := t.TempDir()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = errors.Join(root.WriteFile("git", []byte("#!/bin/sh\n"+script), 0o700), root.Close()); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	return dir
}

// Git is given the listed names of the person's environment and nothing else: a secret under another name does not reach it.
func TestAnUnlistedNameOfTheEnvironmentDoesNotReachGit(t *testing.T) {
	fakeGit(t, "/usr/bin/env\n")
	t.Setenv("LAUNCHWAY_PLANTED_SECRET", "planted-value")
	t.Setenv("AWS_SECRET_ACCESS_KEY", "planted-value")
	t.Setenv("SSH_AUTH_SOCK", "/run/agent")
	var out, said bytes.Buffer
	if err := (ownGit{}).Run(t.Context(), Command{Args: []string{"version"}, Env: personal(os.LookupEnv), Stdout: &out, Stderr: &said, Timeout: time.Minute}); err != nil {
		t.Fatal(err, said.String())
	}
	if got := out.String(); strings.Contains(got, "planted-value") || !strings.Contains(got, "SSH_AUTH_SOCK=/run/agent\n") {
		t.Errorf("Git was given:\n%s", got)
	}
	for _, n := range inheritedNames() {
		if n.why == "" {
			t.Errorf("%s is passed on for no reason", n.name)
		}
	}
}

// Git runs in a session of its own, so an ssh that would ask on the person's terminal finds none and fails at once.
func TestGitHasNoTerminal(t *testing.T) {
	fakeGit(t, "read -r pid name state parent group session rest < /proc/$$/stat\necho \"$pid $session\"\n")
	var out, said bytes.Buffer
	if err := (ownGit{}).Run(t.Context(), Command{Args: []string{"version"}, Env: []string{}, Stdout: &out, Stderr: &said, Timeout: time.Minute}); err != nil {
		t.Fatal(err, said.String())
	}
	if f := strings.Fields(out.String()); len(f) != 2 || f[0] != f[1] {
		t.Errorf("Git does not lead a session of its own: %q", out.String())
	}
}

// An interrupt ends Git and what Git started.
func TestAnInterruptEndsGitAndItsChildren(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	fakeGit(t, "/bin/sleep 60 &\necho $! > \"$1.new\"\n/bin/mv \"$1.new\" \"$1\"\nwait\n")
	ctx, interrupt := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		var out bytes.Buffer
		done <- (ownGit{}).Run(ctx, Command{Args: []string{pidFile}, Env: []string{}, Stdout: &out, Stderr: &out, Timeout: time.Minute})
	}()
	child := waitForPID(t, dir, "pid")
	interrupt()
	ending, over := context.WithTimeout(t.Context(), 20*time.Second)
	defer over()
	select {
	case err := <-done:
		if err == nil {
			t.Error("an interrupted run succeeded")
		}
	case <-ending.Done():
		t.Fatal("Git was not ended")
	}
	// A process that was killed may still be there, waiting to be collected.
	if stat, err := fs.ReadFile(os.DirFS("/proc"), strconv.Itoa(child)+"/stat"); err == nil && !strings.Contains(string(stat), ") Z ") {
		t.Errorf("Git's child still runs: %s", stat)
	}
}

func waitForPID(t *testing.T, dir, name string) int {
	t.Helper()
	ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	var raw []byte
	err := errors.New("it was not looked for")
	if ended := wait.Every(ctx, 20*time.Millisecond, func(context.Context) {
		if raw, err = fs.ReadFile(os.DirFS(dir), name); err == nil {
			stop()
		}
	}); err != nil {
		t.Fatal("Git did not start: ", err, ended)
	}
	pid, perr := strconv.Atoi(strings.TrimSpace(string(raw)))
	if perr != nil {
		t.Fatal(perr)
	}
	return pid
}

// What Git says is shown without the token and without a proxy's password.
func TestWhatGitSaysIsShownWithoutSecrets(t *testing.T) {
	got := withoutSecrets("fatal: tok123 http://u:pw@proxy:8080 refused", "tok123", []string{"https_proxy=http://u:pw@proxy:8080", "HOME=/x"})
	if got != "fatal: *** *** refused" {
		t.Error(got)
	}
}
