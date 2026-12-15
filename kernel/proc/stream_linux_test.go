//go:build linux

package proc_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

const helperMode = "PROC_STREAM_HELPER"

// TestStreamHelperProcess is the real program used by the integration tests. It never starts through a shell.
func TestStreamHelperProcess(t *testing.T) {
	mode := os.Getenv(helperMode)
	if mode == "" {
		return
	}
	if simpleHelper(mode, t) {
		return
	}
	switch mode {
	case "grandchild":
		announce(t, true)
	case "hold":
		announce(t, false)
	case "ignoreterm":
		signal.Ignore(syscall.SIGTERM)
		announce(t, false)
	case "movegroup":
		moveGroup(t)
	case "cleanup":
		term := make(chan os.Signal, 1)
		signal.Notify(term, syscall.SIGTERM)
		fmt.Println("ready")
		<-term
		fmt.Fprintln(os.Stderr, "cleaned up")
	case "termgroup":
		termGroup(t)
	case "termworker":
		termWorker(t)
	case "escape":
		escapedChild(t)
	default:
		t.Fatalf("no such helper mode %q", mode)
	}
}

func simpleHelper(mode string, t *testing.T) bool {
	switch mode {
	case "env":
		for _, kv := range os.Environ() {
			fmt.Println("env", kv)
		}
	case "once":
		fmt.Println("output")
	case "mark":
		if err := os.WriteFile("started", []byte("started"), 0o600); err != nil {
			t.Fatal(err)
		}
	case "fail":
		fmt.Fprint(os.Stderr, "boom: it failed")
		os.Exit(3)
	case "flood":
		if _, err := os.Stderr.Write([]byte("STDERR-PREFIX\n")); err != nil {
			t.Fatal(err)
		}
		chunk := bytes.Repeat([]byte("x"), 1<<20)
		for range 64 {
			if _, err := os.Stderr.Write(chunk); err != nil {
				t.Fatal(err)
			}
			fmt.Println("progress") // lets the test sample the heap while stderr is flooding.
		}
	case "readone":
		fmt.Println("ready")
		if n, err := os.Stdin.Read(make([]byte, 1)); n != 1 || err != nil {
			t.Fatalf("read one byte: n=%d err=%v", n, err)
		}
	default:
		return false
	}
	return true
}

func announce(t *testing.T, grandchild bool) {
	fmt.Println("pid", os.Getpid())
	child := exec.CommandContext(t.Context(), "sleep", "600")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	if grandchild {
		fmt.Println("grandchild", child.Process.Pid)
	}
	fmt.Println("ready")
	if err := child.Wait(); err != nil {
		t.Fatal(err)
	}
}

func moveGroup(t *testing.T) {
	signal.Ignore(syscall.SIGTERM)
	fmt.Println("pid", os.Getpid())
	child := exec.CommandContext(t.Context(), "sleep", "600")
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	pgid, err := syscall.Getpgid(os.Getppid())
	if err != nil {
		t.Fatal(err)
	}
	if err := syscall.Setpgid(0, pgid); err != nil {
		t.Fatal(err)
	}
	fmt.Println("ready")
	if err := child.Wait(); err == nil {
		t.Fatal("the old-group child unexpectedly survived")
	}
	never := make(chan os.Signal, 1)
	signal.Notify(never, syscall.SIGUSR1)
	<-never
}

// termGroup exits its leader as soon as TERM arrives. The worker remains in the group and needs the grace to finish its cleanup.
func termGroup(t *testing.T) {
	readyR, readyW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	child := exec.CommandContext(t.Context(), "/proc/self/exe", "-test.run=^TestStreamHelperProcess$")
	child.Env = []string{helperMode + "=termworker"}
	child.Stdout, child.Stderr = os.Stdout, os.Stderr
	child.ExtraFiles = []*os.File{readyW}
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	if err := readyW.Close(); err != nil {
		t.Fatal(err)
	}
	fmt.Println("pid", os.Getpid())
	fmt.Println("grandchild", child.Process.Pid)
	if _, err := readyR.Read(make([]byte, 1)); err != nil {
		t.Fatal(err)
	}
	if err := readyR.Close(); err != nil {
		t.Fatal(err)
	}
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	fmt.Println("ready")
	<-term
	os.Exit(0)
}

