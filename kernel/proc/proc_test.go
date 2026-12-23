package proc_test

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

func shell(script proc.Script) proc.ShellCommand {
	return proc.ShellCommand{Script: script, Env: []string{"X=1"}, Timeout: time.Minute}
}

func program(name string, args ...string) proc.Command {
	return proc.Command{Program: name, Args: args, Env: []string{"X=1"}, Timeout: time.Minute}
}

func TestShellCapturesOutputAndTheEnvironmentIsExplicit(t *testing.T) {
	res, err := proc.Shell(t.Context(), shell(`echo "$X"; echo bad >&2; test -z "$HOME"`))
	if err != nil || strings.TrimSpace(string(res.Stdout)) != "1" || strings.TrimSpace(string(res.Stderr)) != "bad" {
		t.Fatalf("got %q %q %v", res.Stdout, res.Stderr, err)
	}
}

func TestRunCapturesOutput(t *testing.T) {
	res, err := proc.Run(t.Context(), program("echo", "hello"))
	if err != nil || strings.TrimSpace(string(res.Stdout)) != "hello" {
		t.Fatalf("got %q %v", res.Stdout, err)
	}
}

func TestRunReportsAFailingExit(t *testing.T) {
	res, err := proc.Run(t.Context(), program("false"))
	var exit *exec.ExitError
	if !errors.As(err, &exit) || res.ExitCode != 1 {
		t.Fatalf("got code %d, %v", res.ExitCode, err)
	}
	res, err = proc.Shell(t.Context(), shell("exit 3"))
	if !errors.As(err, &exit) || res.ExitCode != 3 {
		t.Fatalf("got code %d, %v", res.ExitCode, err)
	}
}

func TestRunRefusesAnIncompleteCommand(t *testing.T) {
	good := program("true")
	noProgram, noEnv, noTimeout := good, good, good
	noProgram.Program = ""
	noEnv.Env = nil
	noTimeout.Timeout = 0
	for name, c := range map[string]struct {
		cmd  proc.Command
		want error
	}{
		"program": {noProgram, proc.ErrNoProgram}, "env": {noEnv, proc.ErrNoEnv}, "timeout": {noTimeout, proc.ErrNoTimeout},
	} {
		if _, err := proc.Run(t.Context(), c.cmd); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
	empty := good
	empty.Env = []string{}
	if _, err := proc.Run(t.Context(), empty); err != nil {
		t.Errorf("an empty environment was refused: %v", err)
	}
}

func TestRunRefusesAShellAndAnInterpreterThatRunsText(t *testing.T) {
	link := filepath.Join(t.TempDir(), "tool")
	if err := os.Symlink("/bin/sh", link); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]proc.Command{
		"sh": program("sh", "-c", "true"), "a path to bash": program("/bin/bash", "-c", "true"), "upper case": program("SH", "-c", "true"),
		"dash": program("dash"), "zsh": program("zsh"), "an exe": program("cmd.exe", "/c", "dir"), "powershell": program("powershell"),
		"env": program("env", "sh", "-c", "true"), "a link to a shell": program(link, "-c", "true"),
		"python with -c": program("python3", "-c", "print(1)"), "perl with -e": program("perl", "-e", "1"),
	} {
		if _, err := proc.Run(t.Context(), c); !errors.Is(err, proc.ErrShell) && !errors.Is(err, exec.ErrNotFound) {
			t.Errorf("%s: got %v, want a refusal", name, err)
		}
	}
	for _, name := range []string{"sh", "/bin/bash", "env"} {
		if _, err := proc.Run(t.Context(), program(name)); !errors.Is(err, proc.ErrShell) {
			t.Errorf("%s: a shell was run: %v", name, err)
		}
	}
	if _, err := proc.Run(t.Context(), program(link, "-c", "true")); !errors.Is(err, proc.ErrShell) {
		t.Errorf("a link to a shell was run: %v", err)
	}
	if _, err := proc.Run(t.Context(), program("perl", "-e", "1")); err != nil && !errors.Is(err, proc.ErrShell) && !errors.Is(err, exec.ErrNotFound) {
		t.Errorf("perl: %v", err)
	}
	if _, err := proc.Run(t.Context(), program("echo", "-c")); err != nil {
		t.Errorf("a program that is not an interpreter was refused for a flag: %v", err)
	}
}

func TestShellRunsAFileOfTheRepository(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "run.sh"), []byte("echo from-file\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := proc.Shell(t.Context(), proc.ShellCommand{File: "run.sh", Dir: dir, Env: []string{}, Timeout: time.Minute})
	if err != nil || strings.TrimSpace(string(res.Stdout)) != "from-file" {
		t.Fatalf("got %q %v", res.Stdout, err)
	}
}

