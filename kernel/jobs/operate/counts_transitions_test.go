package operate

import (
	"context"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/claimdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs/internal/jobsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy/admin"
)

// countsOf is what the counts hold for one Organization: its folded row and the changes not yet folded, added up, the age of the
// oldest ready job as of the last fold, and how many rows of counts the Organization has.
func (w *world) countsOf(scope tenancy.Scope) (Stats, int64) {
	w.t.Helper()
	var r claimdb.OrganizationCountsRow
	now := w.q.now()
	err := admin.ReadGlobal(w.t.Context(), w.cell, func(ctx context.Context, tx tenancy.Tx) (err error) {
		r, err = claimdb.New(tx).OrganizationCounts(ctx, claimdb.OrganizationCountsParams{OrgID: scope.Organization().ID(), Now: now})
		return err
	})
	if err != nil {
		w.t.Fatal(err)
	}
	return Stats{Scheduled: r.Scheduled, Pending: r.Pending, Running: r.Running, Failed: r.Failed, Parked: r.Parked,
		OldestReady: time.Duration(r.OldestReadyMs) * time.Millisecond}, r.Rows
}

// fold folds every change there is.
func (w *world) fold() {
	w.t.Helper()
	for {
		n, err := w.q.FoldCounts(w.t.Context())
		if err != nil {
			w.t.Fatal(err)
		}
		if n == 0 {
			return
		}
	}
}

// checkOrganization says that the counts of the Organization are exactly what counting its jobs gives and what the step expects:
// every state before the changes are folded, and the age of the oldest ready job as well after.
func (w *world) checkOrganization(step string, scope tenancy.Scope, want Stats) {
	w.t.Helper()
	counted := w.stats(scope)
	if want.OldestReady != counted.OldestReady {
		w.t.Errorf("%s: the oldest ready job has waited %s by counting, the test expects %s", step, counted.OldestReady, want.OldestReady)
	}
	if counted != want {
		w.t.Errorf("%s: counting the jobs gives %+v, the test expects %+v", step, counted, want)
	}
	got, _ := w.countsOf(scope)
	got.OldestReady = want.OldestReady // as of the last fold: checked below
	if got != want {
		w.t.Errorf("%s: the counts before a fold are %+v, want %+v", step, got, want)
	}
	w.fold()
	got, rows := w.countsOf(scope)
	if got != want {
		w.t.Errorf("%s: the counts after a fold are %+v, want %+v", step, got, want)
	}
	if empty := want == (Stats{}); empty && rows != 0 || !empty && rows != 1 {
		w.t.Errorf("%s: %d rows of counts for %+v", step, rows, want)
	}
}

// exactRun is the run of steps of TestTheCountsAreExactForEachKindOfChangeOfAJob: two Organizations, a, whose jobs change, and b,
// which has one ready job and one that waits all through, so that a change of a is never taken for a change of b.
type exactRun struct {
	t       *testing.T
	w       *world
	ctx     context.Context
	a, b    tenancy.Scope
	elapsed time.Duration // how long the clock has gone on: the age of b's ready job
}

func (r *exactRun) advance(d time.Duration) {
	r.w.clock.Advance(d)
	r.elapsed += d
}

// step makes a change and says what a holds afterwards.
func (r *exactRun) step(name string, change func(), then Stats) {
	r.t.Helper()
	change()
	r.w.checkOrganization(name+", a", r.a, then)
	r.w.checkOrganization(name+", b", r.b, Stats{Scheduled: 1, Pending: 1, OldestReady: r.elapsed})
}

// claim is a visit to a that claims a job.
func (r *exactRun) claim() *claimed {
	r.t.Helper()
	c, err := r.w.q.visit(r.ctx, r.a.Organization().ID())
	if err != nil || c == nil {
		r.t.Fatalf("claim: %v, %v", c, err)
	}
	return c
}

// cancel cancels a job of a.
func (r *exactRun) cancel(id JobID) {
	r.t.Helper()
	err := tenancy.InOrg(r.ctx, r.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		ok, cerr := r.w.q.Cancel(ctx, tx, r.a, id)
		if cerr == nil && !ok {
			r.t.Error("the job was not cancelled")
		}
		return cerr
	})
	if err != nil {
		r.t.Fatal(err)
	}
}

