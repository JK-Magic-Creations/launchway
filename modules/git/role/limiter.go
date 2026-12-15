package role

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"time"
)

// Why a request waited for a slot and did not get one.
var (
	errBusy      = errors.New("role: the server is serving as many Git requests as it will")
	errCallerCap = errors.New("role: the caller already has as many Git requests running as one caller may")
)

// limiter caps the Git processes serving requests at once, and one caller's share of them.
type limiter struct {
	slots     chan struct{}
	perCaller int

	mu      sync.Mutex
	callers map[string]int
	waiters int
}

func newLimiter(total, perCaller int) *limiter {
	return &limiter{slots: make(chan struct{}, total), perCaller: perCaller, callers: map[string]int{}}
}

// errGone is a wait for a slot that ended because the repository the request waited for was deleted.
var errGone = errors.New("role: the repository was deleted while the request waited")

// acquire takes a slot for the caller, waiting up to wait for one to be free, or until gone is closed. A caller at its share is
// refused at once, so one caller cannot hold the line. The returned function gives the slot back.
func (l *limiter) acquire(ctx context.Context, caller string, wait time.Duration, gone <-chan struct{}) (func(), error) {
	l.mu.Lock()
	if l.callers[caller] >= l.perCaller {
		l.mu.Unlock()
		return nil, errCallerCap
	}
	l.callers[caller]++
	l.mu.Unlock()
	undo := func() {
		l.mu.Lock()
		if l.callers[caller]--; l.callers[caller] <= 0 {
			delete(l.callers, caller)
		}
		l.mu.Unlock()
	}
	waitCtx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	l.addWaiter(1)
	defer l.addWaiter(-1)
	select {
	case l.slots <- struct{}{}:
		return func() { <-l.slots; undo() }, nil
	case <-gone:
		undo()
		return nil, errGone
	case <-waitCtx.Done():
		undo()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errBusy
	}
}

func (l *limiter) addWaiter(n int) {
	l.mu.Lock()
	l.waiters += n
	l.mu.Unlock()
}

// waiting is how many requests are waiting for a slot.
func (l *limiter) waiting() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.waiters
}

// limitedBuffer keeps the first max bytes written to it and drops the rest, so a process that writes without end to its error
// output cannot grow the server's memory.
type limitedBuffer struct {
	buf *bytes.Buffer
	max int
}

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if room := b.max - b.buf.Len(); room > 0 {
		b.buf.Write(p[:min(len(p), room)])
	}
	return len(p), nil
}
