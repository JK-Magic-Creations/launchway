package operate

import (
	"context"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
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
	// The second transaction makes its change, is given the waiting job and stays open until it is told to commit.
	found, commit := make(chan JobID), make(chan struct{})
	second := spawn.Go(t.Context(), "enqueuer", func(ctx context.Context) error {
		defer close(found)
		return tenancy.InOrg(ctx, a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			if err := addNote(ctx, tx, a, "the change"); err != nil {
				return err
			}
			id, err := w.q.Enqueue(ctx, tx, a, "look", `"y"`, DedupKey("k"))
			if err != nil {
				return err
			}
			found <- id
			<-commit
			return nil
		})
	})
	id, enqueued := <-found
	if enqueued {
		if id != first {
			t.Errorf("the enqueue made job %v, want the waiting one %v", id, first)
		}
		if n := w.drain(w.q); n != 0 {
			t.Errorf("%d jobs ran while the change was not committed, want none", n)
		}
	}
	close(commit)
	if err := second.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	w.drain(w.q)
	if len(saw) != 1 || saw[0] != 1 {
		t.Errorf("the runs saw %v changes, want one run that sees the one change", saw)
	}
}
