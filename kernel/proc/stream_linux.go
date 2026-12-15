//go:build linux

package proc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	ossignal "os/signal"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// streamHooks is the narrow seam used by the internal lifecycle stress test. Production leaves both functions nil.
type streamHooks struct {
	signal   func(pid int, signal syscall.Signal) error
	reap     func(cmd *exec.Cmd) error
	observe  func(pidfd int) error
	admitted func()
}

func runStream(ctx context.Context, c StreamCommand) (StreamResult, error) {
	if ossignal.Ignored(syscall.SIGCHLD) {
		return StreamResult{}, fmt.Errorf("run %s: %w: SIGCHLD is ignored", c.Program, ErrChildOwnership)
	}
	return runStreamWithHooks(ctx, c, streamHooks{})
}

// joinContext is for obtaining a task's result after its function has signaled completion. It never runs a task and has no Done
// channel, so a canceled run cannot make spawn.Task.Wait discard the result or recovered panic of the function that already ended.
type joinContext struct{ context.Context }

func (joinContext) Done() <-chan struct{} { return nil }

func taskResultContext(ctx context.Context) context.Context { return joinContext{Context: ctx} }

// streamTask adds a completion channel that can be selected beside cancellation. The channel is closed by fn's defer; result uses
// taskResultContext because spawn's own completion happens just afterward, when its panic handler has stored the result.
type streamTask struct {
	task *spawn.Task
	done chan struct{}
}

func startStreamTask(ctx context.Context, name string, fn func() error) *streamTask {
	t := &streamTask{done: make(chan struct{})}
	t.task = spawn.Go(ctx, name, func(context.Context) error {
		defer close(t.done)
		return fn()
	})
	return t
}

// result joins the task and returns its real result even when the run context has ended.
func (t *streamTask) result(ctx context.Context) error {
	if t == nil {
		return nil
	}
	<-t.done
	return t.task.Wait(taskResultContext(ctx))
}

func taskRunning(t *streamTask) bool {
	if t == nil {
		return false
	}
	select {
	case <-t.done:
		return false
	default:
		return true
	}
}

type streamKind uint8

const (
	streamStdin streamKind = iota
	streamStdout
	streamStderr
)

// streamRun owns the child ends and parent ends of all pipes. Each parent end is normally closed by its copier's defer; the lifecycle
// owner can also close it to interrupt a copy, and closeFile makes the second close harmless.
type streamRun struct {
	c        StreamCommand
	cmd      *exec.Cmd
	attr     *groupAttrs
	hooks    streamHooks
	in       *inGuard
	out      *outGuard
	errOut   *keepBuffer
	stdinN   atomic.Int64
	pidfd    int
	ownerMu  sync.Mutex
	reserved bool
	leader   *streamTask
	feed     *streamTask
	drain    *streamTask
	drainErr *streamTask

	stdinR, stdinW   *os.File
	stdoutR, stdoutW *os.File
	stderrR, stderrW *os.File
}

func runStreamWithHooks(parent context.Context, c StreamCommand, hooks streamHooks) (StreamResult, error) {
	ctx, stop := context.WithTimeout(parent, c.Timeout)
	defer stop()
	r, closeChildErr, err := startStreamRun(ctx, c, hooks)
	if err != nil {
		return StreamResult{}, err
	}
	res := StreamResult{ExitCode: -1}
	reported := make(map[streamKind]bool, 3)
	normalExit, observed, runErrs := r.awaitStop(ctx, reported)
	errs := append([]error{closeChildErr}, runErrs...)
	errs = append(errs, r.stopAndReap(ctx, normalExit, observed)...)
	if r.cmd.ProcessState != nil {
		res.ExitCode = r.cmd.ProcessState.ExitCode()
	}
	drainErrors, drainReported := r.drainOutputs(ctx, reported)
	errs = append(errs, drainErrors...)
	r.in.gate.close()
	r.out.gate.close()
	errs = append(errs, r.closeParentEnds())
	for _, p := range []struct {
		task *streamTask
		kind streamKind
	}{{r.feed, streamStdin}, {r.drain, streamStdout}, {r.drainErr, streamStderr}} {
		if p.task != nil && !drainReported[p.kind] {
			errs = append(errs, r.pumpError(p.kind, p.task.result(ctx)))
		}
	}
	r.in.gate.wait()
	r.out.gate.wait()
	res.Stderr = r.errOut.bytes()
	res.StderrDropped = r.errOut.dropped.Load()
	res.StdinBytes = r.stdinN.Load()
	res.StdoutBytes = r.out.n.Load()
	if err := errors.Join(errs...); err != nil {
		return res, fmt.Errorf("run %s: %w", c.Program, err)
	}
	return res, nil
}

