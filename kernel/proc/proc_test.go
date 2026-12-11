package proc_test

import (
	"errors"
	"os/exec"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

func command(args ...string) proc.Command {
	return proc.Command{Program: "sh", Args: append([]string{"-c"}, args...), Env: []string{"X=1"}, Timeout: time.Minute}
}

func TestRunCapturesOutputAndTheEnvironmentIsExplicit(t *testing.T) {
	res, err := proc.Run(t.Context(), command(`echo "$X"; echo bad >&2; test -z "$HOME"`))
	if err != nil || strings.TrimSpace(string(res.Stdout)) != "1" || strings.TrimSpace(string(res.Stderr)) != "bad" {
		t.Fatalf("got %q %q %v", res.Stdout, res.Stderr, err)
	}
}

func TestRunReportsAFailingExit(t *testing.T) {
	res, err := proc.Run(t.Context(), command("exit 3"))
	var exit *exec.ExitError
	if !errors.As(err, &exit) || res.ExitCode != 3 {
		t.Fatalf("got code %d, %v", res.ExitCode, err)
	}
}

func TestRunRefusesAnIncompleteCommand(t *testing.T) {
	good := command("true")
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

func TestRunKillsAProcessThatOutlivesItsTimeout(t *testing.T) {
	c := command("sleep 30")
	c.Env = []string{"PATH=/usr/bin:/bin"}
	c.Timeout = 100 * time.Millisecond
	if _, err := proc.Run(t.Context(), c); err == nil {
		t.Fatal("a process past its timeout was not stopped")
	}
}

func TestRunReportsAMissingProgram(t *testing.T) {
	c := command("true")
	c.Program = "/nonexistent/program"
	if _, err := proc.Run(t.Context(), c); err == nil {
		t.Fatal("a missing program was accepted")
	}
}

func TestSurfaceIsPinned(t *testing.T) {
	testlib.PinSurface(t, ".", []string{
		"Command", "Command.Args", "Command.Dir", "Command.Env", "Command.Program", "Command.Timeout",
		"ErrNoEnv", "ErrNoProgram", "ErrNoTimeout", "Result", "Result.ExitCode", "Result.Stderr", "Result.Stdout", "Run",
	})
}
