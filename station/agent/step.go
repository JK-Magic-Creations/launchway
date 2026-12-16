package agent

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// StepHandler runs an item as one container step. It resolves the step's image to a digest and runs the image at that digest, so the
// Station reports what it ran; it writes the step's output to a log file named after the item; it makes the step's workspace, a
// directory of its own under Workspaces; and it cleans up after the run whether or not the run succeeded. Plan says what the item
// runs. The exit status is the result: 0 is succeeded, anything else failed, with a code naming the exit, a timeout or memory.
type StepHandler struct {
	Exec       Executor
	Plan       func(w Work) (Step, error)
	Workspaces string
	LogDir     string
}

// Handle runs the item's step. A failure to start the step is an error of the handler; a step that ran and exited is a result.
func (h StepHandler) Handle(ctx context.Context, w Work) (res Result, err error) {
	if w.Lifetime == nil {
		return Result{}, errors.New("agent: a work item has no lifetime context")
	}
	s, err := h.Plan(w)
	if err != nil {
		return Result{}, err
	}
	s.Lifetime = w.Lifetime
	digest, err := h.Exec.Pull(ctx, s.Image)
	if err != nil {
		return Result{}, err
	}
	s.Image = imageAt(s.Image, digest)
	s.Workspace = filepath.Join(h.Workspaces, w.Item.String())
	if err = os.MkdirAll(s.Workspace, 0o700); err != nil {
		return Result{}, fmt.Errorf("agent: making the workspace: %w", err)
	}
	logf, err := os.OpenFile(filepath.Join(h.LogDir, w.Item.String()+".log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return Result{}, fmt.Errorf("agent: making the log: %w", err)
	}
	// A close that fails may be the loss of the log's last writes, so it is an error of the step like any other.
	defer func() { err = errors.Join(err, logf.Close()) }()
	if _, err := fmt.Fprintf(logf, "image %s\n", s.Image); err != nil {
		return Result{}, err
	}
	// The executor writes the output of both streams from one goroutine, so the two writers need no lock.
	run, runErr := h.Exec.Run(ctx, logf, logf, s)
	// The cleanup runs with the agent's lifetime context, so it still happens when the item's context has ended.
	cleanErr := h.Exec.Cleanup(w.Lifetime, s)
	if err := errors.Join(runErr, cleanErr); err != nil {
		return Result{Digest: digest}, err
	}
	outcome, code := resultOf(run)
	return Result{Outcome: outcome, Code: code, Digest: digest}, nil
}

// resultOf maps a step's outcome to the outcome and result code the server takes.
func resultOf(o Outcome) (string, string) {
	switch {
	case o.Exit == 0 && !o.TimedOut && !o.OOM:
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
