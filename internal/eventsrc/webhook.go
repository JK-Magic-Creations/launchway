package eventsrc

import (
	"context"
	"errors"
	"sync"
	"time"
)

// The signed webhook is the adapter that is pushed to instead of polled: the server's route for a source's address
// verifies the call and judges it directly (internal/api, internal/source), and describes itself here so that every
// kind of source is listed, validated and shown the same way. PushConsumer is its form as a Consumer, for a runner that
// is fed by something that cannot be polled (a test, or a Detachment relaying a call).

func init() { Register(webhookAdapter{}) }

type webhookAdapter struct{}

func (webhookAdapter) Schema() Schema {
	return Schema{Kind: "webhook", Summary: "A signed call to the source's own address (HMAC with a timestamp, sealed secret)",
		Fields: []Field{{Name: "secret", Help: "the signing secret; made for you and shown once", Secret: true}}}
}

func (webhookAdapter) Open(context.Context, Config) (Consumer, error) { return NewPush(64), nil }

// PushConsumer is a Consumer fed with Push.
type PushConsumer struct {
	mu     sync.Mutex
	q      []Message
	cap    int
	closed bool
	acked  map[string]bool
}

// NewPush makes a consumer that holds at most capacity unacknowledged messages.
func NewPush(capacity int) *PushConsumer {
	return &PushConsumer{cap: capacity, acked: map[string]bool{}}
}

// ErrFull is what Push answers when the consumer holds capacity messages: the caller answers its own sender "busy".
var ErrFull = errors.New("the source is full")

// Push adds a message.
func (p *PushConsumer) Push(m Message) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return errors.New("closed")
	}
	if len(p.q) >= p.cap {
		return ErrFull
	}
	p.q = append(p.q, m)
	return nil
}

// Poll returns what has been pushed.
func (p *PushConsumer) Poll(ctx context.Context, max int) ([]Message, error) {
	deadline := time.Now().Add(250 * time.Millisecond)
	for {
		p.mu.Lock()
		if n := min(max, len(p.q)); n > 0 {
			out := append([]Message(nil), p.q[:n]...)
			p.mu.Unlock()
			return out, nil
		}
		p.mu.Unlock()
		if time.Now().After(deadline) || ctx.Err() != nil {
			return nil, nil
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// Ack removes acknowledged messages.
func (p *PushConsumer) Ack(_ context.Context, msgs []Message) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	gone := map[string]bool{}
	for _, m := range msgs {
		gone[m.Token] = true
	}
	kept := p.q[:0]
	for _, m := range p.q {
		if !gone[m.Token] {
			kept = append(kept, m)
		}
	}
	p.q = kept
	return nil
}

// Health is always well: nothing is connected.
func (p *PushConsumer) Health(context.Context) error { return nil }

// Close stops accepting.
func (p *PushConsumer) Close() error { p.mu.Lock(); p.closed = true; p.mu.Unlock(); return nil }
