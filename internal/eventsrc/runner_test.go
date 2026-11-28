package eventsrc

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type memSeen struct {
	mu sync.Mutex
	m  map[string]bool
}

func (s *memSeen) Claim(_ context.Context, src, id string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.m == nil {
		s.m = map[string]bool{}
	}
	if s.m[src+"|"+id] {
		return false, nil
	}
	s.m[src+"|"+id] = true
	return true, nil
}

type fakeAdapter struct {
	c     *PushConsumer
	opens atomic.Int32
	fail  atomic.Int32 // opens that fail first
}

func (f *fakeAdapter) Schema() Schema { return Schema{Kind: "fake"} }
func (f *fakeAdapter) Open(context.Context, Config) (Consumer, error) {
	f.opens.Add(1)
	if f.fail.Add(-1) >= 0 {
		return nil, errors.New("connection refused")
	}
	return f.c, nil
}

func run(t *testing.T, a Adapter, d Deliver, seen Seen) (*Runner, func()) {
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runner{Source: "s", Adapter: a, Deliver: d, Seen: seen, Options: Options{Batch: 8, MinBackoff: 5 * time.Millisecond, MaxBackoff: 20 * time.Millisecond, Idle: 5 * time.Millisecond}}
	r.Metrics = &Metrics{}
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	return r, func() { cancel(); <-done }
}

func waitFor(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for i := 0; i < 400; i++ {
		if ok() {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", what)
}

func TestDeliveredMessagesAreAcknowledgedAndRepeatsAreDropped(t *testing.T) {
	f := &fakeAdapter{c: NewPush(100)}
	var got sync.Map
	r, stop := run(t, f, func(_ context.Context, m Message) error { got.Store(string(m.Body), true); return nil }, &memSeen{})
	defer stop()
	for i := range 5 {
		_ = f.c.Push(Message{ID: fmt.Sprint("m", i%3), Token: fmt.Sprint("t", i), Body: []byte(fmt.Sprint("b", i))})
	}
	waitFor(t, "five acknowledged", func() bool { return r.Metrics.Acked.Load() == 5 })
	s := r.Metrics.Snapshot()
	if s.Delivered != 3 || s.Duplicates != 2 || s.Received != 5 || s.State != StateRunning {
		t.Fatalf("%+v", s)
	}
}

func TestAFailedDeliveryIsOfferedAgainAndNotAcknowledgedUntilItWorks(t *testing.T) {
	f := &fakeAdapter{c: NewPush(10)}
	var tries atomic.Int32
	r, stop := run(t, f, func(context.Context, Message) error {
		if tries.Add(1) < 3 {
			return errors.New("the server is restarting")
		}
		return nil
	}, nil)
	defer stop()
	_ = f.c.Push(Message{Token: "t", Body: []byte("x")})
	waitFor(t, "ack", func() bool { return r.Metrics.Acked.Load() == 1 })
	if s := r.Metrics.Snapshot(); s.Failed != 2 || s.Delivered != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestAConnectionThatFailsIsRetriedWithBackoffAndTheErrorIsShown(t *testing.T) {
	f := &fakeAdapter{c: NewPush(10)}
	f.fail.Store(2)
	r, stop := run(t, f, func(context.Context, Message) error { return nil }, nil)
	defer stop()
	waitFor(t, "running after retries", func() bool { return r.Metrics.Snapshot().State == StateRunning })
	if f.opens.Load() != 3 {
		t.Errorf("%d opens", f.opens.Load())
	}
	_ = f.c.Push(Message{Token: "t"})
	waitFor(t, "ack", func() bool { return r.Metrics.Acked.Load() == 1 })
}

func TestBusyHoldsTheRestAtTheOriginAndShrinksTheBatch(t *testing.T) {
	f := &fakeAdapter{c: NewPush(100)}
	var busy atomic.Bool
	busy.Store(true)
	r, stop := run(t, f, func(context.Context, Message) error {
		if busy.Load() {
			return ErrBusy
		}
		return nil
	}, nil)
	defer stop()
	for i := range 20 {
		_ = f.c.Push(Message{Token: fmt.Sprint(i)})
	}
	waitFor(t, "busy answers", func() bool { return r.Metrics.Failed.Load() >= 3 })
	if r.Metrics.Acked.Load() != 0 || r.Metrics.Received.Load() > r.Metrics.Failed.Load()*8 {
		t.Fatalf("%+v", r.Metrics.Snapshot())
	}
	busy.Store(false)
	waitFor(t, "all twenty acknowledged", func() bool { return r.Metrics.Acked.Load() == 20 })
}

func TestValidateAndRegistry(t *testing.T) {
	for _, k := range []string{"webhook", "cron", "sqs", "s3"} {
		if _, ok := Lookup(k); !ok {
			t.Errorf("%s is not registered", k)
		}
	}
	if err := Validate("sqs", Config{Settings: map[string]string{"queue_url": "q"}}); err == nil {
		t.Error("a missing secret passed")
	}
	if err := Validate("sqs", Config{Settings: map[string]string{"queue_url": "q", "bogus": "1"}, Secrets: map[string]string{"access_key": "a", "secret_key": "b"}}); err == nil {
		t.Error("an unknown setting passed")
	}
	if err := Validate("sqs", Config{Settings: map[string]string{"queue_url": "q"}, Secrets: map[string]string{"access_key": "a", "secret_key": "b"}}); err != nil {
		t.Error(err)
	}
	if err := Validate("nope", Config{}); err == nil {
		t.Error("an unknown kind passed")
	}
}

func TestAFailureEndsTheBatchSoNothingAfterItIsAcknowledgedAndAPoisonMessageIsGivenUp(t *testing.T) {
	f := &fakeAdapter{c: NewPush(10)}
	var order []string
	var mu sync.Mutex
	var poisoned atomic.Int32
	ctx, cancel := context.WithCancel(context.Background())
	r := &Runner{Source: "s", Adapter: f, Options: Options{Batch: 8, MinBackoff: time.Millisecond, MaxBackoff: 5 * time.Millisecond, Idle: time.Millisecond}, Metrics: &Metrics{},
		Deliver: func(_ context.Context, m Message) error {
			if string(m.Body) == "bad" {
				return errors.New("cannot be handled")
			}
			mu.Lock()
			order = append(order, string(m.Body))
			mu.Unlock()
			return nil
		},
		Poison: func(context.Context, Message, error) { poisoned.Add(1) }}
	done := make(chan struct{})
	go func() { r.Run(ctx); close(done) }()
	defer func() { cancel(); <-done }()
	for _, b := range []string{"one", "bad", "two"} {
		_ = f.c.Push(Message{Token: b, ID: b, Body: []byte(b)})
	}
	waitFor(t, "all three acknowledged", func() bool { return r.Metrics.Acked.Load() == 3 })
	mu.Lock()
	defer mu.Unlock()
	if len(order) != 2 || order[0] != "one" || order[1] != "two" || poisoned.Load() != 1 || r.Metrics.Poisoned.Load() != 1 {
		t.Fatalf("order %v, poisoned %d", order, poisoned.Load())
	}
}
