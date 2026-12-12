package operate

import (
	"context"
	"slices"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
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
		orgs, err := takeTurnsApplied(ctx, w.q)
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
	ctx := t.Context()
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
	watch := testlib.Watch(t, w.url)
	// Relative, in this run: the cheapest of the first five segments against the cheapest of the last five, so a burst of load on the
	// machine in one segment moves neither.
	var segs []time.Duration
	written := 0
	seen := watch.RowVersions(ctx, "kernel", "job_orgs")
	for range segments - 2 {
		segs = append(segs, turnsTaken(t, w, segment))
		if now := watch.RowVersions(ctx, "kernel", "job_orgs"); now != seen {
			written++
			seen = now
		}
	}
	first, last := slices.Min(segs[:5]), slices.Min(segs[len(segs)-5:])
	close(release)
	if err := holder.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	// What the clock above cannot say for certain: a turn does not write the rows of the round (a write of the same values still
	// makes a new row version). A row changes only when what it says changes, as a backlog drains through a few weights.
	t.Logf("the round's rows were written in %d of %d segments", written, segments-2)
	if written > 12 {
		t.Errorf("turns of the round wrote its rows in %d of %d segments", written, segments-2)
	}
	t.Logf("1,000 turns took %s at the start and %s after %d turns, with a transaction open throughout", first, last, segments*segment)
	if last > 3*first+50*time.Millisecond {
		t.Errorf("a turn costs %.1f times as much after %d turns (%s against %s)", float64(last)/float64(first), segments*segment, last, first)
	}
}

// Promoting the Organizations whose wait is over reads through an index whatever the size of the round and whatever the
// statistics say: written as a join, the planner chose to read the table whole and hash it from a few thousand rows.
func TestPromotingDueOrganizationsReadsThroughAnIndexWithAndWithoutStatistics(t *testing.T) {
	w := newWorldIn(t, wall.Pool{MaxConns: 24}, nil, func(c *Config) { c.StateClock = nil; c.Concurrency = 8 })
	const orgs = 3000
	ctx := t.Context()
	var tasks []*spawn.Task
	scopes := make([]tenancy.Scope, orgs)
	for i := range scopes {
		scopes[i] = w.org("due-" + strconv.Itoa(i))
	}
	for worker := range 8 {
		tasks = append(tasks, spawn.Go(ctx, "seed", func(ctx context.Context) error {
			for i := worker; i < orgs; i += 8 {
				err := tenancy.InOrg(ctx, scopes[i], tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
					_, e := w.q.Enqueue(ctx, tx, scopes[i], "later", nil, Delay(time.Hour))
					return e
				})
				if err != nil {
					return err
				}
				if err = w.q.applyWakes(ctx, []uuid.UUID{scopes[i].Organization().ID()}); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	for _, task := range tasks {
		if err := task.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	for _, analysed := range []bool{false, true} {
		if analysed {
			testlib.Analyze(t, w.url, "kernel.job_orgs")
		}
		plan := testlib.ExplainGeneric(t, w.url, "kernel/jobs/internal/claimdb", "promoteDueOrganizations", "NULL::timestamptz", "100")
		if len(plan.SeqScans) != 0 {
			t.Errorf("with statistics %v the promotion reads %v from beginning to end", analysed, plan.SeqScans)
		}
	}
}
