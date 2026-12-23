package agent

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
	"github.com/jk-magic-creations/launchway-kernel/station/client"
)

// outside is a handler whose work runs outside its own calls, as a container does: it goes on until StopItem or a stop ends it, whatever
// becomes of the handler's context. It notes what happened in order.
type outside struct {
	mu    sync.Mutex
	notes []string
	// stopErr gives the errors of StopItem in turn, and recoverErr those of Recover.
	stopErr, recoverErr []error
	// ignoresStop is work that does not end when it is asked to. reports is a handler that has nothing left but its report.
	ignoresStop, reports bool
	begun                chan struct{}
	killed               chan struct{}
	kill                 func()
}

func newOutside() *outside {
	o := &outside{begun: make(chan struct{}), killed: make(chan struct{})}
	o.kill = sync.OnceFunc(func() { close(o.killed) })
	return o
}

func (o *outside) note(s string) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.notes = append(o.notes, s)
}

func (o *outside) noted() []string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return slices.Clone(o.notes)
}

func (o *outside) Handle(ctx context.Context, w Work) (Result, error) {
	if o.reports && !w.Ended() {
		o.note("lost before its report")
	}
	close(o.begun)
	asked := w.Stopped
	if o.ignoresStop {
		asked = nil
	}
	if o.reports {
		<-ctx.Done()
		o.note("the report was cut off")
		return Result{}, ctx.Err()
	}
	select {
	case <-asked:
		o.note("ended when asked")
	case <-o.killed:
		o.note("killed")
	}
	if !w.IsLost() {
		o.note("reported")
	}
	return Result{Started: true}, nil
}

func (o *outside) StopItem(ctx context.Context, _ uuid.UUID) error {
	if ctx.Err() != nil {
		o.note("StopItem under a context that had ended")
	}
	o.mu.Lock()
	var err error
	if len(o.stopErr) > 0 {
		err, o.stopErr = o.stopErr[0], o.stopErr[1:]
	}
	o.mu.Unlock()
	if err != nil {
		o.note("StopItem failed")
		return err
	}
	o.note("StopItem")
	o.kill()
	return nil
}

func (o *outside) Recover(context.Context) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if len(o.recoverErr) > 0 {
		err := o.recoverErr[0]
		o.recoverErr = o.recoverErr[1:]
		return err
	}
	o.notes = append(o.notes, "recovered")
	return nil
}

// leaseRig is an agent that runs one item with the handler given, on a clock and a pacer that move together.
type leaseRig struct {
	t     *testing.T
	clk   *clock.Fake
	pacer *wait.FakePacer
	srv   *fakeServer
	waits waits
	stop  context.CancelFunc
	done  <-chan error
}

func newLeaseRig(t *testing.T, h Handler, renewErr error) *leaseRig {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	it.LeaseSeconds, it.RenewInSeconds = 90, 10
	it.LeaseExpiresAt = clk.Now().Add(-time.Hour) // a clock of the server's that is far behind: the length counts, not the time
	r := &leaseRig{t: t, clk: clk, pacer: wait.NewFakePacer(), srv: &fakeServer{script: [][]client.Item{{it}}, renewErr: renewErr, lease: client.Lease{LeaseSeconds: 90, RenewInSeconds: 10}}}
	o, is := h.(*outside)
	if !is {
		t.Fatalf("the rig runs work that is outside, not %T", h)
	}
	a := newAgent(t, r.srv, clk, Config{Pacer: r.pacer, Wait: func(ctx context.Context, what string, d time.Duration) error {
		err := r.waits.wait(ctx, what, d)
		if d == 15*time.Second && !o.ignoresStop {
			<-ctx.Done() // work that ends when it is asked to ends before this wait does
			return ctx.Err()
		}
		return err
	}})
	a.Register("test.step", h)
	ctx, cancel := context.WithCancel(t.Context())
	r.stop, r.done = cancel, runAgent(ctx, a)
	until(t, "the rhythms of the renewals and of the watch to start", func() bool { return r.pacer.Beats() == 2 })
	return r
}

// beat moves ten seconds on and waits for the renewal.
func (r *leaseRig) beat() {
	r.t.Helper()
	before, _, _ := r.srv.counts()
	r.clk.Advance(10 * time.Second)
	r.pacer.Advance(10 * time.Second)
	until(r.t, "a renewal", func() bool { n, _, _ := r.srv.counts(); return n == before+1 })
}

