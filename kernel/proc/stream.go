package proc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

var (
	// ErrNotAbsolute is a StreamCommand whose program is not an absolute path: a streamed program is never looked up on a search path.
	ErrNotAbsolute = errors.New("proc: a streamed program must be given as an absolute path")
	// ErrNoStreamTimeout is a StreamCommand with no Timeout, no MaxTimeout, or a MaxTimeout above StreamCeiling.
	ErrNoStreamTimeout = errors.New("proc: a streamed command needs a timeout and the longest timeout its caller allows, at most StreamCeiling")
	// ErrTimeoutAboveMax is a StreamCommand whose Timeout is longer than its MaxTimeout.
	ErrTimeoutAboveMax = errors.New("proc: the timeout of a streamed command is longer than the maximum its caller allows")
	// ErrStreamHeld is returned by Stream when the streams of the command were still in use after it ended and the grace passed:
	// a Reader blocked in a Read, a Writer blocked in a Write, or a process outside the group holding a pipe. The command has been
	// killed; the call that is blocked ends when its Read or Write returns, and nothing it passes on is delivered after Stream
	// has returned.
	ErrStreamHeld = errors.New("proc: the streams of the command were still in use after it ended")
	// ErrStdinFailed wraps the error of the Reader of a command that failed while it ran.
	ErrStdinFailed = errors.New("proc: reading the input of the command failed")
	// ErrStdoutFailed wraps the error of the Writer of a command that failed while it ran; the process is killed when it does.
	ErrStdoutFailed = errors.New("proc: writing the output of the command failed")
)

// StreamCeiling is the longest MaxTimeout a StreamCommand may name: no caller may allow a process more than a day.
const StreamCeiling = 24 * time.Hour

const (
	defaultStderrKeep = 64 << 10
	defaultGrace      = 5 * time.Second
	maxStderrKeep     = 16 << 20
)

// StreamCommand describes a process whose input and output are streamed: a Git server's fetch or push, where the bytes are many
// times what memory should hold. Unlike Command, it is given an input and an output, and runs for as long as its caller allows.
type StreamCommand struct {
	// Program is the absolute path of the program. Run's other refusals apply: a shell, or an interpreter asked to run text.
	Program string
	// Args are the arguments, one per element. They are never split or expanded.
	Args []string
	// Env is the whole environment, as KEY=value entries. It must not be nil; nothing is inherited.
	Env []string
	// Dir is the working directory; empty means the current one.
	Dir string
	// Stdin is read as the process reads, and never held whole; nil means no input. It ends when the process stops reading. A Read
	// that blocks cannot be interrupted: the caller must make it return when its own context ends.
	Stdin io.Reader
	// Stdout receives what the process writes as it writes it; nil discards it. A Write that fails kills the process. A Write that
	// blocks cannot be interrupted: the caller must make it return (a write deadline) when its own context ends.
	Stdout io.Writer
	// Timeout is how long the process may run, and MaxTimeout the longest the caller allows any such command: Timeout above it is
	// refused, never cut, so a setting that is too long is seen. Both are required; MaxTimeout is at most StreamCeiling.
	Timeout    time.Duration
	MaxTimeout time.Duration
	// Grace is how long a process has to exit after it is asked to stop (SIGTERM to its whole group, which lets Git remove what it
	// has half written) before the group is killed, and how long the streams may stay in use after that. Default 5 seconds.
	Grace time.Duration
	// StderrKeep is how many bytes of standard error are kept for the error message (the first ones); the rest is counted and
	// dropped. Default 64 KiB, at most 16 MiB.
	StderrKeep int
}

// StreamResult is what a streamed command did.
type StreamResult struct {
	// ExitCode is the status of the process, or -1 when it was stopped by a signal.
	ExitCode int
	// Stderr is the first StderrKeep bytes of the process's standard error, and StderrDropped the number of bytes after them.
	Stderr        []byte
	StderrDropped int64
	// StdinBytes and StdoutBytes are the bytes that went in and came out.
	StdinBytes  int64
	StdoutBytes int64
}

