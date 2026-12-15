package proc_test

import (
	"bufio"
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
)

// helperMode names what the test binary does when Stream starts it as a program of its own: a process that prints its
// environment, starts a grandchild, ignores SIGTERM, floods standard error or fails. The tests run it so that every behavior
// under test is a real process, with no shell.
const helperMode = "PROC_STREAM_HELPER"

// TestStreamHelperProcess is not a test of its own: it is the program the other tests start, and it does nothing unless it is asked.
func TestStreamHelperProcess(t *testing.T) {
	mode := os.Getenv(helperMode)
	if mode == "" {
		return
	}
	switch mode {
	case "env":
		for _, kv := range os.Environ() {
			fmt.Println("env", kv)
		}
	case "fail":
		fmt.Fprint(os.Stderr, "boom: it failed")
		os.Exit(3)
	case "flood":
		chunk := []byte(strings.Repeat("x", 1<<20))
		for range 64 {
			if _, err := os.Stderr.Write(chunk); err != nil {
				t.Fatal(err)
			}
		}
		fmt.Println("done")
	case "grandchild":
		announce(t.Context(), t, true)
	case "ignoreterm":
		signal.Ignore(syscall.SIGTERM)
		announce(t.Context(), t, false)
	case "cleanup":
		term := make(chan os.Signal, 1)
		signal.Notify(term, syscall.SIGTERM)
		fmt.Println("ready")
		<-term
		fmt.Println("cleaned up")
	default:
		t.Fatalf("no such helper mode %q", mode)
	}
}

// announce prints the process id of the helper and, with a grandchild, of a process it started in its own group; then it waits for a
// signal that does not come.
func announce(ctx context.Context, t *testing.T, grandchild bool) {
	fmt.Println("pid", os.Getpid())
	child := exec.CommandContext(ctx, "sleep", "600")
	if grandchild {
		if err := child.Start(); err != nil {
			t.Fatal(err)
		}
		fmt.Println("grandchild", child.Process.Pid)
	} else if err := child.Start(); err != nil {
		t.Fatal(err)
	}
	fmt.Println("ready")
	if err := child.Wait(); err != nil {
		t.Fatal(err)
	}
}

// helper is a StreamCommand that runs the helper in a mode.
func helper(t *testing.T, mode string, extra ...string) proc.StreamCommand {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	testlib.NeedTool(t, "sleep")
	env := append([]string{helperMode + "=" + mode, "PATH=/usr/bin:/bin"}, extra...)
	return proc.StreamCommand{Program: self, Args: []string{"-test.run=^TestStreamHelperProcess$"}, Env: env, Timeout: time.Minute, MaxTimeout: time.Hour, Grace: time.Second}
}

// bound is how long a test waits for Stream to return: far longer than any of these commands needs, far shorter than what a
// process left running (sleep 600) would hold it.
const bound = 30 * time.Second

// limit is a channel that closes when a test has waited bound.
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

// stream runs Stream and fails the test when it has not returned within bound.
func stream(ctx context.Context, t *testing.T, c proc.StreamCommand) (proc.StreamResult, error) {
	t.Helper()
	done := make(chan streamOutcome, 1)
	go func() {
		res, err := proc.Stream(ctx, c)
		done <- streamOutcome{res, err}
	}()
	select {
	case o := <-done:
		return o.res, o.err
	case <-limit(t):
		t.Fatalf("Stream did not return within %v", bound)
		return proc.StreamResult{}, nil
	}
}

// lines collects what the process prints, line by line, and tells a channel about each.
type lines struct {
	mu   sync.Mutex
	text strings.Builder
	seen chan string
}

