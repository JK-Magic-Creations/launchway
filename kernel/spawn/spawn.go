// Package spawn is the one place that starts a goroutine. Every task has a context, a
// name and a panic handler: a panic in the task is captured and returned as an error
// to whoever waits for it, instead of ending the process or vanishing.
package spawn

import (
	"context"
	"errors"
	"fmt"
	"runtime/debug"
)

// ErrNoName is the result of a task that was started without a name.
var ErrNoName = errors.New("spawn: a task needs a name")

// PanicError is the error of a task that panicked.
type PanicError struct {
	Task  string
	Value any
	Stack []byte
}

// Error describes the panic.
func (p *PanicError) Error() string {
	return fmt.Sprintf("task %s panicked: %v", p.Task, p.Value)
}

// Task is a running function.
type Task struct {
	name string
	done chan struct{}
	err  error
}

// Go runs fn in a new goroutine with ctx. A task with no name does not run, and its
// Wait returns ErrNoName.
func Go(ctx context.Context, name string, fn func(context.Context) error) *Task {
	t := &Task{name: name, done: make(chan struct{})}
	if name == "" {
		t.err = ErrNoName
		close(t.done)
		return t
	}
	go t.run(ctx, fn)
	return t
}

func (t *Task) run(ctx context.Context, fn func(context.Context) error) {
	defer close(t.done)
	defer func() {
		if v := recover(); v != nil {
			t.err = &PanicError{Task: t.name, Value: v, Stack: debug.Stack()}
		}
	}()
	t.err = fn(ctx)
}

// Name is the name the task was started with.
func (t *Task) Name() string { return t.name }

// Wait blocks until the task ends and returns its error, or a *PanicError when it
// panicked. It returns early with the context's error when ctx ends first.
func (t *Task) Wait(ctx context.Context) error {
	select {
	case <-t.done:
		return t.err
	case <-ctx.Done():
		return fmt.Errorf("wait for task %s: %w", t.name, ctx.Err())
	}
}
