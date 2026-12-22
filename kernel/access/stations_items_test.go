package access_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
)

// lostEnqueuer is a job queue that keeps the jobs it was asked to queue.
type lostEnqueuer struct {
	kinds    []string
	payloads []access.LostPayload
}

func (e *lostEnqueuer) Enqueue(_ context.Context, _ tenancy.Tx, _ tenancy.Scope, kind string, payload any, _ ...jobs.Option) (jobs.JobID, error) {
	p, ok := payload.(access.LostPayload)
	if !ok {
		return jobs.JobID{}, errors.New("the payload is not a lost item's")
	}
	e.kinds = append(e.kinds, kind)
	e.payloads = append(e.payloads, p)
	return jobs.JobID{}, nil
}

// An item a claim failed as lost is handed to the job of its kind once, with the attempts and the fence of the loss; a second run hands
// on none; an item of a kind the lost map does not name is not handed on, and stays for a run that names it.
func TestALostItemIsHandedToItsJobOnceAndAnotherKindIsNot(t *testing.T) {
	f := newAPIWorld(t, wall.Pool{})
	code := f.issue(f.owner, f.slug, f.pool.ID, []string{"linux"}, 1)
	st := f.join(code.Code)
	item := f.enqueue(f.pool.ID, "linux")
	for range 3 {
		write(t, f.scope, func(ctx context.Context, tx tenancy.Tx) error {
			got, err := f.s.queue.Claim(ctx, tx, f.scope, stations.Claimer{Station: st.joined.Station}, 1)
			if err == nil && (len(got) != 1 || got[0].Item != item) {
				t.Fatalf("claimed %v, want the item", got)
			}
			return err
		})
		f.w.clk.Advance(stations.Defaults().Lease + time.Second)
	}
	write(t, f.scope, func(ctx context.Context, tx tenancy.Tx) error {
		_, err := f.s.queue.Claim(ctx, tx, f.scope, stations.Claimer{Station: st.joined.Station}, 1) // the fourth claim fails the item as lost
		return err
	})
	lostState, err := getState(t, f, item)
	if err != nil || lostState.State != "failed" || lostState.Outcome != "lost" {
		t.Fatalf("the item after its last lease: %+v, %v", lostState, err)
	}

	units := worktest.Units{Module: "access", Recorder: f.w.rec, Checker: wall.Checker(t, f.w.cell)}
	run := func(lost map[string]string, enq *lostEnqueuer) {
		t.Helper()
		if err := units.Do(t.Context(), f.scope, false, func(ctx context.Context, u *work.Unit) error {
			return access.HandOnLost(f.s.queue, enq, lost)(ctx, u, nil)
		}); err != nil {
			t.Fatal(err)
		}
	}
	other := &lostEnqueuer{}
	run(map[string]string{"other.step": "notes.lost"}, other)
	if len(other.kinds) != 0 {
		t.Fatalf("a kind the lost map does not name was handed on: %v", other.kinds)
	}
	enq := &lostEnqueuer{}
	run(map[string]string{"test.step": "notes.lost"}, enq)
	run(map[string]string{"test.step": "notes.lost"}, enq)
	want := access.LostPayload{Version: access.LostPayloadVersion, Kind: "test.step", Subject: lostState.Subject, Attempt: lostState.Attempts, Fence: lostState.Fence, Item: item, Until: f.w.clk.Now().Add(-time.Second).UTC()} // the end of the last lease
	if len(enq.kinds) != 1 || enq.kinds[0] != "notes.lost" || enq.payloads[0] != want {
		t.Fatalf("the jobs queued: %v %+v, want one of notes.lost with %+v", enq.kinds, enq.payloads, want)
	}
	if want.Attempt != 3 {
		t.Errorf("the attempts in the payload: %d, want 3", want.Attempt)
	}
}

// getState reads an item of the test's Organization from the server's queue.
func getState(t *testing.T, f *apiWorld, item uuid.UUID) (stations.State, error) {
	t.Helper()
	var out stations.State
	var err error
	write(t, f.scope, func(ctx context.Context, tx tenancy.Tx) error {
		out, err = f.s.queue.Get(ctx, tx, f.scope, item)
		return nil
	})
	return out, err
}
