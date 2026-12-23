// Package proc is the one place that starts a process. A command is a program and a
// list of arguments (never a shell line), an environment the caller states in full, and
// a timeout; a command missing any of these is refused. The process is killed when its
// context ends or the timeout passes.
//
// Run refuses a shell as the program, and an interpreter asked to run text (python -c,
// perl -e): the text would be a program that no one reviewed. The one way to run a shell
// is Shell, whose script is a constant (the type Script cannot be made from a variable:
// a rule refuses the conversion) or a file of the repository, and whose timeout is cut
// to MaxTimeout.
package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

var (
	// ErrNoProgram is returned for a command with no program.
	ErrNoProgram = errors.New("proc: a command needs a program")
	// ErrNoEnv is returned for a command whose environment is nil. An empty list is a
	// valid choice: it means the process sees no environment variables at all.
	ErrNoEnv = errors.New("proc: a command needs an explicit environment")
	// ErrNoTimeout is returned for a command with no positive timeout.
	ErrNoTimeout = errors.New("proc: a command needs a timeout")
	// ErrShell is returned by Run for a shell, or an interpreter asked to run text.
	ErrShell = errors.New("proc: a shell is run with Shell, never as the program of Run")
	// ErrShellInput is returned by Shell unless exactly one of Script and File is set.
	ErrShellInput = errors.New("proc: a shell command needs exactly one of a script and a file")
	// ErrShellFile is returned by Shell for a file that is not a relative path inside Dir.
	ErrShellFile = errors.New("proc: a script file must be a relative path inside the directory")
	// ErrCgroup is a Command with a Cgroup given to Run, which cannot start a process in one; RunLong can.
	ErrCgroup = errors.New("proc: only RunLong starts a command in a cgroup")
	// ErrFiles is a Command with Files given to Run, which passes no descriptor beyond the three standard ones.
	ErrFiles = errors.New("proc: only RunLong passes files to a command")
	// ErrSession is a Command with NewSession given to Run.
	ErrSession = errors.New("proc: only RunLong starts a command in a session of its own")
)

// MaxTimeout is the longest any command may run; a longer timeout is cut to it, by Run and by Shell.
const MaxTimeout = 10 * time.Minute

// Script is the text of a shell script. It can only be written as a constant: a rule
// refuses the conversion of anything else to this type.
type Script string

// ShellCommand describes one shell script to run with /bin/sh.
type ShellCommand struct {
	// Script is the text to run. Set exactly one of Script and File.
	Script Script
	// File is a script of the repository: a path relative to Dir.
	File string
	// Env is the whole environment, as KEY=value entries. It must not be nil.
	Env []string
	// Dir is the working directory; it is required when File is set.
	Dir string
	// Timeout is how long the script may run, at most MaxTimeout.
	Timeout time.Duration
}

// Command describes one process to run.
type Command struct {
	// Program is the program to run: a path, or a name looked up on the search path.
	Program string
	// Args are the arguments, one per element. They are never split or expanded.
	Args []string
	// Env is the whole environment, as KEY=value entries. It must not be nil.
	Env []string
	// Dir is the working directory; empty means the current one.
	Dir string
	// Timeout is how long the process may run.
	Timeout time.Duration
	// Cgroup, for RunLong only, is a cgroup v2 directory the process starts in (and everything it starts stays in): the
	// caller's limits of memory and processes hold from its first instruction. Run refuses it.
	Cgroup string
	// Files, for RunLong only, are open files the process gets as its descriptors 3, 4 and on, in order (a program
	// that reads its input from a descriptor it is told, such as a sandbox's filter). Run refuses them.
	Files []*os.File
	// NewSession, for RunLong only, starts the command in a session of its own instead of a group alone: it and what it starts
	// have no terminal, so a program that would ask there (ssh, for a passphrase) fails instead of being stopped by the system.
	NewSession bool
}

// Result is what a finished process printed.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// isShell reports whether a program name is a shell, or starts one that runs text.
func isShell(name string) bool {
	switch name {
	case "sh", "bash", "dash", "zsh", "ash", "ksh", "csh", "tcsh", "fish", "busybox", "cmd", "powershell", "pwsh",
		"env", "xargs", "sudo", "su", "doas", "nohup", "exec", "command", "eval", "start", "wsl", "script":
		return true
	}
	return false
}

// isInterpreter reports whether a program name is an interpreter that runs text when given an eval flag.
func isInterpreter(name string) bool {
	switch name {
	case "python", "python2", "python3", "perl", "ruby", "node", "nodejs", "php", "lua", "awk", "gawk", "osascript":
		return true
	}
	return false
}

