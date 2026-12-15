package proc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

var (
	// ErrNotAbsolute is a StreamCommand whose program is not an absolute path: a streamed program is never looked up on a search path.
	ErrNotAbsolute = errors.New("proc: a streamed program must be given as an absolute path")
	// ErrNoStreamTimeout is a StreamCommand with no Timeout, no MaxTimeout, or a MaxTimeout above StreamCeiling.
	ErrNoStreamTimeout = errors.New("proc: a streamed command needs a timeout and the longest timeout its caller allows, at most StreamCeiling")
	// ErrTimeoutAboveMax is a StreamCommand whose Timeout is longer than its MaxTimeout.
	ErrTimeoutAboveMax = errors.New("proc: the timeout of a streamed command is longer than the maximum its caller allows")
	// ErrStreamEnv is a streamed environment with an entry that is not KEY=value, an empty or invalid key, a NUL, or a repeated key.
	ErrStreamEnv = errors.New("proc: a streamed environment must contain each well-formed key exactly once")
	// ErrStreamGrace is a negative Grace or one above a minute.
	ErrStreamGrace = errors.New("proc: a streamed command's grace must be between zero and a minute")
	// ErrChildOwnership is returned when SIGCHLD is ignored or Stream can no longer prove that its child's pid and pgid are reserved.
	ErrChildOwnership = errors.New("proc: exclusive ownership of the child's exit status is required")
	// ErrStreamPipe wraps an unexpected failure of a pipe Stream owns, never an error or panic of the caller's Reader or Writer.
	ErrStreamPipe = errors.New("proc: an owned process pipe failed")
	// ErrStreamDrain is returned when output was still being copied after the drain grace, so Stream closed its pipes and abandoned
	// the output that remained. StdoutBytes and Stderr say what was delivered or retained before that happened.
	ErrStreamDrain = errors.New("proc: command output was abandoned when its drain grace ended")
	// ErrStdinFailed wraps an error or recovered panic of the Reader of a command. An error from Stream's own pipe is not one.
	ErrStdinFailed = errors.New("proc: reading the input of the command failed")
	// ErrStdoutFailed wraps an error or recovered panic of the Writer of a command. An error from Stream's own pipe, or one caused
	// by UnblockStdout during shutdown, is not one.
	ErrStdoutFailed = errors.New("proc: writing the output of the command failed")
)

// StreamCeiling is the longest MaxTimeout a StreamCommand may name: no caller may allow a process more than a day.
const StreamCeiling = 24 * time.Hour

const (
	defaultStderrKeep = 64 << 10
	defaultGrace      = 5 * time.Second
	maxStderrKeep     = 16 << 20
	maxStreamGrace    = time.Minute
)

// StreamCommand describes a process whose input and output are streamed: a Git server's fetch or push, where the bytes are many
// times what memory should hold. Unlike Command, it is given an input and an output, and runs for as long as its caller allows.
//
// Program must be a deployment-controlled absolute path for the Git wiring. As in Run, Stream resolves symbolic links and refuses
// names of shells and interpreters asked to evaluate text. That name check is a policy check, not a security boundary or an identity
// check: it does not establish that the file is the intended executable, and it cannot make an untrusted path safe.
type StreamCommand struct {
	// Program is the absolute path of the program. Run's other refusals apply: a shell, or an interpreter asked to run text.
	Program string
	// Args are the arguments, one per element. They are never split or expanded.
	Args []string
	// Env is the whole environment, as KEY=value entries. It must not be nil; nothing is inherited. Keys are non-empty names of
	// ASCII letters, digits and underscores, do not start with a digit, and occur once. Entries and values containing NUL are refused.
	Env []string
	// Dir is the working directory; empty means the current one.
	Dir string
	// Stdin is read as the process reads, and never held whole; nil means no input. Stream closes admission to it on shutdown and
	// joins the read before returning. If a Read can block, UnblockStdin is required for a bounded return.
	Stdin io.Reader
	// UnblockStdin persistently aborts Stdin.Read. It is called at most once, must not block, and is normally a read-deadline setter
	// or a Close. The abort must remain effective for an admitted call that has not entered Read yet; a one-shot wakeup is not enough.
	// Errors returned by Read after it is called are treated as shutdown consequences, not Reader failures.
	UnblockStdin func() error
	// Stdout receives what the process writes as it writes it; nil discards it. A Write failure stops the process. Stream closes
	// admission to it and joins the write before returning. If a Write can block, UnblockStdout is required for a bounded return.
	Stdout io.Writer
	// UnblockStdout persistently aborts Stdout.Write. It is called at most once on abnormal shutdown or when the drain grace expires,
	// must not block, and is normally a write-deadline setter or a Close. The abort must remain effective for an admitted call that
	// has not entered Write yet; a one-shot wakeup is not enough. Later Write errors are shutdown consequences.
	UnblockStdout func() error
	// Timeout is how long the process may run, and MaxTimeout the longest the caller allows any such command: Timeout above it is
	// refused, never cut, so a setting that is too long is seen. Both are required; MaxTimeout is at most StreamCeiling.
	Timeout    time.Duration
	MaxTimeout time.Duration
	// Grace is the TERM grace for the process group and, separately, the longest output drain after the group has stopped.
	// Default 5 seconds, at most a minute. Return can still wait for caller I/O whose Unblock function is nil or does not unblock it.
	Grace time.Duration
	// StderrKeep is how many bytes of standard error are kept for the error message (the first ones); the rest is counted and
	// dropped. Default 64 KiB, at most 16 MiB.
	StderrKeep int
}

