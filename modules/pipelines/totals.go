package pipelines

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// What a recount reads: the days the sums keep, at most goingFlights that go on, and the ids of those that ended in the last
// recentFor, at most recentFlights: a report of one of those may still be waiting.
const (
	// KindCount is the job that counts the Flights of one pipeline for the sums of its Project.
	KindCount     = "pipelines.count_flights"
	recountDays   = 14
	goingFlights  = 1000
	recentFlights = 5000
	recentFor     = 10 * time.Minute
)

type countTask struct {
	Pipeline uuid.UUID `json:"pipeline"`
}

// onDefaultBranch says a Flight ran at the default branch of its pipeline.
func onDefaultBranch(kind, ref, branch string) bool {
	return (kind == RefBranch || kind == "") && (ref == branch || ref == "refs/heads/"+branch)
}

// report tells the register that a Flight started (no status) or ended, so that the Project's sums say it. It is part of the unit
// that starts or ends the Flight. A Flight for a pull request is not told: it tries what nobody has agreed to, so it says nothing of the
// pipeline's runs or failures, as a count of them anew does not.
func (r *Records) report(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, status string) error {
	if r.register.places == nil || isForPull(fl) {
		return nil
	}
	branch, err := pipelinesdb.New(u.Tx()).DefaultBranchOf(ctx, pipelinesdb.DefaultBranchOfParams{OrgID: u.Organization(), ID: fl.PipelineID})
	if err != nil {
		return notFound(err)
	}
	return r.register.places.ReportIn(ctx, u, fl.PipelineID, projects.Report{RunID: fl.ID, Number: fl.Number, Status: status,
		OnDefaultBranch: onDefaultBranch(refKindOf(fl), fl.Ref, branch), At: u.Now()})
}

// countLater queues the count of one pipeline's Flights, to run in a unit of its own once this one is committed: a count reads much
// and must hold nothing a Flight's start waits for. With no queue it is counted at once.
func (r *Records) countLater(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	if r.register.places == nil {
		return nil
	}
	if r.queue == nil {
		return r.recount(ctx, u, id)
	}
	_, err := r.queue.EnqueueFor(ctx, u, KindCount, countTask{Pipeline: id})
	return err
}

// CountJob counts the Flights of one pipeline. Repeating it changes nothing.
func (r *Records) CountJob(ctx context.Context, u *work.Unit, raw []byte) error {
	if r.register.places == nil {
		return nil
	}
	var t countTask
	if err := json.Unmarshal(raw, &t); err != nil {
		return fmt.Errorf("pipelines: the payload of a count of Flights: %w", err)
	}
	return r.recount(ctx, u, t.Pipeline)
}

// recount writes the sums of a pipeline anew from its Flights: a server of an earlier build reported none of those it ran, and
// which branch is the default one may have changed. A pipeline that is gone has nothing to count.
func (r *Records) recount(ctx context.Context, u *work.Unit, id uuid.UUID) error {
	q := pipelinesdb.New(u.Tx())
	branch, err := q.DefaultBranchOf(ctx, pipelinesdb.DefaultBranchOfParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) {
		return nil
	}
	if err != nil {
		return err
	}
	if err = r.register.places.RecountStartIn(ctx, u, id); err != nil {
		return err
	}
	counted, err := countDays(ctx, u, id)
	if err != nil {
		return err
	}
	if counted.Runs, err = namedRuns(ctx, u, id, branch); err != nil {
		return err
	}
	return r.register.places.RecountIn(ctx, u, id, counted)
}

// countDays is the Flights that ended on each day kept, and those that ended just now.
func countDays(ctx context.Context, u *work.Unit, id uuid.UUID) (projects.Counted, error) {
	out := projects.Counted{Before: u.Now().Add(-recentFor)}
	since := u.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, 1-recountDays)
	rows, err := pipelinesdb.New(u.Tx()).CountFlightDays(ctx, pipelinesdb.CountFlightDaysParams{OrgID: u.Organization(), PipelineID: id,
		Since: since, Recent: out.Before, RowLimit: recentFlights})
	for _, row := range rows {
		if row.Part == 1 {
			out.Days = append(out.Days, projects.DayRuns{Day: row.Day, Runs: row.Runs, Failed: row.Failed})
		} else {
			out.Ended = append(out.Ended, row.FlightID)
		}
	}
	return out, err
}

// runOf is a Flight as the sums read it.
func runOf(f pipelinesdb.GoingFlightsRow, branch string) projects.Report {
	kind := deref(f.TriggerRefKind)
	if kind == "" {
		kind = deref(f.RefKind)
	}
	run := projects.Report{RunID: f.ID, Number: f.Number, OnDefaultBranch: onDefaultBranch(kind, f.Ref, branch), At: f.CreatedAt}
	if f.FinishedAt != nil {
		run.Status, run.At = f.Status, *f.FinishedAt
	}
	return run
}

// namedRuns are the Flights that go on, the newest, and the newest on the default branch that succeeded or failed: each is read by
// an index of its own.
func namedRuns(ctx context.Context, u *work.Unit, id uuid.UUID, branch string) ([]projects.Report, error) {
	q, org := pipelinesdb.New(u.Tx()), u.Organization()
	var runs []projects.Report
	going, err := q.GoingFlights(ctx, pipelinesdb.GoingFlightsParams{OrgID: org, PipelineID: id, RowLimit: goingFlights})
	if err != nil {
		return nil, err
	}
	for _, f := range going {
		runs = append(runs, runOf(f, branch))
	}
	newest, err := q.NewestFlight(ctx, pipelinesdb.NewestFlightParams{OrgID: org, PipelineID: id})
	if err != nil {
		return nil, err
	}
	for _, f := range newest {
		runs = append(runs, runOf(pipelinesdb.GoingFlightsRow(f), branch))
	}
	for _, ref := range []string{branch, "refs/heads/" + branch} {
		decided, err := q.NewestDecidedFlight(ctx, pipelinesdb.NewestDecidedFlightParams{OrgID: org, PipelineID: id, Ref: ref})
		if err != nil {
			return nil, err
		}
		for _, f := range decided {
			runs = append(runs, runOf(pipelinesdb.GoingFlightsRow(f), branch))
		}
	}
	return runs, nil
}
