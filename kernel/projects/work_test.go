package projects_test

import (
	"context"
	"maps"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// running is a world with one thing placed, whose runs are reported.
type running struct {
	*world
	thing uuid.UUID
}

func newRunning(t *testing.T) *running {
	t.Helper()
	r := &running{world: newWorld(t), thing: uuid.New()}
	if err := r.place(r.a, pingModule, thing, r.thing, projects.DefaultID(r.a.Organization().ID()), projects.VisibilityOrganization); err != nil {
		t.Fatal(err)
	}
	return r
}

// run is a report of the run with the number: its start with no status, else its end.
func (r *running) run(id uuid.UUID, number int64, status string) projects.Report {
	return projects.Report{RunID: id, Number: number, Status: status, OnDefaultBranch: true, At: r.clock.Now()}
}

func (r *running) report(reports ...projects.Report) {
	r.t.Helper()
	for _, rep := range reports {
		r.must(r.a, func(ctx context.Context, tx tenancy.Tx) error { return r.svc.Report(ctx, tx, r.a, r.thing, rep) })
	}
}

func (r *running) work(scope tenancy.Scope) (projects.Work, bool) {
	r.t.Helper()
	var out map[uuid.UUID]projects.Work
	r.must(scope, func(ctx context.Context, tx tenancy.Tx) (err error) {
		out, err = r.svc.WorkOf(ctx, tx, scope, []uuid.UUID{r.thing})
		return err
	})
	w, ok := out[r.thing]
	return w, ok
}

func (r *running) expect(what string, runs, failed int64, last string, failing bool) {
	r.t.Helper()
	w, _ := r.work(r.a)
	if w.Runs != runs || w.Failed != failed || w.LastRunStatus != last || w.IsFailing != failing {
		r.t.Errorf("%s: %d runs, %d failed, last %q, failing %v; want %d, %d, %q, %v", what, w.Runs, w.Failed, w.LastRunStatus, w.IsFailing, runs, failed, last, failing)
	}
}

func TestTheRunsOfAResourceAddUp(t *testing.T) {
	r := newRunning(t)
	one, two := uuid.New(), uuid.New()
	r.report(r.run(one, 1, ""))
	r.expect("a run going on", 0, 0, "", false)
	r.report(r.run(one, 1, "failed"), r.run(two, 2, ""))
	r.expect("a failed run, then one going on", 1, 1, "", true)
	r.report(r.run(two, 2, "succeeded"))
	r.expect("then one that succeeded", 2, 1, "succeeded", false)
	if _, ok := r.work(r.b); ok {
		t.Error("another Organization reads the runs")
	}
	r.clock.Advance(8 * 24 * time.Hour)
	r.expect("a week later", 0, 0, "succeeded", false)
}

// A report is made while another holds the resource's sums: it waits for nothing, and a read says it at once.
func TestAReportWaitsForNoOtherOfItsResource(t *testing.T) {
	r := newRunning(t)
	held, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- r.in(r.a, func(ctx context.Context, tx tenancy.Tx) error {
			err := r.svc.RecountStart(ctx, tx, r.a, r.thing)
			close(held)
			<-release
			return err
		})
	}()
	<-held
	// Were the report to wait for the lock, it would never come back, since the holder lets go only after it.
	r.report(r.run(uuid.New(), 1, "failed"))
	r.expect("while the sums are held", 1, 1, "failed", true)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	r.report(r.run(uuid.New(), 2, "succeeded"))
	r.expect("added with the next report", 2, 1, "succeeded", false)
}

func TestManyRunsEndingAtOnceAreAllCounted(t *testing.T) {
	r := newRunning(t)
	const runs = 200
	var wait sync.WaitGroup
	errs := make(chan error, runs)
	for n := range runs {
		wait.Go(func() {
			status := "succeeded"
			if n%4 == 0 {
				status = "failed"
			}
			errs <- r.in(r.a, func(ctx context.Context, tx tenancy.Tx) error {
				return r.svc.Report(ctx, tx, r.a, r.thing, r.run(uuid.New(), int64(n+1), status))
			})
		})
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatalf("a run could not end: %v", err)
		}
	}
	r.expect("all ended", runs, runs/4, "succeeded", false)
}