func TestShellRefusesWhatIsNotAConstantScriptOrARepositoryFile(t *testing.T) {
	both := shell("true")
	both.File, both.Dir = "x.sh", "."
	neither := shell("")
	absolute := proc.ShellCommand{File: "/etc/passwd", Dir: ".", Env: []string{}, Timeout: time.Minute}
	outside := proc.ShellCommand{File: "../x.sh", Dir: ".", Env: []string{}, Timeout: time.Minute}
	noDir := proc.ShellCommand{File: "x.sh", Env: []string{}, Timeout: time.Minute}
	noEnv, noTimeout := shell("true"), shell("true")
	noEnv.Env = nil
	noTimeout.Timeout = 0
	cases := []struct {
		name string
		cmd  proc.ShellCommand
		want error
	}{
		{"a script and a file", both, proc.ErrShellInput}, {"neither", neither, proc.ErrShellInput},
		{"an absolute file", absolute, proc.ErrShellFile}, {"a file outside the directory", outside, proc.ErrShellFile},
		{"a file with no directory", noDir, proc.ErrShellFile}, {"no environment", noEnv, proc.ErrNoEnv}, {"no timeout", noTimeout, proc.ErrNoTimeout},
	}
	for _, c := range cases {
		if _, err := proc.Shell(t.Context(), c.cmd); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", c.name, err, c.want)
		}
	}
}

func TestShellAcceptsALongTimeout(t *testing.T) {
	c := shell("true")
	c.Timeout = 1000 * time.Hour
	if _, err := proc.Shell(t.Context(), c); err != nil {
		t.Fatalf("a long timeout was refused: %v", err)
	}
}

func TestRunAcceptsALongTimeout(t *testing.T) {
	c := program("true")
	c.Timeout = 1000 * time.Hour
	if _, err := proc.Run(t.Context(), c); err != nil {
		t.Fatalf("a long timeout was refused: %v", err)
	}
}

func TestRunKillsAProcessThatOutlivesItsTimeout(t *testing.T) {
	c := program("sleep", "30")
	c.Env = []string{"PATH=/usr/bin:/bin"}
	c.Timeout = 100 * time.Millisecond
	if _, err := proc.Run(t.Context(), c); err == nil {
		t.Fatal("a process past its timeout was not stopped")
	}
}

func TestRunReportsAMissingProgram(t *testing.T) {
	if _, err := proc.Run(t.Context(), program("/nonexistent/program")); err == nil {
		t.Fatal("a missing program was accepted")
	}
}

func TestSurfaceIsPinned(t *testing.T) {
	testlib.PinSurface(t, ".", []string{
		"Command", "Command.Args", "Command.Cgroup", "Command.Dir", "Command.Env", "Command.Files", "Command.NewSession", "Command.Program", "Command.Timeout",
		"ErrCgroup", "ErrChildOwnership", "ErrFiles", "ErrNoEnv", "ErrNoGroup", "ErrNoProgram", "ErrNoStreamTimeout", "ErrNoTimeout", "ErrNotAbsolute", "ErrOutputHeld", "ErrOutputLimit", "ErrSession", "ErrShell", "ErrShellFile", "ErrShellInput", "ErrStdinFailed", "ErrStdoutFailed", "ErrStreamDrain", "ErrStreamEnv", "ErrStreamGrace", "ErrStreamPipe", "ErrTimeoutAboveMax", "LongMaxOutput", "LongMaxTimeout", "MaxTimeout",
		"Result", "Result.ExitCode", "Result.Stderr", "Result.Stdout", "Run", "RunLong", "Script",
		"Shell", "ShellCommand", "ShellCommand.Dir", "ShellCommand.Env", "ShellCommand.File", "ShellCommand.Script", "ShellCommand.Timeout",
		"Stream", "StreamCeiling", "StreamCommand", "StreamCommand.Args", "StreamCommand.Dir", "StreamCommand.Env", "StreamCommand.Grace", "StreamCommand.MaxTimeout",
		"StreamCommand.Program", "StreamCommand.StderrKeep", "StreamCommand.Stdin", "StreamCommand.Stdout", "StreamCommand.Timeout", "StreamCommand.UnblockStdin", "StreamCommand.UnblockStdout",
		"StreamResult", "StreamResult.ExitCode", "StreamResult.Stderr", "StreamResult.StderrDropped", "StreamResult.StdinBytes", "StreamResult.StdoutBytes",
	})
}
