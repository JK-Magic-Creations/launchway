package blob_test

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob"
	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/store"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/operate"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// A sweep that could not do its work is one waiting job, the retry of itself, with one session and with a full batch of them,
// however often it is tried; once the store answers again it goes on as before.
func TestAFailingSweepLeavesOneJobWaiting(t *testing.T) {
	t.Run("one session", func(t *testing.T) { failingSweep(t, 1) })
	t.Run("a full batch", func(t *testing.T) { failingSweep(t, fullBatch) })
}

// fullBatch is one more session than one sweep works through.
const fullBatch = 101

func failingSweep(t *testing.T, sessions int) {
	stubborn := &stubbornStore{}
	w := buildWorld(t, worldOptions{WrapFS: func(s store.Store) store.Store { stubborn.Store = s; return stubborn }})
	w.PlaceAll(w.A, FSStore)
	w.jobs.only = blob.JobSweep
	for i := range sessions {
		sess, err := w.Svc.CreateSession(w.Ctx(), w.A, blob.SessionParams{Kind: blob.KindArtifact, PlainSize: 100, Holder: newHolder()})
		if err != nil {
			t.Fatal(err)
		}
		if i == 0 {
			stubborn.watch(blob.StoreKey(w.A.Organization().ID(), blob.KindArtifact, sess.ID))
			w.Clock.Advance(time.Second)
		}
	}
	// The store is out: nothing of the batch can be ended.
	stubborn.out()
	w.Clock.Advance(25 * time.Hour)
	run, err := w.Queue.Start(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if serr := run.Stop(context.Background()); serr != nil {
			t.Error(serr)
		}
	})
	waiting := func(when string) {
		t.Helper()
		st := settled(t, w, func(st operate.Stats) bool { return stubborn.attempts() > 0 && st.Running == 0 })
		if st.Scheduled+st.Pending != 1 || st.Failed != 0 || st.Parked != 0 {
			t.Errorf("%s: %d scheduled, %d pending, %d failed, %d parked, want one job waiting", when, st.Scheduled, st.Pending, st.Failed, st.Parked)
		}
	}
	waiting("after the sweep failed")
	// It is tried again, fails again, and nothing is added.
	tried := stubborn.attempts()
	w.Clock.Advance(time.Hour)
	settled(t, w, func(st operate.Stats) bool { return stubborn.attempts() > tried && st.Running == 0 })
	waiting("after it failed again")

	stubborn.heal()
	before := stubborn.attempts()
	// The retry comes after its back-off.
	w.Clock.Advance(time.Hour)
	settled(t, w, func(st operate.Stats) bool { return stubborn.attempts() > before && st.Running == 0 })
	// The sweep that succeeds schedules the next: no job is added to what there was.
	st := settled(t, w, func(st operate.Stats) bool { return st.Running == 0 })
	if st.Scheduled+st.Pending != 1 || st.Failed != 0 {
		t.Errorf("after the store healed: %+v", st)
	}
}

// settled waits until the Organization's jobs are as asked, and gives their numbers.
func settled(t *testing.T, w *testWorld, ready func(operate.Stats) bool) (st operate.Stats) {
	t.Helper()
	watching, seen := context.WithTimeout(t.Context(), 30*time.Second)
	defer seen()
	ended := wait.Every(watching, 20*time.Millisecond, func(ctx context.Context) {
		err := tenancy.InOrg(actortest.User(ctx, w.Person, uuid.New()), w.A, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) (serr error) {
			st, serr = w.Queue.Stats(ctx, tx, w.A)
			return serr
		})
		switch {
		case err != nil:
			t.Error(err)
			seen()
		case ready(st) && st.OldestReady == 0:
			seen()
		default:
			// The queue waits on the test's clock between its looks.
			w.Clock.Advance(10 * time.Millisecond)
		}
	})
	if !ready(st) {
		t.Fatalf("the jobs did not settle: %+v (%v)", st, ended)
	}
	return st
}
