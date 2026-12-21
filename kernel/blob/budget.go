package blob

import (
	"context"
	"sync"
)

// budget is a number of bytes that requests take for as long as they hold memory, and give back: a request that finds none left
// waits until another gives some back or its context ends. It is the one place the memory of the parts of uploads is counted.
type budget struct {
	mu   sync.Mutex
	free int64
	// wake is closed, and replaced, whenever bytes are given back: the waiters look again.
	wake chan struct{}
}

func newBudget(total int64) *budget { return &budget{free: total, wake: make(chan struct{})} }

// take waits until n bytes are free and takes them, or ends with the context's error. A request for more than the budget can never
// be given waits for the context, so callers ask only for what the configuration allows (a part is at most the budget).
func (b *budget) take(ctx context.Context, n int64) error {
	for {
		b.mu.Lock()
		if b.free >= n {
			b.free -= n
			b.mu.Unlock()
			return nil
		}
		wake := b.wake
		b.mu.Unlock()
		select {
		case <-wake:
		case <-ctx.Done():
			return ctx.Err()
		}
	}
}

// give returns bytes taken, and wakes the requests that wait.
func (b *budget) give(n int64) {
	b.mu.Lock()
	b.free += n
	close(b.wake)
	b.wake = make(chan struct{})
	b.mu.Unlock()
}
