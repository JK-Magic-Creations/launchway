package role

import (
	"context"
	"sync"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// activity counts work that must actually exit before a server can finish stopping. A full activity refuses more work; zero means
// no limit. Its zero value is ready to use.
type activity struct {
	mu   sync.Mutex
	n    int
	idle chan struct{}
}

// begin adds work unless the server has stopped or limit has been reached. Checking stopped under the same lock as the count means
// a Wait that follows shutdown cannot miss a late entrant.
func (a *activity) begin(stopped <-chan struct{}, limit int) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	select {
	case <-stopped:
		return false
	default:
	}
	if limit > 0 && a.n >= limit {
		return false
	}
	if a.n == 0 {
		a.idle = make(chan struct{})
	}
	a.n++
	return true
}

func (a *activity) done() {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.n--
	if a.n == 0 {
		close(a.idle)
	}
}

// runReserved hands an existing activity count to the task, which keeps it even if Wait returns early.
func (a *activity) runReserved(ctx context.Context, name string, fn func(context.Context) error) error {
	task := spawn.Go(ctx, name, func(c context.Context) error {
		defer a.done()
		return fn(c)
	})
	if err := task.Wait(ctx); err != nil {
		if ctx.Err() != nil {
			return context.Cause(ctx)
		}
		return err
	}
	return nil
}

// wait returns when all work has actually exited, not merely when its context was canceled.
func (a *activity) wait(ctx context.Context) error {
	a.mu.Lock()
	if a.n == 0 {
		a.mu.Unlock()
		return nil
	}
	idle := a.idle
	a.mu.Unlock()
	select {
	case <-idle:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