func newLines() *lines { return &lines{seen: make(chan string, 64)} }

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	l.text.Write(p)
	l.mu.Unlock()
	sc := bufio.NewScanner(strings.NewReader(string(p)))
	for sc.Scan() {
		select {
		case l.seen <- sc.Text():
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

// waitFor blocks until the process has printed a line that starts with prefix and returns what follows it.
func (l *lines) waitFor(t *testing.T, prefix string) string {
	t.Helper()
	deadline := limit(t)
	for {
		select {
		case line := <-l.seen:
			if rest, ok := strings.CutPrefix(line, prefix); ok {
				return strings.TrimSpace(rest)
			}
		case <-deadline:
			t.Fatalf("the process never printed %q; it printed %q", prefix, l.String())
			return ""
		}
	}
}

// alive says whether a process still runs: a zombie, which only waits for its parent to collect it, is not running.
func alive(pid int) bool {
	data, err := os.ReadFile("/proc/" + strconv.Itoa(pid) + "/stat")
	if err != nil {
		return false
	}
	_, after, _ := strings.Cut(string(data), ") ")
	return !strings.HasPrefix(after, "Z")
}

// exists says whether a process is anywhere in the process table, a zombie included.
func exists(pid int) bool {
	_, err := os.Stat("/proc/" + strconv.Itoa(pid))
	return err == nil
}

func pidOf(t *testing.T, s string) int {
	t.Helper()
	pid, err := strconv.Atoi(s)
	if err != nil || pid <= 1 {
		t.Fatalf("no process id in %q: %v", s, err)
	}
	return pid
}

// pattern is a reader of n bytes that are never held: it fills each buffer it is given, and hashes what it gave.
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
		p.next++ // a byte wraps: the pattern repeats every 256 bytes
	}
	p.left -= int64(n)
	p.sum.Write(b[:n])
	return n, nil
}

// heapPeak is a writer that hashes what it is given and notes the highest the heap was while it was written.
type heapPeak struct {
	sum  hash.Hash
	n    int64
	peak uint64
}

func (h *heapPeak) Write(b []byte) (int, error) {
	h.sum.Write(b)
	before := h.n
	h.n += int64(len(b))
	if before>>22 != h.n>>22 { // every 4 MiB
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		h.peak = max(h.peak, m.HeapInuse)
	}
	return len(b), nil
}

func TestStreamMovesAHundredMebibytesThroughCatInBoundedMemory(t *testing.T) {
	cat := testlib.NeedTool(t, "cat")
	const size = 100 << 20
	in := &pattern{left: size, sum: sha256.New()}
	out := &heapPeak{sum: sha256.New()}
	var before runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	res, err := stream(t.Context(), t, proc.StreamCommand{Program: cat, Env: []string{}, Stdin: in, Stdout: out, Timeout: time.Minute, MaxTimeout: time.Hour})
	if err != nil {
		t.Fatalf("%v (stderr %q)", err, res.Stderr)
	}
	if res.StdinBytes != size || res.StdoutBytes != size || out.n != size {
		t.Fatalf("%d bytes in, %d out, %d written, want %d", res.StdinBytes, res.StdoutBytes, out.n, size)
	}
	if string(in.sum.Sum(nil)) != string(out.sum.Sum(nil)) {
		t.Fatal("what came out is not what went in")
	}
	if out.peak > before.HeapInuse+32<<20 {
		t.Fatalf("the heap grew by %d MiB while 100 MiB went through: the stream is being held", (out.peak-before.HeapInuse)>>20)
	}
}

func TestStreamCancelKillsTheWholeGroupIncludingAGrandchild(t *testing.T) {
	out := newLines()
	c := helper(t, "grandchild")
	c.Stdout = out
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	type result struct {
		res proc.StreamResult
		err error
	}
	done := make(chan result, 1)
	go func() {
		res, err := proc.Stream(ctx, c)
		done <- result{res, err}
	}()
	leader := pidOf(t, out.waitFor(t, "pid "))
	child := pidOf(t, out.waitFor(t, "grandchild "))
	out.waitFor(t, "ready")
	if !alive(leader) || !alive(child) {
		t.Fatal("the process and its grandchild were not both running before the cancel")
	}
	cancel()
	var r result
	select {
	case r = <-done:
	case <-limit(t):
		t.Fatal("Stream did not return after its context was cancelled")
	}
	if !errors.Is(r.err, context.Canceled) {
		t.Fatalf("the error is %v, want the context's", r.err)
	}
	if alive(child) {
		t.Error("the grandchild still runs after the cancel")
	}
	if exists(leader) {
		t.Error("the process was not waited for: it is still in the process table")
	}
}

