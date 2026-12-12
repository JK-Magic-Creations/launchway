package operate

import (
	"context"
	"sync/atomic"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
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
		return w.q.touch(ctx, jq, scope.Organization().ID(), options{})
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
