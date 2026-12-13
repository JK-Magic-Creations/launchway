package proc

import (
	"context"
	"errors"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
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

// makeCommand runs make in a directory whose Makefile has one target with the recipe.
func makeCommand(t *testing.T, recipe string, timeout time.Duration) (Command, string) {
	t.Helper()
	testlib.NeedTool(t, "make")
	dir := testlib.WriteTree(t, map[string]string{"Makefile": "all:\n\t" + recipe + "\n"})
	return Command{Program: "make", Args: []string{"-s"}, Env: []string{"PATH=/usr/bin:/bin"}, Dir: dir, Timeout: timeout}, dir
}

func TestRunLongCapturesOutputAndTheExit(t *testing.T) {
	c, _ := makeCommand(t, "echo out; echo err >&2; exit 3", time.Hour)
	res, err := RunLong(t.Context(), c)
	if err == nil || res.ExitCode == 0 || string(res.Stdout) != "out\n" || !strings.Contains(string(res.Stderr), "err") {
		t.Fatalf("got %+v %v", res, err)
	}
	c, _ = makeCommand(t, "echo fine", time.Hour)
	if res, err := RunLong(t.Context(), c); err != nil || string(res.Stdout) != "fine\n" || res.ExitCode != 0 {
		t.Fatalf("got %+v %v", res, err)
	}
}

// A command that writes much more than a pipe holds to stderr, before it writes anything to stdout and ends, finishes:
// the two pipes are drained at the same time (a server logs to stderr for as long as it runs).
func TestRunLongDrainsBothOutputsAtOnce(t *testing.T) {
	c, _ := makeCommand(t, "head -c 1048576 /dev/zero >&2; echo done", time.Hour)
	res, err := RunLong(t.Context(), c)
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
	res, err := RunLong(t.Context(), c)
	if err != nil || string(res.Stdout) != "started\n" {
		t.Fatalf("got %+v %v", res, err)
	}
	grandchild(t, dir)
}

func TestRunLongKillsTheGroupAtItsDeadline(t *testing.T) {
	c, dir := makeCommand(t, "sleep 600 & echo $$! > pid; sleep 600", 2*time.Second)
	_, err := RunLong(t.Context(), c)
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
	if _, err := RunLong(ctx, c); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v", err)
	}
}