func termWorker(t *testing.T) {
	term := make(chan os.Signal, 1)
	signal.Notify(term, syscall.SIGTERM)
	ready := os.NewFile(3, "ready")
	if _, err := ready.Write([]byte{1}); err != nil {
		t.Fatal(err)
	}
	if err := ready.Close(); err != nil {
		t.Fatal(err)
	}
	<-term
	// This is intentional work during the grace, not a test-side sleep used to guess readiness. An immediate final KILL prevents
	// the cleanup line and makes the parent test fail.
	beat := wait.Real().Beat(50 * time.Millisecond)
	<-beat.Ticks()
	beat.Stop()
	fmt.Fprintln(os.Stderr, "child-cleaned")
}

func escapedChild(t *testing.T) {
	child := exec.CommandContext(context.Background(), "sleep", "600")
	child.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	child.Stdout, child.Stderr = os.Stdout, os.Stderr
	if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	fmt.Println("pid", os.Getpid())
	fmt.Println("escaped", child.Process.Pid)
	fmt.Println("ready")
	// The leader deliberately leaves the escaped child running and exits. It cannot be reaped here.
}

func helper(t *testing.T, mode string, extra ...string) proc.StreamCommand {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	env := append([]string{helperMode + "=" + mode, "PATH=/usr/bin:/bin"}, extra...)
	return proc.StreamCommand{Program: self, Args: []string{"-test.run=^TestStreamHelperProcess$"}, Env: env,
		Timeout: time.Minute, MaxTimeout: time.Hour, Grace: 100 * time.Millisecond}
}

const bound = 30 * time.Second

func limit(t *testing.T) <-chan struct{} {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), bound)
	t.Cleanup(cancel)
	return ctx.Done()
}

type streamOutcome struct {
	res proc.StreamResult
	err error
}

func startStream(ctx context.Context, c proc.StreamCommand) <-chan streamOutcome {
	done := make(chan streamOutcome, 1)
	go func() {
		res, err := proc.Stream(ctx, c)
		done <- streamOutcome{res, err}
	}()
	return done
}

func awaitStream(t *testing.T, done <-chan streamOutcome) (proc.StreamResult, error) {
	t.Helper()
	select {
	case outcome := <-done:
		return outcome.res, outcome.err
	case <-limit(t):
		t.Fatalf("Stream did not return within %v", bound)
		return proc.StreamResult{}, nil
	}
}

func stream(ctx context.Context, t *testing.T, c proc.StreamCommand) (proc.StreamResult, error) {
	t.Helper()
	return awaitStream(t, startStream(ctx, c))
}

func waitSignal(t *testing.T, ready <-chan struct{}) {
	t.Helper()
	select {
	case <-ready:
	case <-limit(t):
		t.Fatal("a callback did not start")
	}
}

// lines retains complete lines across arbitrary Write boundaries. A readiness line can never be lost because two lines arrived in
// one Write or half a line arrived in each of two Writes.
type lines struct {
	mu      sync.Mutex
	text    strings.Builder
	partial string
	seen    chan string
}

func newLines() *lines { return &lines{seen: make(chan string, 128)} }

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	l.text.Write(p)
	text := l.partial + string(p)
	var complete []string
	for {
		line, rest, ok := strings.Cut(text, "\n")
		if !ok {
			l.partial = text
			break
		}
		complete = append(complete, line)
		text = rest
	}
	l.mu.Unlock()
	for _, line := range complete {
		select {
		case l.seen <- line:
		default:
		}
	}
	return len(p), nil
}

func (l *lines) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.text.String()
}

