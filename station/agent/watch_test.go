package agent

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// deafServer takes a claim and never answers it, whatever its context says: the way a stuck connection looks to the loop.
type deafServer struct {
	fakeServer
	asked, free chan struct{}
	once        sync.Once
}

func (d *deafServer) Claim(context.Context, int, int) ([]client.Item, error) {
	d.once.Do(func() { close(d.asked) })
	<-d.free
	return nil, errors.New("nobody hears this")
}

// watchedAgent is an agent whose watch beats when the test says so.
func watchedAgent(t *testing.T, srv Server, clk clock.Clock, log slog.Handler) (*Agent, *wait.FakePacer) {
	t.Helper()
	pacer := wait.NewFakePacer()
	return newAgent(t, srv, clk, Config{Pacer: pacer, Log: slog.New(log)}), pacer
}

// A loop that asked for work and hears nothing for longer than any answer takes ends the program with the reason, so that it is started again.
func TestALoopThatIsStuckEndsTheProgram(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	srv := &deafServer{asked: make(chan struct{}), free: make(chan struct{})}
	defer close(srv.free)
	log := &logLines{}
	a, pacer := watchedAgent(t, srv, clk, log)
	done := runAgent(t.Context(), a)
	<-srv.asked
	clk.Advance(defaultStall)
	until(t, "a look at a loop that is within its time", func() bool { pacer.Advance(watchBeat); return log.has("at work") })
	if log.has("stuck") {
		t.Fatal("a loop within its time was judged stuck")
	}
	clk.Advance(time.Second)
	until(t, "the end of the program", func() bool { pacer.Advance(watchBeat); return len(done) == 1 })
	if err := <-done; !errors.Is(err, ErrStalled) || !log.has("stuck") {
		t.Errorf("the program ended with %v", err)
	}
}

