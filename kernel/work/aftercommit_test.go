package work_test

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// hooked runs fn in a unit of the example module through the kernel path of the tests, which runs the unit's after-commit
// functions once its commit returned, and keeps what they report.
type hooked struct {
	w       *world
	mu      sync.Mutex
	reports []error
}

func (h *hooked) do(t *testing.T, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	units := worktest.Units{Module: example.Name, Recorder: h.w.rec, Checker: h.w.checker, Report: func(err error) {
		h.mu.Lock()
		defer h.mu.Unlock()
		h.reports = append(h.reports, err)
	}}
	return units.Do(t.Context(), h.w.a, false, fn)
}

// The functions of a unit run after its commit, in their order: each sees the change committed, and the unit has ended.
func TestAfterCommitFunctionsRunAfterTheCommitInOrder(t *testing.T) {
	h := &hooked{w: newWorld(t)}
	// count reads the notes in a transaction of its own: a function run after the commit is outside the unit's, and the context
	// of the unit's work would open the Organization inside its own door.
	count := func() int { return len(h.w.notes(t)) }
	var ran []int
	var seen int
	var ended error
	err := h.do(t, func(ctx context.Context, u *work.Unit) error {
		if _, aerr := example.Add(ctx, u, "visible"); aerr != nil {
			return aerr
		}
		for i := range 3 {
			if herr := work.AfterCommit(u, func() {
				ran = append(ran, i)
				if i == 0 {
					seen = count()
					ended = u.Err()
				}
			}); herr != nil {
				return herr
			}
		}
		if len(ran) != 0 {
			t.Error("a function ran before the commit")
		}
		return nil
	})
	if err != nil || !slices.Equal(ran, []int{0, 1, 2}) || seen != 1 || !errors.Is(ended, work.ErrUnitEnded) {
		t.Fatalf("ran %v, saw %d notes, unit %v, %v", ran, seen, ended, err)
	}
}

// A unit that rolls back, or whose commit is refused because it changed a row and recorded nothing, runs none of its functions.
func TestAfterCommitFunctionsDoNotRunWithoutACommit(t *testing.T) {
	h := &hooked{w: newWorld(t)}
	ran := 0
	failed := errors.New("the handler failed")
	if err := h.do(t, func(_ context.Context, u *work.Unit) error {
		return errors.Join(work.AfterCommit(u, func() { ran++ }), failed)
	}); !errors.Is(err, failed) {
		t.Fatalf("a failed unit: %v", err)
	}
	if err := h.do(t, func(ctx context.Context, u *work.Unit) error {
		if herr := work.AfterCommit(u, func() { ran++ }); herr != nil {
			return herr
		}
		_, aerr := notesdb.New(u.Tx()).AddNote(ctx, notesdb.AddNoteParams{OrgID: u.Organization(), ID: uuid.New(), Body: "silent"})
		return aerr
	}); !errors.Is(err, work.ErrUnrecorded) {
		t.Fatalf("a refused commit: %v", err)
	}
	if ran != 0 {
		t.Fatalf("%d functions ran without a commit", ran)
	}
}

// A function that panics is reported; the others run, and the work's outcome is the commit's.
func TestAPanickingAfterCommitFunctionIsContained(t *testing.T) {
	h := &hooked{w: newWorld(t)}
	after := false
	err := h.do(t, func(_ context.Context, u *work.Unit) error {
		var boom []int
		return errors.Join(work.AfterCommit(u, func() { _ = boom[1] }), work.AfterCommit(u, func() { after = true }))
	})
	if err != nil || !after || len(h.reports) != 1 {
		t.Fatalf("outcome %v, the next ran %v, reports %v", err, after, h.reports)
	}
}

// A unit takes a bounded number of functions, and no nil one.
func TestAUnitTakesABoundedNumberOfAfterCommitFunctions(t *testing.T) {
	h := &hooked{w: newWorld(t)}
	err := h.do(t, func(_ context.Context, u *work.Unit) error {
		for i := range work.DefaultMaxAfterCommit {
			if err := work.AfterCommit(u, func() {}); err != nil {
				t.Errorf("function %d: %v", i, err)
			}
		}
		if err := work.AfterCommit(u, func() {}); !errors.Is(err, work.ErrTooManyHooks) {
			t.Errorf("one past the bound: %v", err)
		}
		if err := work.AfterCommit(u, nil); !errors.Is(err, work.ErrTooManyHooks) {
			t.Errorf("a nil function: %v", err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
