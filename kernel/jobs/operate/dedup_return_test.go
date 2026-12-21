package operate

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/crypt"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// returning is a way a running job goes back to waiting.
type returning struct {
	name string
	// act sends the running job c back, and says the error the visit or write answered with.
	act func(w *world, scope tenancy.Scope, c *claimed) error
}

// returns are the five ways a running job goes back to waiting (a sixth, parking, leaves the index's states).
func returns() []returning {
	return []returning{
		{"fail", func(w *world, scope tenancy.Scope, c *claimed) error {
			entry := w.q.reg.kinds["note"]
			w.q.fail(w.t.Context(), c, entry, errBoom, false)
			return nil
		}},
		{"expire", func(w *world, scope tenancy.Scope, c *claimed) error {
			w.clock.Advance(time.Hour)
			_, err := w.q.visit(w.t.Context(), scope.Organization().ID())
			return err
		}},
		{"release", func(w *world, _ tenancy.Scope, c *claimed) error { return w.q.releaseJob(w.t.Context(), c) }},
		{"defer", func(w *world, _ tenancy.Scope, c *claimed) error {
			w.q.unrunnable(w.t.Context(), c, "this server does not know the kind")
			return nil
		}},
		{"hold", func(w *world, scope tenancy.Scope, c *claimed) error {
			return tenancy.InOrg(w.t.Context(), scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
				row := jobsdb.ClaimJobsRow{ID: c.id, Topic: c.kind, Fence: c.fence}
				return w.q.holdBack(ctx, jobsdb.New(tx), scope.Organization().ID(), row, crypt.ErrKeyUnavailable)
			})
		}},
	}
}

// A running job that goes back to waiting while another job of its kind and key waits does not break the index of waiting keys, and does not
// stop the Organization's queue: the returning job gives up its key, so both jobs survive and both run.
func TestARunningJobThatGoesBackToWaitingWhileAnotherHoldsItsKeyKeepsTheQueueMoving(t *testing.T) {
	for _, ret := range returns() {
		t.Run(ret.name, func(t *testing.T) {
			var runs atomic.Int64
			w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
			a := w.org("dedup-return-" + ret.name)
			w.enqueue(a, "note", `"first"`, DedupKey("k"), MaxAttempts(5))
			held := w.claimRounds(2)
			if len(held) != 1 {
				t.Fatalf("claimed %d jobs, want the first", len(held))
			}
			// While it runs, its key is free: another job takes it and waits.
			second := w.enqueue(a, "note", `"second"`, DedupKey("k"))
			if second == held[0].id {
				t.Fatal("the second enqueue found the running job")
			}
			if err := ret.act(w, a, held[0]); err != nil {
				t.Fatalf("the job going back to waiting: %v", err)
			}
			// Both jobs survive. The visit that expired the lease also claimed the other job, so one runs after it.
			if s := w.stats(a); s.Running+s.Pending+s.Scheduled != 2 || s.Failed != 0 || (ret.name != "expire" && s.Running != 0) {
				t.Fatalf("after the return the Organization holds %+v, want both jobs alive and none failed", s)
			}
			for range 3 {
				w.clock.Advance(2 * time.Hour)
				w.drain(w.q)
			}
			if runs.Load() != 2 {
				t.Errorf("%d runs, want both jobs to run once", runs.Load())
			}
		})
	}
}

// A person who puts a failed job back while another job of its kind and key waits does not break the index either: the job put back gives up
// its key, and both run.
func TestAFailedJobPutBackWhileAnotherHoldsItsKeyGivesUpItsKey(t *testing.T) {
	var runs atomic.Int64
	fail := atomic.Bool{}
	fail.Store(true)
	w := newWorld(t, func(w *world) {
		register(t, w, "note", func(ctx context.Context, tx tenancy.Tx, l Lease, p []byte) error {
			if fail.Load() {
				return errBoom
			}
			return noteHandler(&runs)(ctx, tx, l, p)
		}, KindOptions{})
	}, nil)
	a := w.org("dedup-retry")
	failed := w.enqueue(a, "note", `"first"`, DedupKey("k"), MaxAttempts(1))
	w.drain(w.q)
	if s := w.stats(a); s.Failed != 1 {
		t.Fatalf("the first job did not fail: %+v", s)
	}
	w.enqueue(a, "note", `"second"`, DedupKey("k"))
	fail.Store(false)
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		_, rerr := w.q.Retry(ctx, tx, a, failed)
		return rerr
	})
	if err != nil {
		t.Fatalf("putting the failed job back: %v", err)
	}
	w.wakeUp(a)
	w.drain(w.q)
	if runs.Load() != 2 {
		t.Errorf("%d runs, want both jobs to run once", runs.Load())
	}
}
