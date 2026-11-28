package runner

import (
	"context"
	"sync"
	"time"
)

// stepContext is the context steps run under. It is ctx itself, unless a shutdown grace is set: then
// it ends only that long after ctx does, so running steps can finish.
func (r *Runner) stepContext(ctx context.Context) context.Context {
	if r.ShutdownGrace <= 0 {
		return ctx
	}
	sc, cancel := context.WithCancel(context.WithoutCancel(ctx))
	go func() {
		<-ctx.Done()
		r.Log.Info("stopping: no new steps are taken; running steps may finish", "grace", r.ShutdownGrace)
		select {
		case <-time.After(r.ShutdownGrace):
			r.Log.Warn("the shutdown grace ended; running steps are stopped and handed back")
		case <-r.stepsDone():
		}
		cancel()
	}()
	return sc
}

// holding counts steps in hand, and tells BusyChange when the count leaves or reaches zero.
func (r *Runner) holding(delta int) {
	r.busy.mu.Lock()
	before := r.busy.n
	r.busy.n += delta
	after := r.busy.n
	r.busy.mu.Unlock()
	if r.BusyChange != nil && (before == 0) != (after == 0) {
		r.BusyChange(after > 0)
	}
}

// stepsDone is closed when no step is in hand; used to end the grace early.
func (r *Runner) stepsDone() <-chan struct{} {
	ch := make(chan struct{})
	go func() {
		for {
			r.busy.mu.Lock()
			n := r.busy.n
			r.busy.mu.Unlock()
			if n == 0 {
				close(ch)
				return
			}
			time.Sleep(200 * time.Millisecond)
		}
	}()
	return ch
}

// busyCount is the number of steps in hand.
type busyCount struct {
	mu sync.Mutex
	n  int
}
