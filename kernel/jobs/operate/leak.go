package operate

import (
	"context"
	"strconv"
	"sync"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// DefaultMaxLeaked is how many runs of one kind's handler may be going on after they were told to stop before the kind is parked.
const DefaultMaxLeaked = 3

// leaks counts, for each kind, the runs the server gave up waiting for that have not ended: a handler that ignores its context
// keeps its goroutine, and a kind whose handlers do it again and again would fill the process with them.
type leaks struct {
	mu sync.Mutex
	n  map[string]int
}

func (l *leaks) add(kind string, delta int) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.n == nil {
		l.n = map[string]int{}
	}
	l.n[kind] += delta
	return l.n[kind]
}

func (l *leaks) count(kind string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.n[kind]
}

// runHandler runs fn on a task of its own, so that a panic comes back as an error of the run, and waits for it until ctx ends. A
// run that ends no sooner than the context is given up on, counted as leaked until it does end, and the Observer is told.
func (q *Queue) runHandler(ctx context.Context, kind string, fn func(context.Context) error) error {
	var mu sync.Mutex
	var ended, abandoned bool
	task := spawn.Go(ctx, "jobs.handler."+kind, func(c context.Context) error {
		defer func() {
			mu.Lock()
			defer mu.Unlock()
			ended = true
			if abandoned {
				q.obs.Leaked(kind, q.leaked.add(kind, -1))
			}
		}()
		return fn(c)
	})
	err := task.Wait(ctx)
	if err != nil {
		mu.Lock()
		if !ended {
			abandoned = true
			q.obs.Leaked(kind, q.leaked.add(kind, 1))
		}
		mu.Unlock()
	}
	return err
}

// leakReason is what a job of a kind whose handlers leak is parked with.
func leakReason(kind string, n int) string {
	return "kind " + kind + " is parked: " + strconv.Itoa(n) + " runs of its handler ignored their cancellation and are still going; fix the handler to stop when its context ends, or restart the server, then retry the job"
}
