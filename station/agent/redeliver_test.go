package agent

import (
	"context"
	"errors"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// late keeps one result, which the server takes at the delivery numbered takesAt.
type late struct {
	handle
	mu               sync.Mutex
	takesAt, deliver int
}

func (l *late) Deliver(context.Context, Work) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.deliver++
	return nil
}

func (l *late) Kept() ([]KeptItem, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.deliver >= l.takesAt {
		return nil, nil
	}
	return []KeptItem{{Item: uuid.UUID{9}, Fence: 3}}, nil
}

// What is kept is tried again with a wait that grows to five minutes, its lease is renewed, new work is taken meanwhile, and the server is
// told that the earlier run ended once nothing is kept.
func TestWhatIsKeptIsTriedAgainWhileNewWorkIsTaken(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	ran := make(chan struct{})
	k := &late{takesAt: 12, handle: func(context.Context, Work) (Result, error) {
		close(ran)
		return Result{Outcome: "succeeded", Code: "ok"}, nil
	}}
	srv := &fakeServer{script: [][]client.Item{{item(clk, "test.step")}}}
	var mu sync.Mutex
	var waits []time.Duration
	taken := make(chan struct{})
	a := newAgent(t, srv, clk, Config{Wait: func(ctx context.Context, reason string, d time.Duration) error {
		if reason != "the next try to send what was kept" {
			return ctx.Err()
		}
		<-taken // the work is taken before the second try
		mu.Lock()
		defer mu.Unlock()
		waits = append(waits, d)
		return ctx.Err()
	}})
	a.Register("test.step", k)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	<-ran
	if said := srv.saidSoFar(); len(said) != 0 {
		t.Errorf("the server was told while a result was kept: %+v", said)
	}
	close(taken)
	until(t, "the word that the earlier run ended", func() bool { return len(srv.saidSoFar()) > 0 })
	a.Stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	want := []time.Duration{}
	for _, s := range []int{1, 2, 4, 8, 16, 32, 64, 128, 256, 300, 300} {
		want = append(want, time.Duration(s)*time.Second)
	}
	if !slices.Equal(waits, want) || k.deliver != 12 {
		t.Errorf("%d deliveries with the waits %v, want %v", k.deliver, waits, want)
	}
	if renews := srv.renewed(); renews == 0 {
		t.Error("the lease of what is kept was not renewed")
	}
}

// saidSoFar are the calls of Drop and DropEarlier so far.
func (f *fakeServer) saidSoFar() []dropCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.drops)
}

func (f *fakeServer) renewed() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.renews
}

// shelf keeps what a test says it keeps, and counts the deliveries.
type shelf struct {
	handle
	mu      sync.Mutex
	kept    []KeptItem
	failure error
	deliver int
}

func (s *shelf) Deliver(context.Context, Work) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.deliver++
	return nil
}

func (s *shelf) Kept() ([]KeptItem, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.kept), s.failure
}

func (s *shelf) set(kept []KeptItem, failure error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.kept, s.failure = kept, failure
}

func (s *shelf) deliveries() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.deliver
}

// The server is told that an earlier run ended only once it is known that no result waits for it: not while what is kept cannot be listed.
// What is only to be removed does not hold the word back.
func TestTheWordThatAnEarlierRunEndedWaitsOnlyForResults(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	k := &shelf{failure: errors.New("the directory cannot be read")}
	srv := &fakeServer{}
	next := make(chan struct{})
	a := newAgent(t, srv, clk, Config{Wait: func(ctx context.Context, _ string, _ time.Duration) error {
		select {
		case <-next:
		case <-ctx.Done():
		}
		return ctx.Err()
	}})
	a.Register("test.step", k)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "a try", func() bool { return k.deliveries() > 0 })
	next <- struct{}{}
	until(t, "a second try", func() bool { return k.deliveries() > 1 })
	if said := srv.saidSoFar(); len(said) != 0 {
		t.Errorf("the server was told while nobody knew what was kept: %+v", said)
	}
	k.set([]KeptItem{{}}, nil)
	next <- struct{}{}
	until(t, "the word that the earlier run ended", func() bool { return len(srv.saidSoFar()) > 0 })
	a.Stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// What a step of this run could not deliver is tried again in this run.
func TestWhatAStepOfThisRunKeptIsDelivered(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	k := &shelf{}
	k.handle = func(context.Context, Work) (Result, error) {
		k.set([]KeptItem{{Item: uuid.UUID{9}, Fence: 3}}, nil)
		return Result{Started: true, Reported: true}, nil
	}
	srv := &fakeServer{script: [][]client.Item{{item(clk, "test.step")}}}
	a := newAgent(t, srv, clk, Config{})
	a.Register("test.step", k)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "tries of what the step kept", func() bool { return k.deliveries() > 3 })
	if srv.renewed() == 0 {
		t.Error("the lease of what is kept was not renewed")
	}
	a.Stop()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
