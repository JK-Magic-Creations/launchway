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
	until(t, "the renewal rhythm to start", func() bool { return r.pacer.Beats() == 1 })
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