// The sums say what the runs say, however reports and recounts are mixed: some runs are never reported, as by an earlier build,
// until a recount reads them.
func TestTheSumsMatchTheRunsHoweverReportsAndRecountsMix(t *testing.T) {
	r := newRunning(t)
	random := &sequence{state: 7}
	statuses := []string{"succeeded", "failed", "canceled"}
	var runs []projects.Report
	recount := func() {
		r.must(r.a, func(ctx context.Context, tx tenancy.Tx) error {
			if err := r.svc.RecountStart(ctx, tx, r.a, r.thing); err != nil {
				return err
			}
			return r.svc.Recount(ctx, tx, r.a, r.thing, countedOf(runs, r.clock.Now()))
		})
	}
	for step := range 120 {
		switch n := random.IntN(10); {
		case n < 4 || len(runs) == 0:
			runs = append(runs, r.run(uuid.New(), int64(len(runs)+1), ""))
			if random.IntN(5) > 0 {
				r.report(runs[len(runs)-1])
			}
		case n < 9:
			i := random.IntN(len(runs))
			if runs[i].Status != "" {
				continue
			}
			runs[i].Status, runs[i].OnDefaultBranch = statuses[random.IntN(len(statuses))], random.IntN(3) > 0
			r.report(runs[i])
		default:
			recount()
		}
		if step%30 == 29 {
			recount()
			var ended, failed int64
			failing := false
			for _, run := range runs {
				if run.Status == "" {
					continue
				}
				ended++
				if run.Status == "failed" {
					failed++
				}
				if run.OnDefaultBranch && run.Status != "canceled" {
					failing = run.Status == "failed"
				}
			}
			r.expect("after a recount", ended, failed, runs[len(runs)-1].Status, failing)
		}
	}
}

// A run may end between the count of the days and the read of the runs that are named: its report stays, and is added.
func TestARunThatEndsBetweenTheTwoReadsOfARecountIsKept(t *testing.T) {
	r := newRunning(t)
	run := r.run(uuid.New(), 1, "failed")
	held, release := make(chan struct{}), make(chan struct{})
	done := make(chan error, 1)
	go func() {
		done <- r.in(r.a, func(ctx context.Context, tx tenancy.Tx) error {
			err := r.svc.RecountStart(ctx, tx, r.a, r.thing)
			close(held)
			<-release
			if err != nil {
				return err
			}
			return r.svc.Recount(ctx, tx, r.a, r.thing, projects.Counted{Runs: []projects.Report{run}, Before: r.clock.Now().Add(-10 * time.Minute)})
		})
	}()
	<-held
	r.report(run)
	close(release)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	r.expect("after the recount", 1, 1, "failed", true)
}

// countedOf is what a module counts of these runs: those going on, the newest, the newest at the default branch that ran to an
// end, how many ended on each day, and which ended just now.
func countedOf(runs []projects.Report, now time.Time) projects.Counted {
	out := projects.Counted{Before: now.Add(-10 * time.Minute)}
	days := map[int32]projects.DayRuns{}
	decided := -1
	for i, run := range runs {
		if run.Status == "" || i == len(runs)-1 {
			out.Runs = append(out.Runs, run)
		}
		if run.Status == "" {
			continue
		}
		if run.OnDefaultBranch && run.Status != "canceled" {
			decided = i
		}
		day := int32(run.At.Unix() / (24 * 60 * 60) % (1 << 31))
		d := days[day]
		d.Day, d.Runs = day, d.Runs+1
		if run.Status == "failed" {
			d.Failed++
		}
		days[day] = d
		if !run.At.Before(out.Before) {
			out.Ended = append(out.Ended, run.RunID)
		}
	}
	if decided >= 0 && runs[decided].Status != "" && decided != len(runs)-1 {
		out.Runs = append(out.Runs, runs[decided])
	}
	out.Days = slices.Collect(maps.Values(days))
	return out
}

// A run that ends while its resource's place is not committed yet keeps its report, which the next holder of the lock adds.
func TestARunReportedBeforeThePlaceIsNotLost(t *testing.T) {
	r := newRunning(t)
	early := uuid.New()
	r.must(r.a, func(ctx context.Context, tx tenancy.Tx) error {
		return r.svc.Report(ctx, tx, r.a, early, r.run(uuid.New(), 1, "failed"))
	})
	r.thing = early
	if err := r.place(r.a, pingModule, thing, early, projects.DefaultID(r.a.Organization().ID()), projects.VisibilityOrganization); err != nil {
		t.Fatal(err)
	}
	r.report(r.run(uuid.New(), 2, ""))
	r.expect("after the place", 1, 1, "", true)
}

func TestARemovedResourceKeepsNoRuns(t *testing.T) {
	r := newRunning(t)
	r.report(r.run(uuid.New(), 1, "failed"))
	r.must(r.a, func(ctx context.Context, tx tenancy.Tx) error {
		return r.svc.Remove(ctx, tx, r.a, pingModule, thing, r.thing)
	})
	if w, ok := r.work(r.a); ok {
		t.Errorf("a removed resource keeps %+v", w)
	}
	// A report for it says nothing and is no error: ending a run never fails over its sums.
	r.report(r.run(uuid.New(), 2, "succeeded"))
	if _, ok := r.work(r.a); ok {
		t.Error("a resource with no place is summed")
	}
}

// sequence gives numbers that look mixed and are the same in every run.
type sequence struct{ state int64 }

// IntN is the next number below n.
func (s *sequence) IntN(n int) int {
	s.state = (s.state*1103515245 + 12345) % (1 << 31)
	return int(s.state>>16) % n
}
