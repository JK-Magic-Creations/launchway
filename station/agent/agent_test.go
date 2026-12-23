package agent

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
	"github.com/jk-magic-creations/launchway-kernel/station/secrets"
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
	// releaseErr is the error of each release.
	releaseErr error
	renews     int
	// drops are the calls of Drop and DropEarlier, and dropErr their errors in turn.
	drops   []dropCall
	dropErr []error
	// lease is the answer of each renewal.
	lease client.Lease
}

type dropCall struct {
	item  uuid.UUID
	fence int64
	// earlier is the word about earlier runs of the program, and own the one that this run is over too.
	earlier, own bool
}

func (f *fakeServer) Drop(_ context.Context, item uuid.UUID, fence int64) error {
	return f.said(dropCall{item: item, fence: fence})
}

func (f *fakeServer) DropEarlier(_ context.Context, own bool) error {
	return f.said(dropCall{earlier: true, own: own})
}

func (f *fakeServer) said(d dropCall) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.drops = append(f.drops, d)
	if len(f.dropErr) > 0 {
		err := f.dropErr[0]
		f.dropErr = f.dropErr[1:]
		return err
	}
	return nil
}

func (f *fakeServer) dropped() []dropCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.drops)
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

func (f *fakeServer) Renew(_ context.Context, _ uuid.UUID, _ int64) (client.Lease, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.renews++
	return f.lease, f.renewErr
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
	return f.releaseErr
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

// notedPacer is a FakePacer that keeps the periods of the rhythms that began.
type notedPacer struct {
	*wait.FakePacer
	mu      sync.Mutex
	periods []time.Duration
}

func (p *notedPacer) Beat(period time.Duration) wait.Beat {
	b := p.FakePacer.Beat(period)
	p.mu.Lock()
	defer p.mu.Unlock()
	p.periods = append(p.periods, period)
	return b
}

func (p *notedPacer) has(period time.Duration) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Contains(p.periods, period)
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
func newAgent(t *testing.T, srv Server, clk clock.Clock, cfg Config) *Agent {
	t.Helper()
	cfg.Server, cfg.Clock = srv, clk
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
	until(t, "the rhythms of the renewals and of the watch to start", func() bool { return pacer.Beats() == 2 })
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

// The server says how often it wants a renewal, with the claim and in each answer; one that asks for less often than a third of the lease is
// not followed.
func TestTheLeaseIsRenewedAsOftenAsTheServerAsks(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	it.RenewInSeconds = 10
	srv := &fakeServer{script: [][]client.Item{{it}}, lease: client.Lease{RenewInSeconds: 20}}
	pacer := &notedPacer{FakePacer: wait.NewFakePacer()}
	a := newAgent(t, srv, clk, Config{Pacer: pacer})
	a.Register("test.step", handle(func(ctx context.Context, _ Work) (Result, error) {
		<-ctx.Done()
		return Result{}, ctx.Err()
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	renewed := func(after time.Duration, want int, next int) {
		t.Helper()
		until(t, "a renewal every "+after.String(), func() bool { return pacer.has(after) && pacer.Beats() == 2 })
		srv.mu.Lock()
		srv.lease.RenewInSeconds = next
		srv.mu.Unlock()
		pacer.Advance(after - time.Second)
		if r, _, _ := srv.counts(); r != want-1 {
			t.Errorf("%d renewals a second before %s, want %d", r, after, want-1)
		}
		pacer.Advance(time.Second)
		until(t, "a renewal", func() bool { r, _, _ := srv.counts(); return r == want })
	}
	renewed(10*time.Second, 1, 10)
	renewed(10*time.Second, 2, 20)
	renewed(20*time.Second, 3, 5) // the server asked for another time in its answer
	renewed(5*time.Second, 4, 5)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		seconds int
		want    time.Duration
	}{{0, 30 * time.Second}, {20, 20 * time.Second}, {3600, 30 * time.Second}, {1, time.Second}} {
		if got := (&keeper{lease: 90 * time.Second}).period(c.seconds); got != c.want {
			t.Errorf("a server that asks for %d seconds: every %s, want %s", c.seconds, got, c.want)
		}
	}
}

// A stop that the server asks for reaches the handler of that item alone, whose context goes on, so that it can report.
func TestAHandlerHearsThatItsItemWasStopped(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	srv := &fakeServer{script: [][]client.Item{{it}}, lease: client.Lease{Stop: true}}
	pacer := wait.NewFakePacer()
	a := newAgent(t, srv, clk, Config{Pacer: pacer})
	a.Register("test.step", handle(func(ctx context.Context, w Work) (Result, error) {
		if w.IsStopped() {
			t.Error("the item was stopped before the server said so")
		}
		select {
		case <-w.Stopped:
			return Result{Outcome: "failed", Code: CodeCanceled}, ctx.Err()
		case <-ctx.Done():
			return Result{}, ctx.Err()
		}
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "the rhythms of the renewals and of the watch to start", func() bool { return pacer.Beats() == 2 })
	pacer.Advance(30 * time.Second)
	until(t, "the finish", func() bool { _, f, _ := srv.counts(); return f == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := srv.finishes[0]; got.code != CodeCanceled {
		t.Errorf("the item ended with %+v", got)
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
	until(t, "the rhythms of the renewals and of the watch to start", func() bool { return pacer.Beats() == 2 })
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
	until(t, "the pause", func() bool { return len(w.list()) > 0 })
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

func TestAHandlerIsToldTheStationStopsBeforeItsContextEnds(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	srv := &fakeServer{script: [][]client.Item{{item(clk, "test.step")}}}
	a := newAgent(t, srv, clk, Config{Grace: time.Minute})
	started, told := make(chan struct{}), make(chan error, 1)
	a.Register("test.step", handle(func(ctx context.Context, w Work) (Result, error) {
		if w.Clock != clk {
			told <- errors.New("the work has no clock of the program's")
		}
		close(started)
		select {
		case <-w.Stopping:
			told <- ctx.Err()
		case <-ctx.Done():
			told <- ctx.Err()
		}
		return Result{Outcome: "succeeded", Code: "ok"}, nil
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	<-started
	a.Stop()
	if err := <-told; err != nil {
		t.Fatalf("the context had ended, or the work was not as expected: %v", err)
	}
	if err := <-done; err != nil {
		t.Fatalf("a shutdown returned %v", err)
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

// logLines keeps the messages the loop logs.
type logLines struct {
	mu   sync.Mutex
	msgs []string
}

func (*logLines) Enabled(context.Context, slog.Level) bool { return true }
func (l *logLines) Handle(_ context.Context, r slog.Record) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.msgs = append(l.msgs, r.Message)
	return nil
}
func (l *logLines) WithAttrs([]slog.Attr) slog.Handler { return l }
func (l *logLines) WithGroup(string) slog.Handler      { return l }

// has says whether a message that holds the text was logged.
func (l *logLines) has(text string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	for _, m := range l.msgs {
		if strings.Contains(m, text) {
			return true
		}
	}
	return false
}

// stoppedWithAHandlerStillRunning starts one item whose handler reports its result, closes ran and then holds until release is closed;
// it cancels the root once the handler holds, waits until the item has been decided, and returns the server and the log. The decision
// is the end of the item: it was left, finished or handed back.
func stoppedWithAHandlerStillRunning(t *testing.T, release chan struct{}) (*fakeServer, *logLines) {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	srv := &fakeServer{script: [][]client.Item{{item(clk, "test.step")}}}
	lines := &logLines{}
	a := newAgent(t, srv, clk, Config{Log: slog.New(lines)})
	ran := make(chan struct{})
	a.Register("test.step", handle(func(context.Context, Work) (Result, error) {
		close(ran)
		<-release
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
	until(t, "the decision on the item", func() bool {
		return lines.has("left to its lease") || lines.has("item finished") || lines.has("item handed back")
	})
	return srv, lines
}

func TestAHandlerStillRunningWhenTheProgramStopsLeavesItsItemToTheLease(t *testing.T) {
	release := make(chan struct{})
	srv, lines := stoppedWithAHandlerStillRunning(t, release)
	// The handler is still held: nothing of its result may have been read, so the item is neither finished nor handed back.
	if _, f, rel := srv.counts(); f != 0 || rel != 0 {
		t.Fatalf("an item whose handler had not ended was finished %d times and handed back %d times", f, rel)
	}
	if !lines.has("left to its lease") {
		t.Fatal("the item was not left to its lease")
	}
	close(release)
	// Released, the handler ends and writes its result; the agent has already decided and reads nothing of it.
	if _, f, rel := srv.counts(); f != 0 || rel != 0 {
		t.Fatalf("the item was finished %d times and handed back %d times after its handler ended", f, rel)
	}
}

func TestAHandlerThatNeverEndsLeavesItsItemToTheLease(t *testing.T) {
	release := make(chan struct{}) // never closed before the test ends
	t.Cleanup(func() { close(release) })
	srv, lines := stoppedWithAHandlerStillRunning(t, release)
	if _, f, rel := srv.counts(); f != 0 || rel != 0 {
		t.Fatalf("an item whose handler never ended was finished %d times and handed back %d times", f, rel)
	}
	if !lines.has("left to its lease") {
		t.Fatal("the item was not left to its lease")
	}
}

func TestAHandlerThatEndedBeforeTheProgramStoppedIsFinishedWithItsResult(t *testing.T) {
	for name, tc := range map[string]struct {
		res         Result
		err         error
		outcome, cd string
	}{
		"its result":      {res: Result{Outcome: "failed", Code: "lint_failed"}, outcome: "failed", cd: "lint_failed"},
		"its error":       {err: errors.New("the work broke"), outcome: "failed", cd: "handler_error"},
		"a refused shape": {res: Result{Outcome: "maybe", Code: "ok"}, outcome: "failed", cd: "handler_error"},
	} {
		t.Run(name, func(t *testing.T) {
			clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
			it := item(clk, "test.step")
			srv := &fakeServer{script: [][]client.Item{{it}}}
			a := newAgent(t, srv, clk, Config{})
			a.Register("test.step", handle(func(context.Context, Work) (Result, error) { return tc.res, tc.err }))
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
			if want := (finishCall{item: it.Item, fence: 7, outcome: tc.outcome, code: tc.cd}); srv.finishes[0] != want {
				t.Fatalf("finished %v, want %v", srv.finishes[0], want)
			}
		})
	}
}

func TestAHandlerIsGivenTheStationsStoreLayerAndNothingElseToReadSecretsWith(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	srv := &fakeServer{script: [][]client.Item{{item(clk, "test.step")}}}
	ceiling, err := secrets.NewCeiling([]secrets.Rule{{Stores: []string{"*"}, Keys: []string{"*"}, Uses: []secrets.Use{secrets.UseEnv}}})
	if err != nil {
		t.Fatal(err)
	}
	layer := secrets.NewLayer(nil, ceiling)
	a := newAgent(t, srv, clk, Config{Secrets: layer})
	got := make(chan *secrets.Layer, 1)
	a.Register("test.step", handle(func(_ context.Context, w Work) (Result, error) {
		got <- w.Secrets
		return Result{Outcome: "succeeded", Code: "ok"}, nil
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	if w := <-got; w != layer {
		t.Fatal("the handler is given the layer the Station was configured with")
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// gatedServer holds back its claim number gateAt until gate is closed, so a test claims an item again only after it chose to.
type gatedServer struct {
	*fakeServer
	gateAt int
	gate   chan struct{}
}

func (g *gatedServer) Claim(ctx context.Context, n, waitMs int) ([]client.Item, error) {
	g.mu.Lock()
	next := g.claims + 1
	g.mu.Unlock()
	if next == g.gateAt {
		select {
		case <-g.gate:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	return g.fakeServer.Claim(ctx, n, waitMs)
}

func closed(c <-chan struct{}) bool {
	select {
	case <-c:
		return true
	default:
		return false
	}
}

func TestAClaimOfAnItemWhoseEarlierAttemptIsRunningIsHandedBackAndNotStarted(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	first := item(clk, "test.step")
	again := first
	again.Fence = first.Fence // not higher, so the running attempt is not fenced out
	again.Attempt = 2
	base := &fakeServer{script: [][]client.Item{{first}, {again}, {again}, {again}, {again}, {again}}}
	srv := &gatedServer{fakeServer: base, gateAt: 3, gate: make(chan struct{})}
	w := &waits{}
	a := newAgent(t, base, clk, Config{Slots: 2, Wait: w.wait})
	a.cfg.Server = srv
	var mu sync.Mutex
	starts := 0
	running := make(chan struct{})
	end := make(chan struct{})
	a.Register("test.step", handle(func(_ context.Context, _ Work) (Result, error) {
		mu.Lock()
		starts++
		n := starts
		mu.Unlock()
		if n == 1 {
			close(running)
			<-end
		}
		return Result{}, nil
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "the second claim to be handed back", func() bool { _, _, rel := base.counts(); return rel == 1 })
	until(t, "the first attempt to start", func() bool { return closed(running) })
	mu.Lock()
	got := starts
	mu.Unlock()
	if got != 1 {
		t.Fatalf("the handler started %d times while the first attempt ran; want 1", got)
	}
	until(t, "the loop to wait before it claims the busy item again", func() bool { return len(w.list()) > 0 })
	// The first attempt ends; the item can then be claimed and run again.
	close(end)
	until(t, "the first attempt to finish", func() bool { _, f, _ := base.counts(); return f == 1 })
	close(srv.gate)
	until(t, "the item to run again", func() bool { _, f, _ := base.counts(); return f == 2 })
	mu.Lock()
	got = starts
	mu.Unlock()
	// The server offers the item again until a claim finds the first attempt's entry gone, so later claims may start it more often.
	if got < 2 {
		t.Fatalf("the handler started %d times; want at least 2", got)
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestTheTaskOfARunningAttemptIsNotOverwrittenByAClaimOfTheSameItem(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	srv := &fakeServer{}
	a := newAgent(t, srv, clk, Config{Slots: 2})
	end := make(chan struct{})
	running := make(chan struct{})
	a.Register("test.step", handle(func(_ context.Context, _ Work) (Result, error) {
		close(running)
		<-end
		return Result{}, nil
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	hard, hardCancel := context.WithCancel(ctx)
	defer hardCancel()
	r := &run{a: a, root: ctx, hard: hard, hardCancel: hardCancel, stopCtx: ctx, stopCancel: cancel,
		sem: make(chan struct{}, 2), freed: make(chan struct{}, 1), tasks: map[uuid.UUID]*live{}}
	if r.start(hard, it, clk.Now()) != startedItem {
		t.Fatal("the first start was refused")
	}
	<-running
	r.mu.Lock()
	before := r.tasks[it.Item]
	r.mu.Unlock()
	if r.start(hard, it, clk.Now()) == startedItem {
		t.Fatal("a second start of a running item was accepted")
	}
	r.mu.Lock()
	after, n := r.tasks[it.Item], len(r.tasks)
	r.mu.Unlock()
	if before == nil || after != before || n != 1 {
		t.Fatalf("the entry of the running attempt changed: before %p after %p, %d entries", before, after, n)
	}
	if len(r.sem) != 1 {
		t.Fatalf("%d slots are taken; want 1, the refused claim must free its slot", len(r.sem))
	}
	close(end)
	until(t, "the entry to be removed", func() bool { r.mu.Lock(); defer r.mu.Unlock(); return len(r.tasks) == 0 })
}

func TestARoundThatStartedAnItemDoesNotWaitBecauseAnotherWasHandedBack(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	first := item(clk, "test.step")
	again := first
	again.Fence = 8
	fresh := item(clk, "test.step")
	srv := &fakeServer{script: [][]client.Item{{first}, {again, fresh}}}
	w := &waits{}
	a := newAgent(t, srv, clk, Config{Slots: 3, Wait: w.wait})
	end := make(chan struct{})
	var mu sync.Mutex
	ran := map[uuid.UUID]bool{}
	a.Register("test.step", handle(func(_ context.Context, w Work) (Result, error) {
		mu.Lock()
		ran[w.Item] = true
		mu.Unlock()
		<-end
		return Result{}, nil
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "the new item to run and the busy one to be handed back", func() bool {
		mu.Lock()
		defer mu.Unlock()
		_, _, rel := srv.counts()
		return ran[fresh.Item] && rel == 1
	})
	until(t, "the loop to claim again", func() bool { srv.mu.Lock(); defer srv.mu.Unlock(); return srv.claims >= 3 })
	if got := w.list(); len(got) != 0 {
		t.Fatalf("the loop waited %v after a round that started an item; it must claim again at once", got)
	}
	close(end)
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestAClaimUnderAHigherFenceCancelsTheFencedOutAttemptWhichWritesNothing(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	first := item(clk, "test.step")
	again := first
	again.Fence = 8
	srv := &fakeServer{script: [][]client.Item{{first}, {again}}}
	a := newAgent(t, srv, clk, Config{Slots: 2})
	cancelled := make(chan struct{})
	a.Register("test.step", handle(func(ctx context.Context, _ Work) (Result, error) {
		<-ctx.Done()
		close(cancelled)
		return Result{}, nil
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "the fenced-out handler to be cancelled", func() bool { return closed(cancelled) })
	until(t, "the new claim to be handed back", func() bool { _, _, rel := srv.counts(); return rel == 1 })
	until(t, "the old attempt to end", func() bool {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		return srv.claims >= 3
	})
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, f, rel := srv.counts(); f != 0 || rel != 1 {
		t.Fatalf("%d finishes and %d hand-backs; the fenced-out attempt must write nothing and only the new claim is handed back", f, rel)
	}
}

// Whether the agent sees the handler's end before it decides is a race by design: the item is left to its lease or finished as failed, never handed
// back, so the scenario is run many times and no run may hand it back. Run returns when the program stops, and the item's own task decides
// after that; the test waits for the decision in a synctest bubble, where it is made when every goroutine waits, instead of spinning against a
// wall-clock deadline that a starved process can spend before the task is scheduled.
func TestAnItemWhoseWorkBeganIsNotHandedBackWhenTheProgramStops(t *testing.T) {
	for range 100 {
		var runErr error
		var decided bool
		var handedBack int
		synctest.Test(t, func(t *testing.T) {
			clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
			srv := &fakeServer{script: [][]client.Item{{item(clk, "test.step")}}}
			lines := &logLines{}
			a := newAgent(t, srv, clk, Config{Log: slog.New(lines)})
			ran := make(chan struct{})
			a.Register("test.step", handle(func(ctx context.Context, _ Work) (Result, error) {
				close(ran)
				<-ctx.Done()
				return Result{Started: true}, ctx.Err()
			}))
			ctx, cancel := context.WithCancel(t.Context())
			done := runAgent(ctx, a)
			<-ran
			cancel()
			runErr = <-done
			synctest.Wait()
			decided = lines.has("the item is given up") || lines.has("left to its lease") || lines.has("item handed back")
			_, _, handedBack = srv.counts()
		})
		if runErr != nil {
			t.Fatal(runErr)
		}
		if !decided {
			t.Fatal("the decision on the item did not happen")
		}
		if handedBack != 0 {
			t.Fatalf("an item whose work began was handed back %d times", handedBack)
		}
	}
}

func TestAHandlerThatFailedBeforeTheServerBeganTheWorkAsksForTheItemToBeHandedBack(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	srv := &fakeServer{script: [][]client.Item{{item(clk, "test.step")}}}
	a := newAgent(t, srv, clk, Config{})
	a.Register("test.step", handle(func(context.Context, Work) (Result, error) { return Result{Release: true}, errors.New("no answer") }))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "the hand-back", func() bool { _, _, rel := srv.counts(); return rel == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if _, f, _ := srv.counts(); f != 0 {
		t.Fatalf("the item was finished %d times", f)
	}
}

// A handler's report goes through the Work's Retry: it is sent again after a 503 and a lost connection, and not after a final answer or
// once the item's context has ended.
func TestTheRetryOfAHandlersWorkSendsAgainOnlyWhatMayBeSentAgain(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	srv := &fakeServer{script: [][]client.Item{{item(clk, "test.step")}}}
	a := newAgent(t, srv, clk, Config{Wait: func(ctx context.Context, _ string, _ time.Duration) error { return ctx.Err() }})
	type outcome struct {
		tries int
		err   error
	}
	got := make(chan map[string]outcome, 1)
	a.Register("test.step", handle(func(ctx context.Context, w Work) (Result, error) {
		out := map[string]outcome{}
		for name, answers := range map[string][]error{
			"503 then reset then ok": {&client.Error{Status: 503}, errors.New("reset"), nil},
			"429 then ok":            {&client.Error{Status: 429}, nil},
			"409":                    {&client.Error{Status: 409}, nil},
			"404":                    {&client.Error{Status: 404}, nil},
		} {
			tries := 0
			err := w.Retry(ctx, name, func(context.Context) error { e := answers[tries]; tries++; return e })
			out[name] = outcome{tries, err}
		}
		got <- out
		return Result{Reported: true}, nil
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	out := <-got
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	want := map[string]int{"503 then reset then ok": 3, "429 then ok": 2, "409": 1, "404": 1}
	for name, tries := range want {
		if out[name].tries != tries {
			t.Errorf("%s: %d tries, want %d", name, out[name].tries, tries)
		}
	}
	if out["409"].err == nil || out["503 then reset then ok"].err != nil {
		t.Errorf("the answers were %+v", out)
	}
}