func (r *leaseRig) end() {
	r.t.Helper()
	r.stop()
	if err := <-r.done; err != nil {
		r.t.Fatal(err)
	}
	if _, f, rel := r.srv.counts(); f != 0 || rel != 0 {
		r.t.Errorf("a lost item was finished %d times and handed back %d times", f, rel)
	}
}

// setErr changes what the renewals answer from now on.
func (r *leaseRig) setErr(err error) {
	r.srv.mu.Lock()
	defer r.srv.mu.Unlock()
	r.srv.renewErr = err
}

var errCutOff = errors.New("connection timed out")

// A Station that cannot renew a lease ends the work before the lease ends: it is asked to end 20 seconds before, and what does not end is ended
// by force 5 seconds before, while the handler's context still lives. Nothing is reported. Until then the work runs on.
func TestAStepIsEndedBeforeALeaseThatCannotBeRenewed(t *testing.T) {
	for name, c := range map[string]struct {
		ignores bool
		first   string
		notes   int // with the last StopItem, which comes once the handler has ended
	}{"it ends when asked": {false, "ended when asked", 3}, "it must be killed": {true, "StopItem", 4}} {
		t.Run(name, func(t *testing.T) {
			h := newOutside()
			h.ignoresStop = c.ignores
			r := newLeaseRig(t, h, nil)
			r.beat() // a renewal that works: the lease now ends 90 seconds from here
			r.setErr(errCutOff)
			for range 6 {
				r.beat()
			}
			if got := h.noted(); !slices.Equal(got, []string{"recovered"}) {
				t.Fatalf("60 seconds after the last renewal: %v, want work that runs on", got)
			}
			r.beat()
			until(t, "the work to end", func() bool { return len(h.noted()) >= c.notes })
			r.end()
			got := h.noted()
			if got[1] != c.first || slices.Contains(got, "reported") || !slices.Contains(got, "StopItem") || slices.Contains(got, "StopItem under a context that had ended") {
				t.Errorf("what happened: %v", got)
			}
			if waited := r.waits.list(); len(waited) == 0 || waited[0] != 15*time.Second {
				t.Errorf("it was given %v to end, want 15s", waited)
			}
		})
	}
}

// A renewal that works again in time moves the end of the lease, and the work goes on.
func TestARenewalThatWorksAgainKeepsTheWork(t *testing.T) {
	h := newOutside()
	r := newLeaseRig(t, h, errCutOff)
	for range 6 {
		r.beat()
	}
	r.setErr(nil)
	r.beat()
	r.setErr(errCutOff)
	for range 6 {
		r.beat()
	}
	if got := h.noted(); !slices.Equal(got, []string{"recovered"}) {
		t.Errorf("what happened: %v, want work that runs on", got)
	}
	h.kill()
	r.stop()
	if err := <-r.done; err != nil {
		t.Fatal(err)
	}
}

// Work that has ended and is only being reported is not cut off by a lease that cannot be renewed; an answer that the item is lost ends it.
func TestAReportGoesOnPastALeaseThatCannotBeRenewed(t *testing.T) {
	h := newOutside()
	h.reports = true
	r := newLeaseRig(t, h, errCutOff)
	<-h.begun
	for range 12 {
		r.beat()
	}
	if got := h.noted(); !slices.Equal(got, []string{"recovered"}) {
		t.Fatalf("what happened: %v, want a report that goes on", got)
	}
	r.setErr(&client.Error{Status: http.StatusConflict, Code: "conflict"})
	r.beat()
	until(t, "the report to end", func() bool { return slices.Contains(h.noted(), "the report was cut off") })
	r.end()
}

