package blob

import (
	"context"
	"fmt"
	"sync"

	"github.com/google/uuid"
)

// budget is a number of bytes that requests take for as long as they hold memory, and give back: a request that finds none left
// waits until another gives some back or its context ends. It is the one place the memory of the parts of uploads is counted. Each
// Organization may hold at most its share of the whole, so one cannot take it all from the rest.
type budget struct {
	mu                 sync.Mutex
	total, share, free int64
	// held is what each Organization that holds any has taken.
	held map[uuid.UUID]int64
	// wake is closed, and replaced, whenever bytes are given back: the waiters look again.
	wake chan struct{}
}

func newBudget(total, share int64) *budget {
	return &budget{total: total, share: share, free: total, held: map[uuid.UUID]int64{}, wake: make(chan struct{})}
}

// take waits until n bytes are free, and within the Organization's share, and takes them, or ends with the context's error. A request
// for nothing, for less, or for more than could ever be given (the budget, or one Organization's share of it) is refused at once: a
// count that is not one a buffer can have must never move the budget.
func (b *budget) take(ctx context.Context, org uuid.UUID, n int64) error {
	if n <= 0 || n > b.total || n > b.share {
		return fmt.Errorf("%w: a buffer of %d bytes is not one the memory for uploads can give (%d in all, %d to an Organization)", ErrInvalid, n, b.total, b.share)
	}
	for {
		b.mu.Lock()
		if b.free >= n && b.held[org] <= b.share-n {
			b.free -= n
			b.held[org] += n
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

// give returns bytes an Organization took, and wakes the requests that wait.
func (b *budget) give(org uuid.UUID, n int64) {
	b.mu.Lock()
	b.free += n
	if b.held[org] -= n; b.held[org] <= 0 {
		delete(b.held, org)
	}
	close(b.wake)
	b.wake = make(chan struct{})
	b.mu.Unlock()
}