// startStreamRun starts all work and returns a close error separately because the process must still be shut down when closing a
// child descriptor fails. Once this succeeds there are no early returns: stopAndReap and the final joins own every resource.
func startStreamRun(ctx context.Context, c StreamCommand, hooks streamHooks) (*streamRun, error, error) {
	attr, err := groupAttr()
	if err != nil {
		return nil, nil, err
	}
	r := &streamRun{c: c, attr: attr, hooks: hooks, in: &inGuard{r: c.Stdin, admitted: hooks.admitted}, out: &outGuard{w: c.Stdout},
		errOut: &keepBuffer{limit: c.StderrKeep}, pidfd: -1}
	// Supplying PidFD asks os/exec's ordinary Start path for a descriptor of our own. The standard library may duplicate it for
	// os.Process; neither descriptor is used to reap until every group signal below has completed.
	attr.sys.PidFD = &r.pidfd
	r.cmd = &exec.Cmd{Path: c.Program, Args: append([]string{c.Program}, c.Args...), Env: c.Env, Dir: c.Dir, SysProcAttr: attr.sys}
	if err := r.pipes(); err != nil {
		return nil, nil, err
	}
	if cause := context.Cause(ctx); cause != nil {
		return nil, nil, errors.Join(fmt.Errorf("start %s: %w", c.Program, cause), r.closeChildEnds(), r.closeParentEnds())
	}
	startErr := r.cmd.Start()
	closeChildErr := r.closeChildEnds()
	if startErr != nil {
		return nil, nil, errors.Join(fmt.Errorf("start %s: %w", c.Program, startErr), closeChildErr, r.closeParentEnds())
	}
	r.reserved = true
	if r.pidfd < 0 {
		// The child exists but the kernel cannot provide the handle on which the no-reuse guarantee rests. Kill and reap before
		// refusing; do not start an observer or any pump in this degraded path.
		killErr := r.signal(syscall.SIGKILL)
		reapErr := r.reap()
		return nil, nil, errors.Join(fmt.Errorf("start %s: %w: Linux supplied no pidfd", c.Program, ErrNoGroup),
			closeChildErr, killErr, reapErr, r.closeParentEnds())
	}
	observe := hooks.observe
	if observe == nil {
		observe = observeLeader
	}
	r.leader = startStreamTask(ctx, "observe the leader of "+c.Program, func() error {
		err := observe(r.pidfd)
		r.ownerMu.Lock()
		if err != nil {
			r.reserved = false
		}
		r.ownerMu.Unlock()
		return err
	})
	r.startPumps(ctx)
	return r, closeChildErr, nil
}

// awaitStop observes the running state. It reports the leader through observed whether it exited or observation failed, so the
// stopping path never waits on the same task twice. A cleanly closed input or output does not by itself stop the process.
func (r *streamRun) awaitStop(ctx context.Context, reported map[streamKind]bool) (normalExit, observed bool, errs []error) {
	leaderDone := r.leader.done
	feedDone, stdoutDone, stderrDone := doneChannel(r.feed), doneChannel(r.drain), doneChannel(r.drainErr)
	for !normalExit {
		if cause := context.Cause(ctx); cause != nil {
			return false, observed, append(errs, fmt.Errorf("%s stopped: %w", r.c.Program, cause))
		}
		var pump *streamTask
		var kind streamKind
		select {
		case <-ctx.Done():
			continue
		case <-leaderDone:
			leaderDone, observed = nil, true
			if err := r.leader.result(ctx); err != nil {
				return false, observed, append(errs, fmt.Errorf("observe %s: %w", r.c.Program, err))
			}
			normalExit = true
		case <-feedDone:
			feedDone, pump, kind = nil, r.feed, streamStdin
		case <-stdoutDone:
			stdoutDone, pump, kind = nil, r.drain, streamStdout
		case <-stderrDone:
			stderrDone, pump, kind = nil, r.drainErr, streamStderr
		}
		if pump != nil {
			if err := r.pumpError(kind, pump.result(ctx)); err != nil {
				reported[kind] = true
				return false, observed, append(errs, err)
			}
		}
	}
	return normalExit, observed, errs
}

