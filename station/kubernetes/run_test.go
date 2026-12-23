package kubernetes

import (
	"archive/tar"
	"bytes"
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/station/agent"
)

// syncBuf is a buffer two goroutines may write and read.
type syncBuf struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (s *syncBuf) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuf) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

func TestAStepsWorkspaceGoesInAndTheWorkspaceItLeftComesBack(t *testing.T) {
	host := newFakeHost(t)
	e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
	s := stepOf(t, "echo hi > /workspace/out.txt", "rm /workspace/gone.txt")
	if err := os.MkdirAll(filepath.Join(s.Workspace, "src", "deep"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Workspace, "src", "deep", "main.go"), []byte("package main\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(s.Workspace, "gone.txt"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	host.script = func(context.Context, io.Writer, io.Writer) (int, error) {
		// The step's own work: it writes a file into the pod's workspace and removes one. The fake runs it on the directory the helper fills.
		if err := os.WriteFile(filepath.Join(host.mapped("/workspace"), "out.txt"), []byte("hi\n"), 0o600); err != nil {
			return 1, err
		}
		return 0, os.Remove(filepath.Join(host.mapped("/workspace"), "gone.txt"))
	}
	out, err := e.Run(context.Background(), io.Discard, io.Discard, s)
	if err != nil {
		t.Fatal(err)
	}
	if out.Exit != 0 || out.TimedOut || out.OOM {
		t.Fatalf("outcome %+v: want a clean exit", out)
	}
	if got, err := os.ReadFile(filepath.Join(s.Workspace, "out.txt")); err != nil || string(got) != "hi\n" {
		t.Errorf("the file the step wrote is %q (%v): want it copied back", got, err)
	}
	if got, err := os.ReadFile(filepath.Join(s.Workspace, "src", "deep", "main.go")); err != nil || string(got) != "package main\n" {
		t.Errorf("the source did not come back: %q (%v)", got, err)
	}
	if _, err := os.Stat(filepath.Join(s.Workspace, "gone.txt")); !os.IsNotExist(err) {
		t.Errorf("a file the step removed is still on the Station: %v", err)
	}
}

func TestTheEnvironmentAndScriptAreFilesInThePodNotInTheSpec(t *testing.T) {
	host := newFakeHost(t)
	e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
	s := stepOf(t, "echo $GREETING", "echo done")
	if _, err := e.Run(context.Background(), io.Discard, io.Discard, s); err != nil {
		t.Fatal(err)
	}
	env, err := os.ReadFile(filepath.Join(host.root, "lw", "step", "env"))
	if err != nil {
		t.Fatal(err)
	}
	if want := "export GREETING='hello there'\nexport QUOTE='it'\\''s'\n"; string(env) != want {
		t.Errorf("env file %q: want %q", env, want)
	}
	script, err := os.ReadFile(filepath.Join(host.root, "lw", "step", "script"))
	if err != nil || string(script) != "echo $GREETING\necho done\n" {
		t.Errorf("script %q (%v): want the commands, one a line", script, err)
	}
	for _, c := range host.commands() {
		if strings.Contains(strings.Join(c, " "), "hello there") {
			t.Errorf("a step's value reached a command line: %v", c)
		}
	}
}

func TestTheStepsOutputComesFromTheExecStream(t *testing.T) {
	host := newFakeHost(t)
	e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
	host.script = func(_ context.Context, stdout, stderr io.Writer) (int, error) {
		if _, err := io.WriteString(stdout, "to stdout\n"); err != nil {
			return 1, err
		}
		_, err := io.WriteString(stderr, "to stderr\n")
		return 0, err
	}
	var stdout, stderr syncBuf
	if _, err := e.Run(context.Background(), &stdout, &stderr, stepOf(t, "true")); err != nil {
		t.Fatal(err)
	}
	if stdout.String() != "to stdout\n" || stderr.String() != "to stderr\n" {
		t.Errorf("stdout %q, stderr %q: want each stream where it was written", stdout.String(), stderr.String())
	}
}

func TestTheExitStatusIsTheOutcome(t *testing.T) {
	host := newFakeHost(t)
	e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
	host.script = func(context.Context, io.Writer, io.Writer) (int, error) { return 3, nil }
	out, err := e.Run(context.Background(), io.Discard, io.Discard, stepOf(t, "exit 3"))
	if err != nil {
		t.Fatal(err)
	}
	if out.Exit != 3 || out.OOM || out.TimedOut {
		t.Errorf("outcome %+v: want exit 3 and nothing else", out)
	}
}

func TestAKillForMemoryIsOutOfMemoryWithANote(t *testing.T) {
	host := newFakeHost(t)
	client := fakeCluster(runningStatus)
	oom := &atomic.Bool{}
	recordOOMKill(client, oom)
	e, _, _ := testExecutor(t, client, host, nil)
	host.script = func(context.Context, io.Writer, io.Writer) (int, error) {
		oom.Store(true)
		return 137, nil
	}
	var stderr syncBuf
	out, err := e.Run(context.Background(), io.Discard, &stderr, stepOf(t, "true"))
	if err != nil {
		t.Fatal(err)
	}
	if !out.OOM || out.TimedOut || out.Exit != 137 {
		t.Errorf("outcome %+v: want out of memory at exit 137, not timed out", out)
	}
	if !strings.Contains(stderr.String(), "memory") {
		t.Errorf("the reason is not in the step's output: %q", stderr.String())
	}
}

// TestAnUnrecordedExit137IsAKilledStepNotOutOfMemory checks that exit status 137 alone is not out of memory: the container records no
// OOM kill, so the step is a killed step, with no note about memory.
func TestAnUnrecordedExit137IsAKilledStepNotOutOfMemory(t *testing.T) {
	host := newFakeHost(t)
	e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
	host.script = func(context.Context, io.Writer, io.Writer) (int, error) { return 137, nil }
	var stderr syncBuf
	out, err := e.Run(context.Background(), io.Discard, &stderr, stepOf(t, "true"))
	if err != nil {
		t.Fatal(err)
	}
	if out.OOM || out.TimedOut || out.Exit != 137 {
		t.Errorf("outcome %+v: want exit 137, neither out of memory nor timed out", out)
	}
	if strings.Contains(stderr.String(), "memory") {
		t.Errorf("a note about memory for an unrecorded kill: %q", stderr.String())
	}
}

// TestAStreamThatBreaksAfterAnOOMKillIsOutOfMemory checks that when the exec stream breaks and the container records an OOM kill, the step
// is out of memory and the run is not an error; and that a broken stream with no recorded kill is an error.
func TestAStreamThatBreaksAfterAnOOMKillIsOutOfMemory(t *testing.T) {
	for _, killed := range []bool{true, false} {
		host := newFakeHost(t)
		client := fakeCluster(runningStatus)
		oom := &atomic.Bool{}
		recordOOMKill(client, oom)
		e, _, _ := testExecutor(t, client, host, nil)
		host.script = func(context.Context, io.Writer, io.Writer) (int, error) {
			if killed {
				oom.Store(true)
			}
			return 0, errors.New("the stream broke")
		}
		out, err := e.Run(context.Background(), io.Discard, io.Discard, stepOf(t, "true"))
		if killed && (err != nil || !out.OOM || out.Exit != 137) {
			t.Errorf("a stream that broke after an OOM kill: outcome %+v, err %v: want out of memory at 137, no error", out, err)
		}
		if !killed && err == nil {
			t.Errorf("a stream that broke with no recorded kill reported no error (%+v)", out)
		}
	}
}

// stoppedByItsTimeout runs a step whose script is the one given, which waits for the signals of the host, to its timeout, and returns
// what Run returned and the signals the executor sent. The step's timeout and the stop grace run on real time, which a starved
// machine can spend before the script starts, so the run is in a bubble: there time moves only when every goroutine waits, and the
// timeout comes after the script is running and waiting for a signal.
func stoppedByItsTimeout(t *testing.T, command string, script func(host *fakeHost) func(context.Context, io.Writer, io.Writer) (int, error)) (out agent.Outcome, signals []string, err error) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		host := newFakeHost(t)
		e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
		host.script = script(host)
		s := stepOf(t, command)
		s.Timeout = 30 * time.Millisecond
		out, err = e.Run(context.Background(), io.Discard, io.Discard, s)
		signals = host.signalsSent()
	})
	return out, signals, err
}