// StreamResult is what a streamed command did.
type StreamResult struct {
	// ExitCode is the status of the process, or -1 when it was stopped by a signal or its status could not be waited for.
	ExitCode int
	// Stderr is the first StderrKeep bytes of the process's standard error, and StderrDropped the number of bytes after them that
	// were read and dropped. ErrStreamDrain says when more output could not be read.
	Stderr        []byte
	StderrDropped int64
	// StdinBytes counts bytes successfully written to the child's stdin pipe, not bytes merely read from Stdin. StdoutBytes counts
	// bytes successfully written to Stdout.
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
	}
	if err := checkStreamLimits(c); err != nil {
		return c, err
	}
	if err := checkStreamEnv(c.Env); err != nil {
		return c, err
	}
	resolved, err := filepath.EvalSymlinks(c.Program)
	if err != nil {
		return c, fmt.Errorf("resolve %s: %w", c.Program, err)
	}
	if runsText(c.Program, resolved, c.Args) {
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

func checkStreamLimits(c StreamCommand) error {
	switch {
	case c.Timeout <= 0 || c.MaxTimeout <= 0 || c.MaxTimeout > StreamCeiling:
		return ErrNoStreamTimeout
	case c.Timeout > c.MaxTimeout:
		return fmt.Errorf("%w: %s is more than %s", ErrTimeoutAboveMax, c.Timeout, c.MaxTimeout)
	case c.Grace < 0 || c.Grace > maxStreamGrace:
		return fmt.Errorf("%w: %s", ErrStreamGrace, c.Grace)
	case c.StderrKeep < 0 || c.StderrKeep > maxStderrKeep:
		return errors.New("proc: StderrKeep cannot be negative and is at most 16 MiB")
	}
	return nil
}

// checkStreamEnv rejects entries whose meaning depends on the platform's environment parser or on which duplicate wins.
func checkStreamEnv(env []string) error {
	seen := make(map[string]struct{}, len(env))
	for i, entry := range env {
		key, _, ok := strings.Cut(entry, "=")
		valid := ok && key != "" && !strings.ContainsRune(entry, 0)
		for i, r := range key {
			valid = valid && (r == '_' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || i > 0 && r >= '0' && r <= '9')
		}
		if _, duplicate := seen[key]; !valid || duplicate {
			return fmt.Errorf("%w: entry %d", ErrStreamEnv, i)
		}
		seen[key] = struct{}{}
	}
	return nil
}

// Stream starts the program in a process group of its own, streams Stdin into it and its output into Stdout, and waits for it.
//
// On Linux, one lifecycle owner sends every group signal and does every reap. A pidfd and waitid(WNOWAIT) observe leader exit while
// the leader remains an unreaped, waitable zombie, reserving both its pid and its process-group id. Cancellation or timeout sends
// SIGTERM, allows the full Grace, and sends SIGKILL before the leader is reaped. A normal leader exit or a copy failure also ends in
// a group SIGKILL before reaping. No group signal is ever sent after the leader is reaped, so a reused pid cannot redirect one.
// SIGCHLD must not be ignored, and no other waiter may consume the leader's status. An observer error such as ECHILD makes ownership
// unknown and permanently disables numeric group signals; a forced shutdown can still signal the exact leader through its pidfd.
//
// This is a group-scoped guarantee, not containment. It covers descendants that remain in the group when a signal is sent. A
// descendant that calls setsid or setpgid can escape; a killed descendant whose own parent does not reap it can remain as a zombie.
// Stream always reaps the direct leader, but does not promise that the process table contains no descendant or zombie.
//
// All three pipes and all copiers belong to Stream, not os/exec. Output draining is separate from group shutdown and has its own
// Grace; expiry returns ErrStreamDrain. Stream closes callback admission atomically, tracks each outstanding Read or Write, and
// joins every copier before returning, so the caller owns Stdin and Stdout again on return and no callback can begin afterward.
// Bounded return therefore requires unblockable caller I/O: supply UnblockStdin and UnblockStdout when a Read or Write can block.
// Without them, or if they do not unblock the operation, Stream's return waits for that caller I/O to return.
//
// Stream returns the result with an error when the process cannot be started, exits with a status other than zero (the error wraps
// *exec.ExitError), is stopped by the context or timeout (the error wraps the context's cause), a Reader or Writer fails or panics
// (ErrStdinFailed or ErrStdoutFailed), an unblock function fails, or output is abandoned (ErrStreamDrain). Several can apply.
func Stream(ctx context.Context, c StreamCommand) (StreamResult, error) {
	c, err := c.check()
	if err != nil {
		return StreamResult{}, err
	}
	return runStream(ctx, c)
}

// callbackGate closes admission and tracks outstanding caller callbacks. Add and the closed check share mu with the transition to
// closed, so once close returns no new callback can enter. Wait is called only after close, which excludes a concurrent Add at zero.
type callbackGate struct {
	mu     sync.Mutex
	closed bool
	active sync.WaitGroup
}

func (g *callbackGate) enter() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.closed {
		return false
	}
	g.active.Add(1)
	return true
}