func (l *lines) waitFor(t *testing.T, prefix string) string {
	t.Helper()
	for {
		select {
		case line := <-l.seen:
			if rest, ok := strings.CutPrefix(line, prefix); ok {
				return strings.TrimSpace(rest)
			}
		case <-limit(t):
			t.Fatalf("the process never printed %q; it printed %q", prefix, l.String())
			return ""
		}
	}
}

func pidOf(t *testing.T, s string) int {
	t.Helper()
	pid, err := strconv.Atoi(s)
	if err != nil || pid <= 1 {
		t.Fatalf("no process id in %q: %v", s, err)
	}
	return pid
}

// processState distinguishes an absent process from a zombie. The group guarantee is about execution and signal delivery, not about
// whether some other parent has reaped its child.
func processState(pid int) (byte, bool, error) {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if errors.Is(err, os.ErrNotExist) || errors.Is(err, syscall.ESRCH) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	_, after, ok := strings.Cut(string(data), ") ")
	if !ok || after == "" {
		return 0, true, fmt.Errorf("malformed process stat for %d", pid)
	}
	return after[0], true, nil
}

func assertStopped(t *testing.T, pid int) {
	t.Helper()
	state, exists, err := processState(pid)
	if err != nil {
		t.Fatal(err)
	}
	if exists && state != 'Z' {
		t.Fatalf("process %d is still executing in state %c", pid, state)
	}
}

func assertReaped(t *testing.T, pid int) {
	t.Helper()
	_, exists, err := processState(pid)
	if err != nil {
		t.Fatal(err)
	}
	if exists {
		t.Fatalf("leader %d was not reaped", pid)
	}
}

type pattern struct {
	left int64
	sum  hash.Hash
	next byte
}

func (p *pattern) Read(b []byte) (int, error) {
	if p.left <= 0 {
		return 0, io.EOF
	}
	n := int(min(int64(len(b)), p.left))
	for i := range n {
		b[i] = p.next
		p.next++
	}
	p.left -= int64(n)
	_, _ = p.sum.Write(b[:n])
	return n, nil
}

type heapPeak struct {
	sum  hash.Hash
	n    int64
	peak uint64
}

func (h *heapPeak) Write(b []byte) (int, error) {
	_, _ = h.sum.Write(b)
	before := h.n
	h.n += int64(len(b))
	if before>>22 != h.n>>22 {
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		h.peak = max(h.peak, m.HeapInuse)
	}
	return len(b), nil
}

type heapSampler struct {
	writes int
	peak   uint64
}

func (h *heapSampler) Write(p []byte) (int, error) {
	h.writes++
	var m runtime.MemStats
	runtime.ReadMemStats(&m)
	h.peak = max(h.peak, m.HeapInuse)
	return len(p), nil
}

func TestStreamMovesAHundredMebibytesThroughCatInBoundedMemory(t *testing.T) {
	cat := testlib.NeedTool(t, "cat")
	const size = 100 << 20
	in := &pattern{left: size, sum: sha256.New()}
	out := &heapPeak{sum: sha256.New()}
	var before runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	res, err := stream(t.Context(), t, proc.StreamCommand{Program: cat, Env: []string{}, Stdin: in, Stdout: out,
		Timeout: time.Minute, MaxTimeout: time.Hour})
	if err != nil {
		t.Fatalf("%v (stderr %q)", err, res.Stderr)
	}
	if res.StdinBytes != size || res.StdoutBytes != size || out.n != size {
		t.Fatalf("%d bytes in, %d out, %d written, want %d", res.StdinBytes, res.StdoutBytes, out.n, size)
	}
	if !bytes.Equal(in.sum.Sum(nil), out.sum.Sum(nil)) {
		t.Fatal("what came out is not what went in")
	}
	if out.peak > before.HeapInuse+32<<20 {
		t.Fatalf("the heap grew by %d MiB while 100 MiB went through", (out.peak-before.HeapInuse)>>20)
	}
}

