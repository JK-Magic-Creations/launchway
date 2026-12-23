package operate

import (
	"context"
	"fmt"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// A transaction that is given the waiting job of its key holds that job until it commits: no server claims it before, so its run
// sees the change it was enqueued for.
func TestAWaitingJobFoundByItsKeyIsNotRunBeforeTheChangeCommits(t *testing.T) {
	var saw []int
	w := newWorld(t, func(w *world) {
		register(t, w, "look", func(ctx context.Context, tx tenancy.Tx, l Lease, _ []byte) error {
			changes, err := notesdb.New(tx).ListNotes(ctx, notesdb.ListNotesParams{OrgID: l.Scope.Organization().ID(), PageSize: 10})
			saw = append(saw, len(changes))
			return err
		}, KindOptions{})
	}, nil)
	a := w.org("dedup-commit")
	first := w.enqueue(a, "look", `"x"`, DedupKey("k"))
	commit := holdEnqueue(t, w, a, "look", first, func(ctx context.Context, tx tenancy.Tx) error {
		return addNote(ctx, tx, a, "the change")
	})
	if n := w.drain(w.q); n != 0 {
		t.Errorf("%d jobs ran while the change was not committed, want none", n)
	}
	commit()
	w.drain(w.q)
	if len(saw) != 1 || saw[0] != 1 {
		t.Errorf("the runs saw %v changes, want one run that sees the one change", saw)
	}
}

// holdEnqueue opens a transaction that makes its change and enqueues the kind under the key "k", sees that it is given the waiting
// job, and keeps it open until the returned commit is called.
func holdEnqueue(t *testing.T, w *world, a tenancy.Scope, kind string, waiting JobID, change func(context.Context, tenancy.Tx) error) (commit func()) {
	t.Helper()
	found, release := make(chan JobID), make(chan struct{})
	task := spawn.Go(t.Context(), "enqueuer", func(ctx context.Context) error {
		defer close(found)
		return tenancy.InOrg(ctx, a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			if err := change(ctx, tx); err != nil {
				return err
			}
			id, err := w.q.Enqueue(ctx, tx, a, kind, `"y"`, DedupKey("k"))
			if err != nil {
				return err
			}
			found <- id
			<-release
			return nil
		})
	})
	if id, ok := <-found; !ok {
		t.Fatal(task.Wait(t.Context()))
	} else if id != waiting {
		t.Errorf("the enqueue made job %v, want the waiting one %v", id, waiting)
	}
	return func() {
		close(release)
		if err := task.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
	}
}

// A scheduled job found by its key is held the same way: its time comes while the change is not committed, and it is neither made
// ready nor run before.
func TestAScheduledJobFoundByItsKeyWaitsForTheChangeToCommit(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
	a := w.org("dedup-scheduled")
	first := w.enqueue(a, "note", `"x"`, DedupKey("k"), Delay(time.Minute))
	commit := holdEnqueue(t, w, a, "note", first, func(context.Context, tenancy.Tx) error { return nil })
	w.clock.Advance(time.Hour)
	w.drain(w.q)
	if runs.Load() != 0 {
		t.Errorf("%d runs before the change committed, want none", runs.Load())
	}
	commit()
	w.clock.Advance(time.Hour)
	w.drain(w.q)
	if runs.Load() != 1 {
		t.Errorf("%d runs after it, want one", runs.Load())
	}
}

// The other order: a claim has the job first. The enqueue does not settle for it: it makes a job of its own, which runs.
func TestAnEnqueueBesideAClaimOfTheWaitingJobMakesAnother(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, nil)
	a := w.org("dedup-claim-first")
	first := w.enqueue(a, "note", `"x"`, DedupKey("k"))
	claimed := make(chan struct{})
	claim := spawn.Go(t.Context(), "claim", func(ctx context.Context) error {
		defer close(claimed)
		return tenancy.InOrg(ctx, a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			rows, err := jobsdb.New(tx).ClaimJobs(ctx, jobsdb.ClaimJobsParams{OrgID: a.Organization().ID(), Now: w.q.now(),
				LeaseMs: time.Minute.Milliseconds(), LeasedBy: "another-server", Batch: 1})
			if err != nil || len(rows) != 1 {
				return fmt.Errorf("claimed %d jobs: %w", len(rows), err)
			}
			claimed <- struct{}{}
			// Open long enough for the enqueue to reach the claimed row.
			return wait.For(ctx, "the enqueue beside the claim", 200*time.Millisecond)
		})
	})
	if _, ok := <-claimed; !ok {
		t.Fatal(claim.Wait(t.Context()))
	}
	second := w.enqueue(a, "note", `"y"`, DedupKey("k"))
	if err := claim.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if second == first {
		t.Fatal("the enqueue was given the job a claim had taken")
	}
	w.drain(w.q)
	if runs.Load() != 1 {
		t.Errorf("%d runs, want the new job's", runs.Load())
	}
}
