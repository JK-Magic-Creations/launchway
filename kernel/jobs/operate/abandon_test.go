package operate

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall/example/notesdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// A handler that is in the middle of a statement when its run ends (here, the timeout) must not have its transaction rolled back
// on the connection the statement is using: the run is given up on, the statement is left to end by itself, the transaction does
// not commit, and the connection is not used by two goroutines at once (the race detector, which the suite runs under, fails the
// test when it is) nor taken back by the pool while the statement uses it.
func TestARunEndedInTheMiddleOfAStatementDoesNotUseItsConnectionTwiceOrCommit(t *testing.T) {
	var runs atomic.Int64
	started := make(chan struct{}, 1)
	after := make(chan error, 1)
	taken := uuid.New()
	w := newWorldIn(t, wall.Pool{MaxConns: 12}, func(w *world) {
		register(t, w, "blocked", func(ctx context.Context, tx tenancy.Tx, lease Lease, _ []byte) error {
			// The note's id is the one another transaction has written and not yet ended, so the statement waits for it.
			started <- struct{}{}
			_, err := notesdb.New(tx).AddNote(ctx, notesdb.AddNoteParams{OrgID: lease.Scope.Organization().ID(), ID: taken, Body: "handler"})
			// The run has ended; what the handler does with its transaction now must not reach the database.
			after <- addNote(ctx, tx, lease.Scope, "late")
			return err
		}, KindOptions{Timeout: 300 * time.Millisecond})
		register(t, w, "plain", noteHandler(&runs), KindOptions{})
	}, func(c *Config) {
		c.StateClock = nil
		c.Retry = Retry{Base: time.Hour, Limit: time.Hour}
	})
	scope := w.org("abandon")
	release := make(chan struct{})
	held := make(chan struct{})
	blocker := spawn.Go(t.Context(), "a transaction that holds a note's id", func(ctx context.Context) error {
		return tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
			if _, err := notesdb.New(tx).AddNote(ctx, notesdb.AddNoteParams{OrgID: scope.Organization().ID(), ID: taken, Body: "blocker"}); err != nil {
				return err
			}
			close(held)
			<-release
			return nil
		})
	})
	<-held
	w.enqueue(scope, "blocked", nil)
	if ran := w.step(w.q); ran != 1 {
		t.Fatalf("%d runs, want 1", ran)
	}
	<-started
	if got := w.obs.count(Retried); got != 1 {
		t.Errorf("%d runs were retried, want the timed-out one", got)
	}
	close(release)
	if err := blocker.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := <-after; err == nil {
		t.Error("a statement the handler ran after its run ended was accepted")
	}
	got := notes(t, scope)
	if len(got) != 1 || got[0].Body != "blocker" {
		t.Errorf("the notes are %+v, want the blocker's alone: the abandoned transaction must not commit", got)
	}
	// The connection the statement used is gone from the pool, and the pool serves the next job.
	w.enqueue(scope, "plain", "after")
	w.wakeUp(scope)
	if ran := w.drain(w.q); ran != 1 || runs.Load() != 1 {
		t.Errorf("the job after it ran %d times (%d runs counted), want once", ran, runs.Load())
	}
}
