package proc

import (
	"context"
	"errors"
	"os"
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

// runBounded runs RunLong (with its context already ended when ended is set) and fails the test when it has not
// returned within bound.
func runBounded(t *testing.T, c Command, ended bool) (Result, error) {
	t.Helper()
	return runBoundedWith(t, c, ended, longBounds())
}

// runBoundedWith is runBounded with the given bounds of the output.
func runBoundedWith(t *testing.T, c Command, ended bool, b bounds) (Result, error) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if ended {
		cancel()
	}
	type outcome struct {
		res Result
		err error
	}
	done := make(chan outcome, 1)
	task := spawn.Go(t.Context(), "run the command", func(context.Context) error {
		res, err := runLong(ctx, c, b)
		done <- outcome{res, err}
		return nil
	})
	within, stop := context.WithTimeout(t.Context(), bound)
	defer stop()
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
	res, err := runBounded(t, c, false)
	if err == nil || res.ExitCode == 0 || string(res.Stdout) != "out\n" || !strings.Contains(string(res.Stderr), "err") {
		t.Fatalf("got %+v %v", res, err)
	}
	c, _ = makeCommand(t, "echo fine", time.Hour)
	if res, err := runBounded(t, c, false); err != nil || string(res.Stdout) != "fine\n" || res.ExitCode != 0 {
		t.Fatalf("got %+v %v", res, err)
	}
}

// A command that writes much more than a pipe holds to stderr, before it writes anything to stdout and ends, finishes:
// the two pipes are drained at the same time (a server logs to stderr for as long as it runs).
func TestRunLongDrainsBothOutputsAtOnce(t *testing.T) {
	c, _ := makeCommand(t, "head -c 1048576 /dev/zero >&2; echo done", time.Hour)
	res, err := runBounded(t, c, false)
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
	res, err := runBounded(t, c, false)
	if err != nil || string(res.Stdout) != "started\n" {
		t.Fatalf("got %+v %v", res, err)
	}
	grandchild(t, dir)
}

func TestRunLongKillsTheGroupAtItsDeadline(t *testing.T) {
	c, dir := makeCommand(t, "sleep 600 & echo $$! > pid; sleep 600", 2*time.Second)
	_, err := runBounded(t, c, false)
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
	if _, err := runBounded(t, c, true); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}

// A process that leaves the group (a new session) and keeps the output open is reported once the grace has passed.
func TestRunLongReportsOutputHeldOutsideTheGroup(t *testing.T) {
	testlib.NeedTool(t, "setsid")
	// The new session writes its pid itself, and the recipe waits for it: the group is killed as soon as make ends.
	c, dir := makeCommand(t, "setsid sh -c 'echo $$$$ > pid; exec sleep 600' & while [ ! -s pid ]; do :; done; echo started", time.Hour)
	_, err := runBoundedWith(t, c, false, bounds{output: LongMaxOutput, grace: time.Second})
	pid := grandchild(t, dir)
	if killErr := syscall.Kill(pid, syscall.SIGKILL); killErr != nil && !errors.Is(killErr, syscall.ESRCH) {
		t.Error(killErr)
	}
	if !errors.Is(err, ErrOutputHeld) {
		t.Fatalf("got %v, want ErrOutputHeld", err)
	}
}

// Output beyond the limit is cut to its last part, and the run is an error.
func TestRunLongBoundsItsOutput(t *testing.T) {
	small := bounds{output: 1024, grace: outputGrace}
	c, _ := makeCommand(t, "head -c 100000 /dev/zero; printf end", time.Hour)
	res, err := runBoundedWith(t, c, false, small)
	if !errors.Is(err, ErrOutputLimit) || len(res.Stdout) != 1024 || !strings.HasSuffix(string(res.Stdout), "end") {
		t.Fatalf("%d bytes ending %q, %v; want the last 1024 bytes and ErrOutputLimit", len(res.Stdout), res.Stdout[max(0, len(res.Stdout)-3):], err)
	}
	c, _ = makeCommand(t, "head -c 1024 /dev/zero", time.Hour)
	if res, err = runBoundedWith(t, c, false, small); err != nil || len(res.Stdout) != 1024 {
		t.Fatalf("output at the limit: %d bytes, %v", len(res.Stdout), err)
	}
}