// stopAndReap is the sole group-signal and reap owner. The leader remains running or an unreaped zombie until the final KILL, so its
// pid and pgid cannot be recycled into an unrelated signal target. There are no group signals after reap.
func (r *streamRun) stopAndReap(ctx context.Context, normalExit, observed bool) (errs []error) {
	if normalExit && context.Cause(ctx) != nil {
		errs = append(errs, fmt.Errorf("%s stopped: %w", r.c.Program, context.Cause(ctx)))
		normalExit = false
	}
	observed, observeErr := r.consumeLeader(ctx, observed)
	errs = append(errs, r.observeError(observeErr))
	if taskRunning(r.feed) {
		errs = append(errs, wrapUnblock("stdin", r.in.interrupt(unblockTask(ctx, "stdin", r.c.UnblockStdin))))
	} else {
		r.in.gate.close()
	}
	if !normalExit {
		if taskRunning(r.drain) {
			errs = append(errs, wrapUnblock("stdout", r.out.interrupt(unblockTask(ctx, "stdout", r.c.UnblockStdout))))
		} else {
			r.out.gate.close()
		}
		errs = append(errs, r.signal(syscall.SIGTERM))
		waitTick(r.c.Grace) // descendants get the full grace even when the leader exits immediately after TERM.
		observed, observeErr = r.consumeLeader(ctx, observed)
		errs = append(errs, r.observeError(observeErr))
	}
	errs = append(errs, r.signal(syscall.SIGKILL))
	if !normalExit {
		// The leader may have called setpgid. A pidfd still names exactly that process even when a numeric group is no longer safe.
		errs = append(errs, r.killLeader())
	}
	if !observed {
		errs = append(errs, r.observeError(r.leader.result(ctx)))
	}
	errs = append(errs, r.reap())
	if err := syscall.Close(r.pidfd); err != nil {
		errs = append(errs, err)
	}
	return errs
}

// consumeLeader incorporates an already-completed observation before a signal decision. The observer itself changes reserved under
// ownerMu before completing, so a concurrent cancellation cannot overlook an ECHILD that has already happened.
func (r *streamRun) consumeLeader(ctx context.Context, observed bool) (bool, error) {
	if observed || taskRunning(r.leader) {
		return observed, nil
	}
	return true, r.leader.result(ctx)
}

func (r *streamRun) observeError(err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("observe %s: %w", r.c.Program, err)
}

// unblockTask puts the callback boundary inside spawn's panic handler. The hook is required not to block; waiting with
// taskResultContext ensures that a panic or error is not hidden by the request cancellation that led to the hook call.
func unblockTask(ctx context.Context, which string, fn func() error) func() error {
	if fn == nil {
		return nil
	}
	return func() error {
		task := spawn.Go(ctx, "unblock "+which, func(context.Context) error { return fn() })
		return task.Wait(taskResultContext(ctx))
	}
}

func doneChannel(t *streamTask) <-chan struct{} {
	if t == nil {
		return nil
	}
	return t.done
}

func wrapUnblock(which string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("unblock %s: %w", which, err)
}

// waitTick uses the kernel's single existing owner of real timers. A Beat is stopped after its first tick, giving shutdown a grace
// independent of the already-canceled request context.
func waitTick(d time.Duration) {
	ticks, stop := streamTick(d)
	defer stop()
	<-ticks
}

func streamTick(d time.Duration) (<-chan time.Time, func()) {
	beat := wait.Real().Beat(d)
	return beat.Ticks(), beat.Stop
}

