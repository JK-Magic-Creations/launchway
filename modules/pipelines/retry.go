package pipelines

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A step that failed is tried again when its definition says so (retry), and when it failed for good the Flight goes on without it if the
// definition allows that (on_failure: continue). Both are decided in the unit that ends the attempt, under the row lock of the Flight. A step
// may have had effects before it failed, so nothing is repeated that the definition does not ask to repeat.

// JobRetry queues the next attempt of a step once the pause its definition asks for is over.
const JobRetry = "pipelines.step_retry"

// KindStepRetried is the entry of a failed attempt that is followed by another.
const KindStepRetried entry.Kind = "pipelines.step_retried"

// The causes a definition can name in retry.on, and the longest pause before an attempt, however often it was multiplied.
const (
	retryExit           = "exit"
	retryTimeout        = "timeout"
	retryInfrastructure = "infrastructure"
	longestPause        = time.Hour
)

// retryJob is the payload of JobRetry.
type retryJob struct {
	Flight  uuid.UUID `json:"flight"`
	Attempt uuid.UUID `json:"attempt"`
}

// verdict is what follows the failure of an attempt: another attempt after a pause, or the end of the step, which the Flight may be allowed to
// go on without.
type verdict struct {
	again   bool
	pause   time.Duration
	allowed bool
	// after is what the attempt says followed it (the After constants); empty for one of a Flight that is being canceled.
	after string
}

// What followed a failed attempt, as its row keeps it.
const (
	AfterAgain    = "again"     // another attempt
	AfterUsedUp   = "used_up"   // nothing: it was the last the definition allows
	AfterNotAsked = "not_asked" // nothing: the definition does not repeat this cause
	AfterDeadline = "deadline"  // nothing: another could not begin before the Flight's deadline
)

// judge decides what follows the failure of an attempt with a cause. In a Flight that is being canceled nothing is tried again and
// nothing is excused but the clean-up, and an attempt that could not begin before the end of the Flight's time is not made. The next
// attempt never begins before notBefore.
func judge(fl pipelinesdb.PipelinesFlight, step definition.Step, attempt int32, cause string, now, notBefore time.Time) verdict {
	until := fl.DeadlineAt
	if fl.IsCancelRequested {
		if !cleansUp(fl, step, now) {
			return verdict{}
		}
		until = *fl.CleanUpEndsAt
	}
	v := verdict{allowed: step.OnFailure == definition.OnFailureContinue}
	r := step.Retry
	if r == nil || r.Times == 0 || !retried(r.On, cause) {
		v.after = AfterNotAsked
		return v
	}
	pause := max(pauseBefore(*r, attempt), notBefore.Sub(now))
	switch {
	case int(attempt) > r.Times:
		v.after = AfterUsedUp
	case !now.Add(pause).Before(until):
		v.after = AfterDeadline
	default:
		return verdict{again: true, pause: pause, after: AfterAgain}
	}
	return v
}

// repeats says whether the definition has a step that failed in an attempt with a cause run again.
func repeats(step definition.Step, attempt int32, cause string) bool {
	r := step.Retry
	return r != nil && int(attempt) <= r.Times && retried(r.On, cause)
}

// orNil is a text of a column that is null when there is none.
func orNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

// retried says whether a step that is tried again for the causes named (every cause when none is) is tried again after a failure with this
// code. Some are only tried again when the definition names their cause: a Station that refused a step, and a repository that refused the
// credential, answer the same the next time; and nobody knows how far a step got whose Station was lost, or whose end was not seen
// (CodeOther), so whoever writes the file says that it may be repeated.
func retried(on []string, code string) bool {
	switch code {
	case CodeOther:
		return slices.Contains(on, retryExit)
	case CodeOutputNotKept:
		return slices.Contains(on, retryInfrastructure) // the commands ran
	case CodeScriptExit, CodeOutputMissing, CodeOutputTooLarge, CodeOutputUnusable, CodeListFailed, CodeListEmpty, CodeListDiffers:
		return len(on) == 0 || slices.Contains(on, retryExit)
	case CodeTimeout:
		return len(on) == 0 || slices.Contains(on, retryTimeout)
	case CodeCouldNotRun, CodeUnreachable, CodeSecretAbsent, CodeInputUnavailable:
		return len(on) == 0 || slices.Contains(on, retryInfrastructure)
	case CodeRefused, CodeAccessRefused, CauseStationLost, CauseStationRevoked:
		return slices.Contains(on, retryInfrastructure)
	}
	return false
}

