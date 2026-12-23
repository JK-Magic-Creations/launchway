package agent

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"

	"github.com/jk-magic-creations/launchway-kernel/station/mask"
)

// The result codes of a step whose list did not lead to its commands, beside those of any step.
const (
	// CodeNothing is a step that succeeded without running: its list left nothing for it to do.
	CodeNothing = "nothing"
	// CodeListFailed is a list that did not end with 0, or printed what cannot be a list. CodeListTooLong is one that printed more than MaxList.
	CodeListFailed  = "list_failed"
	CodeListTooLong = "list_too_long"
)

// MaxList is the most a list may print, the ends of its lines included.
const MaxList = 512 << 10

// list runs the list of a step and asks what it leaves to do. runs says the step's own commands follow; when they do not, res is how the step ended.
// The list runs without the services, and its timeout is the step's, as that of the commands is. What it writes to stderr is in the log.
func (h *StepHandler) list(ctx context.Context, w Work, s Step, masker *mask.Masker, logf io.Writer, said *slog.Logger) (res Result, runs bool, err error) {
	said.Info("running the list of the step")
	l := s
	l.Commands, l.Services, l.List = s.List.Commands, nil, nil
	stdout, stderr := &printed{}, masker.Writer(logf)
	run, runErr := h.runWhenRoom(ctx, w, stdout, stderr, l, h.waits(w, masker, said))
	runErr = h.unlessCut(w, run, runErr)
	if flushErr := stderr.FlushTruncated(); errors.Is(flushErr, mask.ErrLateMatch) {
		return Result{Outcome: "failed", Code: CodeOutputLost}, false, nil
	} else if flushErr != nil {
		runErr = errors.Join(runErr, flushErr)
	}
	if cleanErr := h.Exec.Cleanup(ctx, l); cleanErr != nil && ctx.Err() == nil && h.Left != nil {
		h.Left(w, masker.Hide(cleanErr))
	}
	if w.IsStopped() && ctx.Err() == nil {
		said.Info("the step was stopped while its list ran")
		return Result{Outcome: "failed", Code: CodeCanceled}, false, nil
	}
	// A list that lost some of its output would leave items out, so that is a failure here, while it is none for the commands.
	if runErr != nil {
		return Result{}, false, notBegun(runErr)
	}
	if code := listCode(run, stdout, masker, said); code != "" {
		return Result{Outcome: "failed", Code: code}, false, nil
	}
	nothing, code, err := s.List.Take(ctx, stdout.b.Bytes(), said)
	switch {
	case err != nil:
		return Result{}, false, err
	case code != "":
		return Result{Outcome: "failed", Code: code}, false, nil
	case nothing:
		return Result{Outcome: "succeeded", Code: CodeNothing}, false, nil
	}
	return Result{}, true, nil
}

// notBegun is the error of a list for the step it belongs to: whatever the list did, the step's own commands have not begun.
func notBegun(err error) error {
	return &listError{err}
}

type listError struct{ err error }

func (e *listError) Error() string { return "agent: the list of the step: " + e.err.Error() }

// Is keeps what the error matches, but for what says that the commands had begun.
func (e *listError) Is(target error) bool {
	return target != ErrBegun && target != ErrOutput && errors.Is(e.err, target)
}

// listCode is the code a list failed with, and says why in the log; empty for one that can be used.
func listCode(run Outcome, out *printed, masker *mask.Masker, said *slog.Logger) string {
	switch {
	case !run.clean():
		_, code := resultOf(run)
		said.Error("the step does not run: its list did not end well", "result", code)
		if run.TimedOut || run.Canceled {
			return code
		}
		return CodeListFailed
	case out.over:
		said.Error("the step does not run: its list printed too much", "at_most_bytes", MaxList)
		return CodeListTooLong
	case masker.Mask(out.b.String()) != out.b.String():
		// The items leave the Station and are shown to people.
		said.Error("the step does not run: its list printed the value of a secret")
		return CodeListFailed
	}
	return ""
}

// printed keeps what a list prints, up to MaxList, and says when there was more.
type printed struct {
	b    bytes.Buffer
	over bool
}

func (p *printed) Write(b []byte) (int, error) {
	if p.over = p.over || p.b.Len()+len(b) > MaxList; !p.over {
		return p.b.Write(b)
	}
	return len(b), nil
}
