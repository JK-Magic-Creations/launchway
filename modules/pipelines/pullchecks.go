package pipelines

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// ReportPullCheck is the report the Git module takes of a Flight for a pull request, and pullCheck its body (PullCheckReport there).
const ReportPullCheck = "git.pull_check"

type pullCheck struct {
	Repository uuid.UUID  `json:"repository"`
	Pull       int64      `json:"pull"`
	Head       string     `json:"head"`
	Base       string     `json:"base"`
	Test       int64      `json:"test"`
	Source     uuid.UUID  `json:"source"`
	Name       string     `json:"name"`
	Step       string     `json:"step"`
	Proposed   bool       `json:"proposed"`
	Flight     uuid.UUID  `json:"flight"`
	Run        int64      `json:"run"`
	State      string     `json:"state"`
	Reason     string     `json:"reason"`
	StartedAt  time.Time  `json:"started_at"`
	EndedAt    *time.Time `json:"ended_at,omitempty"`
}

// The states of a check. checkWithdrawn takes the check back: the definition does not run for this pull request at all, or is not there. One
// that only its paths leave out is checkNotApplicable, which satisfies a rule.
const (
	checkPending       = "pending"
	checkPassed        = "passed"
	checkFailed        = "failed"
	checkCanceled      = "canceled"
	checkNotApplicable = "not_applicable"
	checkWithdrawn     = "withdrawn"
)

// proposedReason is said beside every check of a definition that a pull request brings.
const proposedReason = "The pipeline file of this change ran, without secrets. It counts for later pull requests once this one is merged."

// ErrNoReports means a Flight for a pull request started or ended with no way to tell the Git module.
var ErrNoReports = errors.New("pipelines: the Git module is told nothing of the Flights for its pull requests")

// reporter is the module's way to report to the modules it needs (module.Reports).
type reporter interface {
	Send(ctx context.Context, u *work.Unit, kind string, body any) error
}

// WithReports gives the work on Flights the way to report to the Git module, which a Flight for a pull request needs.
func (f *Flights) WithReports(r reporter) *Flights {
	f.reports = r
	return f
}

// reportPull tells the Git module what a Flight for a pull request came to, in the unit that starts or ends it: a merge that is decided at the
// same time sees it or comes before it. A Flight for none is told to nobody. When the Flight has ended, each of its steps is told too.
func (f *Flights) reportPull(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, state string) error {
	p, err := pullOf(ctx, u, fl)
	if err != nil || p == nil {
		return err
	}
	if f.reports == nil {
		return ErrNoReports
	}
	pr, err := pipelinesdb.New(u.Tx()).GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: fl.PipelineID})
	if err != nil {
		return notFound(err)
	}
	if deref2(pr.RepositoryID) != p.Repository {
		if state == checkPending {
			return nil // a repeat, by a pipeline that is linked to another repository now, or to none: it says nothing of this one
		}
		state = checkCanceled // what it ran is not vouched for any more, and nobody waits for it
	}
	c := pullCheck{Repository: p.Repository, Pull: p.Number, Head: p.Head, Base: p.Base, Test: p.Order, Source: pr.ID, Name: pr.Name, Proposed: p.Proposed, Flight: fl.ID, Run: fl.Number,
		State: state, StartedAt: fl.CreatedAt, EndedAt: fl.FinishedAt}
	if p.Proposed {
		c.Reason = proposedReason
	}
	if err = f.reports.Send(ctx, u, ReportPullCheck, c); err != nil || state != checkPassed && state != checkFailed && state != checkCanceled || deref2(pr.RepositoryID) != p.Repository {
		return err
	}
	return f.reportSteps(ctx, u, fl, c)
}

// reportSteps tells the Git module what each step of a Flight that ended came to, as the check of the Flight says it but for the step.
func (f *Flights) reportSteps(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, c pullCheck) error {
	rows, err := pipelinesdb.New(u.Tx()).LatestAttempts(ctx, pipelinesdb.LatestAttemptsParams{OrgID: u.Organization(), FlightID: fl.ID})
	if err != nil {
		return err
	}
	for _, r := range rows {
		c.Step, c.State = r.Step, stepCheck(flight.StepStatus(r.Status))
		if r.StartedAt != nil {
			c.StartedAt = *r.StartedAt
		}
		if c.EndedAt = r.FinishedAt; c.EndedAt == nil {
			c.EndedAt = fl.FinishedAt
		}
		if err = f.reports.Send(ctx, u, ReportPullCheck, c); err != nil {
			return err
		}
	}
	return nil
}

// endCheck is the check of a Flight that ended, for the cause it ended with.
func endCheck(status flight.Status, cause string) string {
	switch {
	case cause == CauseNotTriggered:
		return checkWithdrawn
	case status == flight.Succeeded:
		return checkPassed
	case status == flight.Canceled:
		return checkCanceled
	}
	return checkFailed
}

// stepCheck is the check of a step of a Flight that ended. A step that was skipped has no result, whatever left it out, and is no pass.
func stepCheck(s flight.StepStatus) string {
	switch s {
	case flight.StepSucceeded:
		return checkPassed
	case flight.StepFailed:
		return checkFailed
	}
	return checkCanceled
}

// withoutFile ends a Flight for a pull request when the commit its definition is read at has no such file: a first pipeline is on the pull request
// only, and a change may remove one. That is no failure of the change.
func (f *Flights) withoutFile(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, p PullTrigger) error {
	where := "the target branch"
	if p.Proposed {
		where = "the pull request"
	}
	if err := u.Record(ctx, entry.Entry{Kind: KindTriggerDecided, Target: flightTarget(fl.ID), Facts: map[string]any{
		"pipeline": pr.ID, "flight": fl.ID, "ref": truncate(fl.Ref, refBound), "decision": DecisionSkipped, "reason": where + " has no definition file at the path of the pipeline",
	}}); err != nil {
		return err
	}
	return f.endFlight(ctx, u, fl, flight.Canceled, CauseNotTriggered, nil, "", "")
}

// reportLeftOut tells the Git module of a Flight for a pull request that only the paths of its definition left out: the check does not apply, where
// any other reason takes it back.
func (f *Flights) reportLeftOut(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, p *PullTrigger, def *definition.Definition) error {
	on := def.On.PullRequest
	if p == nil || on == nil {
		return nil
	}
	if wanted, _ := decidePull(&definition.PullRequestTrigger{Into: on.Into}, *p, nil, false); !wanted {
		return nil
	}
	now := u.Now()
	fl.FinishedAt = &now
	return f.reportPull(ctx, u, fl, checkNotApplicable)
}