// pauseBefore is the pause after an attempt that failed, the first being 1: the wait of the definition, multiplied by the backoff for each
// attempt after the first.
func pauseBefore(r definition.Retry, attempt int32) time.Duration {
	pause := time.Duration(r.WaitSeconds) * time.Second
	for range attempt - 1 {
		pause = min(pause*time.Duration(max(r.Backoff, 1)), longestPause)
	}
	return pause
}

// tryAgain makes the attempt after one that has just failed: queued at once, or by a job when the pause is over.
func (f *Flights) tryAgain(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, def *definition.Definition, failed pipelinesdb.PipelinesStepAttempt, cause string, pause time.Duration) error {
	id, err := uuid.NewV7()
	if err != nil {
		return err
	}
	in := pipelinesdb.InsertNextAttemptParams{OrgID: u.Organization(), ID: id, Failed: failed.ID}
	if pause > 0 {
		at := u.Now().Add(pause)
		in.DueAt = &at
	}
	next, err := pipelinesdb.New(u.Tx()).InsertNextAttempt(ctx, in)
	if err != nil {
		return fmt.Errorf("the next attempt of a step: %w", err)
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindStepRetried, Target: flightTarget(fl.ID), Facts: map[string]any{
		"flight": fl.ID, "step": failed.Step, "attempt": int64(failed.Attempt), "cause": cause, "next": int64(next.Attempt), "pause_seconds": int64(pause / time.Second),
	}}); err != nil {
		return err
	}
	if pause > 0 {
		return f.wakeAt(ctx, u, retryJob{Flight: fl.ID, Attempt: next.ID}, *in.DueAt)
	}
	return f.queueAgain(ctx, u, fl, pr, def, next)
}

// queueAgain queues an attempt that follows a failed one. A pool that takes the work no more fails it, and the Flight goes on from there.
func (f *Flights) queueAgain(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, pr pipelinesdb.PipelinesPipeline, def *definition.Definition, att pipelinesdb.PipelinesStepAttempt) error {
	status, err := f.queueStep(ctx, u, fl, pr, def, att)
	if err != nil || status == flight.StepQueued {
		return err
	}
	return f.advance(ctx, u, fl, pr, def)
}

// wakeAt queues the job that ends the pause of an attempt.
func (f *Flights) wakeAt(ctx context.Context, u *work.Unit, in retryJob, at time.Time) error {
	if f.queue == nil {
		return ErrNoQueue
	}
	_, err := f.queue.EnqueueFor(ctx, u, JobRetry, in, jobs.RunAt(at))
	return err
}

// Retry is the job of an attempt whose pause is over: it is queued for a Station. An attempt that no longer waits, because its Flight was
// canceled or removed meanwhile or because the job ran before, is left as it is, and a job that comes before the time is queued for it again.
func (f *Flights) Retry(ctx context.Context, u *work.Unit, raw []byte) error {
	var in retryJob
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("the payload of a job about an attempt: %w", err)
	}
	fl, open, err := lockOpen(ctx, u, in.Flight)
	if err != nil || !open {
		return err
	}
	db := pipelinesdb.New(u.Tx())
	att, err := db.GetStepAttempt(ctx, pipelinesdb.GetStepAttemptParams{OrgID: u.Organization(), ID: in.Attempt})
	switch {
	case tenancy.IsNoRows(err):
		return nil
	case err != nil:
		return err
	case flight.StepStatus(att.Status) != flight.StepPending || att.DueAt == nil:
		return nil
	case u.Now().Before(*att.DueAt) && att.Attempt > 1:
		return f.wakeAt(ctx, u, in, *att.DueAt)
	}
	// The first attempt of a step has no pause: it waits for one of another Flight, which can have ended before the time it was said to end by.
	until, look, err := f.earlierMayRun(ctx, u, fl, att.Step)
	if err != nil {
		return err
	}
	if !until.IsZero() {
		return f.wakeAt(ctx, u, in, look)
	}
	pr, err := db.GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: fl.PipelineID})
	if err != nil {
		return fmt.Errorf("the pipeline of a Flight: %w", err)
	}
	def, err := definitionOf(ctx, u, *fl.DefinitionID)
	if err != nil {
		return err
	}
	return f.queueAgain(ctx, u, fl, pr, def, att)
}

