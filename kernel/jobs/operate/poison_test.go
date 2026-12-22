package operate

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// poison adds a job whose payload has the shape of a sealed value and opens under no key, ahead of every other job of the
// Organization, as a corrupted value or a value under a key that is gone would be.
func (w *world) poison(scope tenancy.Scope, kind string) uuid.UUID {
	w.t.Helper()
	id := uuid.New()
	err := tenancy.InOrg(w.t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		jq := jobsdb.New(tx)
		if _, err := jq.InsertJob(ctx, jobsdb.InsertJobParams{OrgID: scope.Organization().ID(), ID: id, Topic: kind, PayloadVersion: 1,
			PayloadSealed: crypttest.Envelope(), Priority: 100, MaxAttempts: 5, TimeoutMs: 60000, Now: w.q.now()}); err != nil {
			return err
		}
		return w.q.touch(ctx, jq, scope.Organization().ID(), "note", options{})
	})
	if err != nil {
		w.t.Fatal(err)
	}
	w.wakeUp(scope)
	return id
}

// A job whose payload does not open is parked, once, with the class of the failure and nothing of the payload; the Organization's
// other jobs run as if it were not there, and a later round does not take it up again.
func TestAJobWhosePayloadDoesNotOpenIsParkedAndTheOthersRun(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
	a := w.org("poisoned")
	bad := w.poison(a, "note")
	for range 5 {
		w.enqueue(a, "note", payloadMarker)
	}
	if n := w.drain(w.q); n != 5 || runs.Load() != 5 {
		t.Fatalf("ran %d jobs (%d handler calls), want the 5 good ones", n, runs.Load())
	}
	for range 3 {
		if n := w.drain(w.q); n != 0 {
			t.Fatalf("a later round ran %d jobs", n)
		}
	}
	stuck := w.stuck(a)
	if len(stuck) != 1 || stuck[0].ID != bad || stuck[0].State != "parked" || stuck[0].Attempts != 1 || stuck[0].Reason == "" {
		t.Fatalf("the job that does not open: %+v", stuck)
	}
	testlib.ScanText(t, "the reason the job was parked", stuck[0].Reason, payloadMarker)
	if n := w.obs.count(Parked); n != 1 {
		t.Fatalf("%d jobs were counted parked, want 1", n)
	}
}

// After an explicit shred the Organization's queued jobs cannot be opened by anyone: each is parked once, and the round goes on.
func TestTheQueuedJobsOfAShreddedOrganizationFailClosedOnce(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
	a, b := w.org("shredded"), w.org("kept")
	for range 3 {
		w.enqueue(a, "note", payloadMarker)
	}
	w.enqueue(b, "note", "kept")
	if err := w.keys.Shred(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if n := w.drain(w.q); n != 1 || runs.Load() != 1 {
		t.Fatalf("ran %d jobs, want only the other Organization's one", n)
	}
	if n := w.drain(w.q); n != 0 {
		t.Fatalf("a later round ran %d jobs", n)
	}
	stuck := w.stuck(a)
	if len(stuck) != 3 {
		t.Fatalf("%d jobs of the shredded Organization are set aside, want 3", len(stuck))
	}
	for _, s := range stuck {
		if s.State != "parked" || s.Attempts != 1 {
			t.Errorf("a job of the shredded Organization: %+v", s)
		}
	}
}

// faultyKeys is a key service that can be made to fail: down (it does not answer), or misconfigured (it does not know the
// reference, or holds other key material under it, as a deploy that has not finished may).
type faultyKeys struct {
	ring  crypt.KeyProvider
	other crypt.KeyProvider
	mu    sync.Mutex
	fault error
}

func (f *faultyKeys) set(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.fault = err
}

func (f *faultyKeys) failure() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.fault
}

func (f *faultyKeys) Wrap(ctx context.Context, ref crypt.KeyRef, key, bound []byte) ([]byte, error) {
	return f.ring.Wrap(ctx, ref, key, bound)
}

func (f *faultyKeys) Unwrap(ctx context.Context, ref crypt.KeyRef, wrapped, bound []byte) ([]byte, error) {
	switch err := f.failure(); {
	case err == nil:
		return f.ring.Unwrap(ctx, ref, wrapped, bound)
	case errors.Is(err, errOtherMaterial):
		return f.other.Unwrap(ctx, ref, wrapped, bound)
	default:
		return nil, err
	}
}

const errOtherMaterial crypt.Err = "test: the key service holds other material under the reference"

// keysOn is a key service of this cell, on the world's clock, as another server would have.
func keysOn(t *testing.T, w *world, p crypt.KeyProvider) *crypt.Service {
	t.Helper()
	return crypttest.NewWith(t, p, w.clock)
}