// A Station that is told that the lease is lost ends the work at once, by force, before the handler's context ends, and tries until it works.
func TestALostLeaseEndsTheContainerOfItsStep(t *testing.T) {
	h := newOutside()
	h.stopErr = []error{errors.New("the runtime does not answer")}
	h.ignoresStop = true
	r := newLeaseRig(t, h, &client.Error{Status: http.StatusConflict, Code: "conflict"})
	<-h.begun
	go func() { // the handler ends with the program that runs the container, whatever becomes of the container
		until(t, "the first try", func() bool { return slices.Contains(h.noted(), "StopItem failed") })
		h.kill()
	}()
	r.beat()
	until(t, "the container to be ended", func() bool { return slices.Contains(h.noted(), "StopItem") })
	r.end()
	if got := h.noted(); !slices.Equal(got, []string{"recovered", "StopItem failed", "killed", "StopItem"}) {
		t.Errorf("what happened: %v", got)
	}
}

// What an earlier run of the program left is ended before anything is claimed, and nothing is claimed until that works.
func TestAStationEndsWhatAnEarlierRunLeftBeforeItClaims(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	srv := &fakeServer{}
	h := newOutside()
	h.recoverErr = []error{errors.New("the runtime does not answer"), errors.New("the runtime does not answer")}
	claimsAtWait := -1
	a := newAgent(t, srv, clk, Config{Wait: func(ctx context.Context, _ string, _ time.Duration) error {
		srv.mu.Lock()
		defer srv.mu.Unlock()
		claimsAtWait = max(claimsAtWait, srv.claims)
		return ctx.Err()
	}})
	a.Register("test.step", h)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "a claim", func() bool { srv.mu.Lock(); defer srv.mu.Unlock(); return srv.claims == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if got := h.noted(); claimsAtWait != 0 || !slices.Equal(got, []string{"recovered"}) {
		t.Errorf("%d claims before it worked, and %v", claimsAtWait, got)
	}
}

// The length of a lease is the server's word. From a server that does not say it, it is what the Station's clock says is left, and never less
// than three renewals, so that a clock that is ahead does not end work whose lease is whole.
func TestTheLengthOfALease(t *testing.T) {
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		seconds, renew int
		expires        time.Time
		want           time.Duration
	}{
		"the server says it":                    {90, 10, now.Add(time.Hour), 90 * time.Second},
		"an older server":                       {0, 10, now.Add(80 * time.Second), 80 * time.Second},
		"an older server and a clock ahead":     {0, 10, now.Add(-time.Hour), 30 * time.Second},
		"an older server that says no renewals": {0, 0, now.Add(80 * time.Second), 80 * time.Second},
	} {
		if got := leaseOf(c.seconds, c.renew, c.expires, now); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
}

// setLease changes the length the server gives a lease from the next renewal on.
func (r *leaseRig) setLease(seconds int) {
	r.srv.mu.Lock()
	defer r.srv.mu.Unlock()
	r.srv.lease.LeaseSeconds = seconds
}

// Work whose lease is long goes on while the server cannot be reached for three minutes, and is reported once the server answers again.
func TestWorkWithALongLeaseOutlastsAnOutageAndIsReported(t *testing.T) {
	h := newOutside()
	r := newLeaseRig(t, h, nil)
	r.setLease(1800)
	r.beat()
	r.setErr(errCutOff)
	for range 18 {
		r.beat()
	}
	if got := h.noted(); !slices.Equal(got, []string{"recovered"}) {
		t.Fatalf("after three minutes: %v, want work that runs on", got)
	}
	r.setErr(nil)
	r.beat()
	h.kill() // the work ends
	until(t, "the report", func() bool { _, n, _ := r.srv.counts(); return n == 1 })
	r.stop()
	if err := <-r.done; err != nil {
		t.Fatal(err)
	}
	if got := r.srv.dropped(); len(got) != 1 {
		t.Errorf("the Station said %+v, want only that it started", got)
	}
}

// A Station that ended the work of an item by itself says so once the work has ended, and goes on saying it until the server hears it.
func TestAStationThatEndedWorkByItselfTellsTheServer(t *testing.T) {
	h := newOutside()
	r := newLeaseRig(t, h, nil)
	r.beat()
	r.setErr(errCutOff)
	r.srv.mu.Lock()
	r.srv.dropErr = []error{errCutOff, errCutOff}
	r.srv.mu.Unlock()
	for range 7 {
		r.beat()
	}
	until(t, "the word that got through", func() bool { return len(r.srv.dropped()) == 4 })
	r.end()
	got := r.srv.dropped()
	if got[0] != (dropCall{earlier: true}) || got[1].item == uuid.Nil || got[1].fence == 0 || got[3] != got[1] {
		t.Errorf("the Station said %+v, want that it started, and three times that it ended the item", got)
	}
}

// A Station that the server told that an item is lost has nothing to tell.
func TestAStationThatWasToldSaysNothing(t *testing.T) {
	h := newOutside()
	r := newLeaseRig(t, h, &client.Error{Status: http.StatusConflict, Code: "conflict"})
	<-h.begun
	r.beat()
	until(t, "the work to be ended", func() bool { return slices.Contains(h.noted(), "StopItem") })
	r.end()
	if got := r.srv.dropped(); len(got) != 1 {
		t.Errorf("the Station said %+v, want only that it started", got)
	}
}

// Before its first claim a Station says that nothing runs of what an earlier run held, and claims nothing until the server heard it. A server
// that does not know the call is not asked again; one that refuses the Station ends it.
func TestAStationSaysThatItStartedBeforeItClaims(t *testing.T) {
	for name, c := range map[string]struct {
		errs   []error
		words  int
		claims int
		ends   error
	}{
		"heard at once":             {nil, 1, 1, nil},
		"heard at the third try":    {[]error{errCutOff, errCutOff}, 3, 1, nil},
		"a server without the call": {[]error{&client.Error{Status: http.StatusNotFound, Code: "not_found"}}, 1, 1, nil},
		"a Station it refuses":      {[]error{&client.Error{Status: http.StatusUnauthorized, Code: "unauthenticated"}}, 1, 0, client.ErrRefused},
	} {
		t.Run(name, func(t *testing.T) {
			clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
			srv := &fakeServer{dropErr: c.errs}
			early := 0
			a := newAgent(t, srv, clk, Config{Wait: func(ctx context.Context, _ string, _ time.Duration) error {
				srv.mu.Lock()
				defer srv.mu.Unlock()
				early += srv.claims
				return ctx.Err()
			}})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := runAgent(ctx, a)
			if c.ends == nil {
				until(t, "a claim", func() bool { srv.mu.Lock(); defer srv.mu.Unlock(); return srv.claims == c.claims })
				cancel()
			}
			if err := <-done; !errors.Is(err, c.ends) {
				t.Fatalf("the agent ended with %v, want %v", err, c.ends)
			}
			if got := srv.dropped(); len(got) != c.words || slices.ContainsFunc(got, func(d dropCall) bool { return d != dropCall{earlier: true} }) || early != 0 {
				t.Errorf("the Station said %+v, and claimed %d times before that", got, early)
			}
		})
	}
}

// A Station that stops with work it had begun ends the work, makes sure of that, and says that it works on nothing any more. When it cannot
// make sure, it says nothing: the lease is waited for.
func TestAStationThatStopsSaysWhatItLeftBehind(t *testing.T) {
	for name, c := range map[string]struct {
		recoverErr error
		words      int
	}{"it ended everything": {nil, 2}, "something may still run": {errors.New("the runtime does not answer"), 1}} {
		t.Run(name, func(t *testing.T) {
			clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
			srv := &fakeServer{script: [][]client.Item{{item(clk, "test.step")}}}
			h := newOutside()
			a := newAgent(t, srv, clk, Config{Grace: time.Millisecond})
			a.Register("test.step", stopsWith{h})
			done := runAgent(t.Context(), a)
			<-h.begun
			h.mu.Lock()
			h.recoverErr = []error{c.recoverErr}
			h.mu.Unlock()
			a.Stop()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if got := srv.dropped(); len(got) != c.words || got[len(got)-1] != (dropCall{earlier: true, own: c.words > 1}) {
				t.Errorf("the Station said %+v, want %d times that nothing runs", got, c.words)
			}
		})
	}
}

// stopsWith is work outside that has begun and ends with the program.
type stopsWith struct{ *outside }

func (s stopsWith) Handle(ctx context.Context, _ Work) (Result, error) {
	close(s.begun)
	<-ctx.Done()
	return Result{Started: true}, ctx.Err()
}

// A handler that has read what to do has the lease renewed at once, and knows from then on how long the server waits.
func TestTheLeaseIsRenewedAtOnceWhenTheWorkBegins(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	it := item(clk, "test.step")
	it.LeaseSeconds, it.RenewInSeconds = 90, 3600
	srv := &fakeServer{script: [][]client.Item{{it}}, lease: client.Lease{LeaseSeconds: 1800, RenewInSeconds: 3600}}
	a := newAgent(t, srv, clk, Config{Pacer: wait.NewFakePacer()})
	var before, after time.Duration
	a.Register("test.step", handle(func(ctx context.Context, w Work) (Result, error) {
		before = w.Lease()
		w.Began(ctx)
		after = w.Lease()
		return Result{Outcome: "succeeded", Code: "ok"}, nil
	}))
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "the finish", func() bool { _, n, _ := srv.counts(); return n == 1 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if n, _, _ := srv.counts(); n != 1 || before != 90*time.Second || after != 30*time.Minute {
		t.Errorf("%d renewals, and a lease of %s before and %s after", n, before, after)
	}
}

// A proxy that answers for a server that is away, with whatever status, has said nothing of an item: the work goes on, and the report is made
// until the server has it.
func TestAnAnswerThatIsNotTheServersEndsNoWork(t *testing.T) {
	for _, status := range []int{http.StatusUnauthorized, http.StatusNotFound, http.StatusConflict, http.StatusBadGateway} {
		t.Run(http.StatusText(status), func(t *testing.T) {
			h := newOutside()
			r := newLeaseRig(t, h, nil)
			r.beat()
			r.setErr(&client.Unreached{Status: status})
			r.srv.mu.Lock()
			r.srv.finishErr = []error{&client.Unreached{Status: status}, &client.Unreached{Status: status}}
			r.srv.mu.Unlock()
			for range 3 {
				r.beat()
			}
			if got := h.noted(); !slices.Equal(got, []string{"recovered"}) {
				t.Fatalf("what happened: %v, want work that runs on", got)
			}
			h.kill() // the work ends
			until(t, "the third report", func() bool { _, n, _ := r.srv.counts(); return n == 3 })
			r.stop()
			if err := <-r.done; err != nil {
				t.Fatal(err)
			}
		})
	}
}

// A machine whose clock is wrong has not lost its identity: the program goes on, and says what to set.
func TestAWrongClockDoesNotEndTheStation(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
	skew := &client.Error{Status: http.StatusUnauthorized, Code: "clock_skew"}
	srv := &fakeServer{dropErr: []error{skew}, claimErr: []error{skew, skew}}
	a := newAgent(t, srv, clk, Config{Wait: func(ctx context.Context, _ string, _ time.Duration) error { return ctx.Err() }})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := runAgent(ctx, a)
	until(t, "a third claim", func() bool { srv.mu.Lock(); defer srv.mu.Unlock(); return srv.claims >= 3 })
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

// givesBack is work whose first request may have arrived without its answer: it hands the item back.
type givesBack struct{}

func (givesBack) Handle(context.Context, Work) (Result, error) { return Result{Release: true}, nil }

// An item that cannot be handed back because the request whose answer was lost had begun it is given up at once, by its fence: nobody waits
// for the end of a long lease for work that never ran.
func TestAnItemThatWasBegunWithoutAnAnswerIsGivenUpAtOnce(t *testing.T) {
	for name, c := range map[string]struct {
		releaseErr error
		drops      int
	}{
		"begun":     {&client.Error{Status: http.StatusConflict, Code: "conflict"}, 2},
		"not begun": {nil, 1},
		"not there": {&client.Error{Status: http.StatusNotFound, Code: "not_found"}, 1},
	} {
		t.Run(name, func(t *testing.T) {
			clk := clock.NewFake(time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC))
			it := item(clk, "test.step")
			srv := &fakeServer{script: [][]client.Item{{it}}, releaseErr: c.releaseErr}
			a := newAgent(t, srv, clk, Config{})
			a.Register("test.step", givesBack{})
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			done := runAgent(ctx, a)
			until(t, "the hand-back and the word", func() bool { _, _, n := srv.counts(); return n == 1 && len(srv.dropped()) == c.drops })
			cancel()
			if err := <-done; err != nil {
				t.Fatal(err)
			}
			if got := srv.dropped(); c.drops == 2 && got[1] != (dropCall{item: it.Item, fence: it.Fence}) {
				t.Errorf("the Station said %+v, want the item and its fence", got)
			}
		})
	}
}
