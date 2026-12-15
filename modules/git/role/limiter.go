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
}

func newLimiter(total, perCaller int) *limiter {
	return &limiter{slots: make(chan struct{}, total), perCaller: perCaller, callers: map[string]int{}}
}

// acquire takes a slot for the caller, waiting up to wait for one to be free. A caller at its share is refused at once, so one
// caller cannot hold the line. The returned function gives the slot back.
func (l *limiter) acquire(ctx context.Context, caller string, wait time.Duration) (func(), error) {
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
	select {
	case l.slots <- struct{}{}:
		return func() { <-l.slots; undo() }, nil
	case <-waitCtx.Done():
		undo()
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, errBusy
	}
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
