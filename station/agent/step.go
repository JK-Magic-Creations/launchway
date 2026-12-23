package agent

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/station/mask"
)

// StepHandler runs an item as one container step. It resolves the step's image to a digest and runs the image at that digest, so the
// Station reports what it ran; it writes the step's output to a log file named after the item; it makes the step's workspace, a
// directory of its own under Workspaces; and it cleans up after the run whether or not the run succeeded. Plan says what the item
// runs. The exit status is the result: 0 is succeeded, anything else failed, with a code naming the exit, a timeout or memory. It is a
// Stopper: a shutdown ends the containers of the steps it is running.
type StepHandler struct {
	Exec       Executor
	Plan       func(w Work) (Step, error)
	Workspaces string
	LogDir     string
	// RoomWait is how long a step waits for room (default DefaultRoomWait), and Wait is what each delay is waited by (default wait.For).
	RoomWait time.Duration
	Wait     func(ctx context.Context, reason string, d time.Duration) error
	// Waiting, when set, is told that a step waits for room, and why.
	Waiting func(w Work, why error)
	// Left, when set, is told that something of a step that ended was not removed, and why. It does not change the step's result.
	Left func(w Work, why error)
	// Lost, when set, is told that some of a step's output is missing from its log, and why. The log says so too, unless it is the log that
	// could not be written.
	Lost func(w Work, why error)
	// Ran, when set, is told the result of a step as soon as its commands ended and its log is whole, before anything of it is removed.
	Ran func(w Work, res Result)

	mu      sync.Mutex
	running map[uuid.UUID]Step
	// isStopping says that StopAll was called: what ends from then on may have been ended by it.
	isStopping bool
}

// ErrStopping is the error of a step that was ended because its Station stops. It has no result: the runtime calls such a step killed, as it calls
// one that took too much memory, and whoever read that would look for a fault the step does not have.
var ErrStopping = errors.New("agent: the step was ended because the Station stops")

// NewStepHandler returns a step handler over the executor, with the plan and the directories given.
func NewStepHandler(exec Executor, plan func(w Work) (Step, error), workspaces, logDir string) *StepHandler {
	return &StepHandler{Exec: exec, Plan: plan, Workspaces: workspaces, LogDir: logDir, running: map[uuid.UUID]Step{}}
}

// StopAll ends the containers of the steps that are running, under ctx, by the executor's ForceCleanup. It is the shutdown's call, and the handler
// runs no step after it. It is noted before anything is ended, so that no step that ends by it is taken for one that failed.
func (h *StepHandler) StopAll(ctx context.Context) error {
	h.mu.Lock()
	h.isStopping = true
	steps := slices.Collect(maps.Values(h.running))
	h.mu.Unlock()
	var errs []error
	for _, s := range steps {
		errs = append(errs, h.Exec.ForceCleanup(ctx, s))
	}
	return errors.Join(errs...)
}

// StopItem ends the containers of an item's step by force, whether or not this handler still knows of it: the agent calls it when the
// Station no longer holds the item. It makes the handler an ItemStopper.
func (h *StepHandler) StopItem(ctx context.Context, item uuid.UUID) error {
	return h.Exec.ForceCleanup(ctx, Step{Workspace: filepath.Join(h.Workspaces, item.String())})
}

// Recover ends what an earlier run of the program left running. It makes the handler a Recoverer.
func (h *StepHandler) Recover(ctx context.Context) error { return h.Exec.EndLeft(ctx, h.Workspaces) }

// setRunning records a step as running, so that StopAll ends it. After StopAll nothing starts any more: nothing would end it.
func (h *StepHandler) setRunning(item uuid.UUID, s Step) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.isStopping {
		return ErrStopping
	}
	h.running[item] = s
	return nil
}

func (h *StepHandler) forgetRunning(item uuid.UUID) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.running, item)
}

