package jobs

import (
	"context"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// turnsTaken runs n turns of the round on w, running the jobs of every sixteenth, and returns the database's time they took.
func turnsTaken(t *testing.T, w *world, n int) time.Duration {
	t.Helper()
	ctx := t.Context()
	from := databaseTime(t, w)
	for i := range n {
		orgs, err := w.q.takeTurns(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if i%16 != 0 {
			continue
		}
		for _, org := range orgs[:min(len(orgs), 1)] {
			c, verr := w.q.visit(ctx, org)
			if verr != nil {
				t.Fatal(verr)
			}
			if c != nil {
				w.q.execute(ctx, ctx, c)
			}
		}
	}
	return databaseTime(t, w).Sub(from)
}

// A turn costs the same after fifty thousand turns as at the start, though a transaction opened at the start is still open:
// the table of the round gets no new row version from a turn, so the dead ones that the open transaction keeps do not pile up in
// front of the scan.
func TestATurnOfTheRoundCostsTheSameAfterFiftyThousandTurnsWithATransactionHeldOpen(t *testing.T) {
	var runs atomic.Int64
	// The pool lets the open transaction sit idle for the whole run.
	w := newWorldIn(t, wall.Pool{IdleInTx: 10 * time.Minute}, func(w *world) { register(t, w, "note", noteHandler(&runs), KindOptions{}) }, func(c *Config) { c.StateClock = nil })
	const orgs, jobsEach = 8, 500
	for i := range orgs {
		w.enqueueMany(w.org("bloat-"+string(rune('a'+i))), "note", jobsEach)
	}
	opened, release := make(chan struct{}), make(chan struct{})
	scope := w.org("bloat-holder")
	holder := spawn.Go(t.Context(), "snapshot", func(ctx context.Context) error {
		// Not read-only: the read pool has its own idle limit.
		return tenancy.InOrg(ctx, scope, tenancy.Options{Isolation: tenancy.RepeatableRead}, func(ctx context.Context, tx tenancy.Tx) error {
			if _, err := w.q.Stats(ctx, tx, scope); err != nil {
				return err
			}
			close(opened)
			<-release
			return nil
		})
	})
	<-opened
	const segment, segments = 1000, 50
	turnsTaken(t, w, segment) // warm up
	first := turnsTaken(t, w, segment)
	var last time.Duration
	for range segments - 2 {
		last = turnsTaken(t, w, segment)
	}
	close(release)
	if err := holder.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	t.Logf("1,000 turns took %s at the start and %s after %d turns, with a transaction open throughout", first, last, segments*segment)
	if last > 3*first+50*time.Millisecond {
		t.Errorf("a turn costs %.1f times as much after %d turns (%s against %s)", float64(last)/float64(first), segments*segment, last, first)
	}
}
