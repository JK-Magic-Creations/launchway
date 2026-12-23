package role

import (
	"bytes"
	"container/list"
	"context"
	"errors"
	"sync"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// Why a request waited for a slot and did not get one, or was not let in.
var (
	errBusy      = errors.New("role: the server is serving as many Git requests as it will")
	errCallerCap = errors.New("role: the caller already has as many Git requests running as one caller may")
	errPending   = errors.New("role: the server is holding as many requests waiting as it will")
)

// bucketsToKeep is how many callers the rate limit tracks at once. A caller that is not tracked is not limited by rate, which is
// a fairness aid: the slots and the pending bound are what hold the server's load.
const bucketsToKeep = 1 << 16

// limiter caps the Git processes serving requests at once, one caller's share of them, the requests that wait, and the rate of one
// caller's requests.
type limiter struct {
	slots      chan struct{}
	perCaller  int
	maxPending int
	rate       float64 // requests a second
	burst      float64
	clock      clock.Clock

	// Those with no sign-in have all together maxAnonymous of the slots, and one address perAnonymous of them.
	maxAnonymous, perAnonymous int

	mu        sync.Mutex
	anonymous int
	callers   map[string]int
	waiters   int
	// moved is closed, and replaced, each time a request starts or stops waiting for a slot.
	moved   chan struct{}
	pending int
	buckets map[string]*bucket
	recent  *list.List
}

// bucket is a caller's allowance of requests: tokens that fill at the limiter's rate up to its burst.
type bucket struct {
	tokens  float64
	at      time.Time
	element *list.Element
}

func newLimiter(l Limits, clk clock.Clock) *limiter {
	return &limiter{slots: make(chan struct{}, l.MaxConcurrent), perCaller: l.MaxPerCaller, maxPending: l.MaxPending, maxAnonymous: l.MaxAnonymous, perAnonymous: l.MaxPerAnonymous,
		rate: float64(l.RatePerCaller), burst: float64(l.RateBurst), clock: clk, callers: map[string]int{}, buckets: map[string]*bucket{}, recent: list.New()}
}

// admit counts a request that is waiting to run, and refuses it when as many are waiting as may. The returned function says the
// request is no longer waiting (it holds a slot, or is over), and may be called more than once.
func (l *limiter) admit() (func(), error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.pending >= l.maxPending {
		return nil, errPending
	}
	l.pending++
	var once sync.Once
	return func() {
		once.Do(func() {
			l.mu.Lock()
			l.pending--
			l.mu.Unlock()
		})
	}, nil
}

// allow takes one request from the caller's allowance. When there is none it says how long until there is.
func (l *limiter) allow(key string) (time.Duration, bool) {
	now := l.clock.Now()
	l.mu.Lock()
	defer l.mu.Unlock()
	b := l.buckets[key]
	if b == nil {
		if len(l.buckets) >= bucketsToKeep {
			oldest := l.recent.Back()
			oldestKey, ok := oldest.Value.(string)
			if !ok {
				return 0, false
			}
			delete(l.buckets, oldestKey)
			_ = l.recent.Remove(oldest)
		}
		b = &bucket{tokens: l.burst, at: now}
		b.element = l.recent.PushFront(key)
		l.buckets[key] = b
	} else {
		l.recent.MoveToFront(b.element)
	}
	b.tokens = min(l.burst, b.tokens+now.Sub(b.at).Seconds()*l.rate)
	b.at = now
	if b.tokens < 1 {
		return time.Duration((1 - b.tokens) / l.rate * float64(time.Second)), false
	}
	b.tokens--
	return 0, true
}

// errGone is a wait for a slot that ended because the repository the request waited for was deleted.
var errGone = errors.New("role: the repository was deleted while the request waited")

// acquireAnonymous is acquire for a caller with no sign-in, named by its address: refused at once when those with none have
// their share of the slots, or the address has its own.
func (l *limiter) acquireAnonymous(ctx context.Context, caller string, wait time.Duration, gone <-chan struct{}) (func(), error) {
	l.mu.Lock()
	switch {
	case l.anonymous >= l.maxAnonymous:
		l.mu.Unlock()
		return nil, errBusy
	case l.callers[caller] >= l.perAnonymous:
		l.mu.Unlock()
		return nil, errCallerCap
	}
	l.anonymous++
	l.mu.Unlock()
	var once sync.Once
	leave := func() {
		once.Do(func() {
			l.mu.Lock()
			l.anonymous--
			l.mu.Unlock()
		})
	}
	release, err := l.acquire(ctx, caller, wait, gone)
	if err != nil {
		leave()
		return nil, err
	}
	return func() { release(); leave() }, nil
}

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
	select {
	case l.slots <- struct{}{}: // free now, also for a caller that does not wait
		return func() { <-l.slots; undo() }, nil
	default:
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
	if l.moved != nil {
		close(l.moved)
		l.moved = nil
	}
	l.mu.Unlock()
}

// waitUntilWaiting returns once at least n requests are waiting for a slot, or when ctx ends.
func (l *limiter) waitUntilWaiting(ctx context.Context, n int) error {
	for {
		l.mu.Lock()
		if l.waiters >= n {
			l.mu.Unlock()
			return nil
		}
		if l.moved == nil {
			l.moved = make(chan struct{})
		}
		moved := l.moved
		l.mu.Unlock()
		select {
		case <-moved:
		case <-ctx.Done():
			return ctx.Err()
		}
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