func (r *streamRun) signal(signal syscall.Signal) error {
	r.ownerMu.Lock()
	defer r.ownerMu.Unlock()
	if !r.reserved {
		return nil
	}
	if err := r.confirmReserved(); err != nil {
		r.reserved = false
		return err
	}
	if r.hooks.signal != nil {
		return r.hooks.signal(r.cmd.Process.Pid, signal)
	}
	return r.attr.signal(r.cmd.Process.Pid, signal)
}

// confirmReserved proves only that the leader is still running or waitable; WNOWAIT never consumes its status. Any error makes
// ownership unknown and disables the numeric group permanently. The no-pidfd startup fallback has only the just-started child path.
func (r *streamRun) confirmReserved() error {
	if r.pidfd < 0 {
		return nil
	}
	var info unix.Siginfo
	for {
		err := unix.Waitid(unix.P_PIDFD, r.pidfd, &info, unix.WEXITED|unix.WNOWAIT|unix.WNOHANG, nil)
		if err == nil {
			return nil
		}
		if !errors.Is(err, syscall.EINTR) {
			return os.NewSyscallError("waitid(confirm ownership)", err)
		}
	}
}

func (r *streamRun) killLeader() error {
	if err := unix.PidfdSendSignal(r.pidfd, syscall.SIGKILL, nil, 0); err != nil && !errors.Is(err, syscall.ESRCH) {
		return err
	}
	return nil
}

func (r *streamRun) reap() error {
	r.ownerMu.Lock()
	r.reserved = false
	r.ownerMu.Unlock()
	if r.hooks.reap != nil {
		return r.hooks.reap(r.cmd)
	}
	return r.cmd.Wait()
}

// observeLeader waits for the leader to become waitable without reaping it. P_PIDFD was added to waitid in Linux 5.4. The status is
// deliberately unread because exec.Cmd.Wait obtains it during the later reap.
func observeLeader(pidfd int) error {
	var info unix.Siginfo
	for {
		err := unix.Waitid(unix.P_PIDFD, pidfd, &info, unix.WEXITED|unix.WNOWAIT, nil)
		if err == nil {
			return nil
		}
		if !errors.Is(err, syscall.EINTR) {
			return os.NewSyscallError("waitid(WNOWAIT)", err)
		}
	}
}

// pipes creates only pipes whose caller stream exists, plus the always-bounded stderr pipe. Every child endpoint is an *os.File, so
// exec.Cmd.Start creates no copier of its own and exec.Cmd.Wait has no stream goroutine for which it can wait.
func (r *streamRun) pipes() (err error) {
	if r.c.Stdin != nil {
		if r.stdinR, r.stdinW, err = os.Pipe(); err != nil {
			return err
		}
		r.cmd.Stdin = r.stdinR
	}
	if r.c.Stdout != nil {
		if r.stdoutR, r.stdoutW, err = os.Pipe(); err != nil {
			return errors.Join(err, r.closeParentEnds(), r.closeChildEnds())
		}
		r.cmd.Stdout = r.stdoutW
	}
	if r.stderrR, r.stderrW, err = os.Pipe(); err != nil {
		return errors.Join(err, r.closeParentEnds(), r.closeChildEnds())
	}
	r.cmd.Stderr = r.stderrW
	return nil
}

func (r *streamRun) startPumps(ctx context.Context) {
	if r.stdinW != nil {
		r.feed = startStreamTask(ctx, "stream the input of "+r.c.Program, func() (err error) {
			defer func() { err = errors.Join(err, closeFile(r.stdinW)) }()
			_, err = io.CopyBuffer(&streamCountWriter{w: r.stdinW, n: &r.stdinN}, r.in, make([]byte, 128<<10))
			return err
		})
	}
	if r.stdoutR != nil {
		r.drain = startStreamTask(ctx, "stream the output of "+r.c.Program, func() (err error) {
			defer func() { err = errors.Join(err, closeFile(r.stdoutR)) }()
			_, err = io.Copy(r.out, r.stdoutR)
			return err
		})
	}
	r.drainErr = startStreamTask(ctx, "stream the standard error of "+r.c.Program, func() (err error) {
		defer func() { err = errors.Join(err, closeFile(r.stderrR)) }()
		_, err = io.Copy(r.errOut, r.stderrR)
		return err
	})
}

