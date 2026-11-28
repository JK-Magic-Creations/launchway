package eventsrc

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"time"
)

// Deliver hands one message to the event model. A nil answer means it was judged (started, filtered, or refused with
// a recorded reason: all of these are final and acknowledged); an error means try again later; ErrBusy slows the
// runner down.
type Deliver func(ctx context.Context, m Message) error

// Seen remembers message IDs for a source so a repeat is not delivered twice. It returns true when the ID is new.
type Seen interface {
	Claim(ctx context.Context, source, id string) (bool, error)
}

// Releaser is an optional part of Seen: it forgets an ID whose delivery failed after it was claimed, so the message
// may be offered again and delivered.
type Releaser interface {
	Release(ctx context.Context, source, id string) error
}

// Metrics are the counts of one source since the runner started, safe to read while it runs.
type Metrics struct {
	Received, Delivered, Duplicates, Failed, Poisoned, Acked, Polls, PollErrors atomic.Int64
	lastError                                                                   atomic.Value // string
	lastMessage                                                                 atomic.Int64 // Unix ms
	lag                                                                         atomic.Int64 // ms between a message's time and its delivery
	state                                                                       atomic.Value // string
}

// Snapshot is a copy of the metrics.
type Snapshot struct {
	State       string `json:"state"`
	LastError   string `json:"last_error,omitempty"`
	LastMessage int64  `json:"last_message_at,omitempty"`
	LagMS       int64  `json:"lag_ms"`
	Received    int64  `json:"received"`
	Delivered   int64  `json:"delivered"`
	Duplicates  int64  `json:"duplicates"`
	Failed      int64  `json:"failed"`
	Acked       int64  `json:"acked"`
}

// Snapshot reads the metrics.
func (m *Metrics) Snapshot() Snapshot {
	s, _ := m.state.Load().(string)
	e, _ := m.lastError.Load().(string)
	return Snapshot{State: s, LastError: e, LastMessage: m.lastMessage.Load(), LagMS: m.lag.Load(), Received: m.Received.Load(),
		Delivered: m.Delivered.Load(), Duplicates: m.Duplicates.Load(), Failed: m.Failed.Load(), Acked: m.Acked.Load()}
}

// States of a runner.
const (
	StateConnecting = "connecting"
	StateRunning    = "running"
	StateRetrying   = "retrying"
	StateStopped    = "stopped"
)

// Options tune a runner; zero values are the defaults.
type Options struct {
	// Batch is the most messages taken in one poll (default 10). Under back-pressure it halves down to 1 and grows
	// back by one after each clean batch.
	Batch int
	// MinBackoff and MaxBackoff bound the wait after a failure (default 1s and 1m); the wait doubles.
	MinBackoff, MaxBackoff time.Duration
	// Idle is the wait after an empty poll (default 200ms).
	Idle time.Duration
	Now  func() time.Time
}

func (o *Options) fill() {
	if o.Batch <= 0 {
		o.Batch = 10
	}
	if o.MinBackoff <= 0 {
		o.MinBackoff = time.Second
	}
	if o.MaxBackoff <= 0 {
		o.MaxBackoff = time.Minute
	}
	if o.Idle <= 0 {
		o.Idle = 200 * time.Millisecond
	}
	if o.Now == nil {
		o.Now = time.Now
	}
}

// Runner runs one source: it opens the consumer (again, with backoff, whenever it fails), polls, drops repeats,
// delivers, and acknowledges what was delivered.
type Runner struct {
	Source  string
	Adapter Adapter
	Config  Config
	Deliver Deliver
	Seen    Seen
	Options Options
	Metrics *Metrics
	// Poison, when set, is called with a message that failed MaxAttempts times (default 5); the message is then
	// acknowledged. It records why, in the event log.
	Poison      func(ctx context.Context, m Message, err error)
	MaxAttempts int
	mu          sync.Mutex
	tries       map[string]int
}

// Run blocks until ctx ends.
func (r *Runner) Run(ctx context.Context) {
	r.Options.fill()
	if r.Metrics == nil {
		r.Metrics = &Metrics{}
	}
	m := r.Metrics
	defer m.state.Store(StateStopped)
	backoff := r.Options.MinBackoff
	batch := r.Options.Batch
	fail := func(err error) {
		m.lastError.Store(err.Error())
		m.state.Store(StateRetrying)
		select {
		case <-ctx.Done():
		case <-time.After(backoff):
		}
		if backoff *= 2; backoff > r.Options.MaxBackoff {
			backoff = r.Options.MaxBackoff
		}
	}
	for ctx.Err() == nil {
		m.state.Store(StateConnecting)
		c, err := r.Adapter.Open(ctx, r.Config)
		if err != nil {
			fail(err)
			continue
		}
		m.state.Store(StateRunning)
		m.lastError.Store("")
		backoff = r.Options.MinBackoff
		for ctx.Err() == nil {
			n, err := r.once(ctx, c, &batch)
			if err != nil {
				_ = c.Close()
				fail(err)
				break
			}
			backoff = r.Options.MinBackoff
			if n == 0 {
				select {
				case <-ctx.Done():
				case <-time.After(r.Options.Idle):
				}
			}
		}
		_ = c.Close()
	}
}

