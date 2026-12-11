package spawn_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

func TestTaskReturnsItsError(t *testing.T) {
	boom := errors.New("boom")
	task := spawn.Go(t.Context(), "fails", func(context.Context) error { return boom })
	if err := task.Wait(t.Context()); !errors.Is(err, boom) {
		t.Fatalf("got %v, want boom", err)
	}
	if task.Name() != "fails" {
		t.Fatalf("name %q", task.Name())
	}
	ok := spawn.Go(t.Context(), "works", func(context.Context) error { return nil })
	if err := ok.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestPanicIsCapturedWithItsStack(t *testing.T) {
	task := spawn.Go(t.Context(), "panics", func(context.Context) error { panic("oops") })
	var pe *spawn.PanicError
	if err := task.Wait(t.Context()); !errors.As(err, &pe) || pe.Value != "oops" || len(pe.Stack) == 0 {
		t.Fatalf("got %v, want a PanicError with a stack", err)
	}
	if testlib.ErrorText(pe) == "" {
		t.Fatal("empty panic text")
	}
}

func TestATaskWithoutANameDoesNotRun(t *testing.T) {
	ran := false
	task := spawn.Go(t.Context(), "", func(context.Context) error { ran = true; return nil })
	if err := task.Wait(t.Context()); !errors.Is(err, spawn.ErrNoName) || ran {
		t.Fatalf("got %v, ran %v", err, ran)
	}
}

func TestWaitStopsWhenItsContextEnds(t *testing.T) {
	release := make(chan struct{})
	task := spawn.Go(t.Context(), "blocked", func(context.Context) error { <-release; return nil })
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := task.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want canceled", err)
	}
	close(release)
	if err := task.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func TestSurfaceIsPinned(t *testing.T) {
	testlib.PinSurface(t, ".", []string{"ErrNoName", "Go", "PanicError", "PanicError.Error", "PanicError.Stack", "PanicError.Task", "PanicError.Value", "Task", "Task.Name", "Task.Wait"})
}
