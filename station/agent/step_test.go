package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/mask"
)

// fakeExecutor runs no container. Pull gives digest; Run records the step, writes output and gives the outcome and error it was
// given. Run returns when it is cancelled, with exit 137, when block is set.
type fakeExecutor struct {
	mu     sync.Mutex
	digest string
	output string
	errOut string
	// script, if set, is what Run writes in place of output and errOut: it writes to the two streams in the order it likes.
	script func(stdout, stderr io.Writer) error
	// straggler, if set, is written to the step's stdout by Cleanup, after Run returned: output that came too late.
	straggler string
	late      io.Writer
	outcome   Outcome
	runErr    error
	block     bool
	// stopErr is the error of a Run that its Stop ended; pull, if set, is what Pull does.
	stopErr  error
	pull     func(ctx context.Context) error
	cancelCh chan struct{}
	started  chan struct{}
	steps    []Step
	pulled   int
	cleanups []Step
	// cleanErr is the error of each Cleanup; left is what EndLeft was asked for.
	cleanErr error
	left     []string
	// running is the context of the last Run, and forcedLate says a ForceCleanup came when that had ended.
	running    context.Context
	forcedLate bool
	// forced records whether the context of each ForceCleanup had ended when the call was made.
	forced []bool
}

func newFakeExecutor() *fakeExecutor {
	return &fakeExecutor{digest: "sha256:abc", cancelCh: make(chan struct{}), started: make(chan struct{}, 4)}
}