// A key rotated on another server a moment ago is not known here yet: the job sealed with it is valid, so it is not parked; it is
// held back, without using an attempt, and runs once this server has read the keys again.
func TestAJobSealedWithAKeyRotatedOnAnotherServerRunsHere(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
	a := w.org("rotated")
	hereKeys, thereKeys := keysOn(t, w, crypttest.Ring(t)), keysOn(t, w, crypttest.Ring(t))
	here := w.another("here", func(c *Config) { c.Crypt = hereKeys })
	there := w.another("there", func(c *Config) { c.Crypt = thereKeys })
	if err := hereKeys.Warm(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	if err := thereKeys.Rotate(t.Context(), a, crypt.PurposeData); err != nil {
		t.Fatal(err)
	}
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := there.Enqueue(ctx, tx, a, "note", payloadMarker)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	w.wakeUp(a)
	w.drain(here)
	for _, s := range w.stuck(a) {
		if s.State == "parked" || s.State == "failed" || s.HeldBy != HeldStale {
			t.Fatalf("a valid job was set aside: %+v", s)
		}
	}
	w.clock.Advance(w.q.cfg.Hold + time.Second)
	w.wakeUp(a)
	if n := w.drain(here); n != 1 || runs.Load() != 1 {
		t.Fatalf("ran %d jobs (%d handler calls) after the hold, want the rotated one", n, runs.Load())
	}
	if st := w.stuck(a); len(st) != 0 {
		t.Fatalf("set aside: %+v", st)
	}
}

// A key service that is down, does not know the reference, or holds other material under it says nothing about the job: nothing is
// parked, no attempt is used, the failure is reported, and the jobs run when the key service is right again.
func TestAKeyServiceThatFailsParksNothingAndTheJobsRunWhenItIsBack(t *testing.T) {
	for name, fault := range map[string]error{
		"down":                 crypt.ErrKeyUnavailable,
		"an unknown reference": crypt.ErrUnknownRef,
		"other key material":   errOtherMaterial,
	} {
		t.Run(name, func(t *testing.T) {
			var runs atomic.Int64
			w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
			a := w.org("keys-fail")
			for range 3 {
				w.enqueue(a, "note", payloadMarker)
			}
			other, err := crypt.NewKeyring(map[crypt.KeyRef][]byte{crypttest.Ref: bytes.Repeat([]byte{9}, 32)})
			if err != nil {
				t.Fatal(err)
			}
			keys := &faultyKeys{ring: crypttest.Ring(t), other: other}
			keys.set(fault)
			here := w.another("here", func(c *Config) { c.Crypt = keysOn(t, w, keys) })
			errorsBefore := w.obs.errorCount()
			for range 3 {
				w.drain(here)
				w.clock.Advance(w.q.cfg.Hold + time.Second)
				w.wakeUp(a)
			}
			for _, s := range w.stuck(a) {
				if s.State == "parked" || s.State == "failed" || s.HeldBy == "" {
					t.Fatalf("with the key service failing, set aside: %+v", s)
				}
			}
			if runs.Load() != 0 {
				t.Fatalf("%d jobs ran with the key service failing", runs.Load())
			}
			if w.obs.errorCount() == errorsBefore {
				t.Error("the failure of the key service was not reported")
			}
			keys.set(nil)
			w.clock.Advance(w.q.cfg.Hold + time.Second)
			w.wakeUp(a)
			if n := w.drain(here); n != 3 || runs.Load() != 3 {
				t.Fatalf("ran %d jobs (%d handler calls) once the key service was back, want 3", n, runs.Load())
			}
			for _, s := range w.stuck(a) {
				t.Errorf("set aside: %+v", s)
			}
		})
	}
}

// The list of stuck jobs shows every one of them even when the error of one cannot be opened any more (its Organization's keys
// were destroyed since): that job shows the class of the failure in place of its error, and the listing does not fail.
func TestStuckListsEveryJobWhenAnErrorCannotBeOpened(t *testing.T) {
	w := newWorld(t, func(w *world) {
		register(t, w, "fails", func(context.Context, tenancy.Tx, Lease, []byte) error { return errors.New(payloadMarker) }, KindOptions{})
	}, nil)
	a := w.org("errors-unread")
	for range 2 {
		w.enqueue(a, "fails", "x", MaxAttempts(1))
	}
	w.drain(w.q)
	if st := w.stuck(a); len(st) != 2 || st[0].Reason == "" {
		t.Fatalf("before: %+v", st)
	}
	if err := w.keys.Shred(t.Context(), a); err != nil {
		t.Fatal(err)
	}
	var st []Stuck
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (err error) {
		st, err = w.q.Stuck(ctx, tx, a, uuid.Nil, 100)
		return err
	})
	if err != nil || len(st) != 2 {
		t.Fatalf("after the shred the listing gave %d jobs, %v", len(st), err)
	}
	for _, s := range st {
		if s.State != "failed" || s.Reason == "" {
			t.Errorf("a job whose error cannot be opened: %+v", s)
		}
		testlib.ScanText(t, "the reason shown for it", s.Reason, payloadMarker)
	}
}

