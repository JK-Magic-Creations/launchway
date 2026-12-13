package proc

import (
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

func TestLongTimeoutIsCutToTheStatedMaximum(t *testing.T) {
	if LongMaxTimeout != 2*time.Hour {
		t.Fatalf("the stated maximum is %v", LongMaxTimeout)
	}
	for in, want := range map[time.Duration]time.Duration{time.Second: time.Second, MaxTimeout: MaxTimeout, 3 * time.Hour: LongMaxTimeout} {
		if got := cutLongTimeout(in); got != want {
			t.Errorf("cutLongTimeout(%v) = %v, want %v", in, got, want)
		}
	}
}

func TestRunLongRefusesWhatRunRefuses(t *testing.T) {
	env := []string{"PATH=/usr/bin:/bin"}
	cases := map[string]struct {
		c    Command
		want error
	}{
		"a shell":                       {Command{Program: "sh", Args: []string{"-c", "true"}, Env: env, Timeout: time.Minute}, ErrShell},
		"an interpreter that runs text": {Command{Program: "python3", Args: []string{"-c", "1"}, Env: env, Timeout: time.Minute}, ErrShell},
		"no environment":                {Command{Program: "true", Timeout: time.Minute}, ErrNoEnv},
		"no timeout":                    {Command{Program: "true", Env: env}, ErrNoTimeout},
		"no program":                    {Command{Env: env, Timeout: time.Minute}, ErrNoProgram},
	}
	for name, c := range cases {
		if _, err := RunLong(t.Context(), c.c); !errors.Is(err, c.want) {
			t.Errorf("%s: got %v, want %v", name, err, c.want)
		}
	}
	if _, err := RunLong(t.Context(), Command{Program: "/nonexistent/program", Env: env, Timeout: time.Minute}); err == nil {
		t.Error("a missing program was accepted")
	}
}

// bound is how long a test waits for RunLong to return: far longer than any of these commands needs, far shorter than
// what a command left running (sleep 600) would hold it. A RunLong that does not return within it fails the test,
// not the test runner's own timeout.
const bound = 30 * time.Second

// runBounded runs RunLong and fails the test when it has not returned within bound.
func runBounded(t *testing.T, ctx context.Context, c Command) (Result, error) {
	t.Helper()
	type outcome struct {
		res Result
		err error
	}
	done := make(chan outcome, 1)
	task := spawn.Go(ctx, "run the command", func(ctx context.Context) error {
		res, err := RunLong(ctx, c)
		done <- outcome{res, err}
		return nil
	})
	within, cancel := context.WithTimeout(t.Context(), bound)
	defer cancel()
	select {
	case o := <-done:
		if err := task.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
		return o.res, o.err
	case <-within.Done():
		t.Fatalf("RunLong did not return within %v", bound)
		return Result{}, nil
	}
}

// makeCommand runs make in a directory whose Makefile has one target with the recipe.
func makeCommand(t *testing.T, recipe string, timeout time.Duration) (Command, string) {
	t.Helper()
	testlib.NeedTool(t, "make")
	dir := testlib.WriteTree(t, map[string]string{"Makefile": "all:\n\t" + recipe + "\n"})
	return Command{Program: "make", Args: []string{"-s"}, Env: []string{"PATH=/usr/bin:/bin"}, Dir: dir, Timeout: timeout}, dir
}

func TestRunLongCapturesOutputAndTheExit(t *testing.T) {
	c, _ := makeCommand(t, "echo out; echo err >&2; exit 3", time.Hour)
	res, err := runBounded(t, t.Context(), c)
	if err == nil || res.ExitCode == 0 || string(res.Stdout) != "out\n" || !strings.Contains(string(res.Stderr), "err") {
		t.Fatalf("got %+v %v", res, err)
	}
	c, _ = makeCommand(t, "echo fine", time.Hour)
	if res, err := runBounded(t, t.Context(), c); err != nil || string(res.Stdout) != "fine\n" || res.ExitCode != 0 {
		t.Fatalf("got %+v %v", res, err)
	}
}

// A command that writes much more than a pipe holds to stderr, before it writes anything to stdout and ends, finishes:
// the two pipes are drained at the same time (a server logs to stderr for as long as it runs).
func TestRunLongDrainsBothOutputsAtOnce(t *testing.T) {
	c, _ := makeCommand(t, "head -c 1048576 /dev/zero >&2; echo done", time.Hour)
	res, err := runBounded(t, t.Context(), c)
	if err != nil || string(res.Stdout) != "done\n" || len(res.Stderr) != 1<<20 {
		t.Fatalf("stdout %q, %d bytes of stderr, %v", res.Stdout, len(res.Stderr), err)
	}
}

// grandchild reads the process id a recipe wrote, proving a process outlived the command's own.
func grandchild(t *testing.T, dir string) int {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	text, err := root.ReadFile("pid")
	if closeErr := root.Close(); err != nil || closeErr != nil {
		t.Fatal(err, closeErr)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(text)))
	if err != nil || pid <= 1 {
		t.Fatalf("no process id: %q %v", text, err)
	}
	return pid
}

func TestRunLongKillsTheGroupWhenTheCommandExits(t *testing.T) {
	// The recipe leaves a process behind that holds the output open for ten minutes. RunLong returns only once every
	// holder of the output has exited, so a clean return proves the group was killed; the deadline is never reached.
	c, dir := makeCommand(t, "sleep 600 & echo $$! > pid; echo started", time.Hour)
	res, err := runBounded(t, t.Context(), c)
	if err != nil || string(res.Stdout) != "started\n" {
		t.Fatalf("got %+v %v", res, err)
	}
	grandchild(t, dir)
}

