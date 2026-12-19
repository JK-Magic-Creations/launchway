package pipelines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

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

// eventManual is the event of a Flight started by a person or a program, as a condition reads it.
const eventManual = "manual"

// shortCommit is how many characters of the commit a condition reads as short_commit.
const shortCommit = 7

// flightFacts are the values a step condition reads from flight: all text, and empty for what does not apply.
func flightFacts(ref, refKind, commit string) map[string]string {
	facts := map[string]string{"event": eventManual, "ref": ref, "commit": commit, "branch": "", "tag": "", "short_commit": commit}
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

// advanceFlight is advance for a Flight that was planned some time ago: its definition and pool are read again.
func (f *Flights) advanceFlight(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) error {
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
	return f.advance(ctx, u, fl, pr.PoolID, def)
}

// advance decides every pending step of a Flight, again and again until none changes (a skipped step may settle the ones that need it),
// then ends the Flight if every step has ended. The attempts are read once and the passes run over them in memory, so the cost is the
// steps' own writes. A Flight that has ended is left alone. The Flight's row is locked by the caller.
func (f *Flights) advance(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pool *uuid.UUID, def *definition.Definition) error {
	if flight.Status(fl.Status).Final() {
		return nil
	}
	byName := make(map[string]definition.Step, len(def.Steps))
	for _, s := range def.Steps {
		byName[s.Name] = s
	}
	facts := flightFacts(fl.Ref, deref(fl.RefKind), deref(fl.Revision))
	rows, err := pipelinesdb.New(u.Tx()).LatestAttempts(ctx, pipelinesdb.LatestAttemptsParams{OrgID: u.Organization(), FlightID: fl.ID})
	if err != nil {
		return err
	}
	status := make(map[string]flight.StepStatus, len(rows))
	for _, r := range rows {
		status[r.Step] = flight.StepStatus(r.Status)
	}
	for range len(rows) + 1 { // each pass settles at least one more step, or it is the last
		changed := false
		for _, r := range rows {
			if status[r.Step] != flight.StepPending {
				continue
			}
			to, err := f.decide(ctx, u, fl, r, byName[r.Step], status, facts, pool)
			if err != nil {
				return err
			}
			if to != "" {
				status[r.Step], changed = to, true
			}
		}
		if !changed {
			break
		}
	}
	return finishWhenDone(ctx, u, fl, rows, status)
}

// decide settles one pending step if its needs and its condition allow, and says the status it moved to ("" when it did not move).
func (f *Flights) decide(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, r pipelinesdb.PipelinesStepAttempt, step definition.Step, status map[string]flight.StepStatus, facts map[string]string, pool *uuid.UUID) (flight.StepStatus, error) {
	var needs []string
	if err := json.Unmarshal(r.Needs, &needs); err != nil {
		return "", fmt.Errorf("the needs of a step attempt: %w", err)
	}
	ns := make([]flight.StepStatus, len(needs))
	for i, n := range needs {
		ns[i] = status[n]
	}
	db := pipelinesdb.New(u.Tx())
	switch flight.GateOf(ns) {
	case flight.GateWait:
		return "", nil
	case flight.GateBlocked:
		return flight.StepSkipped, skip(ctx, db, u, r, skipUpstream)
	}
	ok, err := holds(ctx, step, facts)
	switch {
	case err != nil:
		cause := CauseConditionError
		if _, err = db.FailStepAttempt(ctx, pipelinesdb.FailStepAttemptParams{OrgID: u.Organization(), ID: r.ID, Cause: &cause}); err != nil {
			return "", err
		}
		return flight.StepFailed, u.Record(ctx, entry.Entry{Kind: KindStepFinished, Target: flightTarget(fl.ID), Facts: map[string]any{
			"flight": fl.ID, "step": r.Step, "attempt": int64(r.Attempt), "status": string(flight.StepFailed), "cause": cause, "image_digest": "",
		}})
	case !ok:
		return flight.StepSkipped, skip(ctx, db, u, r, skipCondition)
	}
	if pool == nil || f.units == nil {
		return "", ErrNoPool
	}
	item, err := f.units.EnqueueIn(ctx, u, stations.Item{Pool: *pool, Kind: KindStepItem, Subject: r.ID, MaxAttempts: stepItemAttempts})
	if err != nil {
		return "", err
	}
	_, err = db.QueueStepAttempt(ctx, pipelinesdb.QueueStepAttemptParams{OrgID: u.Organization(), ID: r.ID, ItemID: &item})
	return flight.StepQueued, err
}

func skip(ctx context.Context, db *pipelinesdb.Queries, u *work.Unit, r pipelinesdb.PipelinesStepAttempt, kind string) error {
	_, err := db.SkipStepAttempt(ctx, pipelinesdb.SkipStepAttemptParams{OrgID: u.Organization(), ID: r.ID, SkipKind: &kind})
	return err
}

// finishWhenDone ends the Flight when every step has ended: failed if one failed, else canceled if one was, else succeeded.
func finishWhenDone(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, rows []pipelinesdb.PipelinesStepAttempt, status map[string]flight.StepStatus) error {
	failed, canceled := false, false
	for _, r := range rows {
		s := status[r.Step]
		if !s.Final() {
			return nil
		}
		failed = failed || s == flight.StepFailed
		canceled = canceled || s == flight.StepCanceled
	}
	switch {
	case failed:
		return endFlight(ctx, u, fl, flight.Failed, CauseStepFailed, nil, "", "")
	case canceled:
		return endFlight(ctx, u, fl, flight.Canceled, "", nil, "", "")
	}
	return endFlight(ctx, u, fl, flight.Succeeded, "", nil, "", "")
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}
