package agent

import (
	"context"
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

func (l *late) Kept() []KeptItem {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.deliver >= l.takesAt {
		return nil
	}
	return []KeptItem{{Item: uuid.UUID{9}, Fence: 3}}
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