func TestStreamKeepsTheStartOfAStderrFloodAndCountsTheRest(t *testing.T) {
	c := helper(t, "flood")
	c.StderrKeep = 1 << 10
	out := newLines()
	c.Stdout = out
	var before runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	res, err := stream(t.Context(), t, c)
	if err != nil {
		t.Fatalf("%v (stderr %.100q)", err, res.Stderr)
	}
	// The test binary may add a line of its own to standard error; the helper wrote 64 MiB.
	total := int64(len(res.Stderr)) + res.StderrDropped
	if len(res.Stderr) != 1<<10 || total < 64<<20 || total > 64<<20+4<<10 {
		t.Fatalf("kept %d bytes and dropped %d of 64 MiB", len(res.Stderr), res.StderrDropped)
	}
	if !strings.Contains(out.String(), "done") {
		t.Fatalf("the process did not finish: %q", out.String())
	}
	var after runtime.MemStats
	runtime.ReadMemStats(&after)
	if after.HeapInuse > before.HeapInuse+16<<20 {
		t.Fatalf("the heap grew by %d MiB while 64 MiB of standard error went by", (after.HeapInuse-before.HeapInuse)>>20)
	}
}

func TestStreamKillsAProcessAtItsDeadline(t *testing.T) {
	out := newLines()
	c := helper(t, "grandchild")
	c.Stdout, c.Timeout, c.Grace = out, 500*time.Millisecond, 200*time.Millisecond
	started := time.Now()
	res, err := stream(t.Context(), t, c)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("the error is %v, want the deadline", err)
	}
	if took := time.Since(started); took > 10*time.Second {
		t.Fatalf("a deadline of half a second took %v to end the process", took)
	}
	child := pidOf(t, out.waitFor(t, "grandchild "))
	if alive(child) {
		t.Error("the grandchild still runs after the deadline")
	}
	if res.ExitCode == 0 {
		t.Errorf("a process stopped by its deadline reports exit status %d", res.ExitCode)
	}
}

func TestStreamAsksForAStopFirstAndKillsWhatIgnoresIt(t *testing.T) {
	// A process that handles SIGTERM gets the grace to finish what it was doing...
	out := newLines()
	c := helper(t, "cleanup")
	c.Stdout = out
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		_, err := proc.Stream(ctx, c)
		done <- err
	}()
	out.waitFor(t, "ready")
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("the error is %v", err)
	}
	if !strings.Contains(out.String(), "cleaned up") {
		t.Fatalf("the process was not given the chance to clean up: %q", out.String())
	}
	// ...and one that ignores it is killed when the grace is over, with its grandchild.
	out = newLines()
	c = helper(t, "ignoreterm")
	c.Stdout, c.Grace = out, 300*time.Millisecond
	ctx2, cancel2 := context.WithCancel(t.Context())
	done2 := make(chan error, 1)
	go func() {
		_, err := proc.Stream(ctx2, c)
		done2 <- err
	}()
	leader := pidOf(t, out.waitFor(t, "pid "))
	out.waitFor(t, "ready")
	cancel2()
	select {
	case err := <-done2:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("the error is %v", err)
		}
	case <-limit(t):
		t.Fatal("a process that ignores SIGTERM held Stream past its grace")
	}
	if exists(leader) {
		t.Error("the process that ignored SIGTERM was not killed and waited for")
	}
}

// blockedWriter blocks in its first Write until it is released, and records every Write that reaches it.
type blockedWriter struct {
	entered chan struct{}
	release chan struct{}
	mu      sync.Mutex
	writes  int
}

func (b *blockedWriter) Write(p []byte) (int, error) {
	b.mu.Lock()
	b.writes++
	first := b.writes == 1
	b.mu.Unlock()
	if first {
		close(b.entered)
		<-b.release
	}
	return len(p), nil
}