func TestAStepThatEndsOnTermIsTimedOutWithoutAKill(t *testing.T) {
	out, got, err := stoppedByItsTimeout(t, "sleep 100", func(host *fakeHost) func(context.Context, io.Writer, io.Writer) (int, error) {
		return func(ctx context.Context, _ io.Writer, _ io.Writer) (int, error) {
			select {
			case <-host.signals:
				return 143, nil
			case <-ctx.Done():
				return -1, ctx.Err()
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !out.TimedOut || out.OOM {
		t.Errorf("outcome %+v: want timed out, not out of memory", out)
	}
	if len(got) != 1 || got[0] != "TERM" {
		t.Errorf("signals %v: want TERM alone", got)
	}
}

func TestAStepThatIgnoresTermIsKilledAfterTheGrace(t *testing.T) {
	out, got, err := stoppedByItsTimeout(t, "trap '' TERM; sleep 100", func(host *fakeHost) func(context.Context, io.Writer, io.Writer) (int, error) {
		return func(ctx context.Context, _ io.Writer, _ io.Writer) (int, error) {
			for {
				select {
				case sig := <-host.signals:
					if sig == "KILL" {
						return 137, nil
					}
				case <-ctx.Done():
					return -1, ctx.Err()
				}
			}
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if !out.TimedOut || out.OOM {
		t.Errorf("outcome %+v: want timed out, and not out of memory though the kill was 137", out)
	}
	if len(got) != 2 || got[0] != "TERM" || got[1] != "KILL" {
		t.Errorf("signals %v: want TERM then KILL", got)
	}
}

func TestACancelledStepIsNotTimedOutNorOutOfMemory(t *testing.T) {
	host := newFakeHost(t)
	e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
	started := make(chan struct{})
	host.script = func(ctx context.Context, _ io.Writer, _ io.Writer) (int, error) {
		close(started)
		select {
		case <-host.signals:
			return 143, nil
		case <-ctx.Done():
			return -1, ctx.Err()
		}
	}
	type result struct {
		out agent.Outcome
		err error
	}
	done := make(chan result, 1)
	task := spawnRun(e, stepOf(t, "sleep 100"), func(out agent.Outcome, err error) { done <- result{out, err} })
	<-started
	e.Cancel("the Station is stopping")
	r := <-done
	if err := task.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r.err != nil {
		t.Fatal(r.err)
	}
	if r.out.TimedOut || r.out.OOM {
		t.Errorf("outcome %+v: a cancel is neither a timeout nor out of memory", r.out)
	}
}

func TestAStepThatIsStoppedGetsTermAndIsCanceled(t *testing.T) {
	host := newFakeHost(t)
	e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
	stop := make(chan struct{})
	var got []string
	host.script = func(ctx context.Context, _ io.Writer, _ io.Writer) (int, error) {
		close(stop)
		select {
		case sig := <-host.signals:
			got = append(got, sig)
			return 143, nil
		case <-ctx.Done():
			return -1, ctx.Err()
		}
	}
	s := stepOf(t, "sleep 100")
	s.Stop = stop
	out, err := e.Run(t.Context(), io.Discard, io.Discard, s)
	if err != nil || !out.Canceled || out.TimedOut || out.OOM || len(got) != 1 || got[0] != "TERM" {
		t.Errorf("outcome %+v, %v, signals %v: want canceled after TERM alone", out, err, got)
	}
}

// stopsWith runs a step that is stopped as soon as its script runs. The script ends with the status given: at once when the stop is known, or
// when it was sent a signal.
func stopsWith(t *testing.T, status int, onSignal bool, command int, log io.Writer) (out agent.Outcome) {
	t.Helper()
	synctest.Test(t, func(t *testing.T) {
		host := newFakeHost(t)
		host.signalStatus = command
		e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, func(cfg *Config) { cfg.Log = slog.New(slog.NewTextHandler(log, nil)) })
		stop := make(chan struct{})
		host.script = func(ctx context.Context, _ io.Writer, _ io.Writer) (int, error) {
			close(stop)
			if !onSignal {
				synctest.Wait()
				return status, nil
			}
			select {
			case <-host.signals:
				return status, nil
			case <-ctx.Done():
				return oomStatus, nil
			}
		}
		s := stepOf(t, "deploy")
		s.Stop = stop
		var err error
		if out, err = e.Run(t.Context(), io.Discard, io.Discard, s); err != nil {
			t.Error(err)
		}
	})
	return out
}

// A step that ended before the TERM could reach it keeps its own result, whatever was asked for meanwhile. One that ended after it is
// canceled, with the status it ended with, also when that is zero.
func TestAStepIsCanceledOnlyWhenItEndedAfterItWasAsked(t *testing.T) {
	for name, c := range map[string]struct {
		status   int
		onSignal bool
		command  int
		want     agent.Outcome
	}{
		"ended with 0 before":            {0, false, nobodyLeft, agent.Outcome{}},
		"ended with 2 before":            {2, false, nobodyLeft, agent.Outcome{Exit: 2}},
		"ended with 0 after it was told": {0, true, 0, agent.Outcome{Canceled: true}},
		"ended with 2 after it was told": {2, true, 0, agent.Outcome{Exit: 2, Canceled: true}},
	} {
		t.Run(name, func(t *testing.T) {
			if out := stopsWith(t, c.status, c.onSignal, c.command, io.Discard); out != c.want {
				t.Errorf("outcome %+v, want %+v", out, c.want)
			}
		})
	}
}

// A signal whose command fails in the pod is told in the Station's log, with what it said.
func TestAStepThatCouldNotBeAskedToEndIsToldInTheLog(t *testing.T) {
	var log bytes.Buffer
	if out := stopsWith(t, 0, true, 2, &log); !out.Canceled {
		t.Errorf("outcome %+v, want canceled", out)
	}
	if got := log.String(); !strings.Contains(got, "could not be asked to end") || !strings.Contains(got, "kill: a refusal") {
		t.Errorf("the Station's log: %q", got)
	}
}

func TestACancelWhileThePodStartsIsAnError(t *testing.T) {
	pending := func(*corev1.Pod) corev1.PodStatus { return corev1.PodStatus{Phase: corev1.PodPending} }
	client := fakeCluster(pending)
	created := make(chan struct{}, 1)
	client.PrependReactor("create", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
		created <- struct{}{}
		return false, nil, nil
	})
	e, _, _ := testExecutor(t, client, newFakeHost(t), nil)
	done := make(chan error, 1)
	task := spawnRun(e, stepOf(t, "true"), func(_ agent.Outcome, err error) { done <- err })
	<-created
	e.Cancel("stop")
	if err := <-done; !errors.Is(err, ErrCancelled) {
		t.Errorf("err %v: want ErrCancelled", err)
	}
	if err := task.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
}

// spawnRun runs a step on its own task and hands its outcome to done. The caller waits for the task.
func spawnRun(e *Executor, s agent.Step, done func(agent.Outcome, error)) *spawn.Task {
	return spawn.Go(context.Background(), "test run", func(ctx context.Context) error {
		out, err := e.Run(ctx, io.Discard, io.Discard, s)
		done(out, err)
		return nil
	})
}

func TestAnImageThatCannotBePulledNamesImagePullBackOff(t *testing.T) {
	backoff := func(pod *corev1.Pod) corev1.PodStatus {
		return corev1.PodStatus{Phase: corev1.PodPending, ContainerStatuses: []corev1.ContainerStatus{{
			Name: stepContainer, Image: pod.Spec.Containers[0].Image,
			State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ImagePullBackOff", Message: "back-off pulling image"}},
		}}}
	}
	e, _, _ := testExecutor(t, fakeCluster(backoff), newFakeHost(t), nil)
	_, err := e.Run(context.Background(), io.Discard, io.Discard, stepOf(t, "true"))
	var se *StartError
	if !errors.As(err, &se) || !strings.Contains(se.Reason, "ImagePullBackOff") {
		t.Errorf("err %v: want ErrCannotStart naming ImagePullBackOff", err)
	}
}

func TestEveryPodIsRemovedWhenItsStepEnds(t *testing.T) {
	host := newFakeHost(t)
	client := fakeCluster(runningStatus)
	e, _, _ := testExecutor(t, client, host, nil)
	if _, err := e.Run(context.Background(), io.Discard, io.Discard, stepOf(t, "true")); err != nil {
		t.Fatal(err)
	}
	list, err := client.CoreV1().Pods("launch").List(context.Background(), metav1.ListOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if len(list.Items) != 0 {
		t.Errorf("%d pods are left after the step: want none", len(list.Items))
	}
}

// TestAStepTheStationEndsHasNoResult: a pod the Station removes as it stops ends its step with 137 or with a broken stream. Neither says anything of
// the step.
func TestAStepTheStationEndsHasNoResult(t *testing.T) {
	for name, broken := range map[string]error{"killed": nil, "a stream that breaks": errors.New("the stream broke")} {
		t.Run(name, func(t *testing.T) {
			host, client := newFakeHost(t), fakeCluster(runningStatus)
			started, removed := make(chan struct{}), make(chan struct{})
			gone := sync.OnceFunc(func() { close(removed) })
			client.PrependReactor("delete", "pods", func(k8stesting.Action) (bool, runtime.Object, error) { gone(); return false, nil, nil })
			host.script = func(ctx context.Context, _, _ io.Writer) (int, error) {
				close(started)
				select {
				case <-removed:
					return oomStatus, broken
				case <-ctx.Done():
					return -1, ctx.Err()
				}
			}
			e, _, _ := testExecutor(t, client, host, nil)
			h := agent.NewStepHandler(e, func(agent.Work) (agent.Step, error) { return stepOf(t, "sleep 100"), nil }, t.TempDir(), filepath.Join(t.TempDir(), "logs"))
			h.Ran = func(_ agent.Work, res agent.Result) { t.Errorf("it has the result %+v", res) }
			done := make(chan error, 1)
			task := spawn.Go(t.Context(), "the step", func(ctx context.Context) error {
				_, err := h.Handle(ctx, agent.Work{Item: uuid.New(), Subject: uuid.New(), Kind: "test.step", Fence: 1, Attempt: 1})
				done <- err
				return nil
			})
			<-started
			if err := h.StopAll(t.Context()); err != nil {
				t.Fatal(err)
			}
			if err := <-done; !errors.Is(err, agent.ErrStopping) {
				t.Errorf("the step ended with %v, want ErrStopping", err)
			}
			if err := task.Wait(t.Context()); err != nil {
				t.Fatal(err)
			}
		})
	}
}

// TestTheLogOfAKubernetesStepHidesItsSecrets runs a step through the agent's handler, which writes the log: the step prints its secret
// on both streams, and the log holds *** where the secret was.
func TestTheLogOfAKubernetesStepHidesItsSecrets(t *testing.T) {
	const secret = "test-only-not-a-secret"
	host := newFakeHost(t)
	e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
	host.script = func(_ context.Context, stdout, stderr io.Writer) (int, error) {
		if _, err := io.WriteString(stdout, "out "+secret+"\n"); err != nil {
			return 1, err
		}
		_, err := io.WriteString(stderr, "err "+secret+"\n")
		return 0, err
	}
	logs := filepath.Join(t.TempDir(), "logs")
	if err := os.MkdirAll(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	plan := func(agent.Work) (agent.Step, error) {
		s := stepOf(t, "echo $TOKEN")
		s.Env = append(s.Env, "TOKEN="+secret)
		s.Secrets = []string{secret}
		return s, nil
	}
	h := agent.NewStepHandler(e, plan, t.TempDir(), logs)
	w := agent.Work{Item: uuid.New(), Subject: uuid.New(), Kind: "test.step", Fence: 1, Attempt: 1}
	if _, err := h.Handle(context.Background(), w); err != nil {
		t.Fatal(err)
	}
	logged, err := fs.ReadFile(os.DirFS(logs), w.Item.String()+".log")
	if err != nil {
		t.Fatal(err)
	}
	// Each stream has a masking writer of its own and holds back the end of its last line, so the lines of the two streams may come out
	// in another order than they were written.
	if strings.Contains(string(logged), secret) || strings.Count(string(logged), "***\n") != 2 || !strings.Contains(string(logged), "out ") || !strings.Contains(string(logged), "err ") {
		t.Errorf("log %q: want the secret masked on both streams", logged)
	}
}

// TestTheFakeClusterWritesOnlyWhereAContainerMounts checks the fake that the run tests use: a container writes into the volumes its pod
// spec mounts, and nowhere else, as the sandbox's read-only root requires.
func TestTheFakeClusterWritesOnlyWhereAContainerMounts(t *testing.T) {
	host := newFakeHost(t)
	client := fakeCluster(runningStatus)
	e, _, _ := testExecutor(t, client, host, nil)
	pod := e.podFor(stepOf(t, "true"), "launchway-fake")
	if _, err := client.CoreV1().Pods("launch").Create(context.Background(), pod, metav1.CreateOptions{}); err != nil {
		t.Fatal(err)
	}
	var empty bytes.Buffer
	if err := writeEntries(&empty, nil); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		container, dir string
		ok             bool
	}{
		{stepContainer, "/workspace", true},
		{stepContainer, homeVolume, true},
		{helperContainer, homeVolume, true},
		{helperContainer, "/tmp", false},
		{helperContainer, "/etc", false},
		{stepContainer, "/usr/local", false},
	}
	for _, c := range cases {
		err := host.exec(context.Background(), "launchway-fake", c.container, []string{"tar", "xf", "-", "-C", c.dir}, bytes.NewReader(empty.Bytes()), io.Discard, io.Discard)
		if (err == nil) != c.ok {
			t.Errorf("%s writes %s: err %v, want ok=%v", c.container, c.dir, err, c.ok)
		}
	}
}

// TestAWorkspaceOverACopyBackLimitFailsTheStep checks that a step whose workspace passes a copy-back limit fails with ErrWorkspaceTooLarge,
// and that the workspace the Station had is kept as it was.
func TestAWorkspaceOverACopyBackLimitFailsTheStep(t *testing.T) {
	cases := map[string]struct {
		mod   func(*Config)
		files int
		size  int
	}{
		"archive bytes":   {func(c *Config) { c.MaxArchiveBytes = 1000 }, 1, 2000},
		"extracted bytes": {func(c *Config) { c.MaxExtractedBytes = 1000 }, 1, 2000},
		"entries":         {func(c *Config) { c.MaxEntries = 2 }, 3, 10},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			host := newFakeHost(t)
			e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, c.mod)
			s := stepOf(t, "true")
			if err := os.WriteFile(filepath.Join(s.Workspace, "kept.txt"), []byte("kept"), 0o600); err != nil {
				t.Fatal(err)
			}
			host.script = func(context.Context, io.Writer, io.Writer) (int, error) {
				for i := range c.files {
					if err := os.WriteFile(filepath.Join(host.mapped("/workspace"), "big"+string(rune('0'+i))), []byte(strings.Repeat("x", c.size)), 0o600); err != nil {
						return 1, err
					}
				}
				return 0, nil
			}
			_, err := e.Run(context.Background(), io.Discard, io.Discard, s)
			if !errors.Is(err, ErrWorkspaceTooLarge) {
				t.Fatalf("err %v: want ErrWorkspaceTooLarge", err)
			}
			if got, err := os.ReadFile(filepath.Join(s.Workspace, "kept.txt")); err != nil || string(got) != "kept" {
				t.Errorf("the Station's workspace is %q (%v): want it kept", got, err)
			}
			if _, err := os.Stat(filepath.Join(s.Workspace, "big0")); !os.IsNotExist(err) {
				t.Errorf("a file of the step was copied back past the limit: %v", err)
			}
		})
	}
}

// TestACancelledStepThatExitsZeroIsNotASuccess checks that a step stopped by a Cancel is cancelled, though its script traps TERM and exits
// with zero.
func TestACancelledStepThatExitsZeroIsNotASuccess(t *testing.T) {
	host := newFakeHost(t)
	e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
	started := make(chan struct{})
	host.script = func(ctx context.Context, _ io.Writer, _ io.Writer) (int, error) {
		close(started)
		select {
		case <-host.signals:
			return 0, nil
		case <-ctx.Done():
			return -1, ctx.Err()
		}
	}
	type result struct {
		out agent.Outcome
		err error
	}
	done := make(chan result, 1)
	task := spawnRun(e, stepOf(t, "trap '' TERM; sleep 100"), func(out agent.Outcome, err error) { done <- result{out, err} })
	<-started
	e.Cancel("the Station is stopping")
	r := <-done
	if err := task.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if r.err != nil {
		t.Fatal(r.err)
	}
	if !r.out.Canceled || r.out.TimedOut {
		t.Errorf("outcome %+v: want canceled, and not timed out", r.out)
	}
}

// TestAFailedCopyBackKeepsTheWorkspaceAndStagesNothing checks that a copy back whose exec fails after the whole archive was read leaves the
// Station's workspace as it was, and no staging directory behind.
func TestAFailedCopyBackKeepsTheWorkspaceAndStagesNothing(t *testing.T) {
	host := newFakeHost(t)
	e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
	e.exec = func(ctx context.Context, pod, container string, cmd []string, stdin io.Reader, stdout, stderr io.Writer) error {
		if len(cmd) > 1 && cmd[1] == "cf" {
			return errors.Join(host.exec(ctx, pod, container, cmd, stdin, stdout, stderr), errors.New("the helper stopped early"))
		}
		return host.exec(ctx, pod, container, cmd, stdin, stdout, stderr)
	}
	s := stepOf(t, "true")
	if err := os.WriteFile(filepath.Join(s.Workspace, "kept.txt"), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	host.script = func(context.Context, io.Writer, io.Writer) (int, error) {
		return 0, os.WriteFile(filepath.Join(host.mapped("/workspace"), "new.txt"), []byte("new"), 0o600)
	}
	if _, err := e.Run(context.Background(), io.Discard, io.Discard, s); err == nil {
		t.Fatal("a copy back that failed reported no error")
	}
	if _, err := os.Stat(filepath.Join(s.Workspace, "new.txt")); !os.IsNotExist(err) {
		t.Errorf("the step's file reached the Station's workspace from a failed copy back: %v", err)
	}
	if got, err := os.ReadFile(filepath.Join(s.Workspace, "kept.txt")); err != nil || string(got) != "kept" {
		t.Errorf("the Station's workspace changed: %q (%v)", got, err)
	}
	entries, err := os.ReadDir(filepath.Dir(s.Workspace))
	if err != nil {
		t.Fatal(err)
	}
	for _, de := range entries {
		if strings.Contains(de.Name(), ".out-") {
			t.Errorf("a staging directory %s was left behind", de.Name())
		}
	}
}

// receiveSetup is an executor whose helper archives what write makes of the stream, and a workspace with one file, in a directory of its
// own. The directory is returned too.
func receiveSetup(t *testing.T, write func(ctx context.Context, w io.Writer) error) (e *Executor, ws, parent string) {
	t.Helper()
	parent = t.TempDir()
	ws = filepath.Join(parent, "ws")
	if err := os.Mkdir(ws, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws, "keep"), []byte("kept"), 0o600); err != nil {
		t.Fatal(err)
	}
	e, _, _ = testExecutor(t, fakeCluster(runningStatus), newFakeHost(t), nil)
	e.exec = func(ctx context.Context, _, _ string, _ []string, _ io.Reader, stdout, _ io.Writer) error {
		return write(ctx, stdout)
	}
	return e, ws, parent
}

// onlyTheWorkspace checks that the workspace still holds its file, and that nothing else lies beside it.
func onlyTheWorkspace(t *testing.T, ws, parent string) {
	t.Helper()
	if got, err := readUnder(ws, "keep"); err != nil || string(got) != "kept" {
		t.Errorf("the workspace changed: %q (%v)", got, err)
	}
	if n := entriesOf(t, parent); n != 1 {
		t.Errorf("%d entries beside the workspace, want only the workspace", n)
	}
}

func TestAStepThatLeavesALinkChainIsRefusedAtTheCopyBack(t *testing.T) {
	e, ws, parent := receiveSetup(t, func(_ context.Context, w io.Writer) error {
		tw := tar.NewWriter(w)
		for _, h := range []*tar.Header{link("x", "."), link("y", "x/..")} {
			if err := tw.WriteHeader(h); err != nil {
				return err
			}
		}
		return tw.Close()
	})
	if err := e.receiveWorkspace(t.Context(), "pod", ws); err == nil {
		t.Error("a link chain that leaves the workspace was handed back")
	}
	onlyTheWorkspace(t, ws, parent)
}

func TestADeepNameInTheCopyBackIsRefusedAndLeavesNoStagingDirectory(t *testing.T) {
	e, ws, parent := receiveSetup(t, func(_ context.Context, w io.Writer) error {
		tw := tar.NewWriter(w)
		if err := tw.WriteHeader(&tar.Header{Name: dirName(100000, 2), Typeflag: tar.TypeDir, Mode: 0o700}); err != nil {
			return err
		}
		return tw.Close()
	})
	if err := e.receiveWorkspace(t.Context(), "pod", ws); err == nil {
		t.Error("a name 100000 levels deep was accepted")
	}
	onlyTheWorkspace(t, ws, parent)
}

func TestACanceledCopyBackLeavesNoStagingDirectory(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	e, ws, parent := receiveSetup(t, func(ctx context.Context, w io.Writer) error {
		tw := tar.NewWriter(w)
		if err := tw.WriteHeader(&tar.Header{Name: "a/b/", Typeflag: tar.TypeDir, Mode: 0o700}); err != nil {
			return err
		}
		if err := tw.Flush(); err != nil {
			return err
		}
		cancel()
		<-ctx.Done()
		return ctx.Err()
	})
	if err := e.receiveWorkspace(ctx, "pod", ws); err == nil {
		t.Error("a canceled copy back reported no error")
	}
	onlyTheWorkspace(t, ws, parent)
}

// TestACopyInRepairsAWorkspaceALostCopyBackLeftMissing checks that a workspace missing beside a set-aside tree, as a copy back that stopped
// between its renames leaves it, is put back before its files are sent to the pod, that the staging and set-aside leftovers are removed,
// and that a sibling of another name is not touched.
func TestACopyInRepairsAWorkspaceALostCopyBackLeftMissing(t *testing.T) {
	parent := t.TempDir()
	ws := filepath.Join(parent, "ws")
	for _, d := range []string{"ws.old-1", "ws.out-2", "ws2.out-3", "other"} {
		if err := os.Mkdir(filepath.Join(parent, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(parent, "ws.old-1", "last"), []byte("last"), 0o600); err != nil {
		t.Fatal(err)
	}
	e, _, _ := testExecutor(t, fakeCluster(runningStatus), newFakeHost(t), nil)
	var sent []byte
	e.exec = func(_ context.Context, _, _ string, _ []string, stdin io.Reader, _, _ io.Writer) error {
		var err error
		sent, err = io.ReadAll(stdin)
		return err
	}
	if err := e.sendWorkspace(t.Context(), "pod", ws); err != nil {
		t.Fatal(err)
	}
	if got, err := readUnder(ws, "last"); err != nil || string(got) != "last" {
		t.Errorf("the workspace was not restored: %q (%v)", got, err)
	}
	if !bytes.Contains(sent, []byte("last")) {
		t.Error("the restored files were not sent to the pod")
	}
	for _, d := range []string{"ws.old-1", "ws.out-2"} {
		if _, err := os.Stat(filepath.Join(parent, d)); err == nil {
			t.Errorf("%s is left beside the workspace", d)
		}
	}
	for _, d := range []string{"ws", "ws2.out-3", "other"} {
		if _, err := os.Stat(filepath.Join(parent, d)); err != nil {
			t.Errorf("%s is gone: %v", d, err)
		}
	}
	// With the workspace there, a set-aside tree is only removed.
	if err := os.Mkdir(filepath.Join(parent, "ws.old-4"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := e.sendWorkspace(t.Context(), "pod", ws); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(parent, "ws.old-4")); err == nil {
		t.Error("a set-aside tree was left beside a workspace that is there")
	}
}

// A step whose work has already ended when Run starts makes no pod: the pod's creation is under the step's context.
func TestAStepCancelledBeforeItsPodIsMadeMakesNoPod(t *testing.T) {
	client := fakeCluster(runningStatus)
	e, _, _ := testExecutor(t, ctxClient{client}, newFakeHost(t), nil)
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := e.Run(ctx, io.Discard, io.Discard, stepOf(t, "true")); !errors.Is(err, context.Canceled) {
		t.Errorf("%v: want the context's own error", err)
	}
	for _, a := range client.Actions() {
		if a.GetVerb() == "create" {
			t.Errorf("a pod was created for work that had ended")
		}
	}
}

// Steps in Kubernetes run strict, so a failed one ends its log with that, or with what the server said made it strict.
func TestAFailedStepSaysItRanStrict(t *testing.T) {
	for said, want := range map[string]string{
		"":                              "this step ran strict, so packages cannot be installed in it: this Station does not give",
		"the step says sandbox: strict": "packages cannot be installed in it: the step says sandbox: strict",
	} {
		for _, code := range []int{0, 1} {
			host := newFakeHost(t)
			e, _, _ := testExecutor(t, fakeCluster(runningStatus), host, nil)
			host.script = func(context.Context, io.Writer, io.Writer) (int, error) { return code, nil }
			s := stepOf(t, "apk add jq")
			s.Strict = said
			var stderr syncBuf
			if _, err := e.Run(context.Background(), io.Discard, &stderr, s); err != nil {
				t.Fatal(err)
			}
			if got := stderr.String(); strings.Contains(got, want) != (code != 0) {
				t.Errorf("exit %d, strict %q: stderr %q", code, said, got)
			}
		}
	}
}