func (g *callbackGate) leave() { g.active.Done() }

func (g *callbackGate) close() {
	g.mu.Lock()
	g.closed = true
	g.mu.Unlock()
}

func (g *callbackGate) wait() { g.active.Wait() }

// inGuard admits Reads, remembers the first genuine Reader failure, and suppresses only errors after Stream asked for an unblock.
type inGuard struct {
	r           io.Reader
	admitted    func() // non-nil only in the internal admitted-before-Read ordering test.
	gate        callbackGate
	mu          sync.Mutex
	err         error
	interrupted bool
}

func (g *inGuard) Read(p []byte) (n int, err error) {
	if !g.gate.enter() {
		return 0, io.ErrClosedPipe
	}
	defer g.gate.leave()
	if g.admitted != nil {
		g.admitted()
	}
	n, err = g.r.Read(p)
	if err != nil && !errors.Is(err, io.EOF) {
		g.mu.Lock()
		if g.err == nil && !g.interrupted {
			g.err = err
		}
		g.mu.Unlock()
	}
	return n, err
}

// interrupt closes admission before calling fn. If fn is nil it only closes admission and leaves later errors attributable to Reader.
func (g *inGuard) interrupt(fn func() error) error {
	g.gate.close()
	if fn == nil {
		return nil
	}
	g.mu.Lock()
	g.interrupted = true
	g.mu.Unlock()
	return fn()
}

func (g *inGuard) failure() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.err
}

func (g *inGuard) wasInterrupted() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.interrupted
}

// outGuard admits Writes, counts successful bytes, and remembers the first genuine Writer failure.
type outGuard struct {
	w           io.Writer
	gate        callbackGate
	n           atomic.Int64
	mu          sync.Mutex
	err         error
	interrupted bool
}

func (g *outGuard) Write(p []byte) (n int, err error) {
	if !g.gate.enter() {
		return 0, io.ErrClosedPipe
	}
	defer g.gate.leave()
	n, err = g.w.Write(p)
	g.n.Add(int64(n))
	if err != nil {
		g.mu.Lock()
		if g.err == nil && !g.interrupted {
			g.err = err
		}
		g.mu.Unlock()
	}
	return n, err
}

func (g *outGuard) interrupt(fn func() error) error {
	g.gate.close()
	if fn == nil {
		return nil
	}
	g.mu.Lock()
	g.interrupted = true
	g.mu.Unlock()
	return fn()
}

func (g *outGuard) failure() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.err
}

func (g *outGuard) wasInterrupted() bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.interrupted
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
