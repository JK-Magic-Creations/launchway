package pipelines

import (
	"context"
	"errors"
	"fmt"
	"slices"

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

// advanceFlight is advance for a Flight that was planned some time ago: its definition and pool are read again. from is the step
// that just ended ("" when none did).
func (f *Flights) advanceFlight(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, from string) error {
	if fl.DefinitionID == nil {
		return nil
	}
	db := pipelinesdb.New(u.Tx())
	row, err := db.GetDefinition(ctx, pipelinesdb.GetDefinitionParams{OrgID: u.Organization(), ID: *fl.DefinitionID})
	if err != nil {
		return fmt.Errorf("the definition of a Flight: %w", err)
	}
	def, err := definition.Decode(row.Body)
	if err != nil {
		return fmt.Errorf("the definition of a Flight: %w", err)
	}
	pr, err := db.GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: fl.PipelineID})
	if err != nil {
		return fmt.Errorf("the pipeline of a Flight: %w", err)
	}
	return f.advance(ctx, u, fl, pr.PoolID, def, from)
}

// advance decides the pending steps a change can have settled, then ends the Flight if every step has ended. from is the step that
// just ended: only the steps that need it are looked at, and a step that is skipped or failed in turn passes the look on to the steps
// that need it, so each step is decided once for each of its needs and the cost is the graph's own size. With from empty (the Flight
// was just planned) the steps that need nothing are looked at. The attempts are read once. A Flight that has ended is left alone. The
// Flight's row is locked by the caller.
func (f *Flights) advance(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pool *uuid.UUID, def *definition.Definition, from string) error {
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
		if g.status[name] != flight.StepPending {
			continue
		}
		to, err := f.decide(ctx, u, fl, g.row[name], g.step[name], g.statusesOf(name), facts, pool)
		if err != nil {
			return err
		}
		if to == "" {
			continue
		}
		g.status[name] = to
		if to != flight.StepQueued {
			todo = append(todo, g.dependents[name]...)
		}
	}
	return f.finishWhenDone(ctx, u, fl, rows, g.status)
}

// graph is the steps of a Flight as advance reads them: the definition's steps with the latest attempt of each, and for each step the
// steps that need it.
type graph struct {
	step       map[string]definition.Step
	row        map[string]pipelinesdb.PipelinesStepAttempt
	status     map[string]flight.StepStatus
	dependents map[string][]string
	roots      []string
}

func newGraph(def *definition.Definition, rows []pipelinesdb.PipelinesStepAttempt) *graph {
	g := &graph{step: make(map[string]definition.Step, len(def.Steps)), row: make(map[string]pipelinesdb.PipelinesStepAttempt, len(rows)),
		status: make(map[string]flight.StepStatus, len(rows)), dependents: map[string][]string{}}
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
		g.row[r.Step], g.status[r.Step] = r, flight.StepStatus(r.Status)
	}
	return g
}

// start is where the look begins: the steps that need the one that ended, or, for a Flight that was just planned, the steps that need
// nothing and those that need a step which was taken over from another Flight and so has ended already.
func (g *graph) start(from string) []string {
	if from == "" {
		todo := slices.Clone(g.roots)
		for name, s := range g.status {
			if s.Final() {
				todo = append(todo, g.dependents[name]...)
			}
		}
		return todo
	}
	return slices.Clone(g.dependents[from])
}

func (g *graph) statusesOf(name string) []flight.StepStatus {
	needs := g.step[name].Needs
	out := make([]flight.StepStatus, len(needs))
	for i, n := range needs {
		out[i] = g.status[n]
	}
	return out
}

// decide settles one pending step if its needs (their statuses are ns) and its condition allow, and says the status it moved to
// ("" when it did not move). Skipping, failing and queueing each leave an entry.
func (f *Flights) decide(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, r pipelinesdb.PipelinesStepAttempt, step definition.Step, ns []flight.StepStatus, facts map[string]string, pool *uuid.UUID) (flight.StepStatus, error) {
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
		if _, err = db.FailStepAttempt(ctx, pipelinesdb.FailStepAttemptParams{OrgID: u.Organization(), ID: r.ID, Cause: &cause}); err != nil {
			return "", err
		}
		return flight.StepFailed, recordStep(ctx, u, fl, r, flight.StepFailed, cause)
	case !ok:
		return flight.StepSkipped, skip(ctx, db, u, fl, r, skipCondition)
	}
	if pool == nil || f.units == nil {
		return "", ErrNoPool
	}
	item, err := f.units.EnqueueIn(ctx, u, stations.Item{Pool: *pool, Kind: KindStepItem, Subject: r.ID, MaxAttempts: stepItemAttempts})
	if err != nil {
		return "", err
	}
	if _, err = db.QueueStepAttempt(ctx, pipelinesdb.QueueStepAttemptParams{OrgID: u.Organization(), ID: r.ID, ItemID: &item}); err != nil {
		return "", err
	}
	return flight.StepQueued, u.Record(ctx, entry.Entry{Kind: KindStepQueued, Target: flightTarget(fl.ID), Facts: map[string]any{
		"flight": fl.ID, "step": r.Step, "attempt": int64(r.Attempt),
	}})
}

// recordStep is the entry of a step attempt that ended without a Station's report: failed on its condition, or skipped for the reason
// given (the cause field says why).
func recordStep(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, r pipelinesdb.PipelinesStepAttempt, status flight.StepStatus, cause string) error {
	return u.Record(ctx, entry.Entry{Kind: KindStepFinished, Target: flightTarget(fl.ID), Facts: map[string]any{
		"flight": fl.ID, "step": r.Step, "attempt": int64(r.Attempt), "status": string(status), "cause": cause, "image_digest": "",
	}})
}

func skip(ctx context.Context, db *pipelinesdb.Queries, u *work.Unit, fl pipelinesdb.PipelinesFlight, r pipelinesdb.PipelinesStepAttempt, kind string) error {
	if _, err := db.SkipStepAttempt(ctx, pipelinesdb.SkipStepAttemptParams{OrgID: u.Organization(), ID: r.ID, SkipKind: &kind}); err != nil {
		return err
	}
	return recordStep(ctx, u, fl, r, flight.StepSkipped, kind)
}

// finishWhenDone ends the Flight when every step has ended: canceled if a cancel ended one of them, else failed if one failed, else
// succeeded. A cancel that found every step at its end changes nothing of how the Flight ends.
func (f *Flights) finishWhenDone(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, rows []pipelinesdb.PipelinesStepAttempt, status map[string]flight.StepStatus) error {
	failed, canceled := false, len(rows) == 0 // one with no steps ends here only when it was canceled before it had any
	for _, r := range rows {
		s := status[r.Step]
		if !s.Final() {
			return nil
		}
		failed = failed || s == flight.StepFailed
		canceled = canceled || s == flight.StepCanceled
	}
	switch {
	case canceled:
		return f.endFlight(ctx, u, fl, flight.Canceled, deref(fl.CancelCause), nil, "", "")
	case failed:
		return f.endFlight(ctx, u, fl, flight.Failed, CauseStepFailed, nil, "", "")
	}
	return f.endFlight(ctx, u, fl, flight.Succeeded, "", nil, "", "")
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