// streamCountWriter counts bytes the child pipe accepted. A Reader panic cannot lose earlier successful writes because each Write
// updates the count before the next Read is admitted.
type streamCountWriter struct {
	w io.Writer
	n *atomic.Int64
}

func (w *streamCountWriter) Write(p []byte) (int, error) {
	n, err := w.w.Write(p)
	w.n.Add(int64(n))
	return n, err
}

// pumpError separates caller failures (including io.ErrClosedPipe and recovered panics) from closure of the descriptors Stream owns.
func (r *streamRun) pumpError(kind streamKind, err error) error {
	switch kind {
	case streamStdin:
		if callerErr := r.in.failure(); callerErr != nil {
			return fmt.Errorf("%w: %w", ErrStdinFailed, callerErr)
		}
		if isTaskPanic(err) {
			return fmt.Errorf("%w: %w", ErrStdinFailed, err)
		}
		if ownedStreamError(err) || r.in.wasInterrupted() {
			return nil
		}
		return fmt.Errorf("%w: stdin: %w", ErrStreamPipe, err)
	case streamStdout:
		if callerErr := r.out.failure(); callerErr != nil {
			return fmt.Errorf("%w: %w", ErrStdoutFailed, callerErr)
		}
		if isTaskPanic(err) {
			return fmt.Errorf("%w: %w", ErrStdoutFailed, err)
		}
		if ownedStreamError(err) || r.out.wasInterrupted() {
			return nil
		}
		return fmt.Errorf("%w: stdout: %w", ErrStreamPipe, err)
	default:
		if ownedStreamError(err) {
			return nil
		}
		return fmt.Errorf("%w: stderr: %w", ErrStreamPipe, err)
	}
}

func ownedStreamError(err error) bool {
	return err == nil || errors.Is(err, os.ErrClosed) || errors.Is(err, io.ErrClosedPipe) || errors.Is(err, syscall.EPIPE)
}

func isTaskPanic(err error) bool {
	var panicErr *spawn.PanicError
	return errors.As(err, &panicErr)
}

// drainOutputs waits for stdout and stderr after the leader was reaped. Its map records pump errors already appended so final joining
// does not report them twice. A deadline means output was abandoned, never that the output was complete.
func (r *streamRun) drainOutputs(ctx context.Context, reported map[streamKind]bool) ([]error, map[streamKind]bool) {
	var errs []error
	stdoutDone, stderrDone := doneChannel(r.drain), doneChannel(r.drainErr)
	if reported[streamStdout] {
		stdoutDone = nil
	}
	if reported[streamStderr] {
		stderrDone = nil
	}
	if stdoutDone == nil && stderrDone == nil {
		return nil, reported
	}
	ticks, stop := streamTick(r.c.Grace)
	defer stop()
	for stdoutDone != nil || stderrDone != nil {
		var pump *streamTask
		var kind streamKind
		select {
		case <-stdoutDone:
			stdoutDone, pump, kind = nil, r.drain, streamStdout
		case <-stderrDone:
			stderrDone, pump, kind = nil, r.drainErr, streamStderr
		case <-ticks:
			errs = append(errs, ErrStreamDrain, closeFile(r.stdoutR), closeFile(r.stderrR))
			if taskRunning(r.drain) {
				errs = append(errs, wrapUnblock("stdout", r.out.interrupt(unblockTask(ctx, "stdout", r.c.UnblockStdout))))
			}
			return errs, reported
		}
		if err := r.pumpError(kind, pump.result(ctx)); err != nil {
			errs = append(errs, err)
			reported[kind] = true
		}
	}
	return errs, reported
}

func (r *streamRun) closeChildEnds() error {
	return errors.Join(closeFile(r.stdinR), closeFile(r.stdoutW), closeFile(r.stderrW))
}

func (r *streamRun) closeParentEnds() error {
	return errors.Join(closeFile(r.stdinW), closeFile(r.stdoutR), closeFile(r.stderrR))
}

func closeFile(f *os.File) error {
	if f == nil {
		return nil
	}
	if err := f.Close(); err != nil && !errors.Is(err, os.ErrClosed) {
		return err
	}
	return nil
}