func (c StreamCommand) check() (StreamCommand, error) {
	switch {
	case c.Program == "":
		return c, ErrNoProgram
	case !filepath.IsAbs(c.Program):
		return c, fmt.Errorf("%w: %q", ErrNotAbsolute, c.Program)
	case c.Env == nil:
		return c, ErrNoEnv
	case c.Timeout <= 0 || c.MaxTimeout <= 0 || c.MaxTimeout > StreamCeiling:
		return c, ErrNoStreamTimeout
	case c.Timeout > c.MaxTimeout:
		return c, fmt.Errorf("%w: %s is more than %s", ErrTimeoutAboveMax, c.Timeout, c.MaxTimeout)
	case c.StderrKeep < 0 || c.StderrKeep > maxStderrKeep || c.Grace < 0:
		return c, errors.New("proc: StderrKeep and Grace cannot be negative, and StderrKeep is at most 16 MiB")
	case runsText(c.Program, c.Program, c.Args):
		return c, fmt.Errorf("%s: %w", c.Program, ErrShell)
	}
	if c.StderrKeep == 0 {
		c.StderrKeep = defaultStderrKeep
	}
	if c.Grace == 0 {
		c.Grace = defaultGrace
	}
	return c, nil
}

// Stream starts the program in a process group of its own, streams Stdin into it and its output into Stdout, and waits for it.
//
// When the context ends or the Timeout passes, the whole group is sent SIGTERM; a group still running after Grace is killed. A
// failure of Stdout kills it at once. The group is killed whatever way the process ended, so nothing it started outlives the call,
// and the call does not return before the process has been waited for, so none is left to become a zombie.
//
// The streams are copied by tasks of Stream's own, through pipes, so that a Reader or a Writer that does not return cannot hold the
// process or the call: when the context has ended, Stream does not wait for a copy that is inside a Read or a Write, and says so
// with ErrStreamHeld. After Stream has returned no Read or Write reaches the caller's Reader or Writer but the one that was in
// progress.
//
// Stream returns the result with an error when the process cannot be started, exits with a status other than zero (the error wraps
// *exec.ExitError), is stopped by the context or the timeout (the error wraps the context's cause), or when Stdin or Stdout failed
// (ErrStdinFailed, ErrStdoutFailed) or was still in use after the end (ErrStreamHeld). Several can apply, and all are joined.
func Stream(ctx context.Context, c StreamCommand) (StreamResult, error) {
	c, err := c.check()
	if err != nil {
		return StreamResult{}, err
	}
	attr, err := groupAttr()
	if err != nil {
		return StreamResult{}, err
	}
	ctx, stop := context.WithTimeout(ctx, c.Timeout)
	defer stop()
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)

	r := &streamRun{c: c, in: &inGuard{r: c.Stdin}, errOut: &keepBuffer{limit: c.StderrKeep}}
	r.out = &outGuard{w: c.Stdout, cancel: cancel}
	// The command is made with a constant name and then given the real program: the context and the grace are the standard
	// library's, and the program was checked above.
	cmd := exec.CommandContext(ctx, "true")
	cmd.Err = nil
	cmd.Path, cmd.Args = c.Program, append([]string{c.Program}, c.Args...)
	cmd.Env, cmd.Dir, cmd.SysProcAttr = c.Env, c.Dir, attr.sys
	cmd.Stderr = r.errOut
	cmd.WaitDelay = c.Grace
	cmd.Cancel = func() error { return attr.term(cmd.Process.Pid) }
	if err = r.pipes(cmd); err != nil {
		return StreamResult{}, err
	}
	startErr := cmd.Start()
	// The child holds its own copies of these ends.
	closeErr := r.closeChildEnds()
	if startErr != nil {
		return StreamResult{}, errors.Join(fmt.Errorf("start %s: %w", c.Program, startErr), closeErr, r.closeParentEnds())
	}
	r.pump(ctx)
	waitErr := cmd.Wait()
	// Whatever way it ended, nothing the process started stays: a pipe held by a process that left is released by the kill.
	killErr := attr.kill(cmd.Process.Pid)
	held, streamErrs := r.finish(ctx)

	res := StreamResult{ExitCode: cmd.ProcessState.ExitCode(), Stderr: r.errOut.bytes(), StderrDropped: r.errOut.dropped.Load(),
		StdinBytes: r.in.n.Load(), StdoutBytes: r.out.n.Load()}
	errs := append([]error{closeErr, killErr}, r.failures(ctx, waitErr, held)...)
	if err = errors.Join(append(errs, streamErrs...)...); err != nil {
		return res, fmt.Errorf("run %s: %w", c.Program, err)
	}
	return res, nil
}

