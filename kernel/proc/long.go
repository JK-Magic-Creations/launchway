package proc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// LongMaxTimeout is the longest RunLong lets a command run; a longer timeout is cut to it.
const LongMaxTimeout = 2 * time.Hour

// ErrNoGroup is returned by RunLong where a process group cannot be made and killed as a whole.
var ErrNoGroup = errors.New("proc: this platform cannot kill a process group, which RunLong needs")

// ErrOutputHeld is returned by RunLong when a process outside the command's group still held its output a minute after
// the group was killed: a process that left the group and may still be running.
var ErrOutputHeld = errors.New("proc: the output was still held open by a process outside the group")

// cutLongTimeout cuts a timeout to LongMaxTimeout.
func cutLongTimeout(d time.Duration) time.Duration { return min(d, LongMaxTimeout) }

// RunLong runs a command that may need longer than MaxTimeout, up to LongMaxTimeout. A rule keeps it to the few
// packages that need it. It refuses what Run refuses. The command starts a process group of its own. When the command
// exits, or its timeout passes, or the context ends, the whole group is killed. RunLong returns once every process that
// held the command's output open has exited, or a minute after the group was killed when a process outside the group
// still holds it. The process is also killed if the thread that started it dies.
//
// A process that leaves the group (setsid) is out of its reach. Use a PID namespace when that must be stopped too.
func RunLong(ctx context.Context, c Command) (Result, error) {
	if err := check(c); err != nil {
		return Result{}, err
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
	attr, err := groupAttr()
	if err != nil {
		return Result{}, err
	}
	c.Timeout = cutLongTimeout(c.Timeout)
	return startGroup(ctx, c, path, attr)
}

// output is a pipe whose read end a task drains into a buffer.
type output struct {
	r, w *os.File
	buf  bytes.Buffer
}

func newOutput() (*output, error) {
	r, w, err := os.Pipe()
	if err != nil {
		return nil, err
	}
	return &output{r: r, w: w}, nil
}

// startGroup starts the command in a group of its own, waits for it, kills the group and drains the output.
func startGroup(parent context.Context, c Command, path string, attr *groupAttrs) (res Result, err error) {
	ctx, cancel := context.WithTimeout(parent, c.Timeout)
	defer cancel()
	stdout, err := newOutput()
	if err != nil {
		return Result{}, err
	}
	stderr, err := newOutput()
	if err != nil {
		return Result{}, errors.Join(err, stdout.r.Close(), stdout.w.Close())
	}
	cmd := &exec.Cmd{Path: path, Args: append([]string{c.Program}, c.Args...), Env: c.Env, Dir: c.Dir,
		Stdout: stdout.w, Stderr: stderr.w, SysProcAttr: attr.sys}
	startErr := cmd.Start()
	// The child holds its own copies of the write ends; the reads end when every holder has exited.
	closeErr := errors.Join(stdout.w.Close(), stderr.w.Close())
	if startErr != nil {
		return Result{}, errors.Join(fmt.Errorf("start %s: %w", c.Program, startErr), closeErr, stdout.r.Close(), stderr.r.Close())
	}
	drained := make(chan error, 1)
	drain := spawn.Go(ctx, "read the output of "+c.Program, func(context.Context) (err error) {
		defer func() { drained <- err }()
		return readBoth(ctx, stdout, stderr)
	})
	waited := make(chan error, 1)
	wait := spawn.Go(ctx, "wait for "+c.Program, func(context.Context) (err error) {
		defer func() { waited <- err }()
		return cmd.Wait()
	})
	var runErr error
	select {
	case runErr = <-waited:
	case <-ctx.Done():
		runErr = errors.Join(fmt.Errorf("%s stopped: %w", c.Program, ctx.Err()), attr.kill(cmd.Process.Pid), <-waited)
	}
	runErr = errors.Join(runErr, closeErr, attr.kill(cmd.Process.Pid), drainOutput(parent, drained, stdout, stderr))
	runErr = errors.Join(runErr, taskErr(parent, drain), taskErr(parent, wait))
	res = Result{Stdout: stdout.buf.Bytes(), Stderr: stderr.buf.Bytes(), ExitCode: cmd.ProcessState.ExitCode()}
	if runErr != nil {
		return res, fmt.Errorf("run %s: %w", c.Program, runErr)
	}
	return res, nil
}

// taskErr is the error of a task that has ended (a panic), ignoring a context that ended meanwhile.
func taskErr(ctx context.Context, t *spawn.Task) error {
	err := t.Wait(ctx)
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return nil
	}
	return err
}

// outputGrace is how long the output may stay open after the group was killed: processes killed with SIGKILL close it
// at once, so only a process that left the group can hold it this long.
const outputGrace = time.Minute

// drainOutput waits until the output is drained, at most outputGrace after the group was killed. When the grace ends
// first, a process outside the group still holds the output; the read ends are closed, which ends the reads.
func drainOutput(parent context.Context, drained <-chan error, outputs ...*output) error {
	ctx, cancel := context.WithTimeout(parent, outputGrace)
	defer cancel()
	select {
	case err := <-drained:
		return errors.Join(err, closeReads(outputs))
	case <-ctx.Done():
		closeErr := closeReads(outputs)
		return errors.Join(ErrOutputHeld, ctx.Err(), closeErr, <-drained)
	}
}

// readBoth drains the pipes at the same time, each into its buffer, until every one has ended. One after the other
// would not do: a command that fills the second pipe while the first stays open (a server logging to stderr) would
// block on its write for ever.
func readBoth(ctx context.Context, outputs ...*output) error {
	type reader struct {
		task *spawn.Task
		done chan error
	}
	readers := make([]reader, len(outputs))
	for i, o := range outputs {
		done := make(chan error, 1)
		readers[i] = reader{done: done, task: spawn.Go(ctx, "read an output", func(context.Context) (err error) {
			defer func() { done <- err }()
			if _, err = io.Copy(&o.buf, o.r); errors.Is(err, os.ErrClosed) {
				err = nil
			}
			return err
		})}
	}
	var errs []error
	for _, r := range readers {
		// The copy ends when its pipe does (every writer has exited, or the reads are closed after the grace): the
		// wait is not cut short, so no buffer is read while a copy still writes into it.
		errs = append(errs, <-r.done, taskErr(ctx, r.task))
	}
	return errors.Join(errs...)
}

func closeReads(outputs []*output) error {
	var errs []error
	for _, o := range outputs {
		if err := o.r.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
