package pipelines

import (
	"context"
	"errors"
	"slices"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/deal"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// How a divided step is read: as one step with its parts, so that a person sees which part held the others up and what it had to do.

// ErrNoPart says the Flight has no such part of a divided step, or that the part was not given its items yet.
var ErrNoPart = errors.New("pipelines: no such part of a divided step")

// SplitView is a divided step of a Flight.
type SplitView struct {
	Step   string
	Status flight.StepStatus
	// Items is how many the list named, 0 until the first part ran it, and DealtBy is empty until then.
	Items   int
	DealtBy string
	// ExpectedMs is how long the longest part should take, nil when no run timed an item. SlowestPart took longest of those that ended.
	ExpectedMs  *int64
	SlowestPart int
	// Tests are those of all parts together, nil when none has any.
	Tests *TestsResult
	Parts []PartView
}

// PartView is one part of a divided step, by its last attempt.
type PartView struct {
	Part       int
	Step       string
	Status     flight.StepStatus
	Attempt    int
	Items      int
	ExpectedMs *int64
	TookMs     *int64
}

// PartItem is an item of a part, with how long it usually takes when a run timed it.
type PartItem struct {
	Item    string
	UsualMs *int64
}

// FlightSplits is the divided steps of a Flight, by name.
func (f *Flights) FlightSplits(ctx context.Context, u *work.Unit, id uuid.UUID) ([]SplitView, error) {
	if _, err := f.GetFlight(ctx, u, id); err != nil {
		return nil, err
	}
	db, org := pipelinesdb.New(u.Tx()), u.Organization()
	attempts, err := db.LatestAttempts(ctx, pipelinesdb.LatestAttemptsParams{OrgID: org, FlightID: id})
	if err != nil {
		return nil, err
	}
	views, names := viewsOf(attempts)
	if len(views) == 0 {
		return views, nil
	}
	rows, err := db.ListSplits(ctx, pipelinesdb.ListSplitsParams{OrgID: org, FlightID: id})
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		i := slices.IndexFunc(views, func(v SplitView) bool { return v.Step == r.Step })
		if i < 0 {
			continue
		}
		dealt, rerr := readParts(r.Dealt)
		if rerr != nil {
			return nil, rerr
		}
		views[i].Items, views[i].DealtBy = int(r.Items), r.DealtBy
		views[i].expect(dealt)
	}
	reports, err := db.TestsOfLastAttempts(ctx, pipelinesdb.TestsOfLastAttemptsParams{OrgID: org, FlightID: id, Steps: names})
	if err != nil {
		return nil, err
	}
	for _, r := range reports {
		of, _, _ := definition.PartOf(r.Step)
		i := slices.IndexFunc(views, func(v SplitView) bool { return v.Step == of })
		if i >= 0 {
			views[i].count(r)
		}
	}
	return views, nil
}

// viewsOf puts the last attempts of the parts of a Flight together by the step they are parts of, and names them all.
func viewsOf(attempts []pipelinesdb.PipelinesStepAttempt) (views []SplitView, names []string) {
	views = []SplitView{}
	results := map[string][]flight.StepResult{}
	for _, a := range attempts {
		of, part, ok := definition.PartOf(a.Step)
		if !ok {
			continue
		}
		i := slices.IndexFunc(views, func(v SplitView) bool { return v.Step == of })
		if i < 0 {
			i = len(views)
			views = append(views, SplitView{Step: of})
		}
		p := PartView{Part: part, Step: a.Step, Status: flight.StepStatus(a.Status), Attempt: int(a.Attempt)}
		if a.StartedAt != nil && a.FinishedAt != nil {
			took := max(a.FinishedAt.Sub(*a.StartedAt).Milliseconds(), 0)
			p.TookMs = &took
		}
		views[i].Parts = append(views[i].Parts, p)
		names, results[of] = append(names, a.Step), append(results[of], resultOf(a))
	}
	for i := range views {
		v := &views[i]
		slices.SortFunc(v.Parts, func(a, b PartView) int { return a.Part - b.Part })
		v.Status = wholeOf(results[v.Step])
		var longest int64 = -1
		for _, p := range v.Parts {
			if p.TookMs != nil && *p.TookMs > longest {
				longest, v.SlowestPart = *p.TookMs, p.Part
			}
		}
	}
	return views, names
}

// wholeOf is how a divided step stands by how its parts do: as a Flight of these steps alone would, with a part that failed deciding at once.
func wholeOf(parts []flight.StepResult) flight.StepStatus {
	has := func(want ...flight.StepStatus) bool {
		return slices.ContainsFunc(parts, func(p flight.StepResult) bool { return slices.Contains(want, p.Status) })
	}
	switch {
	case has(flight.StepFailed):
		return flight.StepFailed
	case !has(flight.StepRunning, flight.StepSucceeded, flight.StepSkipped, flight.StepCanceled):
		return flight.StepPending
	case has(flight.StepPending, flight.StepQueued, flight.StepClaimed, flight.StepRunning):
		return flight.StepRunning
	case has(flight.StepCanceled):
		return flight.StepCanceled
	case has(flight.StepSucceeded):
		return flight.StepSucceeded
	}
	return flight.StepSkipped
}

// expect gives the parts what they were dealt.
func (v *SplitView) expect(dealt []deal.Part) {
	for i := range v.Parts {
		p := &v.Parts[i]
		if p.Part < 1 || p.Part > len(dealt) {
			continue
		}
		d := dealt[p.Part-1]
		p.Items = len(d.Items)
		if v.DealtBy != DealtByTime {
			continue
		}
		p.ExpectedMs = &d.ExpectedMs
		if v.ExpectedMs == nil || d.ExpectedMs > *v.ExpectedMs {
			v.ExpectedMs = &d.ExpectedMs
		}
	}
}

// count adds the tests of a part.
func (v *SplitView) count(r pipelinesdb.TestsOfLastAttemptsRow) {
	if v.Tests == nil {
		v.Tests = &TestsResult{}
	}
	t := v.Tests
	t.Files, t.Total, t.Passed, t.Failed = t.Files+int(r.Files), t.Total+int(r.Total), t.Passed+int(r.Passed), t.Failed+int(r.Failed)
	t.Errored, t.Skipped, t.Flaky, t.DurationMs = t.Errored+int(r.Errored), t.Skipped+int(r.Skipped), t.Flaky+int(r.Flaky), t.DurationMs+r.DurationMs
}

// PartItems is a page of the items of a part of a divided step, in the order of their names after the one given.
func (f *Flights) PartItems(ctx context.Context, u *work.Unit, id uuid.UUID, step string, part int, after string, size int32) ([]PartItem, error) {
	of, err := f.GetFlight(ctx, u, id)
	if err != nil {
		return nil, err
	}
	_, parts, err := splitOf(ctx, u, id, step)
	if tenancy.IsNoRows(err) || err == nil && (part < 1 || part > len(parts)) {
		return nil, ErrNoPart
	}
	if err != nil {
		return nil, err
	}
	items := parts[part-1].Items
	from, found := slices.BinarySearch(items, after)
	if found {
		from++
	}
	items = items[from:min(from+int(size), len(items))]
	timed, err := timesOf(ctx, u, of.PipelineID, step, items)
	if err != nil {
		return nil, err
	}
	out := make([]PartItem, 0, len(timed))
	for _, t := range timed {
		i := PartItem{Item: t.Name}
		if t.Known {
			i.UsualMs = &t.Ms
		}
		out = append(out, i)
	}
	return out, nil
}