func TestStreamCancelKillsTheWholeGroupIncludingAGrandchild(t *testing.T) {
	out := newLines()
	c := helper(t, "grandchild")
	c.Stdout = out
	ctx, cancel := context.WithCancel(t.Context())
	done := startStream(ctx, c)
	leader := pidOf(t, out.waitFor(t, "pid "))
	child := pidOf(t, out.waitFor(t, "grandchild "))
	out.waitFor(t, "ready")
	cancel()
	res, err := awaitStream(t, done)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("the error is %v, want the context's", err)
	}
	assertStopped(t, child)
	assertReaped(t, leader)
	if res.ExitCode == 0 {
		t.Fatalf("a canceled leader reports exit status %d", res.ExitCode)
	}
}

func TestStreamRefusesIgnoredSIGCHLD(t *testing.T) {
	signal.Ignore(syscall.SIGCHLD)
	t.Cleanup(func() {
		// Reset does not clear the runtime's sticky ignored bit. Enabling and then stopping a notification restores the default
		// disposition and clears that bit, so later tests do not inherit this refusal.
		ch := make(chan os.Signal, 1)
		signal.Notify(ch, syscall.SIGCHLD)
		signal.Stop(ch)
	})
	if _, err := proc.Stream(t.Context(), helper(t, "once")); !errors.Is(err, proc.ErrChildOwnership) {
		t.Fatalf("got %v, want ErrChildOwnership", err)
	}
}

func TestStreamPreCancelledCallDoesNotStartTheProgram(t *testing.T) {
	dir := t.TempDir()
	c := helper(t, "mark")
	c.Dir = dir
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := proc.Stream(ctx, c); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want cancellation", err)
	}
	if _, err := os.Stat(dir + "/started"); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the helper ran: stat error %v", err)
	}
}

func TestStreamKillsALeaderThatLeftItsGroup(t *testing.T) {
	out := newLines()
	c := helper(t, "movegroup")
	c.Stdout, c.Grace = out, 20*time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	done := startStream(ctx, c)
	leader := pidOf(t, out.waitFor(t, "pid "))
	out.waitFor(t, "ready")
	cancel()
	if _, err := awaitStream(t, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want cancellation", err)
	}
	assertReaped(t, leader)
}

func TestStreamReportsPanickingUnblockHooks(t *testing.T) {
	t.Run("stdin", func(t *testing.T) {
		reader := newBlockedReader()
		c := helper(t, "once")
		c.Stdin = reader
		c.UnblockStdin = func() error { close(reader.release); panic("stdin hook") }
		done := startStream(t.Context(), c)
		waitSignal(t, reader.entered)
		_, err := awaitStream(t, done)
		var panicErr *spawn.PanicError
		if !errors.As(err, &panicErr) {
			t.Fatalf("got %v, want the hook's PanicError", err)
		}
	})
	t.Run("stdout", func(t *testing.T) {
		writer := newBlockedWriter()
		c := helper(t, "once")
		c.Stdout, c.Grace = writer, 50*time.Millisecond
		c.UnblockStdout = func() error { close(writer.release); panic("stdout hook") }
		done := startStream(t.Context(), c)
		waitSignal(t, writer.entered)
		_, err := awaitStream(t, done)
		var panicErr *spawn.PanicError
		if !errors.As(err, &panicErr) {
			t.Fatalf("got %v, want the hook's PanicError", err)
		}
	})
}

