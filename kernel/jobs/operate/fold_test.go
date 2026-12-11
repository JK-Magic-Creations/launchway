package operate

import (
	"context"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/organizationsfix"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// Ten thousand Organizations change their jobs without a break for thirty seconds, twelve under the race detector (about a thousand jobs a second, which one server runs as
// they come): the changes of the
// counts that wait to be folded stay within a bound (about as many as one pass over the Organizations that changed leaves), the oldest
// of them is not older than a stated time, and when the jobs stop the backlog is gone within a stated time. A fold that fell behind
// for good would let both grow for as long as the changes came.
func TestTenThousandOrganizationsChangingForThirtySecondsLeaveABoundedBacklogOfChanges(t *testing.T) {
	w := newWorldIn(t, wall.Pool{MaxConns: 80}, func(w *world) {
		register(t, w, "tick", func(context.Context, tenancy.Tx, Lease, []byte) error { return nil }, KindOptions{})
	}, func(c *Config) {
		c.StateClock = nil
		c.Concurrency = 8
		c.ViewEvery = 500 * time.Millisecond
		c.Tick = 50 * time.Millisecond
	})
	ctx := t.Context()
	err := organizationsfix.New(testlib.OwnerHandle(t, w.url)).SeedOrganizations(ctx,
		organizationsfix.SeedOrganizationsParams{HomeCell: w.cell.Name(), Count: scaleOrgs})
	if err != nil {
		t.Fatal(err)
	}
	r, err := w.q.Start(ctx)
	if err != nil {
		t.Fatal(err)
	}
	producers, seconds := 4, 30
	if underRace() {
		seconds = 12 // the bounds are the same; the race detector makes every second several times as costly
	}
	started := databaseTime(t, w)
	var tasks []*spawn.Task
	for p := range producers {
		tasks = append(tasks, w.changeOrganizations(p, started, time.Duration(seconds)*time.Second))
	}
	for _, task := range tasks {
		if err = task.Wait(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if err = r.Stop(ctx); err != nil {
		t.Fatal(err)
	}
	w.obs.mu.Lock()
	series := append([]backlog(nil), w.obs.backlogs...)
	w.obs.mu.Unlock()
	checkBacklogBounded(t, series)
	// The jobs stop: what is left is folded in a stated time.
	from := databaseTime(t, w)
	folded, drained, err := w.q.FoldUntil(ctx, time.Hour)
	if err != nil || !drained {
		t.Fatalf("fold: drained %v, %v", drained, err)
	}
	took := databaseTime(t, w).Sub(from)
	t.Logf("%d Organizations folded in %s once the changes stopped", folded, took.Round(time.Millisecond))
	if took > 30*time.Second {
		t.Errorf("the backlog took %s to fold after the changes stopped", took)
	}
	if err = w.q.reportBacklog(ctx); err != nil {
		t.Fatal(err)
	}
	w.obs.mu.Lock()
	last := w.obs.backlogs[len(w.obs.backlogs)-1]
	w.obs.mu.Unlock()
	if last.changes != 0 {
		t.Errorf("%d changes are left after the fold", last.changes)
	}
}

// changeOrganizations starts a producer that adds a job to one Organization after another, about five hundred a second, until the
// given time has passed on the database's clock since started.
func (w *world) changeOrganizations(p int, started time.Time, d time.Duration) *spawn.Task {
	pace := 2 * time.Millisecond
	if underRace() {
		pace = 10 * time.Millisecond // the race detector makes the server several times slower; the load is cut to match
	}
	return spawn.Go(w.t.Context(), "change", func(ctx context.Context) error {
		for i := 0; ; i++ {
			if i%200 == 0 && databaseTimeAt(ctx, w.t, w).Sub(started) > d {
				return nil
			}
			if err := wait.For(ctx, "the pace of the changes", pace); err != nil {
				return err
			}
			o, err := w.cell.GetByID(ctx, scaleOrgID((i*7919+p*104729)%scaleOrgs+1))
			if err != nil {
				return err
			}
			scope := admin.OrgScope(o)
			err = tenancy.InOrg(ctx, scope, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
				_, eerr := w.q.Enqueue(ctx, tx, scope, "tick", i)
				return eerr
			})
			if err != nil {
				return err
			}
		}
	})
}

// checkBacklogBounded says the reports of the backlog stay within the stated bounds and do not grow over the run.
func checkBacklogBounded(t *testing.T, series []backlog) {
	t.Helper()
	var most backlog
	third := len(series) / 3
	var middle, tail int64
	for i, b := range series {
		most.changes = max(most.changes, b.changes)
		most.oldest = max(most.oldest, b.oldest)
		most.wakes = max(most.wakes, b.wakes)
		switch {
		case i >= third && i < 2*third:
			middle = max(middle, b.changes)
		case i >= 2*third:
			tail = max(tail, b.changes)
		}
	}
	t.Logf("%d reports: at most %d changes waiting, the oldest %s, and %d wakes", len(series), most.changes, most.oldest.Round(time.Second), most.wakes)
	if len(series) < 10 {
		t.Fatalf("the server told the Observer of its backlog %d times", len(series))
	}
	if most.changes > scaleOrgs {
		t.Errorf("up to %d changes waited, more than one for each Organization", most.changes)
	}
	if most.oldest > 10*time.Second {
		t.Errorf("a change waited %s to be folded", most.oldest)
	}
	// It does not grow: the most of the last third is not more than twice the most of the middle third and half a change for each Organization.
	if tail > 2*middle+scaleOrgs/2 {
		t.Errorf("the backlog grew: at most %d changes in the middle of the run, %d at the end", middle, tail)
	}
}