// unlessCut is the error of a run, or ErrStopping when its end is to be put down to the stop of the Station. It is asked as soon as the executor
// returned: a stop that comes later changes nothing of the result. Commands that ended with 0 were not cut, and one that was canceled or out of time has that for its
// reason. Any other end may come of the stop, whatever its exit status: the services of a step are ended with it, and its commands fail for that.
func (h *StepHandler) unlessCut(w Work, run Outcome, err error) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	hasOwnEnd := run.Canceled || run.TimedOut || w.IsStopped() || (run.clean() && (err == nil || errors.Is(err, ErrOutput)))
	if h.isStopping && !hasOwnEnd {
		return ErrStopping
	}
	return err
}

// openLog opens the log of an item. A new Station's work directory is empty, so the directory of the logs is made here.
func (h *StepHandler) openLog(item uuid.UUID) (*os.File, error) {
	if err := os.MkdirAll(h.LogDir, 0o700); err != nil {
		return nil, fmt.Errorf("agent: making the log's directory: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(h.LogDir, item.String()+".log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return nil, fmt.Errorf("agent: making the log: %w", err)
	}
	return f, nil
}

// Handle runs the item's step. A failure to start the step is an error of the handler; a step that ran and exited is a result.
func (h *StepHandler) Handle(ctx context.Context, w Work) (res Result, err error) {
	s, err := h.Plan(w)
	if err != nil {
		return Result{}, err
	}
	// The masker is made before anything runs: a step with more secrets than the masker takes fails here, with nothing started.
	masker, err := mask.New(s.Secrets...)
	if err != nil {
		return Result{}, err
	}
	s.Workspace = filepath.Join(h.Workspaces, w.Item.String())
	if err = os.MkdirAll(s.Workspace, 0o700); err != nil {
		return Result{}, fmt.Errorf("agent: making the workspace: %w", err)
	}
	file, err := h.openLog(w.Item)
	if err != nil {
		return Result{}, err
	}
	logf := &boundedLog{file: file, left: s.LogMax, isBounded: s.LogMax > 0}
	// A close that fails may be the loss of the log's last writes, so it is an error of the step like any other.
	defer func() { err = errors.Join(err, file.Close()) }()
	// What the handler itself has to say goes to the log beside the step's output, masked as that is.
	said := slog.New(slog.NewTextHandler(logf, nil))
	res, err = h.runLogged(ctx, w, s, masker, logf, said)
	// An error that is not the result of a cancel is the only account of why a step did not run.
	if err != nil && ctx.Err() == nil && !errors.Is(err, ErrStopping) {
		said.Error("the step could not run", "reason", masker.Hide(err))
	}
	return res, err
}

// pull resolves the images of the step and of its services and pins them in the step, until the step is stopped.
func (h *StepHandler) pull(ctx context.Context, w Work, s *Step, said *slog.Logger) (digest string, err error) {
	stopping, end := UntilStopped(ctx, w)
	defer end()
	// Said before, not after: a pull can take minutes, and a runtime that holds the image answers at once.
	said.Info("pulling the image", "image", s.Image)
	if digest, err = h.Exec.Pull(stopping, s.Image); err != nil {
		return "", err
	}
	s.Image = imageAt(s.Image, digest)
	s.Services, err = h.pinServices(stopping, s.Services)
	return digest, err
}

// runLogged resolves the step's image, runs it with its output in the log, and cleans up after it.
func (h *StepHandler) runLogged(ctx context.Context, w Work, s Step, masker *mask.Masker, logf io.Writer, said *slog.Logger) (Result, error) {
	digest, err := h.pull(ctx, w, &s, said)
	if w.IsStopped() {
		said.Info("the step was stopped before it started")
		return Result{Outcome: "failed", Code: CodeCanceled}, nil
	}
	if err != nil {
		return Result{}, err
	}
	s.Stop = w.Stopped
	if err = h.setRunning(w.Item, s); err != nil {
		return Result{}, err
	}
	defer h.forgetRunning(w.Item)
	if err = writeHead(logf, s); err != nil {
		return Result{}, err
	}
	if s.List != nil {
		if res, runs, lerr := h.list(ctx, w, s, masker, logf, said); lerr != nil || !runs {
			res.Digest = digest
			return res, lerr
		}
	}
	// Each stream goes to the log through a masking writer of its own, over the one matcher: a secret the step prints whole on a stream is
	// hidden whatever the other stream writes in between. A secret split between the two streams is not found.
	stdout, stderr := masker.Writer(logf), masker.Writer(logf)
	run, runErr := h.runWhenRoom(ctx, w, stdout, stderr, s, h.waits(w, masker, said))
	runErr = h.unlessCut(w, run, runErr)
	// The executor has stopped the sources of output and waited for them before it returned. The writers are flushed next, and closed:
	// a byte that still arrives is dropped, never written, so a late write cannot finish a match whose start has gone out. A step that
	// did not end with a clean exit 0 (any other exit, a signal, a kill, a timeout, a cancel, an out-of-memory stop, or a runtime error) may have been cut in the middle of a value, and its held tails are hidden.
	flushErr := flushed(runErr == nil && run.clean(), stdout, stderr)
	res, missing, err := resultFrom(ctx, w, masker, said, run, runErr, flushErr, stdout.Dropped()+stderr.Dropped() > 0)
	res.Digest = digest
	if missing != nil {
		h.sayLost(w, masker.Hide(missing))
	}
	if err == nil && h.Ran != nil {
		h.Ran(w, res)
	}
	h.cleanUp(ctx, w, s, masker)
	if err == nil && missing == nil && stdout.Dropped()+stderr.Dropped() > 0 { // it came while the container was removed
		said.Warn(outputMissing, "reason", errLate)
		h.sayLost(w, errLate)
	}
	return res, err
}

// flushed writes what the masking writers of a step still hold: hidden, unless the step ended as it should.
func flushed(isWhole bool, writers ...*mask.Writer) error {
	var errs []error
	for _, w := range writers {
		if isWhole {
			errs = append(errs, w.Flush())
		} else {
			errs = append(errs, w.FlushTruncated())
		}
	}
	return errors.Join(errs...)
}

// sayLost tells who asked that some of a step's output is not in its log. why holds no secret.
func (h *StepHandler) sayLost(w Work, why error) {
	if h.Lost != nil {
		h.Lost(w, why)
	}
}

// cleanUp removes what the executor made for a step, and tells who asked when some of it is left.
func (h *StepHandler) cleanUp(ctx context.Context, w Work, s Step, masker *mask.Masker) {
	if err := h.Exec.Cleanup(ctx, s); err != nil && ctx.Err() == nil && h.Left != nil {
		h.Left(w, masker.Hide(err))
	}
}

// waits says that a step waits for room, in its log and to who asked.
func (h *StepHandler) waits(w Work, masker *mask.Masker, said *slog.Logger) func(time.Duration, error) {
	return func(bound time.Duration, why error) {
		said.Info("the step waits for room", "for_at_most", bound, "reason", masker.Hide(why))
		if h.Waiting != nil {
			h.Waiting(w, masker.Hide(why))
		}
	}
}

// outputMissing is what the log of a step says when some of its output is not in it.
const outputMissing = "some of the step's output is missing from this log"

// errLate is output that came after the log of its step was closed.
var errLate = errors.New("agent: some output came after the log was closed")

// resultFrom is the result of a step whose executor returned, from how it ended, what went wrong and whether output came too late for the log.
// missing is why some of the output is not in the log, when that is so.
func resultFrom(ctx context.Context, w Work, masker *mask.Masker, said *slog.Logger, run Outcome, runErr, flushErr error, dropped bool) (res Result, missing, err error) {
	if runErr != nil && w.IsStopped() && ctx.Err() == nil {
		// It was stopped before it ran: while it waited for room, or while its container was made.
		said.Info("the step was stopped before it ran", "reason", masker.Hide(runErr))
		runErr, run = nil, Outcome{Exit: NoExit, Canceled: true}
	}
	// A value found after part of it was written may have left a piece of a secret in the log: the step fails with a reason of its own, whatever
	// else happened, so that somebody looks.
	if errors.Is(flushErr, mask.ErrLateMatch) {
		return Result{Outcome: "failed", Code: CodeOutputLost}, flushErr, nil
	}
	if runErr != nil && !errors.Is(runErr, ErrOutput) {
		return Result{}, nil, runErr
	}
	// The commands ended, and how they did is the step's result: output that was lost is said in the log and changes nothing, as repeating the
	// commands would repeat what they did.
	if missing = errors.Join(runErr, flushErr); missing == nil && dropped {
		missing = errLate
	}
	if missing != nil {
		said.Warn(outputMissing, "reason", masker.Hide(missing))
	}
	outcome, code := resultOf(run)
	res = Result{Outcome: outcome, Code: code}
	if run.Exit >= 0 && run.Exit <= maxExit {
		res.Exit = &run.Exit
	}
	return res, missing, nil
}

// pinServices resolves the image of each service to a digest, as the step's own is.
func (h *StepHandler) pinServices(ctx context.Context, services []Service) ([]Service, error) {
	out := slices.Clone(services)
	for i := range out {
		digest, err := h.Exec.Pull(ctx, out[i].Image)
		if err != nil {
			return nil, fmt.Errorf("agent: the image of the service %s: %w", out[i].Name, err)
		}
		out[i].Image = imageAt(out[i].Image, digest)
	}
	return out, nil
}

// boundedLog is the log file of a step up to a size: what comes after is dropped, so that a step that never stops printing does not fill the
// Station's disk. The step goes on.
type boundedLog struct {
	mu        sync.Mutex
	file      io.Writer
	left      int64
	isBounded bool
}

func (b *boundedLog) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	keep := p
	if b.isBounded {
		keep = p[:min(int64(len(p)), b.left)]
		b.left -= int64(len(keep))
	}
	if n, err := b.file.Write(keep); err != nil {
		return n, err
	}
	return len(p), nil
}