// The command is killed when the process that started it dies (here with SIGKILL, so RunLong itself never kills it).
// The helper below runs RunLong in a process of its own, started by RunLong too; the recipe hands the pid of make, the
// helper's child, back through a FIFO, and the test then kills the helper and waits, through a pidfd, for make to end.
func TestRunLongCommandDiesWithItsStarter(t *testing.T) {
	testlib.NeedTool(t, "make")
	dir := testlib.WriteTree(t, map[string]string{"Makefile": "all:\n\techo $$PPID > fifo; sleep 600\n"})
	if err := syscall.Mkfifo(dir+"/fifo", 0o600); err != nil {
		t.Fatal(err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	helper := spawn.Go(t.Context(), "the helper", func(ctx context.Context) error {
		_, runErr := RunLong(ctx, Command{Program: self, Args: []string{"-test.run=^TestRunLongHelperProcess$"},
			Env: []string{"PATH=/usr/bin:/bin", "PROC_TEST_HELPER_DIR=" + dir}, Timeout: time.Hour})
		return runErr
	})
	pid := readPid(t, dir, "fifo") // blocks until the recipe writes
	// The group of make, when the test fails.
	t.Cleanup(func() {
		if killErr := syscall.Kill(-pid, syscall.SIGKILL); killErr != nil && !errors.Is(killErr, syscall.ESRCH) {
			t.Error(killErr)
		}
	})
	pidfd, err := pidfdOpen(pid)
	if err != nil {
		t.Fatal(err)
	}
	if err = syscall.Kill(readPid(t, dir, "helper"), syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	if err = helper.Wait(t.Context()); err == nil {
		t.Error("the helper was not killed")
	}
	if !exitsWithin(t, pidfd, bound) {
		t.Fatalf("the command (pid %d) outlived the process that started it by %v", pid, bound)
	}
}

// readPid reads a process id from a file (or a FIFO) of dir.
func readPid(t *testing.T, dir, name string) int {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	text, err := root.ReadFile(name)
	if err = errors.Join(err, root.Close()); err != nil {
		t.Fatal(err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(text)))
	if err != nil {
		t.Fatalf("no pid in %s: %q", name, text)
	}
	return pid
}

// TestRunLongHelperProcess is the starter of TestRunLongCommandDiesWithItsStarter; run alone it does nothing. It
// writes its own pid, then runs the recipe until it is killed.
func TestRunLongHelperProcess(t *testing.T) {
	dir := os.Getenv("PROC_TEST_HELPER_DIR")
	if dir == "" {
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	err = errors.Join(root.WriteFile("helper", []byte(strconv.Itoa(os.Getpid())), 0o600), root.Close())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = RunLong(t.Context(), Command{Program: "make", Args: []string{"-s"}, Env: []string{"PATH=/usr/bin:/bin"}, Dir: dir, Timeout: time.Hour}); err != nil {
		t.Fatal(err)
	}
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
	ep, err := syscall.EpollCreate1(syscall.EPOLL_CLOEXEC)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if closeErr := errors.Join(syscall.Close(pidfd), syscall.Close(ep)); closeErr != nil {
			t.Error(closeErr)
		}
	})
	if err = syscall.EpollCtl(ep, syscall.EPOLL_CTL_ADD, pidfd, &syscall.EpollEvent{Events: syscall.EPOLLIN}); err != nil {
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

// Run cannot start a command in a cgroup and says so; RunLong starts it there or not at all: a directory that is not a
// cgroup is refused when the command starts.
func TestACommandStartsInItsCgroupOrNotAtAll(t *testing.T) {
	c, _ := makeCommand(t, "echo started", time.Hour)
	c.Cgroup = t.TempDir()
	if _, err := Run(t.Context(), c); !errors.Is(err, ErrCgroup) {
		t.Fatalf("Run with a cgroup: %v", err)
	}
	res, err := runBounded(t, c, false)
	if err == nil || strings.Contains(string(res.Stdout), "started") {
		t.Fatalf("a command started in a directory that is not a cgroup: %q %v", res.Stdout, err)
	}
}

// RunLong gives the command the files of Files as its descriptors 3, 4 and on, in order; Run refuses them.
func TestRunLongPassesItsFilesFromDescriptorThree(t *testing.T) {
	c, _ := makeCommand(t, "cat /dev/fd/3 /dev/fd/4", time.Hour)
	var files []*os.File
	for _, text := range []string{"three\n", "four\n"} {
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		if _, err = w.WriteString(text); err != nil {
			t.Fatal(err)
		}
		if err = w.Close(); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if err := r.Close(); err != nil {
				t.Error(err)
			}
		})
		files = append(files, r)
	}
	c.Files = files
	if _, err := Run(t.Context(), c); !errors.Is(err, ErrFiles) {
		t.Fatalf("Run with files: %v", err)
	}
	res, err := runBounded(t, c, false)
	if err != nil || string(res.Stdout) != "three\nfour\n" {
		t.Fatalf("got %q %v", res.Stdout, err)
	}
	c.Files, c.NewSession = nil, true
	if _, err := Run(t.Context(), c); !errors.Is(err, ErrSession) {
		t.Errorf("Run with a session of its own: %v", err)
	}
}
