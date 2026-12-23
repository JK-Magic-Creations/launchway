package projects

import (
	"context"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/projects/internal/projectsdb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// How much is kept and read of the runs of a resource.
const (
	// weekDays is the days a week of runs covers, and keptDays the days kept, today included.
	weekDays = 7
	keptDays = 14
	// foldRows is the most reports one holder of a resource's lock adds at once; the rest wait for the next.
	foldRows = 200
	// pendingRows is the most reports not yet added that one read takes.
	pendingRows = 10000
)

// Work is what the runs of a resource add up to.
type Work struct {
	// LastRunID is the newest run; uuid.Nil when none has been reported.
	LastRunID     uuid.UUID
	LastRunNumber int64
	// LastRunStatus is empty while the newest run goes on.
	LastRunStatus string
	LastRunAt     time.Time
	// IsFailing says the newest run at the default branch that said anything failed, and HasTolerated that it had a failed step it
	// went on after.
	IsFailing    bool
	HasTolerated bool
	// Runs and Failed count the runs that ended in the last seven days.
	Runs, Failed int64
}

// dayOf is the day in UTC an instant falls on, counted from 1970-01-01.
func dayOf(t time.Time) int32 {
	const day = 24 * 60 * 60
	n := t.Unix() / day
	if t.Unix()%day < 0 {
		n--
	}
	return int32(max(math.MinInt32, min(math.MaxInt32, n)))
}

// Report records that a run of a resource of the module started or ended, in the transaction that starts or ends it. It waits for no
// other report: it adds a row, and adds the resource's rows into its sums only when nobody else is doing so. The row is written for
// a resource whose place is not committed yet too: it is added once there is one.
func (s *Service) Report(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, r Report) error {
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	row, err := uuid.NewV7()
	if err != nil {
		return err
	}
	if err = q.InsertReport(ctx, projectsdb.InsertReportParams{OrgID: org, ID: row, ResourceID: id, RunID: r.RunID, RunNumber: r.Number, Status: r.Status,
		OnDefault: r.OnDefaultBranch, Tolerated: r.Tolerated, At: r.At}); err != nil {
		return err
	}
	held, err := q.TryLockWork(ctx, projectsdb.TryLockWorkParams{OrgID: org, ID: id})
	if err != nil || len(held) == 0 {
		return err
	}
	return s.fold(ctx, q, org, id)
}

// state is the sums a resource holds now; the zero state when it holds none.
func state(ctx context.Context, q *projectsdb.Queries, org, id uuid.UUID) (workState, error) {
	rows, err := q.GetWork(ctx, projectsdb.GetWorkParams{OrgID: org, Ids: []uuid.UUID{id}})
	if err != nil || len(rows) == 0 {
		return workState{}, err
	}
	r := rows[0]
	return workState{LastRunID: r.LastRunID, LastRunNumber: r.LastRunNumber, LastRunStatus: r.LastRunStatus, LastRunAt: r.LastRunAt,
		Decided: r.DecidedNumber, IsFailing: r.IsFailing, HasTolerated: r.HasTolerated}, nil
}

// fold adds the reports of a resource into its sums. The caller holds the resource's lock.
func (s *Service) fold(ctx context.Context, q *projectsdb.Queries, org, id uuid.UUID) error {
	rows, err := q.ReportsOf(ctx, projectsdb.ReportsOfParams{OrgID: org, ResourceID: id, RowLimit: foldRows})
	if err != nil || len(rows) == 0 {
		return err
	}
	now, err := state(ctx, q, org, id)
	if err != nil {
		return err
	}
	ids, reports := make([]uuid.UUID, 0, len(rows)), make([]Report, 0, len(rows))
	for _, r := range rows {
		ids = append(ids, r.ID)
		reports = append(reports, Report{RunID: r.RunID, Number: r.RunNumber, Status: r.Status, OnDefaultBranch: r.OnDefault, Tolerated: r.Tolerated, At: r.At})
	}
	if err = s.add(ctx, q, org, id, now, reports); err != nil {
		return err
	}
	return q.DeleteReports(ctx, projectsdb.DeleteReportsParams{OrgID: org, Ids: ids})
}

// add writes the sums of a resource after the reports, from the state it was in; the days no longer kept are removed.
func (s *Service) add(ctx context.Context, q *projectsdb.Queries, org, id uuid.UUID, from workState, reports []Report) error {
	oldest := dayOf(s.now()) + 1 - keptDays
	days := map[int32]dayCount{}
	for _, r := range reports {
		next, ran := from.after(r)
		from = next
		if day := dayOf(r.At); ran.Runs > 0 && day >= oldest {
			days[day] = dayCount{Runs: days[day].Runs + ran.Runs, Failed: days[day].Failed + ran.Failed}
		}
	}
	for _, day := range slices.Sorted(maps.Keys(days)) {
		if err := addDay(ctx, q, org, id, day, int64(days[day].Runs), int64(days[day].Failed)); err != nil {
			return err
		}
	}
	if err := q.DeleteDays(ctx, projectsdb.DeleteDaysParams{OrgID: org, ResourceID: id, FromDay: oldest, IsFrom: false}); err != nil {
		return err
	}
	return writeState(ctx, q, org, id, from)
}

// addDay adds runs that ended on a day to what is held of it.
func addDay(ctx context.Context, q *projectsdb.Queries, org, id uuid.UUID, day int32, runs, failed int64) error {
	row, err := uuid.NewV7()
	if err != nil {
		return err
	}
	return q.AddDay(ctx, projectsdb.AddDayParams{OrgID: org, ID: row, ResourceID: id, Day: day, Runs: runs, Failed: failed})
}

// writeState writes the newest run and whether the default branch is failing; nothing for a resource that has not run.
func writeState(ctx context.Context, q *projectsdb.Queries, org, id uuid.UUID, state workState) error {
	if state.LastRunID == uuid.Nil {
		return nil
	}
	return q.UpsertWork(ctx, projectsdb.UpsertWorkParams{OrgID: org, ID: id, LastRunID: state.LastRunID, LastRunNumber: state.LastRunNumber,
		LastRunStatus: state.LastRunStatus, LastRunAt: state.LastRunAt, DecidedNumber: state.Decided, IsFailing: state.IsFailing, HasTolerated: state.HasTolerated})
}

// RecountStart takes the lock of a resource's sums for the rest of the transaction, so that a module can read its runs and have
// them counted again (Recount) with nothing added in between. Reports are not held up: they stay rows until the lock is free.
func (*Service) RecountStart(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID) error {
	_, err := projectsdb.New(tx).LockWork(ctx, projectsdb.LockWorkParams{OrgID: scope.Organization().ID(), ID: id})
	if tenancy.IsNoRows(err) {
		return nil // a resource with no place has no sums to hold
	}
	return err
}

// DayRuns is how many runs of a resource ended on one day, counted in days since 1970-01-01 in UTC, and how many of them failed.
type DayRuns struct {
	Day          int32
	Runs, Failed int64
}

// Counted is what a module counted of the runs of a resource.
type Counted struct {
	// Runs are those going on, the newest, and the newest at the default branch that ran to an end.
	Runs []Report
	// Days count the runs that ended on each day of the days kept.
	Days []DayRuns
	// Ended are the runs that ended at or after Before, read in one statement with Days: a report of one of them is in the counts.
	// Every report made before Before is in them too, as a unit of work lasts far less than what lies between Before and now.
	Ended  []uuid.UUID
	Before time.Time
}

// Recount writes the sums of a resource anew from what the module counted of its runs. It follows RecountStart in the same
// transaction, and the module reads its runs between the two. It makes up what was never reported, as by an earlier build. A run
// that ends while the module reads keeps its report, which is added afterwards.
func (s *Service) Recount(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, id uuid.UUID, c Counted) error {
	q := projectsdb.New(tx)
	org := scope.Organization().ID()
	placed, err := q.PlacedResources(ctx, projectsdb.PlacedResourcesParams{OrgID: org, Ids: []uuid.UUID{id}})
	if err != nil || len(placed) == 0 {
		return err
	}
	ended, going := append([]uuid.UUID{}, c.Ended...), []uuid.UUID{}
	// A run named as ended may have ended after the days were counted: only Ended, read with them, says which are in the days.
	for _, r := range c.Runs {
		if r.Status == "" {
			going = append(going, r.RunID)
		}
	}
	if err = q.DeleteReportsOfRuns(ctx, projectsdb.DeleteReportsOfRunsParams{OrgID: org, ResourceID: id, EndedIds: ended, GoingIds: going, Before: c.Before}); err != nil {
		return err
	}
	if err = s.recounted(ctx, q, org, id, c); err != nil {
		return err
	}
	return s.fold(ctx, q, org, id)
}

// recounted writes the newest run, whether the default branch is failing, and the days, as counted.
func (s *Service) recounted(ctx context.Context, q *projectsdb.Queries, org, id uuid.UUID, c Counted) error {
	oldest := dayOf(s.now()) + 1 - keptDays
	if err := q.DeleteDays(ctx, projectsdb.DeleteDaysParams{OrgID: org, ResourceID: id, FromDay: oldest, IsFrom: true}); err != nil {
		return err
	}
	for _, d := range c.Days {
		if d.Day < oldest {
			continue
		}
		if err := addDay(ctx, q, org, id, d.Day, d.Runs, d.Failed); err != nil {
			return err
		}
	}
	if len(c.Runs) == 0 {
		return nil
	}
	ordered := slices.Clone(c.Runs)
	slices.SortStableFunc(ordered, func(a, b Report) int { return int(a.Number - b.Number) })
	var state workState
	for _, r := range ordered {
		state, _ = state.after(r)
	}
	return writeState(ctx, q, org, id, state)
}

// The parts of the rows of WorkRows.
const (
	partSums = 1
	partDay  = 2
)

// WorkOf is what the runs of each of the resources add up to, the reports not yet added included. A resource that has not run is
// not in the answer.
func (s *Service) WorkOf(ctx context.Context, tx tenancy.Tx, scope tenancy.Scope, ids []uuid.UUID) (map[uuid.UUID]Work, error) {
	since := dayOf(s.now()) + 1 - weekDays
	rows, err := projectsdb.New(tx).WorkRows(ctx, projectsdb.WorkRowsParams{OrgID: scope.Organization().ID(), Ids: ids, Since: since, RowLimit: pendingRows})
	if err != nil {
		return nil, err
	}
	states, sums := map[uuid.UUID]workState{}, map[uuid.UUID]dayCount{}
	count := func(id uuid.UUID, runs, failed int) {
		sums[id] = dayCount{Runs: sums[id].Runs + runs, Failed: sums[id].Failed + failed}
	}
	// The rows come by part: the sums before the days, and both before the reports not yet added to them.
	for _, r := range rows {
		switch r.Part {
		case partSums:
			states[r.ResourceID] = workState{LastRunID: r.RunID, LastRunNumber: r.RunNumber, LastRunStatus: r.Status, LastRunAt: r.At,
				Decided: r.Decided, IsFailing: r.Failing, HasTolerated: r.Tolerated}
		case partDay:
			count(r.ResourceID, int(r.Runs), int(r.Failed))
		default:
			next, ran := states[r.ResourceID].after(Report{RunID: r.RunID, Number: r.RunNumber, Status: r.Status, OnDefaultBranch: r.OnDefault, Tolerated: r.Tolerated, At: r.At})
			states[r.ResourceID] = next
			if dayOf(r.At) >= since {
				count(r.ResourceID, ran.Runs, ran.Failed)
			}
		}
	}
	out := make(map[uuid.UUID]Work, len(states))
	for id, st := range states {
		out[id] = Work{LastRunID: st.LastRunID, LastRunNumber: st.LastRunNumber, LastRunStatus: st.LastRunStatus, LastRunAt: st.LastRunAt,
			IsFailing: st.IsFailing, HasTolerated: st.HasTolerated, Runs: int64(sums[id].Runs), Failed: int64(sums[id].Failed)}
	}
	return out, nil
}

// forgetWork removes what is held of the runs of a resource that is removed.
func forgetWork(ctx context.Context, q *projectsdb.Queries, org, id uuid.UUID) error {
	return q.ForgetWork(ctx, projectsdb.ForgetWorkParams{OrgID: org, ID: id})
}