func TestStreamKeepsTheStartOfAStderrFloodAndSamplesHeapDuringIt(t *testing.T) {
	c := helper(t, "flood")
	c.StderrKeep = 1 << 10
	out := &heapSampler{}
	c.Stdout = out
	var before runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	res, err := stream(t.Context(), t, c)
	if err != nil {
		t.Fatalf("%v (stderr %.100q)", err, res.Stderr)
	}
	wantPrefix := append([]byte("STDERR-PREFIX\n"), bytes.Repeat([]byte("x"), 1<<10)...)
	wantPrefix = wantPrefix[:1<<10]
	if len(res.Stderr) != 1<<10 || !bytes.Equal(res.Stderr, wantPrefix) {
		t.Fatalf("the retained stderr does not begin with its marker and first flood bytes: %q", res.Stderr)
	}
	total := int64(len(res.Stderr)) + res.StderrDropped
	if total < 64<<20+int64(len("STDERR-PREFIX\n")) || total > 64<<20+4<<10 {
		t.Fatalf("kept %d bytes and dropped %d of 64 MiB", len(res.Stderr), res.StderrDropped)
	}
	if out.writes == 0 || out.peak == 0 {
		t.Fatal("the heap was not sampled while the flood was in progress")
	}
	if out.peak > before.HeapInuse+16<<20 {
		t.Fatalf("the heap grew by %d MiB while 64 MiB of standard error went by", (out.peak-before.HeapInuse)>>20)
	}
}

func TestStreamKillsAProcessAtItsDeadline(t *testing.T) {
	// This is deliberately independent of helper startup and readiness output; group membership is tested separately with handshakes.
	c := proc.StreamCommand{Program: testlib.NeedTool(t, "sleep"), Args: []string{"600"}, Env: []string{},
		Timeout: 100 * time.Millisecond, MaxTimeout: time.Hour, Grace: 20 * time.Millisecond}
	started := time.Now()
	res, err := stream(t.Context(), t, c)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the error is %v, want the deadline", err)
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Fatalf("a 100ms deadline took %v to end the process", took)
	}
	if res.ExitCode == 0 {
		t.Errorf("a process stopped by its deadline reports exit status %d", res.ExitCode)
	}
}

func TestStreamDescendantGetsTheWholeTermGrace(t *testing.T) {
	out := newLines()
	c := helper(t, "termgroup")
	c.Stdout, c.Grace = out, 250*time.Millisecond
	ctx, cancel := context.WithCancel(t.Context())
	done := startStream(ctx, c)
	child := pidOf(t, out.waitFor(t, "grandchild "))
	out.waitFor(t, "ready")
	started := time.Now()
	cancel()
	res, err := awaitStream(t, done)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want cancellation", err)
	}
	if elapsed := time.Since(started); elapsed < c.Grace {
		t.Fatalf("shutdown ended after %v, before the %v grace", elapsed, c.Grace)
	}
	if !strings.Contains(string(res.Stderr), "child-cleaned") {
		t.Fatalf("the descendant was killed before cleanup: stderr %q", res.Stderr)
	}
	assertStopped(t, child)
}

func TestStreamAsksForAStopFirstAndKillsWhatIgnoresIt(t *testing.T) {
	out := newLines()
	c := helper(t, "cleanup")
	c.Stdout = out
	ctx, cancel := context.WithCancel(t.Context())
	done := startStream(ctx, c)
	out.waitFor(t, "ready")
	cancel()
	res, err := awaitStream(t, done)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("the error is %v", err)
	}
	if !strings.Contains(string(res.Stderr), "cleaned up") {
		t.Fatalf("the process was not given the chance to clean up: stderr %q", res.Stderr)
	}

	out = newLines()
	c = helper(t, "ignoreterm")
	c.Stdout, c.Grace = out, 30*time.Millisecond
	ctx, cancel = context.WithCancel(t.Context())
	done = startStream(ctx, c)
	leader := pidOf(t, out.waitFor(t, "pid "))
	out.waitFor(t, "ready")
	cancel()
	if _, err := awaitStream(t, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("the error is %v", err)
	}
	assertReaped(t, leader)
}

type blockedWriter struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	writes  int
}

func newBlockedWriter() *blockedWriter {
	return &blockedWriter{entered: make(chan struct{}), release: make(chan struct{})}
}