func (f *fakeExecutor) Pull(ctx context.Context, _ string) (string, error) {
	if f.pull != nil {
		if err := f.pull(ctx); err != nil {
			return "", err
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.pulled++
	return f.digest, nil
}

func (f *fakeExecutor) Run(ctx context.Context, stdout, stderr io.Writer, s Step) (Outcome, error) {
	f.mu.Lock()
	f.late, f.running = stdout, ctx
	f.steps = append(f.steps, s)
	f.mu.Unlock()
	if f.script != nil {
		if err := f.script(stdout, stderr); err != nil {
			return Outcome{}, err
		}
		return f.outcome, nil
	}
	if _, err := io.WriteString(stdout, f.output); err != nil {
		return Outcome{}, err
	}
	if _, err := io.WriteString(stderr, f.errOut); err != nil {
		return Outcome{}, err
	}
	if f.runErr != nil {
		return f.outcome, f.runErr
	}
	if f.block {
		f.started <- struct{}{}
		select {
		case <-f.cancelCh:
			return Outcome{Exit: 137}, nil
		case <-s.Stop:
			return Outcome{Exit: 143, Canceled: true}, f.stopErr
		case <-ctx.Done():
			return Outcome{}, ctx.Err()
		}
	}
	return f.outcome, nil
}

func (f *fakeExecutor) Cancel(string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	select {
	case <-f.cancelCh:
	default:
		close(f.cancelCh)
	}
}

// ForceCleanup records the call and ends a running step, as a kill of its container does.
func (f *fakeExecutor) ForceCleanup(ctx context.Context, _ Step) error {
	f.mu.Lock()
	f.forced = append(f.forced, ctx.Err() != nil)
	f.forcedLate = f.forcedLate || f.running != nil && f.running.Err() != nil
	f.mu.Unlock()
	f.Cancel("force")
	return nil
}

func (f *fakeExecutor) Cleanup(_ context.Context, s Step) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.cleanups = append(f.cleanups, s)
	if f.straggler != "" {
		// The error is the writer's refusal, which is what the test is about; the executor of the step would see it as a failed copy.
		if _, err := io.WriteString(f.late, f.straggler); err == nil {
			return errors.New("the late write was taken")
		}
	}
	return f.cleanErr
}

func (f *fakeExecutor) EndLeft(_ context.Context, workspaces string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.left = append(f.left, workspaces)
	return nil
}

// stepHandler makes a handler over the fake executor in an empty work directory of the test's own, as a new Station has.
func stepHandler(t *testing.T, ex Executor) *StepHandler {
	t.Helper()
	dir := t.TempDir()
	logs := filepath.Join(dir, "logs") // not made here: a new Station's work directory is empty
	plan := func(Work) (Step, error) {
		return Step{Image: "docker.io/library/alpine:3.20", Commands: []string{"echo hi"}, Env: []string{"A=1"}}, nil
	}
	return NewStepHandler(ex, plan, filepath.Join(dir, "work"), logs)
}

// TestAStepRunsTheImageAtItsDigestAndReportsIt checks that the step runs the image at the digest Pull resolved, in a workspace of its
// own, that its output lands in the item's log, and that the result carries the digest and the exit status.
func TestAStepRunsTheImageAtItsDigestAndReportsIt(t *testing.T) {
	ex := newFakeExecutor()
	ex.output = "hi\n"
	h := stepHandler(t, ex)
	w := work()
	res, err := h.Handle(t.Context(), w)
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome != "succeeded" || res.Code != "exit_0" || res.Digest != "sha256:abc" {
		t.Fatalf("result = %+v", res)
	}
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if len(ex.steps) != 1 || ex.steps[0].Image != "docker.io/library/alpine@sha256:abc" {
		t.Fatalf("the step ran %+v, want the image at its digest", ex.steps)
	}
	if want := filepath.Join(h.Workspaces, w.Item.String()); ex.steps[0].Workspace != want {
		t.Fatalf("workspace = %q, want %q", ex.steps[0].Workspace, want)
	}
	info, err := os.Stat(ex.steps[0].Workspace)
	if err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("workspace mode = %v, %v; want 0700", info, err)
	}
	logged, err := os.ReadFile(filepath.Join(h.LogDir, w.Item.String()+".log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(logged), "image docker.io/library/alpine@sha256:abc") || !strings.Contains(string(logged), "hi\n") {
		t.Fatalf("log = %q", logged)
	}
}

// TestTheLogHidesTheStepsSecrets checks that a secret the step prints on either stream is masked in the log, and that the step itself
// was given the secret in its environment, unmasked.
func TestTheLogHidesTheStepsSecrets(t *testing.T) {
	const secret = "test-only-not-a-secret"
	ex := newFakeExecutor()
	ex.output = "out " + secret + "\n"
	ex.errOut = "err " + secret + "\n"
	h := stepHandler(t, ex)
	h.Plan = func(Work) (Step, error) {
		return Step{Image: "docker.io/library/alpine:3.20", Commands: []string{"echo $TOKEN"}, Env: []string{"TOKEN=" + secret}, Secrets: []string{secret}}, nil
	}
	w := work()
	if _, err := h.Handle(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	logged, err := os.ReadFile(filepath.Join(h.LogDir, w.Item.String()+".log"))
	if err != nil {
		t.Fatal(err)
	}
	// Each stream has its own writer, and one holds back the last characters of a line (which a wrapped encoding could go on from) until
	// the stream ends, so the two streams' lines need not come out in the order they were written.
	if strings.Contains(string(logged), secret) || strings.Count(string(logged), "***\n") != 2 || !strings.Contains(string(logged), "out ") || !strings.Contains(string(logged), "err ") {
		t.Fatalf("log = %q: want the secret masked on both streams", logged)
	}
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if len(ex.steps) != 1 || ex.steps[0].Env[0] != "TOKEN="+secret {
		t.Fatalf("the step ran with env %v: want the secret in it", ex.steps)
	}
}

// TestASecretPrintedWholeOnOneStreamIsHiddenWhateverTheOtherWritesBetween: the two streams have a masking writer each, so output on one
// stream in the middle of a secret on the other does not stop the secret being found.
func TestASecretPrintedWholeOnOneStreamIsHiddenWhateverTheOtherWritesBetween(t *testing.T) {
	const secret = "test-only-not-a-secret"
	ex := newFakeExecutor()
	ex.script = func(stdout, stderr io.Writer) error {
		for i := 1; i < len(secret); i++ {
			if _, err := io.WriteString(stdout, secret[i-1:i]); err != nil {
				return err
			}
			if _, err := io.WriteString(stderr, "#"); err != nil {
				return err
			}
		}
		_, err := io.WriteString(stdout, secret[len(secret)-1:]+"\n")
		return err
	}
	h := stepHandler(t, ex)
	h.Plan = func(Work) (Step, error) {
		return Step{Image: "docker.io/library/alpine:3.20", Commands: []string{"true"}, Secrets: []string{secret}}, nil
	}
	w := work()
	if _, err := h.Handle(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	logged, err := os.ReadFile(filepath.Join(h.LogDir, w.Item.String()+".log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(logged), "test-only") || !strings.Contains(string(logged), "***") || strings.Count(string(logged), "#") != len(secret)-1 {
		t.Fatalf("log = %q: want the secret hidden and the other stream's text kept", logged)
	}
}

// TestOutputThatArrivesAfterTheLogWasClosedIsDroppedAndSaid: a start of the secret is held when the output ends and is written as
// it is; the rest arrives late, from a copy that outlived the step, and must not be written (that would leave the whole secret in the
// log): it is dropped and the log says so. The commands ended with 0, which is the step's result: they are not to be repeated for it.
func TestOutputThatArrivesAfterTheLogWasClosedIsDroppedAndSaid(t *testing.T) {
	const secret = "test-only-not-a-secret"
	ex := newFakeExecutor()
	ex.output = "x " + secret[:12]
	ex.straggler = secret[12:] + "\n"
	h := stepHandler(t, ex)
	h.Plan = func(Work) (Step, error) {
		return Step{Image: "docker.io/library/alpine:3.20", Commands: []string{"true"}, Secrets: []string{secret}}, nil
	}
	w := work()
	res, err := h.Handle(t.Context(), w)
	if err != nil || res.Outcome != "succeeded" || res.Code != "exit_0" {
		t.Fatalf("result = %+v, %v: want the result of the commands", res, err)
	}
	logged, rerr := os.ReadFile(filepath.Join(h.LogDir, w.Item.String()+".log"))
	if rerr != nil {
		t.Fatal(rerr)
	}
	if strings.Contains(string(logged), secret[12:]) || strings.Contains(string(logged), secret) {
		t.Fatalf("log = %q: the late part of the secret must not be in it", logged)
	}
	if !strings.Contains(string(logged), "some of the step's output is missing from this log") {
		t.Errorf("log = %q: it does not say that output is missing", logged)
	}
}

// A step whose commands ended keeps their result when its container could not be removed, or the copy of its output did not end well: a
// repeat would do again what they did. The Station is told what was left.
func TestAStepThatEndedKeepsItsResultWhateverTheCleanUpDoes(t *testing.T) {
	for name, c := range map[string]struct {
		outcome          Outcome
		runErr, cleanErr error
		code             string
		told, lost       bool
	}{
		"not removed, exit 0": {Outcome{}, nil, errors.New("removal refused"), "exit_0", true, false},
		"not removed, exit 4": {Outcome{Exit: 4}, nil, errors.New("removal refused"), "exit_4", true, false},
		"output lost, exit 0": {Outcome{}, fmt.Errorf("%w: the copy did not end", ErrOutput), nil, "exit_0", false, true},
		"output lost, exit 4": {Outcome{Exit: 4}, fmt.Errorf("%w: the copy did not end", ErrOutput), nil, "exit_4", false, true},
	} {
		t.Run(name, func(t *testing.T) {
			ex := newFakeExecutor()
			ex.outcome, ex.runErr, ex.cleanErr = c.outcome, c.runErr, c.cleanErr
			h := stepHandler(t, ex)
			told, lost := false, false
			h.Lost = func(_ Work, why error) { lost = errors.Is(why, ErrOutput) }
			h.Left = func(_ Work, why error) { told = errors.Is(why, c.cleanErr) || why != nil }
			res, err := h.Handle(t.Context(), work())
			if err != nil || res.Code != c.code || told != c.told || lost != c.lost {
				t.Errorf("%+v, %v, told %v and %v: want %s", res, err, told, lost, c.code)
			}
		})
	}
}

// StopItem ends the containers of an item's workspace whether or not a step of it is known here, and Recover those of the whole directory.
func TestAnItemsContainersAreFoundByItsWorkspace(t *testing.T) {
	ex := newFakeExecutor()
	h := stepHandler(t, ex)
	if err := errors.Join(h.StopItem(t.Context(), work().Item), h.Recover(t.Context())); err != nil {
		t.Fatal(err)
	}
	if len(ex.forced) != 1 || len(ex.left) != 1 || ex.left[0] != h.Workspaces {
		t.Errorf("ended %d items, and what was left under %v", len(ex.forced), ex.left)
	}
}

// TestAStepKilledBySignalHidesTheStartOfASecretItPrinted: exit 137 with no out-of-memory mark is not a clean end.
func TestAStepKilledBySignalHidesTheStartOfASecretItPrinted(t *testing.T) {
	const secret = "test-only-not-a-secret"
	ex := newFakeExecutor()
	ex.output = "x " + secret[:12]
	ex.outcome = Outcome{Exit: 137}
	h := stepHandler(t, ex)
	h.Plan = func(Work) (Step, error) {
		return Step{Image: "docker.io/library/alpine:3.20", Commands: []string{"true"}, Secrets: []string{secret}}, nil
	}
	w := work()
	if _, err := h.Handle(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	logged, err := os.ReadFile(filepath.Join(h.LogDir, w.Item.String()+".log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(logged), secret[:12]) || !strings.HasSuffix(string(logged), "x ***") {
		t.Fatalf("log = %q: want the start of the secret hidden", logged)
	}
}

// TestAStepThatWasCutShortHidesTheStartOfASecretItPrinted: a step that timed out may have been cut in the middle of a secret, and the
// start of it that was held is hidden.
func TestAStepThatWasCutShortHidesTheStartOfASecretItPrinted(t *testing.T) {
	const secret = "test-only-not-a-secret"
	ex := newFakeExecutor()
	ex.output = "x " + secret[:12]
	ex.outcome = Outcome{TimedOut: true}
	h := stepHandler(t, ex)
	h.Plan = func(Work) (Step, error) {
		return Step{Image: "docker.io/library/alpine:3.20", Commands: []string{"true"}, Secrets: []string{secret}}, nil
	}
	w := work()
	if _, err := h.Handle(t.Context(), w); err != nil {
		t.Fatal(err)
	}
	logged, err := os.ReadFile(filepath.Join(h.LogDir, w.Item.String()+".log"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(logged), secret[:12]) || !strings.HasSuffix(string(logged), "x ***") {
		t.Fatalf("log = %q: want the start of the secret hidden", logged)
	}
}

// TestAStepWithMoreSecretsThanAMaskerTakesRunsNothing: too many secrets, or too much of them, fail the step before the image is pulled, so
// nothing runs that could not be masked.
func TestAStepWithMoreSecretsThanAMaskerTakesRunsNothing(t *testing.T) {
	for name, secrets := range map[string][]string{
		"too many values": slices.Repeat([]string{"test-only-value"}, mask.MaxValues+1),
		"too many bytes":  {strings.Repeat("a", mask.MaxValueBytes+1)},
		"over the total":  slices.Repeat([]string{strings.Repeat("b", mask.MaxValueBytes)}, mask.MaxTotalBytes/mask.MaxValueBytes+1),
	} {
		t.Run(name, func(t *testing.T) {
			ex := newFakeExecutor()
			h := stepHandler(t, ex)
			h.Plan = func(Work) (Step, error) {
				return Step{Image: "docker.io/library/alpine:3.20", Commands: []string{"true"}, Secrets: secrets}, nil
			}
			_, err := h.Handle(t.Context(), work())
			if !errors.Is(err, mask.ErrTooManyValues) && !errors.Is(err, mask.ErrTooMuchSecret) {
				t.Fatalf("expected a refusal of the secrets, got %v", err)
			}
			ex.mu.Lock()
			defer ex.mu.Unlock()
			if len(ex.steps) != 0 || ex.pulled != 0 {
				t.Fatalf("a step that cannot be masked ran or pulled: %d steps, %d pulls", len(ex.steps), ex.pulled)
			}
		})
	}
}

// work is an item of the tests, held under a fence.
func work() Work {
	return Work{Item: uuid.New(), Subject: uuid.New(), Kind: "test.step", Fence: 1, Attempt: 1}
}

// TestTheResultCodesOfAStep checks the outcome and code of each way a step can end.
func TestTheResultCodesOfAStep(t *testing.T) {
	cases := map[string]struct {
		o             Outcome
		outcome, code string
	}{
		"success":   {Outcome{Exit: 0}, "succeeded", "exit_0"},
		"exit 7":    {Outcome{Exit: 7}, "failed", "exit_7"},
		"timed out": {Outcome{Exit: 137, TimedOut: true}, "failed", "timed_out"},
		"memory":    {Outcome{Exit: 137, OOM: true}, "failed", "out_of_memory"},
		"canceled":  {Outcome{Exit: 0, Canceled: true}, "failed", "canceled"},
	}
	for name, c := range cases {
		ex := newFakeExecutor()
		ex.outcome = c.o
		res, err := stepHandler(t, ex).Handle(t.Context(), work())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.Outcome != c.outcome || res.Code != c.code {
			t.Errorf("%s: result %q %q, want %q %q", name, res.Outcome, res.Code, c.outcome, c.code)
		}
	}
}

// TestCleanupRunsWhenTheRunFails checks that a step whose run failed is still cleaned up, and that its error is the handler's.
func TestCleanupRunsWhenTheRunFails(t *testing.T) {
	ex := newFakeExecutor()
	ex.runErr = errors.New("the socket is gone")
	h := stepHandler(t, ex)
	if _, err := h.Handle(t.Context(), work()); err == nil {
		t.Fatal("a failed run gave no error")
	}
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if len(ex.cleanups) != 1 {
		t.Fatalf("%d cleanups after a failed run, want 1", len(ex.cleanups))
	}
}

// TestCancelStopsARunningStep checks that Cancel stops a step that is running: the run returns the exit it ended with, the handler
// gives its result, and the step is cleaned up.
func TestCancelStopsARunningStep(t *testing.T) {
	ex := newFakeExecutor()
	ex.block = true
	h := stepHandler(t, ex)
	type result struct {
		res Result
		err error
	}
	done := make(chan result, 1)
	go func() {
		res, err := h.Handle(t.Context(), work())
		done <- result{res, err}
	}()
	<-ex.started
	ex.Cancel("the station is stopping")
	select {
	case r := <-done:
		if r.err != nil || r.res.Code != "exit_137" {
			t.Fatalf("a cancelled step gave %+v, %v", r.res, r.err)
		}
	case <-t.Context().Done():
		t.Fatal("the handler did not return after Cancel")
	}
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if len(ex.cleanups) != 1 {
		t.Fatalf("%d cleanups, want 1", len(ex.cleanups))
	}
}

// TestTheImageOfADigestReplacesItsTag checks the reference the step runs: the name of the image with the digest in place of the tag,
// with a registry port and a path kept.
// A step that is stopped ends as canceled wherever it was: with its image half pulled, while its container was made, or running. What it
// printed is kept, and it is cleaned up after.
func TestAStoppedStepIsCanceledWhereverItWas(t *testing.T) {
	for name, c := range map[string]struct {
		set      func(ex *fakeExecutor, stop func())
		cleanups int
		output   string
	}{
		"its image is pulled": {func(ex *fakeExecutor, stop func()) {
			ex.pull = func(ctx context.Context) error { stop(); <-ctx.Done(); return ctx.Err() }
		}, 0, "stopped before it started"},
		"its container is made": {func(ex *fakeExecutor, stop func()) {
			ex.script = func(io.Writer, io.Writer) error {
				stop()
				return errors.New("the step was cancelled before it started")
			}
		}, 1, "stopped before it ran"},
		"it runs": {func(ex *fakeExecutor, stop func()) {
			ex.block, ex.output = true, "half a build"
			go func() { <-ex.started; stop() }()
		}, 1, "half a build"},
	} {
		t.Run(name, func(t *testing.T) {
			ex, stopped := newFakeExecutor(), make(chan struct{})
			c.set(ex, sync.OnceFunc(func() { close(stopped) }))
			h, w := stepHandler(t, ex), work()
			w.Stopped = stopped
			res, err := h.Handle(t.Context(), w)
			if err != nil || res.Outcome != "failed" || res.Code != CodeCanceled {
				t.Errorf("the step ended with %+v, %v", res, err)
			}
			log, err := os.ReadFile(filepath.Join(h.LogDir, w.Item.String()+".log"))
			if err != nil || !strings.Contains(string(log), c.output) {
				t.Errorf("the log: %q, %v", log, err)
			}
			if len(ex.cleanups) != c.cleanups {
				t.Errorf("%d cleanups, want %d", len(ex.cleanups), c.cleanups)
			}
		})
	}
}

func TestTheImageOfADigestReplacesItsTag(t *testing.T) {
	cases := map[string]string{
		"alpine:3.20":                       "alpine@sha256:d",
		"docker.io/library/alpine":          "docker.io/library/alpine@sha256:d",
		"registry:5000/team/app:v2":         "registry:5000/team/app@sha256:d",
		"registry:5000/team/app@sha256:old": "registry:5000/team/app@sha256:d",
	}
	for in, want := range cases {
		if got := imageAt(in, "sha256:d"); got != want {
			t.Errorf("imageAt(%q) = %q, want %q", in, got, want)
		}
	}
}

// TestAHandlerRunsNoStepWithoutAPlan checks that a plan's error stops the handler before anything runs.
func TestAHandlerRunsNoStepWithoutAPlan(t *testing.T) {
	ex := newFakeExecutor()
	h := stepHandler(t, ex)
	h.Plan = func(Work) (Step, error) { return Step{}, client.ErrRefused }
	if _, err := h.Handle(t.Context(), work()); !errors.Is(err, client.ErrRefused) {
		t.Fatalf("a plan error gave %v", err)
	}
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if len(ex.steps) != 0 {
		t.Fatal("a step ran with no plan")
	}
}

// TestStopAllEndsARunningStepUnderTheContextGiven checks that StopAll calls the executor's ForceCleanup for each running step, under the
// context it is given, and that the step ends with it, without a result: the kill is the Station's, and reads like one for memory.
func TestStopAllEndsARunningStepUnderTheContextGiven(t *testing.T) {
	ex := newFakeExecutor()
	ex.block = true
	h := stepHandler(t, ex)
	h.Ran = func(_ Work, res Result) { t.Errorf("a step the Station ended has the result %+v", res) }
	done := make(chan error, 1)
	go func() {
		_, err := h.Handle(t.Context(), work())
		done <- err
	}()
	<-ex.started
	if err := h.StopAll(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-done; !errors.Is(err, ErrStopping) {
		t.Fatalf("the stopped step's handler gave %v, want ErrStopping", err)
	}
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if len(ex.forced) != 1 || ex.forced[0] {
		t.Fatalf("ForceCleanup calls = %v, want one call made under a live context", ex.forced)
	}
}

// A step whose commands end while the Station stops keeps a result that cannot come of the stop, and has none otherwise, whatever its exit status: its
// services are ended with it, and it fails for that.
func TestAStepKeepsOnlyAResultTheStopDidNotMake(t *testing.T) {
	for name, c := range map[string]struct {
		out  Outcome
		err  error
		want string
	}{
		"it ended well":                      {want: "exit_0"},
		"it ended well, its output was lost": {err: ErrOutput, want: "exit_0"},
		"its time was over":                  {out: Outcome{Exit: 143, TimedOut: true}, want: "timed_out"},
		"it was canceled":                    {out: Outcome{Exit: 143, Canceled: true}, want: CodeCanceled},
		"it was killed":                      {out: Outcome{Exit: 137}},
		"killed, and taken for memory":       {out: Outcome{Exit: 137, OOM: true}},
		"it failed":                          {out: Outcome{Exit: 1}},
		"the runtime lost it":                {err: errors.New("the stream broke")},
	} {
		for _, inList := range []bool{false, true} {
			if inList && c.want == "exit_0" {
				continue // a list that ended well is followed by the commands
			}
			t.Run(fmt.Sprintf("%s, list %v", name, inList), func(t *testing.T) {
				ex := newFakeExecutor()
				h := stepHandler(t, ex)
				ex.outcome, ex.runErr = c.out, c.err
				stopping := &stopsInside{fakeExecutor: ex, h: h}
				h.Exec = stopping
				if inList {
					h.Plan = withList(h.Plan)
				}
				res, err := h.Handle(t.Context(), work())
				if c.want == "" && !errors.Is(err, ErrStopping) || c.want != "" && (err != nil || res.Code != c.want) {
					t.Errorf("%+v, %v, want %q", res, err, c.want)
				}
				if _, err = h.Handle(t.Context(), work()); !errors.Is(err, ErrStopping) || stopping.runs != 1 {
					t.Errorf("a step after the stop: %v, %d runs", err, stopping.runs)
				}
			})
		}
	}
}

// withList gives a step a list.
func withList(plan func(Work) (Step, error)) func(Work) (Step, error) {
	return func(w Work) (Step, error) {
		s, err := plan(w)
		s.List = &List{Commands: []string{"ls"}}
		return s, err
	}
}

// stopsInside is an executor whose Station begins to stop while the step runs.
type stopsInside struct {
	*fakeExecutor
	h    *StepHandler
	runs int
}

func (s *stopsInside) Run(ctx context.Context, stdout, stderr io.Writer, st Step) (Outcome, error) {
	s.runs++
	if err := s.h.StopAll(ctx); err != nil {
		return Outcome{}, err
	}
	return s.fakeExecutor.Run(ctx, stdout, stderr, st)
}

// A step ended by the stop of the Station is given up, not finished with a failure, though the stop ends it before the agent cancels its handler: the
// server hears at the end that nothing of it runs any more.
func TestAStepTheStopEndedIsGivenUpAndNotFinished(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	cut, next := item(clk, "test.cut"), item(clk, "test.step")
	srv := &fakeServer{script: [][]client.Item{{cut}, {next}}}
	a := newAgent(t, srv, clk, Config{Slots: 1})
	begun := make(chan struct{})
	a.Register("test.cut", handle(func(context.Context, Work) (Result, error) { return Result{}, ErrStopping })) // its context is live
	a.Register("test.step", handle(func(context.Context, Work) (Result, error) {
		close(begun) // the one slot is free again, so the first item is over
		return Result{Outcome: "succeeded", Code: "ok"}, nil
	}))
	done := runAgent(t.Context(), a)
	<-begun
	until(t, "the finish of the second item", func() bool { _, f, _ := srv.counts(); return f > 0 })
	a.Stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, finishes, releases := srv.counts(); finishes != 1 || releases != 0 || srv.finishes[0].item != next.Item {
		t.Errorf("%d finishes and %d hand-backs, want only the finish of the second item", finishes, releases)
	}
	if said := srv.dropped(); len(said) == 0 || !said[len(said)-1].own {
		t.Errorf("the server heard %+v, want at last that nothing of this run is left", said)
	}
}

// TestShutdownForceCleansARunningStepAfterTheGrace checks the agent's shutdown: a step still running when the grace period is over has
// its container ended by ForceCleanup, under a live context, before its handler is cancelled.
func TestShutdownForceCleansARunningStepAfterTheGrace(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	srv := &fakeServer{script: [][]client.Item{{it}}}
	a := newAgent(t, srv, clk, Config{Grace: 20 * time.Millisecond})
	ex := newFakeExecutor()
	ex.block = true
	a.Register("test.step", stepHandler(t, ex))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	<-ex.started
	a.Stop()
	if err := <-done; err != nil {
		t.Fatalf("a shutdown returned %v", err)
	}
	ex.mu.Lock()
	defer ex.mu.Unlock()
	if len(ex.forced) != 1 || ex.forced[0] {
		t.Fatalf("ForceCleanup calls = %v, want one call made under a live context", ex.forced)
	}
}

// A Station that the server refuses while a step runs, at the renewal or at the next claim, ends the step's container under a context that is
// still live, before it cancels the handler: with the handler's context over, nothing could stop the container any more.
func TestARefusedStationEndsItsRunningStep(t *testing.T) {
	for name, atRenewal := range map[string]bool{"at the renewal": true, "at the next claim": false} {
		t.Run(name, func(t *testing.T) {
			clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
			ex := newFakeExecutor()
			ex.block = true
			it := item(clk, "test.step")
			it.RenewInSeconds = 1
			srv := &refusing{fakeServer: &fakeServer{script: [][]client.Item{{it}}}, began: make(chan struct{}), atRenewal: atRenewal}
			go func() { <-ex.started; close(srv.began) }()
			a := newAgent(t, srv, clk, Config{Slots: 2, Grace: time.Minute}) // what ends the step is not the end of the grace
			a.Register("test.step", stepHandler(t, ex))
			if err := a.Run(t.Context()); !errors.Is(err, client.ErrRefused) {
				t.Fatalf("a refused Station ended with %v, want the refusal", err)
			}
			ex.mu.Lock()
			defer ex.mu.Unlock()
			if len(ex.forced) != 1 || ex.forced[0] {
				t.Errorf("ForceCleanup calls = %v, want one call made under a live context", ex.forced)
			}
			if ex.forcedLate {
				t.Error("the handler was cancelled before its container was ended")
			}
		})
	}
}

// refusing is a server that hands out what its script says, and no longer knows the Station once its step began: it says so at the renewal,
// or at the next claim.
type refusing struct {
	*fakeServer
	began     chan struct{}
	atRenewal bool
	claimed   atomic.Bool
}

var errRevoked = &client.Error{Status: http.StatusUnauthorized, Code: "unauthenticated"}

func (r *refusing) Claim(ctx context.Context, slots, seconds int) ([]client.Item, error) {
	if r.atRenewal || r.claimed.CompareAndSwap(false, true) {
		return r.fakeServer.Claim(ctx, slots, seconds)
	}
	<-r.began
	return nil, errRevoked
}

func (r *refusing) Renew(ctx context.Context, item uuid.UUID, fence int64) (client.Lease, error) {
	if !r.atRenewal {
		return r.fakeServer.Renew(ctx, item, fence)
	}
	<-r.began
	return client.Lease{}, errRevoked
}

// A new Station's work directory is empty. The first step it runs makes the directories it needs, and starts.
func TestTheFirstStepOfANewStationStarts(t *testing.T) {
	h := stepHandler(t, newFakeExecutor())
	if _, err := os.Stat(h.LogDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the log's directory is there before the first step: %v", err)
	}
	if res, err := h.Handle(t.Context(), work()); err != nil || res.Outcome != "succeeded" {
		t.Fatalf("the first step: %+v, %v", res, err)
	}
	if info, err := os.Stat(h.LogDir); err != nil || info.Mode().Perm() != 0o700 {
		t.Fatalf("the log's directory: %v, %v; want 0700", info, err)
	}
}