// retryStuck puts back the job of a that is in the given state (failed or parked); there is one of it.
func (r *exactRun) retryStuck(state string) {
	r.t.Helper()
	err := tenancy.InOrg(r.ctx, r.a, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		stuck, serr := r.w.q.Stuck(ctx, tx, r.a, JobID{}, 10)
		var id JobID
		n := 0
		for _, s := range stuck {
			if s.State == state {
				id, n = s.ID, n+1
			}
		}
		if serr != nil || n != 1 {
			r.t.Fatalf("stuck: %v, %v", stuck, serr)
		}
		ok, rerr := r.w.q.Retry(ctx, tx, r.a, id)
		if rerr == nil && !ok {
			r.t.Error("the job was not retried")
		}
		return rerr
	})
	if err != nil {
		r.t.Fatal(err)
	}
}

// Each kind of change of a job is followed by an exact look at the numbers of two Organizations: every state, and the age of the
// oldest ready job, from the counts before they are folded (the states) and after (the age too), against counting the jobs and
// against the numbers the step is meant to give. Every branch of the triggers (insert, update, delete) and of the fold (the oldest
// joins, the oldest leaves, the last ready job leaves, the row empties) is reached by one of the steps.
func TestTheCountsAreExactForEachKindOfChangeOfAJob(t *testing.T) {
	w := newWorld(t, func(w *world) {
		register(t, w, "ok", func(context.Context, tenancy.Tx, Lease, []byte) error { return nil }, KindOptions{})
		register(t, w, "bad", func(context.Context, tenancy.Tx, Lease, []byte) error { return errMixed }, KindOptions{Version: 1})
		register(t, w, "old", func(context.Context, tenancy.Tx, Lease, []byte) error { return nil }, KindOptions{Version: 1})
	}, func(c *Config) { c.Retry = Retry{Base: time.Second, Limit: time.Second} })
	r := &exactRun{t: t, w: w, ctx: t.Context(), a: w.org("exact-a"), b: w.org("exact-b")}
	w.enqueue(r.b, "ok", 0)
	w.enqueue(r.b, "ok", 1, Delay(time.Hour))
	r.joinAndLeave()
	r.endAndRetry()
	r.leaseAndEmpty()
	if got, want := w.stats(r.a), (Stats{Pending: 6, Running: 1, Failed: 1, OldestReady: time.Hour + time.Minute}); got != want {
		t.Errorf("after the last step a holds %+v, want %+v", got, want)
	}
	r.becomesReadyByUpdate()
}

// joinAndLeave: jobs of every kind join, and the oldest is cancelled.
func (r *exactRun) joinAndLeave() {
	var first JobID
	a, w := r.a, r.w
	r.step("a ready job joins", func() { first = w.enqueue(a, "ok", 1) }, Stats{Pending: 1})
	r.advance(10 * time.Second)
	r.step("a later ready job joins: the oldest stays", func() { w.enqueue(a, "ok", 2) }, Stats{Pending: 2, OldestReady: 10 * time.Second})
	r.step("a delayed job joins", func() { w.enqueue(a, "ok", 3, Delay(time.Hour)) }, Stats{Scheduled: 1, Pending: 2, OldestReady: 10 * time.Second})
	r.step("a job with a key that is held makes no change", func() {
		w.enqueue(a, "ok", 4, Delay(time.Hour), DedupKey("k"))
		w.enqueue(a, "ok", 5, Delay(time.Hour), DedupKey("k"))
	}, Stats{Scheduled: 2, Pending: 2, OldestReady: 10 * time.Second})
	r.step("many jobs join in one statement", func() { w.enqueueMany(a, "ok", 3, Delay(time.Hour)) }, Stats{Scheduled: 5, Pending: 2, OldestReady: 10 * time.Second})
	r.step("a delayed job joins and is cancelled", func() { r.cancel(w.enqueue(a, "ok", 9, Delay(time.Hour))) },
		Stats{Scheduled: 5, Pending: 2, OldestReady: 10 * time.Second})
	r.step("the oldest ready job is cancelled: the next becomes the oldest", func() { r.cancel(first) }, Stats{Scheduled: 5, Pending: 1, OldestReady: 0})
}