// failures says why a command that has ended did not end well: stopped by its context or its timeout, a failed Reader or Writer, a
// stream still in use, or an exit status other than zero.
func (r *streamRun) failures(ctx context.Context, waitErr error, held bool) []error {
	var errs []error
	if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, ErrStdoutFailed) {
		errs = append(errs, fmt.Errorf("%s stopped: %w", r.c.Program, cause))
	}
	if e := r.in.failure(); e != nil {
		errs = append(errs, fmt.Errorf("%w: %w", ErrStdinFailed, e))
	}
	if e := r.out.failure(); e != nil {
		errs = append(errs, fmt.Errorf("%w: %w", ErrStdoutFailed, e))
	}
	if held || errors.Is(waitErr, exec.ErrWaitDelay) {
		errs = append(errs, ErrStreamHeld)
	}
	if waitErr != nil && !errors.Is(waitErr, exec.ErrWaitDelay) && !errors.Is(waitErr, context.Canceled) && !errors.Is(waitErr, context.DeadlineExceeded) {
		errs = append(errs, waitErr)
	}
	return errs
}

// streamRun is the plumbing of one Stream: the pipes the process reads and writes, the guards around the caller's Reader and
// Writer, and the tasks that copy between them.
type streamRun struct {
	c      StreamCommand
	in     *inGuard
	out    *outGuard
	errOut *keepBuffer

	stdinR, stdinW   *os.File // the process reads stdinR; a task writes stdinW
	stdoutR, stdoutW *os.File // the process writes stdoutW; a task reads stdoutR
	feed, drain      *pump
}

// pipes makes the pipes the command was given streams for, and attaches the ends the process holds.
func (r *streamRun) pipes(cmd *exec.Cmd) (err error) {
	if r.c.Stdin != nil {
		if r.stdinR, r.stdinW, err = os.Pipe(); err != nil {
			return err
		}
		cmd.Stdin = r.stdinR
	}
	if r.c.Stdout != nil {
		if r.stdoutR, r.stdoutW, err = os.Pipe(); err != nil {
			return errors.Join(err, r.closeParentEnds(), r.closeChildEnds())
		}
		cmd.Stdout = r.stdoutW
	}
	return nil
}

// closeChildEnds closes the ends of the pipes that belong to the process, once it has them (or could not start).
func (r *streamRun) closeChildEnds() error {
	return errors.Join(closeFile(r.stdinR), closeFile(r.stdoutW))
}

// closeParentEnds closes the ends of the pipes that belong to the copying tasks.
func (r *streamRun) closeParentEnds() error {
	return errors.Join(closeFile(r.stdinW), closeFile(r.stdoutR))
}

// closeFile closes a file that may be nil, or closed already.
func closeFile(f *os.File) error {
	if f == nil {
		return nil
	}
	if err := f.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return err
	}
	return nil
}

// pump starts the tasks that copy the input to the process and its output to the Writer.
func (r *streamRun) pump(ctx context.Context) {
	if r.stdinW != nil {
		r.feed = startPump(ctx, "stream the input of "+r.c.Program, func() error {
			// The error of the Reader is the guard's to remember, and a write to a process that has gone is not one.
			_, err := io.Copy(r.stdinW, r.in)
			return errors.Join(unexpected(err, r.in.failure()), closeFile(r.stdinW))
		})
	}
	if r.stdoutR != nil {
		r.drain = startPump(ctx, "stream the output of "+r.c.Program, func() error {
			_, err := io.Copy(r.out, r.stdoutR)
			return unexpected(err, r.out.failure())
		})
	}
}

// finish ends the streams once the process has been waited for and its group killed. While the context lives it waits for the
// output to be delivered, all of it; once the context has ended it waits for nothing: it closes the pipes, which ends every copy
// that is not inside a Read or a Write of the caller's, and reports whether one is. It returns the errors of the tasks.
func (r *streamRun) finish(ctx context.Context) (held bool, errs []error) {
	if r.drain != nil {
		select {
		case <-r.drain.done:
		case <-ctx.Done():
		}
	}
	r.in.close()
	r.out.close()
	errs = append(errs, r.closeParentEnds())
	held = r.in.busy.Load() && ctx.Err() != nil || r.out.busy.Load()
	for _, p := range []*pump{r.feed, r.drain} {
		if p != nil && p.finished() {
			errs = append(errs, p.err())
		}
	}
	return held, errs
}