func (b *blockedWriter) Write(p []byte) (int, error) {
	b.mu.Lock()
	b.writes++
	b.mu.Unlock()
	b.once.Do(func() { close(b.entered) })
	<-b.release
	return len(p), nil
}

func (b *blockedWriter) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.writes
}

type blockedReader struct {
	entered chan struct{}
	release chan struct{}
	once    sync.Once
	mu      sync.Mutex
	reads   int
	panic   bool
}

func newBlockedReader() *blockedReader {
	return &blockedReader{entered: make(chan struct{}), release: make(chan struct{})}
}

func (b *blockedReader) Read([]byte) (int, error) {
	b.mu.Lock()
	b.reads++
	b.mu.Unlock()
	b.once.Do(func() { close(b.entered) })
	<-b.release
	if b.panic {
		panic("reader panic during cancellation")
	}
	return 0, io.EOF
}

func (b *blockedReader) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.reads
}

func TestStreamNormalExitBoundsABlockedStdoutDrainAndJoinsIt(t *testing.T) {
	writer := newBlockedWriter()
	c := helper(t, "once")
	c.Stdout, c.Grace = writer, 50*time.Millisecond
	c.UnblockStdout = func() error {
		close(writer.release)
		return nil
	}
	_, err := stream(t.Context(), t, c)
	if !errors.Is(err, proc.ErrStreamDrain) {
		t.Fatalf("got %v, want ErrStreamDrain", err)
	}
	if writer.count() != 1 {
		t.Fatalf("%d Writes reached the writer after return; want only the joined blocked Write", writer.count())
	}
}

func TestStreamNormalExitUnblocksAndJoinsStdin(t *testing.T) {
	reader := newBlockedReader()
	c := helper(t, "once")
	c.Stdin = reader
	c.UnblockStdin = func() error {
		close(reader.release)
		return nil
	}
	done := startStream(t.Context(), c)
	waitSignal(t, reader.entered)
	if _, err := awaitStream(t, done); err != nil {
		t.Fatal(err)
	}
	if reader.count() != 1 {
		t.Fatalf("%d Reads reached the reader after return; want only the joined blocked Read", reader.count())
	}
}

func TestStreamCancelJoinsBothCallerCallbacks(t *testing.T) {
	reader, writer := newBlockedReader(), newBlockedWriter()
	c := helper(t, "hold")
	c.Stdin, c.Stdout, c.Grace = reader, writer, 20*time.Millisecond
	c.UnblockStdin = func() error { close(reader.release); return nil }
	c.UnblockStdout = func() error { close(writer.release); return nil }
	ctx, cancel := context.WithCancel(t.Context())
	done := startStream(ctx, c)
	waitSignal(t, reader.entered)
	waitSignal(t, writer.entered)
	cancel()
	if _, err := awaitStream(t, done); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want cancellation", err)
	}
	if reader.count() != 1 || writer.count() != 1 {
		t.Fatalf("callbacks after return: %d Reads and %d Writes", reader.count(), writer.count())
	}
}

func TestStreamReportsAnUnblockFailure(t *testing.T) {
	reader := newBlockedReader()
	unblockErr := errors.New("cannot set a read deadline")
	c := helper(t, "once")
	c.Stdin = reader
	c.UnblockStdin = func() error { close(reader.release); return unblockErr }
	if _, err := stream(t.Context(), t, c); !errors.Is(err, unblockErr) {
		t.Fatalf("got %v, want the unblock failure", err)
	}
}

func TestStreamEnvironmentIsExactlyTheOneGiven(t *testing.T) {
	for _, dir := range []string{"", t.TempDir()} {
		out := newLines()
		c := helper(t, "env", "A=1", "B=two words", "EMPTY=")
		c.Stdout, c.Dir = out, dir
		t.Setenv("PROC_STREAM_LEAK", "yes")
		t.Setenv("HOME", "/leaked-home")
		if _, err := stream(t.Context(), t, c); err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, line := range strings.Split(out.String(), "\n") {
			if kv, ok := strings.CutPrefix(line, "env "); ok {
				got = append(got, kv)
			}
		}
		slices.Sort(got)
		want := []string{helperMode + "=env", "PATH=/usr/bin:/bin", "A=1", "B=two words", "EMPTY="}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("with directory %q the process saw\n%q\nwant\n%q", dir, got, want)
		}
	}
}

