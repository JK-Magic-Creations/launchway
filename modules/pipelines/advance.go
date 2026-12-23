package pipelines

import (
	"context"
	"errors"
	"maps"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/expression"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// The graph goes on whenever a step ends or the Flight is planned: each pending step is decided from the steps it needs and its own
// condition. A step whose needs all succeeded and whose condition holds is queued for a Station; one that a need left without a
// success, or whose condition is false, is skipped and says why. When every step has ended the Flight ends with them.

// The reasons a step is skipped.
const (
	skipCondition = "condition"
	skipUpstream  = "upstream"
)

// shortCommit is how many characters of the commit a condition reads as short_commit.
const shortCommit = 7

// flightFacts are the values a step condition reads from flight: all text, and empty for what does not apply. event is what started the
// Flight, the same word its steps are told (eventOf).
func flightFacts(event, ref, refKind, commit string) map[string]string {
	facts := map[string]string{"event": event, "ref": ref, "commit": commit, "branch": "", "tag": "", "short_commit": commit}
	if len(commit) > shortCommit {
		facts["short_commit"] = commit[:shortCommit]
	}
	switch refKind {
	case RefBranch:
		facts["branch"] = ref
	case RefTag:
		facts["tag"] = ref
	}
	return facts
}

// holds says whether the condition of a step holds for the facts: a step with none always does.
func holds(ctx context.Context, step definition.Step, facts map[string]string) (bool, error) {
	if step.When == nil {
		return true, nil
	}
	surface, err := definition.ConditionSurface()
	if err != nil {
		return false, err
	}
	checked, problems := expression.CheckVersion(surface, step.When.If, step.When.Language)
	if len(problems) > 0 {
		return false, errors.New(problems[0].Message)
	}
	v, err := checked.Eval(ctx, map[string]any{"flight": facts})
	if err != nil {
		return false, err
	}
	b, ok := v.Bool()
	if !ok {
		return false, errors.New("the condition does not give true or false")
	}
	return b, nil
}

// advance decides the pending steps a change can have settled, then ends the Flight if every step has ended. from is the step that
// just ended: only the steps that need it are looked at, and a step that is skipped or failed in turn passes the look on to the steps
// that need it, so each step is decided once for each of its needs and the cost is the graph's own size. With from empty (the Flight
// was just planned) the steps that need nothing are looked at. The attempts are read once. A Flight that has ended is left alone. The
// Flight's row is locked by the caller.
func (f *Flights) advance(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, def *definition.Definition, from string) error {
	if flight.Status(fl.Status).Final() {
		return nil
	}
	rows, err := pipelinesdb.New(u.Tx()).LatestAttempts(ctx, pipelinesdb.LatestAttemptsParams{OrgID: u.Organization(), FlightID: fl.ID})
	if err != nil {
		return err
	}
	g := newGraph(def, rows)
	todo := g.start(from)
	facts := flightFacts(eventOf(fl), fl.Ref, deref(fl.RefKind), deref(fl.Revision))
	for len(todo) > 0 {
		name := todo[0]
		todo = todo[1:]
		if g.result[name].Status != flight.StepPending || g.row[name].DueAt != nil {
			continue // it moved already, or it is an attempt that waits for its time (Retry)
		}
		to, err := f.decide(ctx, u, fl, g.row[name], g.step[name], g.needsOf(name), facts, pr, def)
		if err != nil {
			return err
		}
		if to == "" {
			continue
		}
		g.result[name] = flight.StepResult{Status: to, AllowedFailure: to == flight.StepFailed && g.step[name].OnFailure == definition.OnFailureContinue}
		if to != flight.StepQueued {
			todo = append(todo, g.dependents[name]...)
		}
	}
	return finishWhenDone(ctx, u, fl, slices.Collect(maps.Values(g.result)))
}

// graph is the steps of a Flight as advance reads them: the definition's steps with the latest attempt of each, and for each step the
// steps that need it.
type graph struct {
	step       map[string]definition.Step
	row        map[string]pipelinesdb.PipelinesStepAttempt
	result     map[string]flight.StepResult
	dependents map[string][]string
	roots      []string
}

func newGraph(def *definition.Definition, rows []pipelinesdb.PipelinesStepAttempt) *graph {
	g := &graph{step: make(map[string]definition.Step, len(def.Steps)), row: make(map[string]pipelinesdb.PipelinesStepAttempt, len(rows)),
		result: make(map[string]flight.StepResult, len(rows)), dependents: map[string][]string{}}
	for _, s := range def.Steps {
		g.step[s.Name] = s
		if len(s.Needs) == 0 {
			g.roots = append(g.roots, s.Name)
		}
		for _, n := range s.Needs {
			g.dependents[n] = append(g.dependents[n], s.Name)
		}
	}
	for _, r := range rows {
		g.row[r.Step], g.result[r.Step] = r, resultOf(r)
	}
	return g
}

// start is where the look begins: the steps that need the one that ended, or, for a Flight that was just planned, the steps that need
// nothing and those that need a step which was taken over from another Flight and so has ended already.
func (g *graph) start(from string) []string {
	if from == "" {
		todo := slices.Clone(g.roots)
		for name, s := range g.result {
			if s.Status.Final() {
				todo = append(todo, g.dependents[name]...)
			}
		}
		return todo
	}
	return slices.Clone(g.dependents[from])
}

// resultOf is what an attempt says of its Flight.
func resultOf(r pipelinesdb.PipelinesStepAttempt) flight.StepResult {
	return flight.StepResult{Status: flight.StepStatus(r.Status), AllowedFailure: r.FailureAllowedAt != nil}
}

// needsOf is how the steps a step needs stand.
func (g *graph) needsOf(name string) []flight.StepResult {
	needs := g.step[name].Needs
	out := make([]flight.StepResult, len(needs))
	for i, n := range needs {
		out[i] = g.result[n]
	}
	return out
}

// decide settles one pending step if its needs (ns) and its condition allow, and says the status it moved to
// ("" when it did not move). Skipping, failing and queueing each leave an entry.
func (f *Flights) decide(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, r pipelinesdb.PipelinesStepAttempt, step definition.Step, ns []flight.StepResult, facts map[string]string, pr pipelinesdb.PipelinesPipeline, def *definition.Definition) (flight.StepStatus, error) {
	db := pipelinesdb.New(u.Tx())
	switch flight.GateOf(ns) {
	case flight.GateWait:
		return "", nil
	case flight.GateBlocked:
		return flight.StepSkipped, skip(ctx, db, u, fl, r, skipUpstream)
	}
	ok, err := holds(ctx, step, facts)
	switch {
	case err != nil:
		cause := CauseConditionError
		if _, err = db.FailStepAttempt(ctx, pipelinesdb.FailStepAttemptParams{OrgID: u.Organization(), ID: r.ID, Cause: &cause, IsFailureAllowed: step.OnFailure == definition.OnFailureContinue}); err != nil {
			return "", err
		}
		return flight.StepFailed, recordStep(ctx, u, fl, r, flight.StepFailed, cause, step.OnFailure == definition.OnFailureContinue)
	case !ok:
		return flight.StepSkipped, skip(ctx, db, u, fl, r, skipCondition)
	}
	if waits, werr := f.waitForEarlier(ctx, u, fl, r); werr != nil || waits {
		return "", werr
	}
	return f.queueStep(ctx, u, fl, pr, def, r)
}

// waitForEarlier has a step of a repeat wait while a Station may still run it for the Flight it repeats, or for another repeat of the same first
// one that ended without the word of its Station or is stopping: two attempts of a step never run at once. It says whether the step waits; the
// job JobRetry queues it when that is over.
func (f *Flights) waitForEarlier(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, r pipelinesdb.PipelinesStepAttempt) (bool, error) {
	until, look, err := f.earlierMayRun(ctx, u, fl, r.Step)
	if err != nil || until.IsZero() {
		return false, err
	}
	if _, err = pipelinesdb.New(u.Tx()).DelayStepAttempt(ctx, pipelinesdb.DelayStepAttemptParams{OrgID: u.Organization(), ID: r.ID, DueAt: until}); err != nil {
		return false, err
	}
	return true, f.wakeAt(ctx, u, retryJob{Flight: fl.ID, Attempt: r.ID}, look)
}

// earlierMayRun says until when at the latest a Station may still run the step for another Flight of the family of a repeat, zero when none does,
// and when to look again: a Station that is stopping a step can say before that time that it ended.
func (f *Flights) earlierMayRun(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, step string) (until, look time.Time, err error) {
	if fl.RerunOf == nil {
		return until, look, nil
	}
	rows, err := pipelinesdb.New(u.Tx()).AttemptsThatMayRun(ctx, pipelinesdb.AttemptsThatMayRunParams{OrgID: u.Organization(), FlightID: *fl.RerunOf, Step: step, Now: u.Now()})
	if err != nil {
		return until, look, err
	}
	var stopping []uuid.UUID
	for _, r := range rows {
		switch {
		case r.MayRunUntilAt != nil:
			until = laterOf(until, *r.MayRunUntilAt)
		case r.ItemID != nil:
			stopping = append(stopping, *r.ItemID)
		}
	}
	look = until
	if len(stopping) == 0 || f.units == nil {
		return until, look, nil
	}
	kept, err := f.units.KeptIn(ctx, u, stopping)
	for _, k := range kept {
		if k.Until.After(u.Now()) {
			until, look = laterOf(until, k.Until), laterOf(look, earlierOf(k.Until, u.Now().Add(olderRecheck)))
		}
	}
	return until, look, err
}

func laterOf(a, b time.Time) time.Time {
	if b.After(a) {
		return b
	}
	return a
}

func earlierOf(a, b time.Time) time.Time {
	if b.Before(a) {
		return b
	}
	return a
}

// queueStep queues a pending attempt for a Station of the pool its step runs on, with the labels it asks for, and answers the status the
// attempt is left in: queued, or failed when the pool takes this pipeline's work no more. It is the one place a step is queued, so a step
// that follows its needs, one that is tried again and one of a repeat are all held to what the pool serves now.
func (f *Flights) queueStep(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, def *definition.Definition, r pipelinesdb.PipelinesStepAttempt) (flight.StepStatus, error) {
	if f.units == nil {
		return "", ErrNoPool
	}
	step := stepNamed(def, r.Step)
	at, err := f.placeStep(ctx, u, fl, pr, def, step)
	if err != nil {
		return "", err
	}
	if at.refusal != "" {
		return f.failForPool(ctx, u, fl, r, step)
	}
	item, err := f.units.EnqueueIn(ctx, u, stations.Item{Pool: at.pool.ID, Kind: KindStepItem, Subject: r.ID, Labels: at.labels, MaxAttempts: stepItemAttempts})
	if err != nil {
		return "", err
	}
	if _, err = pipelinesdb.New(u.Tx()).QueueStepAttempt(ctx, pipelinesdb.QueueStepAttemptParams{OrgID: u.Organization(), ID: r.ID, ItemID: &item, PoolID: &at.pool.ID}); err != nil {
		return "", err
	}
	return flight.StepQueued, u.Record(ctx, entry.Entry{Kind: KindStepQueued, Target: flightTarget(fl.ID), Facts: map[string]any{
		"flight": fl.ID, "step": r.Step, "attempt": int64(r.Attempt),
	}})
}

// recordStep is the entry of a step attempt that ended without a Station's report: failed on its condition, or skipped for the reason
// given (the cause field says why).
func recordStep(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, r pipelinesdb.PipelinesStepAttempt, status flight.StepStatus, cause string, allowed bool) error {
	return u.Record(ctx, entry.Entry{Kind: KindStepFinished, Target: flightTarget(fl.ID), Facts: map[string]any{
		"flight": fl.ID, "step": r.Step, "attempt": int64(r.Attempt), "status": string(status), "cause": cause, "image_digest": "", "failure_allowed": allowed,
	}})
}

func skip(ctx context.Context, db *pipelinesdb.Queries, u *work.Unit, fl pipelinesdb.PipelinesFlight, r pipelinesdb.PipelinesStepAttempt, kind string) error {
	if _, err := db.SkipStepAttempt(ctx, pipelinesdb.SkipStepAttemptParams{OrgID: u.Organization(), ID: r.ID, SkipKind: &kind}); err != nil {
		return err
	}
	return recordStep(ctx, u, fl, r, flight.StepSkipped, kind, false)
}

// finishWhenDone ends the Flight when every step has ended, as the steps say (flight.Outcome). A Flight with no steps ends here only when it was
// canceled before it had any, and a cancel that found every step at its end changes nothing of how the Flight ends.
func finishWhenDone(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, steps []flight.StepResult) error {
	status, ended := flight.Outcome(steps)
	switch {
	case len(steps) == 0:
		status = flight.Canceled
	case !ended:
		return nil
	}
	cause := map[flight.Status]string{flight.Canceled: deref(fl.CancelCause), flight.Failed: CauseStepFailed}[status]
	return endFlight(ctx, u, fl, status, cause, nil, "", "")
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
