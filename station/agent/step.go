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

	mu      sync.Mutex
	running map[uuid.UUID]Step
}

// NewStepHandler returns a step handler over the executor, with the plan and the directories given.
func NewStepHandler(exec Executor, plan func(w Work) (Step, error), workspaces, logDir string) *StepHandler {
	return &StepHandler{Exec: exec, Plan: plan, Workspaces: workspaces, LogDir: logDir, running: map[uuid.UUID]Step{}}
}

// StopAll ends the containers of the steps that are running, under ctx, by the executor's ForceCleanup. It is the shutdown's call.
func (h *StepHandler) StopAll(ctx context.Context) error {
	h.mu.Lock()
	steps := slices.Collect(maps.Values(h.running))
	h.mu.Unlock()
	var errs []error
	for _, s := range steps {
		errs = append(errs, h.Exec.ForceCleanup(ctx, s))
	}
	return errors.Join(errs...)
}

// setRunning records a step as running, or forgets it when s is nil.
func (h *StepHandler) setRunning(item uuid.UUID, s *Step) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if s == nil {
		delete(h.running, item)
		return
	}
	h.running[item] = *s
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
	logf, err := h.openLog(w.Item)
	if err != nil {
		return Result{}, err
	}
	// A close that fails may be the loss of the log's last writes, so it is an error of the step like any other.
	defer func() { err = errors.Join(err, logf.Close()) }()
	// What the handler itself has to say goes to the log beside the step's output, masked as that is.
	said := slog.New(slog.NewTextHandler(logf, nil))
	res, err = h.runLogged(ctx, w, s, masker, logf, said)
	// An error that is not the result of a cancel is the only account of why a step did not run.
	if err != nil && ctx.Err() == nil {
		said.Error("the step could not run", "reason", masker.Hide(err))
	}
	return res, err
}

// runLogged resolves the step's image, runs it with its output in the log, and cleans up after it.
func (h *StepHandler) runLogged(ctx context.Context, w Work, s Step, masker *mask.Masker, logf io.Writer, said *slog.Logger) (Result, error) {
	stopping, end := UntilStopped(ctx, w)
	defer end()
	// Said before, not after: a pull can take minutes, and a runtime that holds the image answers at once.
	said.Info("pulling the image", "image", s.Image)
	digest, err := h.Exec.Pull(stopping, s.Image)
	if w.IsStopped() {
		said.Info("the step was stopped before it started")
		return Result{Outcome: "failed", Code: CodeCanceled}, nil
	}
	if err != nil {
		return Result{}, err
	}
	s.Stop = w.Stopped
	s.Image = imageAt(s.Image, digest)
	h.setRunning(w.Item, &s)
	defer h.setRunning(w.Item, nil)
	if err := writeHead(logf, s); err != nil {
		return Result{}, err
	}
	// Each stream goes to the log through a masking writer of its own, over the one matcher: a secret the step prints whole on a stream is
	// hidden whatever the other stream writes in between. A secret split between the two streams is not found.
	stdout, stderr := masker.Writer(logf), masker.Writer(logf)
	run, runErr := h.runWhenRoom(ctx, w, stdout, stderr, s, func(bound time.Duration, why error) {
		said.Info("the step waits for room", "for_at_most", bound, "reason", masker.Hide(why))
		if h.Waiting != nil {
			h.Waiting(w, masker.Hide(why))
		}
	})
	// The executor has stopped the sources of output and waited for them before it returned. The writers are flushed next, and closed:
	// a byte that still arrives is dropped, never written, so a late write cannot finish a match whose start has gone out. A step that
	// did not end with a clean exit 0 (any other exit, a signal, a kill, a timeout, a cancel, an out-of-memory stop, or a runtime error) may have been cut in the middle of a value, and its held tails are hidden.
	flush := func(w *mask.Writer) error { return w.Flush() }
	if runErr != nil || !run.clean() {
		flush = func(w *mask.Writer) error { return w.FlushTruncated() }
	}
	flushErr := errors.Join(flush(stdout), flush(stderr))
	cleanErr := h.Exec.Cleanup(ctx, s)
	if runErr != nil && w.IsStopped() && ctx.Err() == nil {
		// It was stopped before it ran: while it waited for room, or while its container was made.
		said.Info("the step was stopped before it ran", "reason", masker.Hide(runErr))
		runErr, run = nil, Outcome{Exit: NoExit, Canceled: true}
	}
	// A value found after part of it was written, or output that came after the end and was dropped, is output lost: the step fails with
	// a reason of its own, whatever else happened.
	if errors.Is(flushErr, mask.ErrLateMatch) || stdout.Dropped()+stderr.Dropped() > 0 {
		return Result{Outcome: "failed", Code: CodeOutputLost, Digest: digest}, nil
	}
	if err := errors.Join(runErr, flushErr, cleanErr); err != nil {
		return Result{Digest: digest}, err
	}
	outcome, code := resultOf(run)
	res := Result{Outcome: outcome, Code: code, Digest: digest}
	if run.Exit >= 0 && run.Exit <= maxExit {
		res.Exit = &run.Exit
	}
	return res, nil
}

// maxExit is the highest exit status of a process.
const maxExit = 255

// CodeOutputLost is the result code of a step whose log lost output: the masker found a value after part of it was written, or output
// arrived after the log had been closed and was dropped. The log may be short of what the step wrote, so the step is failed.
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
	for _, note := range s.Notes {
		if _, err := fmt.Fprintf(w, "note %s\n", note); err != nil {
			return err
		}
	}
	return nil
}