func (b *blockedWriter) count() int {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.writes
}

func TestStreamBlockedWriterDoesNotKeepTheProcessPastCancel(t *testing.T) {
	cat := testlib.NeedTool(t, "cat")
	w := &blockedWriter{entered: make(chan struct{}), release: make(chan struct{})}
	in := &pattern{left: 64 << 20, sum: sha256.New()}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan streamOutcome, 1)
	go func() {
		res, err := proc.Stream(ctx, proc.StreamCommand{Program: cat, Env: []string{}, Stdin: in, Stdout: w, Timeout: time.Minute, MaxTimeout: time.Hour, Grace: 300 * time.Millisecond})
		done <- streamOutcome{res, err}
	}()
	<-w.entered // the writer is blocked, and cat is blocked writing to the full pipe
	cancel()
	var o streamOutcome
	select {
	case o = <-done:
	case <-limit(t):
		t.Fatal("a blocked Writer held Stream past the cancel")
	}
	if !errors.Is(o.err, context.Canceled) || !errors.Is(o.err, proc.ErrStreamHeld) {
		t.Fatalf("the error is %v, want the cancel and ErrStreamHeld", o.err)
	}
	// What the blocked Write was given has been delivered, and nothing after it is: the Writer is the caller's again.
	close(w.release)
	for range 1000 {
		runtime.Gosched()
	}
	if n := w.count(); n != 1 {
		t.Fatalf("%d Writes reached the Writer; only the one that was blocked may", n)
	}
}

// blockedReader blocks in its first Read until it is released.
type blockedReader struct {
	entered chan struct{}
	release chan struct{}
}

func (b *blockedReader) Read([]byte) (int, error) {
	close(b.entered)
	<-b.release
	return 0, io.EOF
}

func TestStreamBlockedReaderDoesNotKeepTheProcessPastCancel(t *testing.T) {
	cat := testlib.NeedTool(t, "cat")
	r := &blockedReader{entered: make(chan struct{}), release: make(chan struct{})}
	defer close(r.release)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan streamOutcome, 1)
	go func() {
		res, err := proc.Stream(ctx, proc.StreamCommand{Program: cat, Env: []string{}, Stdin: r, Timeout: time.Minute, MaxTimeout: time.Hour, Grace: 300 * time.Millisecond})
		done <- streamOutcome{res, err}
	}()
	<-r.entered
	cancel()
	select {
	case o := <-done:
		if !errors.Is(o.err, context.Canceled) || !errors.Is(o.err, proc.ErrStreamHeld) {
			t.Fatalf("the error is %v, want the cancel and ErrStreamHeld", o.err)
		}
	case <-limit(t):
		t.Fatal("a blocked Reader held Stream past the cancel")
	}
}

func TestStreamEnvironmentIsExactlyTheOneGiven(t *testing.T) {
	for _, dir := range []string{"", t.TempDir()} {
		out := newLines()
		c := helper(t, "env", "A=1", "B=two words", "EMPTY=")
		c.Stdout, c.Dir = out, dir
		// The environment of the test process holds variables the process must never see.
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
		// Nothing is added: not PWD for a directory, not a variable of the process that started it.
		want := []string{helperMode + "=env", "PATH=/usr/bin:/bin", "A=1", "B=two words", "EMPTY="}
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Fatalf("with directory %q the process saw\n%q\nwant\n%q", dir, got, want)
		}
	}
}

func TestStreamReportsTheExitStatusAndTheStartOfStandardError(t *testing.T) {
	c := helper(t, "fail")
	res, err := stream(t.Context(), t, c)
	var exit *exec.ExitError
	if !errors.As(err, &exit) || res.ExitCode != 3 || !strings.Contains(string(res.Stderr), "boom: it failed") {
		t.Fatalf("got %+v %v, want exit status 3 with the message", res, err)
	}
}