// maxExit is the highest exit status of a process.
const maxExit = 255

// CodeOutputLost is the result code of a step in whose output the masker found a value after part of it was written: the log may hold a piece
// of a secret, and nothing after it.
const CodeOutputLost = "output_lost"

// clean says whether the step ended by itself, with success.
func (o Outcome) clean() bool { return o.Exit == 0 && !o.Canceled && !o.TimedOut && !o.OOM }

// resultOf maps a step's outcome to the outcome and result code the server takes.
func resultOf(o Outcome) (string, string) {
	switch {
	case o.Canceled:
		return "failed", CodeCanceled
	case o.clean():
		return "succeeded", "exit_0"
	case o.TimedOut:
		return "failed", "timed_out"
	case o.OOM:
		return "failed", "out_of_memory"
	default:
		return "failed", fmt.Sprintf("exit_%d", o.Exit)
	}
}

// imageAt is the reference of the image at a digest: the name of the image with the digest in place of its tag.
func imageAt(image, digest string) string {
	name, _, _ := strings.Cut(image, "@")
	if i := strings.LastIndex(name, ":"); i > strings.LastIndex(name, "/") {
		name = name[:i]
	}
	return name + "@" + digest
}

// writeHead writes the head of the step's log: the image it runs, and the notes the handler has for the reader.
func writeHead(w io.Writer, s Step) error {
	if _, err := fmt.Fprintf(w, "image %s\n", s.Image); err != nil {
		return err
	}
	for _, v := range s.Services {
		if _, err := fmt.Fprintf(w, "service %s image %s\n", v.Name, v.Image); err != nil {
			return err
		}
	}
	for _, note := range s.Notes {
		if _, err := fmt.Fprintf(w, "note %s\n", note); err != nil {
			return err
		}
	}
	return nil
}