func TestStreamReportsTheExitStatusAndTheStartOfStandardError(t *testing.T) {
	res, err := stream(t.Context(), t, helper(t, "fail"))
	var exit *exec.ExitError
	if !errors.As(err, &exit) || res.ExitCode != 3 || !strings.Contains(string(res.Stderr), "boom: it failed") {
		t.Fatalf("got %+v %v, want exit status 3 with the message", res, err)
	}
}

func TestStreamReportsReaderAndWriterFailures(t *testing.T) {
	readFailed := errors.New("the client went away")
	c := helper(t, "hold")
	c.Stdin = io.MultiReader(strings.NewReader("some input"), &failingReader{err: readFailed})
	res, err := stream(t.Context(), t, c)
	if !errors.Is(err, proc.ErrStdinFailed) || !errors.Is(err, readFailed) {
		t.Fatalf("a failed Reader was reported as %v", err)
	}
	if res.StdinBytes != int64(len("some input")) {
		t.Fatalf("%d bytes went in", res.StdinBytes)
	}

	writeFailed := errors.New("the connection broke")
	c = helper(t, "hold")
	c.Stdout = &failingWriter{err: writeFailed}
	_, err = stream(t.Context(), t, c)
	if !errors.Is(err, proc.ErrStdoutFailed) || !errors.Is(err, writeFailed) {
		t.Fatalf("a failed Writer was reported as %v", err)
	}
}

type failingReader struct{ err error }

func (f *failingReader) Read([]byte) (int, error) { return 0, f.err }

type failingWriter struct{ err error }

func (f *failingWriter) Write([]byte) (int, error) { return 0, f.err }

func TestStreamDoesNotSuppressCallerClosedPipeErrors(t *testing.T) {
	c := helper(t, "hold")
	c.Stdin = &failingReader{err: io.ErrClosedPipe}
	if _, err := stream(t.Context(), t, c); !errors.Is(err, proc.ErrStdinFailed) || !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("stdin: got %v, want its ErrClosedPipe", err)
	}
	c = helper(t, "hold")
	c.Stdout = &failingWriter{err: io.ErrClosedPipe}
	if _, err := stream(t.Context(), t, c); !errors.Is(err, proc.ErrStdoutFailed) || !errors.Is(err, io.ErrClosedPipe) {
		t.Fatalf("stdout: got %v, want its ErrClosedPipe", err)
	}
}

type panicReader struct{}

func (panicReader) Read([]byte) (int, error) { panic("reader exploded") }

type panicWriter struct{}

func (panicWriter) Write([]byte) (int, error) { panic("writer exploded") }

func TestStreamRecoversAndReportsPanicsOnBothStreams(t *testing.T) {
	c := helper(t, "hold")
	c.Stdin = panicReader{}
	_, err := stream(t.Context(), t, c)
	var panicErr *spawn.PanicError
	if !errors.Is(err, proc.ErrStdinFailed) || !errors.As(err, &panicErr) {
		t.Fatalf("stdin panic: got %v, want ErrStdinFailed and PanicError", err)
	}

	c = helper(t, "hold")
	c.Stdout = panicWriter{}
	_, err = stream(t.Context(), t, c)
	panicErr = nil
	if !errors.Is(err, proc.ErrStdoutFailed) || !errors.As(err, &panicErr) {
		t.Fatalf("stdout panic: got %v, want ErrStdoutFailed and PanicError", err)
	}
}