// unexpected is the error of a copy that is neither the failure of the caller's Reader or Writer, which is reported on its own, nor
// the end of a pipe because the process or the call has ended.
func unexpected(err, known error) error {
	switch {
	case err == nil, known != nil && errors.Is(err, known):
		return nil
	case errors.Is(err, os.ErrClosed), errors.Is(err, io.ErrClosedPipe), errors.Is(err, syscall.EPIPE):
		return nil
	}
	return err
}

// pump is a task that copies, and the means to ask whether it has ended without waiting for it.
type pump struct {
	task *spawn.Task
	done chan struct{}
	ctx  context.Context
}

func startPump(ctx context.Context, name string, fn func() error) *pump {
	p := &pump{done: make(chan struct{}), ctx: ctx}
	p.task = spawn.Go(ctx, name, func(context.Context) error {
		defer close(p.done)
		return fn()
	})
	return p
}

func (p *pump) finished() bool {
	select {
	case <-p.done:
		return true
	default:
		return false
	}
}

// err is the error of a task that has ended: a panic, or what it returned.
func (p *pump) err() error {
	err := p.task.Wait(p.ctx)
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return nil
	}
	return err
}

// inGuard counts what the process reads, remembers why a Read failed, and refuses every Read after the call has ended, so that a
// Read that was blocked when it ended is the last one that reaches the caller's Reader.
type inGuard struct {
	r      io.Reader
	n      atomic.Int64
	busy   atomic.Bool
	mu     sync.Mutex
	err    error
	closed bool
}

func (g *inGuard) Read(p []byte) (int, error) {
	g.mu.Lock()
	closed := g.closed
	g.mu.Unlock()
	if closed {
		return 0, io.ErrClosedPipe
	}
	g.busy.Store(true)
	n, err := g.r.Read(p)
	g.busy.Store(false)
	g.n.Add(int64(n))
	if err != nil && !errors.Is(err, io.EOF) {
		g.mu.Lock()
		if g.err == nil {
			g.err = err
		}
		g.mu.Unlock()
	}
	return n, err
}

func (g *inGuard) close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
}

func (g *inGuard) failure() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if errors.Is(g.err, io.ErrClosedPipe) {
		return nil
	}
	return g.err
}

// outGuard counts what the process writes, kills the process when a Write fails, and refuses every Write after the call has ended.
type outGuard struct {
	w      io.Writer
	cancel context.CancelCauseFunc
	n      atomic.Int64
	busy   atomic.Bool
	mu     sync.Mutex
	err    error
	closed bool
}

func (g *outGuard) Write(p []byte) (int, error) {
	g.mu.Lock()
	closed := g.closed
	g.mu.Unlock()
	if closed {
		return 0, io.ErrClosedPipe
	}
	g.busy.Store(true)
	n, err := g.w.Write(p)
	g.busy.Store(false)
	g.n.Add(int64(n))
	if err != nil {
		g.mu.Lock()
		if g.err == nil {
			g.err = err
		}
		g.mu.Unlock()
		g.cancel(fmt.Errorf("%w: %w", ErrStdoutFailed, err))
	}
	return n, err
}

func (g *outGuard) close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
}

func (g *outGuard) failure() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if errors.Is(g.err, io.ErrClosedPipe) {
		return nil
	}
	return g.err
}

// keepBuffer keeps the first max bytes written to it, counts the rest and drops them, and never fails, so a process that writes
// without end to standard error neither grows memory nor blocks.
type keepBuffer struct {
	limit   int
	mu      sync.Mutex
	buf     []byte
	dropped atomic.Int64
}

func (b *keepBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	room := b.limit - len(b.buf)
	keep := min(len(p), max(room, 0))
	b.buf = append(b.buf, p[:keep]...)
	b.dropped.Add(int64(len(p) - keep))
	return len(p), nil
}

func (b *keepBuffer) bytes() []byte {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]byte(nil), b.buf...)
}