func TestStreamReportsAFailureOfItsReaderAndKillsOnAFailureOfItsWriter(t *testing.T) {
	cat := testlib.NeedTool(t, "cat")
	readFailed := errors.New("the client went away")
	in := io.MultiReader(strings.NewReader("some input"), &failingReader{err: readFailed})
	res, err := stream(t.Context(), t, proc.StreamCommand{Program: cat, Env: []string{}, Stdin: in, Stdout: io.Discard, Timeout: time.Minute, MaxTimeout: time.Hour})
	if !errors.Is(err, proc.ErrStdinFailed) || !errors.Is(err, readFailed) {
		t.Fatalf("a failed Reader was reported as %v", err)
	}
	if res.StdinBytes != int64(len("some input")) {
		t.Fatalf("%d bytes went in", res.StdinBytes)
	}

	// A process that would write for ever is killed when its Writer fails, and the failure is reported.
	writeFailed := errors.New("the connection broke")
	forever := &pattern{left: 1 << 40, sum: sha256.New()}
	start := time.Now()
	_, err = stream(t.Context(), t, proc.StreamCommand{Program: cat, Env: []string{}, Stdin: forever, Stdout: &failingWriter{after: 1 << 20, err: writeFailed},
		Timeout: time.Minute, MaxTimeout: time.Hour, Grace: time.Second})
	if !errors.Is(err, proc.ErrStdoutFailed) || !errors.Is(err, writeFailed) {
		t.Fatalf("a failed Writer was reported as %v", err)
	}
	if time.Since(start) > 20*time.Second {
		t.Fatal("the process was not stopped by a failed Writer")
	}
}

type failingReader struct{ err error }

func (f *failingReader) Read([]byte) (int, error) { return 0, f.err }

type failingWriter struct {
	after int
	err   error
	n     int
}

func (f *failingWriter) Write(p []byte) (int, error) {
	f.n += len(p)
	if f.n > f.after {
		return 0, f.err
	}
	return len(p), nil
}

func TestStreamRefusesAnIncompleteOrUnboundedCommand(t *testing.T) {
	ok := proc.StreamCommand{Program: "/usr/bin/true", Env: []string{}, Timeout: time.Minute, MaxTimeout: time.Hour}
	with := func(f func(*proc.StreamCommand)) proc.StreamCommand {
		c := ok
		f(&c)
		return c
	}
	for name, tc := range map[string]struct {
		c    proc.StreamCommand
		want error
	}{
		"no program":              {with(func(c *proc.StreamCommand) { c.Program = "" }), proc.ErrNoProgram},
		"a relative program":      {with(func(c *proc.StreamCommand) { c.Program = "true" }), proc.ErrNotAbsolute},
		"no environment":          {with(func(c *proc.StreamCommand) { c.Env = nil }), proc.ErrNoEnv},
		"no timeout":              {with(func(c *proc.StreamCommand) { c.Timeout = 0 }), proc.ErrNoStreamTimeout},
		"no maximum":              {with(func(c *proc.StreamCommand) { c.MaxTimeout = 0 }), proc.ErrNoStreamTimeout},
		"a maximum past the ceil": {with(func(c *proc.StreamCommand) { c.MaxTimeout = proc.StreamCeiling + time.Second }), proc.ErrNoStreamTimeout},
		"a timeout past the max":  {with(func(c *proc.StreamCommand) { c.Timeout = 2 * time.Hour }), proc.ErrTimeoutAboveMax},
		"a shell":                 {with(func(c *proc.StreamCommand) { c.Program = "/bin/sh"; c.Args = []string{"-c", "true"} }), proc.ErrShell},
		"an interpreter":          {with(func(c *proc.StreamCommand) { c.Program = "/usr/bin/python3"; c.Args = []string{"-c", "1"} }), proc.ErrShell},
	} {
		if _, err := proc.Stream(t.Context(), tc.c); !errors.Is(err, tc.want) {
			t.Errorf("%s: got %v, want %v", name, err, tc.want)
		}
	}
	if _, err := proc.Stream(t.Context(), with(func(c *proc.StreamCommand) { c.Program = "/nonexistent/program" })); err == nil {
		t.Error("a missing program was accepted")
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