func TestRunLongKillsTheGroupAtItsDeadline(t *testing.T) {
	c, dir := makeCommand(t, "sleep 600 & echo $$! > pid; sleep 600", 2*time.Second)
	_, err := runBounded(t, t.Context(), c)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("got %v", err)
	}
	if errors.Is(err, ErrOutputHeld) {
		t.Fatalf("a process of the group outlived the deadline and held the output: %v", err)
	}
	grandchild(t, dir)
}

func TestRunLongStopsWhenItsContextEnds(t *testing.T) {
	c, _ := makeCommand(t, "sleep 600", time.Hour)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := runBounded(t, ctx, c); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

// A process that leaves the group (a new session) and keeps the output open is reported once the grace has passed.
func TestRunLongReportsOutputHeldOutsideTheGroup(t *testing.T) {
	testlib.NeedTool(t, "setsid")
	grace := outputGrace
	outputGrace = time.Second
	t.Cleanup(func() { outputGrace = grace })
	// The new session writes its pid itself, and the recipe waits for it: the group is killed as soon as make ends.
	c, dir := makeCommand(t, "setsid sh -c 'echo $$$$ > pid; exec sleep 600' & while [ ! -s pid ]; do :; done; echo started", time.Hour)
	_, err := runBounded(t, t.Context(), c)
	pid := grandchild(t, dir)
	if killErr := syscall.Kill(pid, syscall.SIGKILL); killErr != nil {
		t.Error(killErr)
	}
	if !errors.Is(err, ErrOutputHeld) {
		t.Fatalf("got %v, want ErrOutputHeld", err)
	}
}

// Output beyond the limit is cut to its last part, and the run is an error.
func TestRunLongBoundsItsOutput(t *testing.T) {
	limit := outputLimit
	outputLimit = 1024
	t.Cleanup(func() { outputLimit = limit })
	c, _ := makeCommand(t, "head -c 100000 /dev/zero; printf end", time.Hour)
	res, err := runBounded(t, t.Context(), c)
	if !errors.Is(err, ErrOutputLimit) || len(res.Stdout) != 1024 || !strings.HasSuffix(string(res.Stdout), "end") {
		t.Fatalf("%d bytes ending %q, %v; want the last 1024 bytes and ErrOutputLimit", len(res.Stdout), res.Stdout[max(0, len(res.Stdout)-3):], err)
	}
	c, _ = makeCommand(t, "head -c 1024 /dev/zero", time.Hour)
	if res, err = runBounded(t, t.Context(), c); err != nil || len(res.Stdout) != 1024 {
		t.Fatalf("output at the limit: %d bytes, %v", len(res.Stdout), err)
	}
}

// The command is killed when the process that started it dies (here with SIGKILL, so RunLong itself never kills it).
// The helper below runs RunLong in a process of its own; the recipe hands the pid of make, RunLong's child, back
// through a FIFO, and the test then kills the helper and waits, through a pidfd, for make to end.
func TestRunLongCommandDiesWithItsStarter(t *testing.T) {
	testlib.NeedTool(t, "make")
	dir := testlib.WriteTree(t, map[string]string{"Makefile": "all:\n\techo $$PPID > fifo; sleep 600\n"})
	if err := syscall.Mkfifo(dir+"/fifo", 0o600); err != nil {
		t.Fatal(err)
	}
	helper := exec.CommandContext(t.Context(), os.Args[0], "-test.run=^TestRunLongHelperProcess$")
	helper.Env = append(os.Environ(), "PROC_TEST_HELPER_DIR="+dir)
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	fifo, err := os.OpenFile(dir+"/fifo", os.O_RDONLY, 0) // blocks until the recipe writes
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(fifo)
	if err = errors.Join(err, fifo.Close()); err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(text)))
	if err != nil {
		t.Fatalf("no pid: %q", text)
	}
	t.Cleanup(func() { _ = syscall.Kill(-pid, syscall.SIGKILL) }) // the group, when the test fails
	pidfd, err := pidfdOpen(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err := helper.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	_ = helper.Wait() // killed: the error says so
	if !exitsWithin(t, pidfd, bound) {
		t.Fatalf("the command (pid %d) outlived the process that started it by %v", pid, bound)
	}
}

// TestRunLongHelperProcess is the starter of TestRunLongCommandDiesWithItsStarter; run alone it does nothing.
func TestRunLongHelperProcess(t *testing.T) {
	dir := os.Getenv("PROC_TEST_HELPER_DIR")
	if dir == "" {
		return
	}
	_, _ = RunLong(t.Context(), Command{Program: "make", Args: []string{"-s"}, Env: []string{"PATH=/usr/bin:/bin"}, Dir: dir, Timeout: time.Hour})
}

func pidfdOpen(pid int) (int, error) {
	fd, _, errno := syscall.Syscall(sysPidfdOpen, uintptr(pid), 0, 0)
	if errno != 0 {
		return -1, errno
	}
	return int(fd), nil
}

// sysPidfdOpen is pidfd_open(2), the same number on every Linux architecture.
const sysPidfdOpen = 434

// exitsWithin waits for the process of a pidfd to exit (the pidfd becomes readable), at most d.
func exitsWithin(t *testing.T, pidfd int, d time.Duration) bool {
	t.Helper()
	defer func() { _ = syscall.Close(pidfd) }()
	ep, err := syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = syscall.Close(ep) }()
	if err = syscall.EpollCtl(ep, syscall.EPOLL_CTL_ADD, pidfd, &syscall.EpollEvent{Events: syscall.EPOLLIN, Fd: int32(pidfd)}); err != nil {
		t.Fatal(err)
	}
	events := make([]syscall.EpollEvent, 1)
	for {
		n, err := syscall.EpollWait(ep, events, int(d.Milliseconds()))
		if errors.Is(err, syscall.EINTR) {
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		return n > 0
	}
}