func TestStreamCancellationCannotDiscardAReaderPanic(t *testing.T) {
	reader := newBlockedReader()
	reader.panic = true
	c := helper(t, "hold")
	c.Stdin, c.Grace = reader, 20*time.Millisecond
	c.UnblockStdin = func() error { close(reader.release); return nil }
	ctx, cancel := context.WithCancel(t.Context())
	done := startStream(ctx, c)
	waitSignal(t, reader.entered)
	cancel()
	_, err := awaitStream(t, done)
	var panicErr *spawn.PanicError
	if !errors.Is(err, context.Canceled) || !errors.Is(err, proc.ErrStdinFailed) || !errors.As(err, &panicErr) {
		t.Fatalf("got %v, want cancellation and the recovered Reader panic", err)
	}
}

func TestStreamAllowsATimeoutBeyondTheBufferedCapUpToTheCallersMaximum(t *testing.T) {
	if proc.MaxTimeout >= 6*time.Hour {
		t.Fatal("the buffered cap is not below the six hours this test asks for")
	}
	trueBin := testlib.NeedTool(t, "true")
	res, err := stream(t.Context(), t, proc.StreamCommand{Program: trueBin, Env: []string{}, Timeout: 6 * time.Hour, MaxTimeout: 6 * time.Hour})
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("a six-hour timeout was refused or failed: %+v %v", res, err)
	}
}

type gatedLargeReader struct {
	started chan struct{}
	read    int
	left    int
}

func (r *gatedLargeReader) Read(p []byte) (int, error) {
	<-r.started
	if r.left == 0 {
		return 0, io.EOF
	}
	for i := range p {
		p[i] = 'a'
	}
	r.read += len(p)
	r.left -= len(p)
	return len(p), nil
}

func TestStreamStdinBytesCountsAcceptedPipeWrites(t *testing.T) {
	out := newLines()
	reader := &gatedLargeReader{started: make(chan struct{}), left: 1 << 20}
	c := helper(t, "readone")
	c.Stdin, c.Stdout = reader, out
	done := startStream(t.Context(), c)
	out.waitFor(t, "ready")
	close(reader.started)
	res, err := awaitStream(t, done)
	if err != nil {
		t.Fatal(err)
	}
	if reader.read <= 64<<10 {
		t.Fatalf("the test Reader supplied only %d bytes; need more than a pipe holds", reader.read)
	}
	if res.StdinBytes <= 0 || res.StdinBytes >= int64(reader.read) {
		t.Fatalf("counted %d bytes after reading %d; want only successful partial pipe writes", res.StdinBytes, reader.read)
	}
}

func TestStreamDrainDeadlineReportsAnEscapedPipeHolder(t *testing.T) {
	out := newLines()
	c := helper(t, "escape")
	c.Stdout, c.Grace = out, 50*time.Millisecond
	done := startStream(t.Context(), c)
	leader := pidOf(t, out.waitFor(t, "pid "))
	escaped := pidOf(t, out.waitFor(t, "escaped "))
	t.Cleanup(func() {
		if err := syscall.Kill(escaped, syscall.SIGKILL); err != nil && !errors.Is(err, syscall.ESRCH) {
			t.Errorf("kill escaped child: %v", err)
		}
	})
	_, err := awaitStream(t, done)
	if !errors.Is(err, proc.ErrStreamDrain) {
		t.Fatalf("got %v, want ErrStreamDrain for the escaped pipe holder", err)
	}
	assertReaped(t, leader)
	// The escaped process is deliberately not asserted dead: leaving the group puts it outside Stream's guarantee.
}

func TestLineCollectionDoesNotDependOnWriteBoundaries(t *testing.T) {
	out := newLines()
	for _, fragment := range []string{"pid 12", "34\nrea", "dy\n"} {
		if _, err := out.Write([]byte(fragment)); err != nil {
			t.Fatal(err)
		}
	}
	if got := pidOf(t, out.waitFor(t, "pid ")); got != 1234 {
		t.Fatalf("pid %d", got)
	}
	out.waitFor(t, "ready")
}