// Nacker is an optional part of a Consumer: it gives messages back to the origin at once (a negative acknowledgement),
// so that they are offered again without waiting for a timeout. Messages are also given back by closing the consumer.
type Nacker interface {
	Nack(ctx context.Context, msgs []Message) error
}

// DefaultMaxAttempts is how many times a message may fail to be delivered before it is given up on.
const DefaultMaxAttempts = 5

// errRedeliver is returned by once when a delivery failed: the rest of the batch was given back and the connection is
// opened again, so that what the origin holds is offered in order.
type errRedeliver struct{ err error }

func (e errRedeliver) Error() string { return "a message could not be delivered: " + e.err.Error() }
func (e errRedeliver) Unwrap() error { return e.err }

// once takes one batch. A failed delivery ends the batch: what was delivered before it is acknowledged (so an origin
// that acknowledges by position, as Kafka does, never skips a message), the failed message and the rest are given
// back, and the connection is reopened. A message that has failed MaxAttempts times is given up on: Poison records why
// and the message is acknowledged, so one bad message cannot hold a source for ever.
func (r *Runner) once(ctx context.Context, c Consumer, batch *int) (int, error) {
	m := r.Metrics
	m.Polls.Add(1)
	msgs, err := c.Poll(ctx, *batch)
	if err != nil {
		m.PollErrors.Add(1)
		return 0, err
	}
	var done []Message
	busy := false
	var failure error
	rest := msgs
	for i, msg := range msgs {
		m.Received.Add(1)
		if msg.ID != "" && r.Seen != nil {
			fresh, err := r.Seen.Claim(ctx, r.Source, msg.ID)
			if err != nil {
				failure, rest = err, msgs[i:]
				break
			}
			if !fresh {
				m.Duplicates.Add(1)
				done = append(done, msg) // a repeat is taken off the origin too
				continue
			}
		}
		if err := r.Deliver(ctx, msg); err != nil {
			if rel, ok := r.Seen.(Releaser); ok && msg.ID != "" {
				_ = rel.Release(ctx, r.Source, msg.ID)
			}
			m.Failed.Add(1)
			m.lastError.Store(err.Error())
			if errors.Is(err, ErrBusy) {
				busy, rest = true, msgs[i:]
				break // the rest stay at the origin
			}
			if r.attempt(msg) >= r.maxAttempts() && r.Poison != nil {
				r.Poison(ctx, msg, err)
				r.forget(msg)
				m.Poisoned.Add(1)
				done = append(done, msg)
				continue
			}
			failure, rest = err, msgs[i:]
			break
		}
		r.forget(msg)
		m.Delivered.Add(1)
		now := r.Options.Now()
		m.lastMessage.Store(now.UnixMilli())
		if !msg.At.IsZero() {
			m.lag.Store(now.Sub(msg.At).Milliseconds())
		}
		done = append(done, msg)
		rest = msgs[i+1:]
	}
	if len(done) > 0 {
		if err := c.Ack(ctx, done); err != nil {
			return len(msgs), err
		}
		m.Acked.Add(int64(len(done)))
	}
	if (busy || failure != nil) && len(rest) > 0 {
		if n, ok := c.(Nacker); ok {
			_ = n.Nack(ctx, rest)
		}
	}
	if failure != nil {
		return len(msgs), errRedeliver{failure}
	}
	switch {
	case busy && *batch > 1:
		*batch /= 2
	case !busy && *batch < r.Options.Batch:
		*batch++
	}
	if busy {
		select {
		case <-ctx.Done():
		case <-time.After(r.Options.Idle):
		}
	}
	return len(msgs), nil
}

func (r *Runner) maxAttempts() int {
	if r.MaxAttempts > 0 {
		return r.MaxAttempts
	}
	return DefaultMaxAttempts
}

func attemptKey(m Message) string {
	if m.ID != "" {
		return m.ID
	}
	return m.Token
}

func (r *Runner) attempt(m Message) int {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.tries == nil || len(r.tries) > 10000 {
		r.tries = map[string]int{}
	}
	r.tries[attemptKey(m)]++
	return r.tries[attemptKey(m)]
}

func (r *Runner) forget(m Message) {
	r.mu.Lock()
	delete(r.tries, attemptKey(m))
	r.mu.Unlock()
}