// A Station whose slots are all taken by work that runs asks for nothing, for as long as the work takes, and is not stuck.
func TestALongStepIsNoStall(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	it.LeaseExpiresAt = clk.Now().Add(24 * time.Hour)
	srv := &fakeServer{script: [][]client.Item{{it}}, lease: client.Lease{LeaseSeconds: 86400}}
	log := &logLines{}
	a, pacer := watchedAgent(t, srv, clk, log)
	running, end := make(chan struct{}), make(chan struct{})
	a.Register("test.step", handle(func(context.Context, Work) (Result, error) {
		close(running)
		<-end
		return Result{Outcome: "succeeded", Code: "ok"}, nil
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	<-running
	clk.Advance(3 * defaultStall)
	until(t, "the word that the Station is at work", func() bool { pacer.Advance(watchBeat); return log.has("at work") })
	close(end)
	until(t, "the finish", func() bool { _, f, _ := srv.counts(); return f == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Errorf("the Station ended with %v", err)
	}
}

// Work that was lost and never ends holds its slot for good: once that has lasted longer than any end of a step takes, the program ends.
func TestLostWorkThatNeverEndsEndsTheProgram(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	srv := &fakeServer{script: [][]client.Item{{it}}, renewErr: &client.Error{Status: 409, Code: "conflict"}}
	log := &logLines{}
	a, pacer := watchedAgent(t, srv, clk, log)
	never := make(chan struct{})
	defer close(never)
	lost := make(chan struct{})
	a.Register("test.step", handle(func(ctx context.Context, _ Work) (Result, error) {
		<-ctx.Done()
		close(lost)
		<-never
		return Result{}, ctx.Err()
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "the item to be lost", func() bool { pacer.Advance(watchBeat); return closed(lost) })
	clk.Advance(defaultStall + time.Second)
	until(t, "the word that the program ends", func() bool { pacer.Advance(watchBeat); return log.has("stuck") })
	cancel()
	if err := <-done; !errors.Is(err, ErrStalled) {
		t.Errorf("the program ended with %v", err)
	}
}

// times is how many messages that hold the text were logged.
func (l *logLines) times(text string) (n int) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, m := range l.msgs {
		if strings.Contains(m, text) {
			n++
		}
	}
	return n
}

// losing is a server that no longer knows one item, and renews the others.
type losing struct {
	*fakeServer
	item uuid.UUID
}

func (l losing) Renew(ctx context.Context, item uuid.UUID, fence int64) (client.Lease, error) {
	if item == l.item {
		return client.Lease{}, &client.Error{Status: 409, Code: "conflict"}
	}
	return l.fakeServer.Renew(ctx, item, fence)
}

// Lost work that never ends does not end the program while another step works beside it: that one goes on to its end, and the log says
// what is wrong.
func TestAHungStepDoesNotEndTheHealthyOneBesideIt(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	hung, healthy := item(clk, "test.hung"), item(clk, "test.step")
	healthy.LeaseExpiresAt = clk.Now().Add(24 * time.Hour)
	srv := losing{&fakeServer{script: [][]client.Item{{hung, healthy}}, lease: client.Lease{LeaseSeconds: 86400}}, hung.Item}
	log, pacer := &logLines{}, wait.NewFakePacer()
	a := newAgent(t, srv, clk, Config{Pacer: pacer, Log: slog.New(log), Slots: 2})
	never, lost, works, end := make(chan struct{}), make(chan struct{}), make(chan struct{}), make(chan struct{})
	defer close(never)
	a.Register("test.hung", handle(func(ctx context.Context, _ Work) (Result, error) {
		<-ctx.Done()
		close(lost)
		<-never
		return Result{}, ctx.Err()
	}))
	a.Register("test.step", handle(func(ctx context.Context, _ Work) (Result, error) {
		close(works)
		select {
		case <-end:
			return Result{Outcome: "succeeded", Code: "ok"}, nil
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	<-works
	until(t, "the item to be lost", func() bool { pacer.Advance(watchBeat); return closed(lost) })
	clk.Advance(3 * defaultStall)
	// Twice: the beat that says it first may have looked at the loop before the clock moved.
	until(t, "the word that lost work keeps a slot, twice", func() bool { pacer.Advance(watchBeat); return log.times("keeps its slots") >= 2 })
	if log.has("stuck") || len(done) != 0 {
		t.Fatal("one hung step ended the program and the healthy step with it")
	}
	close(end)
	until(t, "the finish of the healthy step", func() bool { _, f, _ := srv.counts(); return f == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Errorf("the Station ended with %v", err)
	}
}

// keeping is a handler with a result of an earlier run on its disk.
type keeping struct {
	handle
	mu    sync.Mutex
	order []string
	kept  bool
}

func (k *keeping) note(what string) {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.order = append(k.order, what)
}

func (k *keeping) said() []string {
	k.mu.Lock()
	defer k.mu.Unlock()
	return slices.Clone(k.order)
}

func (k *keeping) Recover(context.Context) error { k.note("recover"); return nil }
func (k *keeping) Deliver(context.Context, Work) error {
	k.note("deliver")
	return nil
}
func (k *keeping) Kept() ([]KeptItem, error) {
	if !k.kept {
		return nil, nil
	}
	return []KeptItem{{Item: uuid.UUID{1}, Fence: 1}}, nil
}

// orderedServer notes what the server is told in the order of the handler's own notes.
type orderedServer struct {
	*fakeServer
	k *keeping
}

func (o orderedServer) DropEarlier(ctx context.Context, own bool) error {
	o.k.note("tell")
	return o.fakeServer.DropEarlier(ctx, own)
}

// What an earlier run finished is delivered before the server is told that nothing of that run is left, since it takes no result after that. A
// Station with a result it could not send does not call its work lost, neither while it runs nor when it stops.
func TestWhatAnEarlierRunFinishedIsDeliveredFirst(t *testing.T) {
	for name, kept := range map[string]bool{"all was sent": false, "a result waits": true} {
		t.Run(name, func(t *testing.T) {
			clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
			begun := make(chan struct{})
			k := &keeping{kept: kept, handle: func(ctx context.Context, _ Work) (Result, error) {
				close(begun)
				<-ctx.Done()
				return Result{Started: true}, ctx.Err()
			}}
			srv := orderedServer{&fakeServer{script: [][]client.Item{{item(clk, "test.step")}}}, k}
			a := newAgent(t, srv, clk, Config{Grace: time.Millisecond, Wait: func(ctx context.Context, _ string, _ time.Duration) error {
				<-ctx.Done() // the next try to send does not come
				return ctx.Err()
			}})
			a.Register("test.step", k)
			done := runAgent(t.Context(), a)
			<-begun
			until(t, "the delivery", func() bool { return slices.Contains(k.said(), "deliver") })
			a.Stop()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			got := strings.Join(k.order, " ")
			if want := "recover deliver tell recover tell"; !kept && got != want {
				t.Errorf("the order was %s, want %s", got, want)
			}
			if kept && (!strings.HasPrefix(got, "recover deliver") || strings.Contains(got, "tell")) {
				t.Errorf("the order was %s, want the result tried and the server told nothing", got)
			}
		})
	}
}