// isEvalFlag reports whether an argument tells an interpreter to run the text that follows.
func isEvalFlag(arg string) bool {
	switch arg {
	case "-c", "-e", "-E", "-r", "-eval", "--eval", "--command", "-command", "-encodedcommand", "/c", "/k":
		return true
	}
	return false
}

// programName is the name a program runs under, lower case, without a directory or an .exe.
func programName(path string) string {
	return strings.TrimSuffix(strings.ToLower(filepath.Base(path)), ".exe")
}

// runsText reports whether the program, found at path, runs text given to it: a shell, or an interpreter with an eval flag.
func runsText(program, path string, args []string) bool {
	for _, name := range []string{programName(program), programName(path)} {
		if isShell(name) || isInterpreter(name) && slices.ContainsFunc(args, isEvalFlag) {
			return true
		}
	}
	return false
}

// Run starts the command and waits for it. A process that exits with a non-zero code
// returns the Result and an error that wraps *exec.ExitError. A process still running
// when the timeout (at most MaxTimeout) passes or the context ends is killed, and the error wraps the
// context's error. A shell, or an interpreter asked to run text, is refused with ErrShell.
func Run(ctx context.Context, c Command) (Result, error) {
	if err := check(c); err != nil {
		return Result{}, err
	}
	if c.Cgroup != "" {
		return Result{}, ErrCgroup
	}
	if len(c.Files) > 0 {
		return Result{}, ErrFiles
	}
	if c.NewSession {
		return Result{}, ErrSession
	}
	path, err := exec.LookPath(c.Program)
	if err != nil {
		return Result{}, fmt.Errorf("find %s: %w", c.Program, err)
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return Result{}, fmt.Errorf("resolve %s: %w", path, err)
	}
	if runsText(c.Program, resolved, c.Args) {
		return Result{}, fmt.Errorf("%s: %w", c.Program, ErrShell)
	}
	c.Timeout = cutTimeout(c.Timeout)
	return start(ctx, c, path)
}

// Shell runs a script with /bin/sh: a constant text or a file of the repository.
func Shell(ctx context.Context, c ShellCommand) (Result, error) {
	hasScript, hasFile := c.Script != "", c.File != ""
	switch {
	case hasScript == hasFile:
		return Result{}, ErrShellInput
	case hasFile && (c.Dir == "" || !filepath.IsLocal(c.File)):
		return Result{}, ErrShellFile
	}
	args := []string{"--", c.File}
	if hasScript {
		args = []string{"-c", string(c.Script)}
	}
	cmd := Command{Program: "/bin/sh", Args: args, Env: c.Env, Dir: c.Dir, Timeout: cutTimeout(c.Timeout)}
	if err := check(cmd); err != nil {
		return Result{}, err
	}
	return start(ctx, cmd, cmd.Program)
}

// cutTimeout cuts a timeout to MaxTimeout.
func cutTimeout(d time.Duration) time.Duration { return min(d, MaxTimeout) }

func check(c Command) error {
	switch {
	case c.Program == "":
		return ErrNoProgram
	case c.Env == nil:
		return ErrNoEnv
	case c.Timeout <= 0:
		return ErrNoTimeout
	}
	return nil
}

// start runs the program found at path and waits for it.
func start(ctx context.Context, c Command, path string) (Result, error) {
	var stdout, stderr bytes.Buffer
	cmd := &exec.Cmd{Path: path, Args: append([]string{c.Program}, c.Args...), Env: c.Env, Dir: c.Dir, Stdout: &stdout, Stderr: &stderr}
	if err := cmd.Start(); err != nil {
		return Result{}, fmt.Errorf("start %s: %w", c.Program, err)
	}
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	waited := make(chan error, 1)
	task := spawn.Go(ctx, "wait for "+c.Program, func(context.Context) error {
		waited <- cmd.Wait()
		return nil
	})
	var runErr error
	select {
	case runErr = <-waited:
	case <-ctx.Done():
		runErr = fmt.Errorf("%s stopped: %w", c.Program, ctx.Err())
		if killErr := cmd.Process.Kill(); killErr != nil && !errors.Is(killErr, os.ErrProcessDone) {
			runErr = errors.Join(runErr, killErr)
		}
		runErr = errors.Join(runErr, <-waited)
	}
	res := Result{Stdout: stdout.Bytes(), Stderr: stderr.Bytes(), ExitCode: cmd.ProcessState.ExitCode()}
	if taskErr := task.Wait(ctx); runErr == nil && taskErr != nil && !errors.Is(taskErr, context.DeadlineExceeded) {
		runErr = taskErr
	}
	if runErr != nil {
		return res, fmt.Errorf("run %s: %w", c.Program, runErr)
	}
	return res, nil
}
