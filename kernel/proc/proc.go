// Package proc is the one place that starts a process. A command is a program and a
// list of arguments (never a shell line), an environment the caller states in full, and
// a timeout; a command missing any of these is refused. The process is killed when its
// context ends or the timeout passes.
package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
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
)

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
}

// Result is what a finished process printed.
type Result struct {
	Stdout   []byte
	Stderr   []byte
	ExitCode int
}

// Run starts the command and waits for it. A process that exits with a non-zero code
// returns the Result and an error that wraps *exec.ExitError. A process still running
// when the timeout passes or the context ends is killed, and the error wraps the
// context's error.
func Run(ctx context.Context, c Command) (Result, error) {
	switch {
	case c.Program == "":
		return Result{}, ErrNoProgram
	case c.Env == nil:
		return Result{}, ErrNoEnv
	case c.Timeout <= 0:
		return Result{}, ErrNoTimeout
	}
	path, err := exec.LookPath(c.Program)
	if err != nil {
		return Result{}, fmt.Errorf("find %s: %w", c.Program, err)
	}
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