// follow goes on after an attempt ended and was recorded: with the next attempt of the step, or with the steps that wait for it.
func (f *Flights) follow(ctx context.Context, u *work.Unit, s stepOf, cause string, v verdict) error {
	if v.again {
		return f.tryAgain(ctx, u, s.flight, s.pipe, s.def, s.attempt, cause, v.pause)
	}
	return f.advance(ctx, u, s.flight, s.pipe, s.def)
}

// step is the step of the definition the attempt is of.
func (s stepOf) step() definition.Step {
	for _, st := range s.def.Steps {
		if st.Name == s.attempt.Step {
			return st
		}
	}
	return definition.Step{}
}

// explain says in words what a code does not: that nobody knows how far a lost step got and how to have it repeated, that an attempt waits for
// its time, and that a failure did not stop the Flight. It is empty when there is nothing to add.
func (s Step) explain() string {
	switch {
	case s.Silent != nil:
		return s.unanswered()
	case s.MayRunUntil != nil && s.Cause == CauseStationSilent:
		return fmt.Sprintf("The step was ended here without its Station, which did not answer. It may still have been running there until %s. ", clockTime(*s.MayRunUntil))
	case s.Status == flight.StepPending && s.NotBefore != nil:
		return s.waits()
	case s.Status == flight.StepSkipped && s.Cause == CauseNothingFailed:
		return "Nothing before this step failed, and it runs only after a failure."
	case s.Status == flight.StepFailed && s.FailureAllowed:
		return s.lost() + "The Flight goes on without this step, because its definition says on_failure: continue."
	case s.Status == flight.StepFailed:
		return s.lost()
	}
	return ""
}

// unanswered is what to know about a step whose Station has not answered for a while.
func (s Step) unanswered() string {
	if s.Stopping {
		return fmt.Sprintf("The Station has not answered since %s, so it could not be told to stop the step. It ends the step by %s at the latest, unless it answers before. ", clockTime(s.Silent.Renewed), clockTime(s.Silent.Until)) +
			"If you know that its machine is gone, cancel the Flight again with force."
	}
	return fmt.Sprintf("The Station has not answered since %s. The step may be running there: its result is taken when the Station answers again, until %s.", clockTime(s.Silent.Renewed), clockTime(s.Silent.Until))
}

// waits is what an attempt with a time before which it is not queued waits for.
func (s Step) waits() string {
	if s.Attempt == 1 {
		return fmt.Sprintf("A Station may still be running this step for a Flight before this one. It is queued when that is over, by %s at the latest.", clockTime(*s.NotBefore))
	}
	return fmt.Sprintf("Attempt %d failed. This one is queued when the pause between the attempts is over.", s.Attempt-1)
}

// clockTime is a time as an explanation says it.
func clockTime(t time.Time) string { return t.UTC().Format("2006-01-02 15:04 UTC") }

// lost is what to know about an attempt whose Station did not come back.
func (s Step) lost() string {
	var how string
	switch s.Cause {
	case CauseStationLost:
		how = "The Station that ran this attempt stopped answering, or started again,"
	case CauseStationRevoked:
		how = "The Station that ran this attempt was revoked"
	default:
		return ""
	}
	how += " after the step had begun, so nobody knows how far it got. "
	switch s.AfterFailure {
	case AfterAgain:
		return how + "Another attempt followed, as the definition asks for one. "
	case AfterUsedUp:
		return how + "The attempts its definition allows are used up: " + s.byHand() + ". "
	case AfterDeadline:
		return how + "Another attempt could not begin before the Flight's deadline. "
	}
	return how + "A step may have changed something before that, so it is repeated only when its definition says that it may be: write retry: { times: 1, on: [infrastructure] } in the step, or " + s.byHand() + ". "
}

// byHand is how a person has a failed step run again. "The failed steps" of a Flight are those that made it fail, so one whose failure is
// allowed is named.
func (s Step) byHand() string {
	if s.FailureAllowed {
		return "name this step to run it again"
	}
	return "run the failed steps of this Flight again"
}
