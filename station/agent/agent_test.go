package agent

import (
	"context"
	"errors"
	"net/http"
	"runtime"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// fakeServer answers the loop's calls. Each claim takes the next batch of the script; after the script it waits for the context to end.
type fakeServer struct {
	mu       sync.Mutex
	script   [][]client.Item
	claimErr []error
	claims   int
	renewErr error
	finishes []finishCall
	// finishErr gives the error of each finish in turn; nil once the list is used up.
	finishErr []error
	releases  []uuid.UUID
	renews    int
}

type finishCall struct {
	item          uuid.UUID
	fence         int64
	outcome, code string
}

func (f *fakeServer) Claim(ctx context.Context, _, _ int) ([]client.Item, error) {
	f.mu.Lock()
	f.claims++
	if len(f.claimErr) > 0 {
		err := f.claimErr[0]
		f.claimErr = f.claimErr[1:]
		f.mu.Unlock()
		return nil, err
	}
	if len(f.script) > 0 {
		batch := f.script[0]
		f.script = f.script[1:]
		f.mu.Unlock()
		return batch, nil
	}
	f.mu.Unlock()
	<-ctx.Done()
	return nil, ctx.Err()
}

func (f *fakeServer) Renew(_ context.Context, _ uuid.UUID, _ int64) (time.Time, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.renews++
	return time.Time{}, f.renewErr
}

func (f *fakeServer) Finish(_ context.Context, item uuid.UUID, fence int64, outcome, code string) (bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.finishes = append(f.finishes, finishCall{item: item, fence: fence, outcome: outcome, code: code})
	if len(f.finishErr) > 0 {
		err := f.finishErr[0]
		f.finishErr = f.finishErr[1:]
		return false, err
	}
	return false, nil
}

func (f *fakeServer) Release(_ context.Context, item uuid.UUID, _ int64) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.releases = append(f.releases, item)
	return nil
}

func (f *fakeServer) counts() (renews, finishes, releases int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.renews, len(f.finishes), len(f.releases)
}

// handle is a handler written as a function.
type handle func(ctx context.Context, w Work) (Result, error)

func (h handle) Handle(ctx context.Context, w Work) (Result, error) { return h(ctx, w) }

// until waits for a condition the loop reaches on its own, and fails the test when it does not come within a few seconds.
func until(t *testing.T, what string, cond func() bool) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	for !cond() {
		if ctx.Err() != nil {
			t.Fatalf("%s did not happen", what)
		}
		runtime.Gosched()
	}
}

// waits records the waits of the loop and returns at once.
type waits struct {
	mu  sync.Mutex
	got []time.Duration
}

func (w *waits) wait(ctx context.Context, _ string, d time.Duration) error {
	w.mu.Lock()
	w.got = append(w.got, d)
	w.mu.Unlock()
	return ctx.Err()
}

func (w *waits) list() []time.Duration {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]time.Duration(nil), w.got...)
}

// item is an item of the kind given, leased for a minute and a half from the clock's now.
func item(clk clock.Clock, kind string) client.Item {
	return client.Item{Item: uuid.New(), Kind: kind, Subject: uuid.New(), Fence: 7, Attempt: 1, LeaseExpiresAt: clk.Now().Add(90 * time.Second)}
}