// hangingKeys is a key service that does not answer: every unwrap waits until its caller gives up. It counts the calls, and those
// made from inside a transaction (which hold a connection and the Organization's locks while they wait).
type hangingKeys struct {
	crypt.KeyProvider
	scope  tenancy.Scope
	calls  atomic.Int64
	inside atomic.Int64
}

func (h *hangingKeys) Unwrap(ctx context.Context, _ crypt.KeyRef, _, _ []byte) ([]byte, error) {
	h.calls.Add(1)
	if errors.Is(tenancy.InOrg(ctx, h.scope, tenancy.Options{ReadOnly: true}, func(context.Context, tenancy.Tx) error { return nil }), tenancy.ErrNested) {
		h.inside.Add(1)
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

// A key service that hangs costs one wait for an Organization in a visit, and that wait is not inside the claim's transaction:
// warming the keys failed, so the claim holds its jobs back without asking the key service again.
func TestAHangingKeyServiceCostsOneWaitAVisitAndNoneInsideTheClaim(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
	a := w.org("keys-hang")
	for range 12 {
		w.enqueue(a, "note", payloadMarker)
	}
	hung := &hangingKeys{KeyProvider: crypttest.Ring(t), scope: a}
	here := w.another("here", func(c *Config) {
		c.Crypt = crypttest.NewWith(t, hung, w.clock, func(k *crypt.Config) { k.ProviderTimeout = 20 * time.Millisecond })
	})
	for range 3 {
		visits := w.obs.roundCount("claim")
		calls := hung.calls.Load()
		w.drain(here)
		visits = w.obs.roundCount("claim") - visits
		if made := hung.calls.Load() - calls; visits == 0 || made > int64(visits) {
			t.Fatalf("%d calls to the key service in %d visits, want at most one a visit", made, visits)
		}
		w.clock.Advance(MaxHoldFactor*w.q.cfg.Hold + time.Second)
		w.wakeUp(a)
	}
	if n := hung.inside.Load(); n != 0 {
		t.Errorf("%d calls to a hanging key service were made inside the claim's transaction", n)
	}
	if runs.Load() != 0 {
		t.Errorf("%d jobs ran with no key service", runs.Load())
	}
}

// A job held back for a fault of the key service is not left to wait unseen: the list of stuck jobs shows it, with the fault (a
// revoked key is said to be revoked), since when and how many times; the counts show how many are held. Its wait doubles with each
// hold, it is never parked for it, and it runs when the fault ends.
func TestHeldJobsAreListedWithTheFaultAndWaitLongerEachTime(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
	a := w.org("keys-revoked")
	for range 2 {
		w.enqueue(a, "note", payloadMarker)
	}
	keys := &faultyKeys{ring: crypttest.Ring(t)}
	keys.set(crypt.ErrKeyRevoked)
	here := w.another("here", func(c *Config) { c.Crypt = keysOn(t, w, keys) })
	hold := w.q.cfg.Hold
	held := func(holds int) {
		t.Helper()
		st := w.stuck(a)
		if len(st) != 2 {
			t.Fatalf("after %d holds the stuck list has %+v, want the 2 held jobs", holds, st)
		}
		for _, s := range st {
			if s.HeldBy != HeldRevoked || s.Holds != holds || s.FirstHeldAt.IsZero() || s.State == "parked" || s.Reason == "" {
				t.Fatalf("after %d holds: %+v", holds, s)
			}
		}
		if s := w.stats(a); s.Held != 2 {
			t.Fatalf("the counts show %d held, want 2", s.Held)
		}
	}
	w.drain(here)
	held(1)
	for _, step := range []struct {
		advance time.Duration
		holds   int
	}{
		{hold + time.Second, 2},   // the first wait is Hold
		{hold + time.Second, 2},   // the second is twice Hold: not yet
		{hold, 3},                 // now
		{3*hold + time.Second, 3}, // the third is four times Hold
		{hold, 4},
	} {
		w.clock.Advance(step.advance)
		w.wakeUp(a)
		w.drain(here)
		held(step.holds)
	}
	keys.set(nil)
	w.clock.Advance(MaxHoldFactor*hold + time.Second)
	w.wakeUp(a)
	if n := w.drain(here); n != 2 || runs.Load() != 2 {
		t.Fatalf("ran %d jobs once the key was back, want 2", n)
	}
	if st := w.stuck(a); len(st) != 0 {
		t.Fatalf("left in the stuck list: %+v", st)
	}
}