// endAndRetry: jobs are promoted, claimed, end, fail, are put back, retry and are set aside.
func (r *exactRun) endAndRetry() {
	a, w, ctx := r.a, r.w, r.ctx
	r.advance(2 * time.Hour)
	var running *claimed
	r.step("a visit promotes the jobs that are due and claims one", func() { running = r.claim() }, Stats{Pending: 5, Running: 1, OldestReady: time.Hour})
	r.step("a run ends and its job goes", func() { w.q.execute(ctx, ctx, running) }, Stats{Pending: 5, OldestReady: time.Hour})
	r.step("a job that will fail for good joins first in line", func() { w.enqueue(a, "bad", 6, Priority(9), MaxAttempts(1)) }, Stats{Pending: 6, OldestReady: time.Hour})
	r.step("its run fails for good", func() { w.q.execute(ctx, ctx, r.claim()) }, Stats{Pending: 5, Failed: 1, OldestReady: time.Hour})
	r.step("the failed job is put back", func() { r.retryStuck("failed") }, Stats{Pending: 6, OldestReady: time.Hour})
	r.step("a job that may try again joins first in line", func() { w.enqueue(a, "bad", 8, Priority(10), MaxAttempts(3)) }, Stats{Pending: 7, OldestReady: time.Hour})
	r.step("a run fails and its job waits for another try", func() { w.q.execute(ctx, ctx, r.claim()) }, Stats{Scheduled: 1, Pending: 6, OldestReady: time.Hour})
	r.step("a job of a version nobody reads joins", func() { w.enqueue(a, "old", 7, Priority(11), PayloadVersion(2)) }, Stats{Scheduled: 1, Pending: 7, OldestReady: time.Hour})
	r.step("its run sets it aside", func() {
		c := r.claim()
		c.releases = MaxHandBacks
		w.q.execute(ctx, ctx, c)
	}, Stats{Scheduled: 1, Pending: 6, Parked: 1, OldestReady: time.Hour})
}

// becomesReadyByUpdate: a job that waited for its time becomes ready by an update of its row, which is how the oldest ready job of an
// Organization that had none is set.
func (r *exactRun) becomesReadyByUpdate() {
	d := r.w.org("exact-d")
	r.w.enqueue(d, "ok", 1, Delay(time.Hour))
	r.w.checkOrganization("a job waits", d, Stats{Scheduled: 1})
	r.advance(2 * time.Hour)
	err := tenancy.InOrg(r.ctx, d, tenancy.Options{}, func(ctx context.Context, tx tenancy.Tx) error {
		return r.w.q.promote(ctx, jobsdb.New(tx), d.Organization().ID())
	})
	if err != nil {
		r.t.Fatal(err)
	}
	r.w.checkOrganization("its time comes and it becomes ready", d, Stats{Pending: 1, OldestReady: time.Hour})
}

// leaseAndEmpty: a claim is handed back, a lease ends, and an Organization's last job ends.
func (r *exactRun) leaseAndEmpty() {
	w, ctx := r.w, r.ctx
	var released *claimed
	r.step("a claim", func() { released = r.claim() }, Stats{Scheduled: 1, Pending: 5, Running: 1, Parked: 1, OldestReady: time.Hour})
	r.step("a claimed job is handed back", func() { w.q.release(ctx, released) }, Stats{Scheduled: 1, Pending: 6, Parked: 1, OldestReady: time.Hour})
	r.step("a claim, whose server goes quiet", func() { r.claim() }, Stats{Scheduled: 1, Pending: 5, Running: 1, Parked: 1, OldestReady: time.Hour})
	r.advance(time.Minute)
	r.step("its lease ends (it has no try left, so it fails) and the retry is due: the next visit promotes and claims", func() { r.claim() },
		Stats{Pending: 5, Running: 1, Failed: 1, Parked: 1, OldestReady: time.Hour + time.Minute})
	r.step("a parked job is put back", func() { r.retryStuck("parked") },
		Stats{Pending: 6, Running: 1, Failed: 1, OldestReady: time.Hour + time.Minute})
	// An Organization whose last job ends has no row of counts left, and its oldest ready job is none.
	c := w.org("exact-c")
	w.enqueue(c, "ok", 1)
	w.checkOrganization("the only job joins", c, Stats{Pending: 1, OldestReady: 0})
	cl, err := w.q.visit(ctx, c.Organization().ID())
	if err != nil || cl == nil {
		r.t.Fatalf("claim: %v, %v", cl, err)
	}
	w.checkOrganization("the only job is claimed", c, Stats{Running: 1})
	w.q.execute(ctx, ctx, cl)
	w.checkOrganization("the only job ends", c, Stats{})
}