// newAgent makes an agent with the fake server, a fake clock and pacer, and no real waits.
func newAgent(t *testing.T, srv *fakeServer, clk clock.Clock, cfg Config) *Agent {
	t.Helper()
	cfg.Server, cfg.Clock = srv, clk
	if cfg.Root == nil {
		cfg.Root = t.Context()
	}
	if cfg.Slots == 0 {
		cfg.Slots = 1
	}
	cfg.Jitter = func(d time.Duration) time.Duration { return d }
	if cfg.Wait == nil {
		cfg.Wait = func(ctx context.Context, _ string, _ time.Duration) error { return ctx.Err() }
	}
	a, err := New(cfg)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

// runAgent runs the loop in the background and returns the channel its error comes on.
func runAgent(ctx context.Context, a *Agent) <-chan error {
	done := make(chan error, 1)
	go func() { done <- a.Run(ctx) }()
	return done
}

func TestAnItemIsFinishedOnceWithTheResultItsHandlerGave(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	srv := &fakeServer{script: [][]client.Item{{it}}}
	a := newAgent(t, srv, clk, Config{})
	a.Register("test.step", handle(func(context.Context, Work) (Result, error) {
		return Result{Outcome: "succeeded", Code: "ok"}, nil
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "the finish", func() bool { _, f, _ := srv.counts(); return f == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if want := (finishCall{item: it.Item, fence: 7, outcome: "succeeded", code: "ok"}); len(srv.finishes) != 1 || srv.finishes[0] != want {
		t.Fatalf("finishes %v, want one %v", srv.finishes, want)
	}
}

func TestTheLeaseIsRenewedAtAThirdOfItsLength(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	srv := &fakeServer{script: [][]client.Item{{it}}}
	pacer := wait.NewFakePacer()
	a := newAgent(t, srv, clk, Config{Pacer: pacer})
	release := make(chan struct{})
	a.Register("test.step", handle(func(ctx context.Context, _ Work) (Result, error) {
		select {
		case <-release:
			return Result{Outcome: "succeeded", Code: "ok"}, nil
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "the renewal rhythm to start", func() bool { return pacer.Beats() == 1 })
	for n := 1; n <= 2; n++ {
		pacer.Advance(30 * time.Second)
		until(t, "a renewal", func() bool { r, _, _ := srv.counts(); return r == n })
	}
	close(release)
	until(t, "the finish", func() bool { _, f, _ := srv.counts(); return f == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestAHandlerIsCancelledWhenItsLeaseIsLost(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	srv := &fakeServer{script: [][]client.Item{{it}}, renewErr: &client.Error{Status: http.StatusConflict, Code: "conflict"}}
	pacer := wait.NewFakePacer()
	a := newAgent(t, srv, clk, Config{Pacer: pacer})
	cancelled := make(chan struct{})
	a.Register("test.step", handle(func(ctx context.Context, _ Work) (Result, error) {
		<-ctx.Done()
		close(cancelled)
		return Result{}, ctx.Err()
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "the renewal rhythm to start", func() bool { return pacer.Beats() == 1 })
	pacer.Advance(30 * time.Second)
	until(t, "the handler to be cancelled", func() bool {
		select {
		case <-cancelled:
			return true
		default:
			return false
		}
	})
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, f, rel := srv.counts(); f != 0 || rel != 0 {
		t.Fatalf("a lost item was finished %d times and handed back %d times; both must be zero", f, rel)
	}
}

func TestAFinishIsTriedAgainWithTheSameResultOnANetworkError(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	netErr := errors.New("connection reset by peer")
	srv := &fakeServer{script: [][]client.Item{{it}}, finishErr: []error{netErr, netErr}}
	var w waits
	a := newAgent(t, srv, clk, Config{Wait: w.wait})
	a.Register("test.step", handle(func(context.Context, Work) (Result, error) {
		return Result{Outcome: "failed", Code: "build_broke"}, nil
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "the third finish", func() bool { _, f, _ := srv.counts(); return f == 3 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	for _, f := range srv.finishes {
		if f != (finishCall{item: it.Item, fence: 7, outcome: "failed", code: "build_broke"}) {
			t.Fatalf("a retry of the finish sent %v", f)
		}
	}
}

func TestAnItemOfAKindWithNoHandlerIsHandedBack(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "not.registered")
	srv := &fakeServer{script: [][]client.Item{{it}}}
	var w waits
	a := newAgent(t, srv, clk, Config{Wait: w.wait})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "the release", func() bool { _, _, r := srv.counts(); return r == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, f, _ := srv.counts(); f != 0 {
		t.Fatalf("an item with no handler was finished %d times", f)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if len(srv.releases) != 1 || srv.releases[0] != it.Item {
		t.Fatalf("released %v, want the item", srv.releases)
	}
	if got := w.list(); len(got) != 1 || got[0] != unknownPause {
		t.Fatalf("the loop waited %v after handing the item back, want one pause of %v before it claims again", got, unknownPause)
	}
}

func TestShutdownGivesHandlersTheGraceThenHandsTheirItemsBack(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	srv := &fakeServer{script: [][]client.Item{{it}}}
	a := newAgent(t, srv, clk, Config{Grace: 20 * time.Millisecond})
	started := make(chan struct{})
	a.Register("test.step", handle(func(ctx context.Context, _ Work) (Result, error) {
		close(started)
		<-ctx.Done()
		return Result{}, ctx.Err()
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	<-started
	a.Stop()
	if err := <-done; err != nil {
		t.Fatalf("a shutdown returned %v", err)
	}
	if _, f, rel := srv.counts(); f != 0 || rel != 1 {
		t.Fatalf("after the shutdown an item was finished %d times and handed back %d times, want none and one", f, rel)
	}
}

func TestBackOffGrowsWhileTheServerIsUnreachableAndStartsAgainAfterAnAnswer(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	netErr := errors.New("connection refused")
	// Four failures, an answer (an empty claim), then one more failure: the back-off starts again after the answer.
	srv := &fakeServer{claimErr: []error{netErr, netErr, netErr, netErr, nil, netErr}}
	var w waits
	a := newAgent(t, srv, clk, Config{Wait: w.wait})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "five waits", func() bool { return len(w.list()) == 5 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	want := []time.Duration{time.Second, 2 * time.Second, 4 * time.Second, 8 * time.Second, time.Second}
	got := w.list()
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("the waits were %v, want %v", got, want)
		}
	}
}

func TestARefusedCredentialStopsTheLoopWithTheRefusal(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	srv := &fakeServer{claimErr: []error{&client.Error{Status: http.StatusUnauthorized, Code: "unauthenticated"}}}
	a := newAgent(t, srv, clk, Config{})
	err := a.Run(t.Context())
	if !errors.Is(err, client.ErrRefused) {
		t.Fatalf("a refused credential ended the loop with %v, want a refusal", err)
	}
}

func TestAHandlerErrorFinishesTheItemFailedWithHandlerError(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	srv := &fakeServer{script: [][]client.Item{{it}}}
	a := newAgent(t, srv, clk, Config{})
	a.Register("test.step", handle(func(context.Context, Work) (Result, error) {
		return Result{}, errors.New("the work broke")
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "the finish", func() bool { _, f, _ := srv.counts(); return f == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	srv.mu.Lock()
	defer srv.mu.Unlock()
	if want := (finishCall{item: it.Item, fence: 7, outcome: "failed", code: "handler_error"}); srv.finishes[0] != want {
		t.Fatalf("finished %v, want %v", srv.finishes[0], want)
	}
}

func TestAHandlerThatReportedItsResultIsNotFinishedAgain(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	srv := &fakeServer{script: [][]client.Item{{it}}}
	a := newAgent(t, srv, clk, Config{})
	ran := make(chan struct{})
	a.Register("test.step", handle(func(context.Context, Work) (Result, error) {
		close(ran)
		return Result{Reported: true, Outcome: "succeeded", Code: "ok"}, nil
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	<-ran
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, f, rel := srv.counts(); f != 0 || rel != 0 {
		t.Fatalf("a reported item was finished %d times and handed back %d times", f, rel)
	}
}
