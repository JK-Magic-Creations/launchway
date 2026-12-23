package pipelines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A Flight is canceled in two steps. In the unit that asks for it, everything that no Station works on ends at once, and the Station of each
// step that runs is told to stop it. The Flight stays open, and shows as stopping, until each of those Stations has said that its step
// stopped, so what a step did until then is in its log and nobody reads "canceled" while something still runs. A Station that answers
// and does not end its step is given silentAfter; one that does not answer keeps the step until its lease ends, unless a person forces the end.
// A person, a deadline and a newer push cancel by this one way.
//
// The steps that run always (when: always) are the clean-up of the Flight: a cancel leaves them to run once everything before them has stopped,
// and does not stop one that runs. They have cleanUpWithin for it, counted from the cancel, or from the end
// of the lease of a Station that does not answer; what is left of them is then stopped like the rest. A Flight no Station began a step of has nothing
// to clean up, and its clean-up would run beside the older Flight it may have waited for: a cancel ends all its steps. A person who cancels once
// more, or forces the end, stops the clean-up too.

// JobDeadline is the job that cancels a Flight that has not ended when its deadline comes. It is queued with the Flight, for that time.
// JobSilent is the job that ends the steps of a canceled Flight whose Stations did not say that they stopped. JobSilentBefore is its name in the
// servers before this one, which end such a step after two minutes and do not know that its Station may run it for longer: a job they queued is
// still done here, and none is queued for them.
const (
	JobDeadline     = "pipelines.flight_deadline"
	JobSilent       = "pipelines.flight_stop_unheard"
	JobSilentBefore = "pipelines.flight_stop_silent"
	// JobCleanUp is the job that stops what is left of the clean-up of a canceled Flight when its time is over.
	JobCleanUp = "pipelines.flight_clean_up_end"
)

// KindCancelRequested is the entry of a cancel that was asked for, once for a Flight; the actor of the entry is who asked.
const KindCancelRequested entry.Kind = "pipelines.flight_cancel_requested"

// The causes of a cancel.
const (
	// CauseCanceled: a member, or a service account or an agent of the Organization, canceled the Flight.
	CauseCanceled = "canceled"
	// CauseDeadline: the Flight had not ended at its deadline.
	CauseDeadline = "deadline"
	// CauseStationSilent is the cause of a step that was ended without its Station, which did not say that it stopped.
	CauseStationSilent = "station_silent"
)

// silentAfter is how long a Station that answers has to stop a step and to send its log and artifacts; one that does not answer is waited for until
// its lease ends (endSilent). It hears of the stop within the time between two
// renewals (stations.Limits.RenewEvery) and gives the step ten seconds to end by itself; the rest is for the sending.
const silentAfter = 2 * time.Minute

// cleanUpWithin is how long the steps that run always may run after a cancel, or after the lease of a Station that does not answer; the Flight's row
// says until when (clean_up_ends_at).
const cleanUpWithin = 15 * time.Minute

// reasonBound is the longest reason of a cancel, in characters.
const reasonBound = 200

// overdueBatch is how many Flights past their deadline a start ends on its way (endOverdue).
const overdueBatch = 10

// ErrEnded means the Flight has ended, so there is nothing to cancel.
var ErrEnded = errors.New("pipelines: the Flight has ended")

// Cancel is who canceled a Flight, when and for what.
type Cancel struct {
	// At is when it was asked for. It, ByKind and By are empty for a Flight that an earlier build canceled.
	At     *time.Time
	ByKind entry.ActorKind
	By     uuid.UUID
	Cause  string
	Reason string
	// ReplacedBy is the Flight of a newer push that took its place, for the cause CauseReplaced; nil for any other.
	ReplacedBy *FlightRef
	// CleanUpEndsAt is until when the steps that run always may still run; nil when the Flight had nothing to clean up.
	CleanUpEndsAt *time.Time
}

func cancelOf(r pipelinesdb.PipelinesFlight) *Cancel {
	if !r.IsCancelRequested {
		return nil
	}
	out := &Cancel{At: r.CancelRequestedAt, CleanUpEndsAt: r.CleanUpEndsAt, ByKind: entry.ActorKind(deref(r.CancelRequestedByKind)), By: deref2(r.CancelRequestedBy), Cause: deref(r.CancelCause), Reason: deref(r.CancelReason)}
	if r.ReplacedBy != nil {
		out.ReplacedBy = &FlightRef{ID: *r.ReplacedBy, Number: r.ReplacedByNumber.Int64}
	}
	return out
}

// Stopping says the Flight was canceled and a Station has not yet said that its step stopped.
func (f Flight) Stopping() bool { return f.Cancel != nil && !f.Status.Final() }

// flightJob is the payload of JobDeadline and of JobSilent.
type flightJob struct {
	Flight uuid.UUID `json:"flight"`
}

// Cancel cancels a Flight for the actor of the unit, with a reason in their words or none. Of a Flight that was canceled before, who canceled
// it first, and why, stays; a person who asks again stops its clean-up, and a program that asks again changes nothing, since it may only be
// repeating a request. One that ended is ErrEnded, which says how.
func (f *Flights) Cancel(ctx context.Context, u *work.Unit, id uuid.UUID, reason string) (Flight, error) {
	reason, err := checkReason(reason)
	if err != nil {
		return Flight{}, err
	}
	fl, err := pipelinesdb.New(u.Tx()).LockFlight(ctx, pipelinesdb.LockFlightParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return Flight{}, notFound(err)
	}
	if fl.IsCancelRequested {
		return f.cancelAgain(ctx, u, fl)
	}
	if s := flight.Status(fl.Status); s.Final() {
		return Flight{}, refuse(ErrEnded, fmt.Sprintf("Flight %d has ended already: it %s", fl.Number, endedAs(s)))
	}
	if err = f.stop(ctx, u, fl, Cancel{Cause: CauseCanceled, Reason: reason}); err != nil {
		return Flight{}, err
	}
	return f.GetFlight(ctx, u, id)
}

// cancelAgain is a cancel of a Flight that was canceled before.
func (f *Flights) cancelAgain(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (Flight, error) {
	if u.Actor().Kind == entry.ActorPerson && !flight.Status(fl.Status).Final() {
		now, stopped, err := endCleanUp(ctx, u, fl)
		if err != nil {
			return Flight{}, err
		}
		if stopped {
			if err = f.stopRest(ctx, u, now); err != nil {
				return Flight{}, err
			}
		}
	}
	return f.GetFlight(ctx, u, fl.ID)
}

// KindCleanUpStopped is the entry of a canceled Flight whose clean-up a person stopped before its time was over.
const KindCleanUpStopped entry.Kind = "pipelines.clean_up_stopped"

// endCleanUp ends the time of a clean-up that is not done, because somebody asked; stopped is false when there is none.
func endCleanUp(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (now pipelinesdb.PipelinesFlight, stopped bool, err error) {
	_, left, err := openSteps(ctx, u, fl, u.Now())
	if err != nil || left == 0 {
		return fl, false, err
	}
	if now, err = pipelinesdb.New(u.Tx()).MoveCleanUp(ctx, pipelinesdb.MoveCleanUpParams{OrgID: u.Organization(), ID: fl.ID, Until: u.Now()}); err != nil {
		return fl, false, err
	}
	return now, true, u.Record(ctx, entry.Entry{Kind: KindCleanUpStopped, Target: flightTarget(fl.ID), Facts: map[string]any{"flight": fl.ID, "steps": int64(left)}})
}

// stopRest stops what is left of a canceled Flight whose clean-up has no more time.
func (f *Flights) stopRest(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) error {
	stopping, _, err := f.stopSteps(ctx, u, fl)
	if err != nil {
		return err
	}
	return f.afterStop(ctx, u, fl, stopping)
}

// endedAs says in words how a Flight ended.
func endedAs(s flight.Status) string {
	if s == flight.Canceled {
		return "was canceled"
	}
	return string(s)
}

// checkReason is the reason of a cancel as it is kept: a line of text.
func checkReason(reason string) (string, error) {
	reason = strings.TrimSpace(reason)
	switch {
	case !utf8.ValidString(reason) || strings.ContainsFunc(reason, unicode.IsControl):
		return "", refuse(ErrInvalid, "the reason is one line of text")
	case strings.ContainsFunc(reason, isInvisible):
		return "", refuse(ErrInvalid, "the reason holds a character that is not seen and can change how the text reads: write it without")
	case utf8.RuneCountInString(reason) > reasonBound:
		return "", refuse(ErrInvalid, fmt.Sprintf("the reason is at most %d characters", reasonBound))
	}
	return reason, nil
}

// watch queues a job about a Flight for a time.
func (f *Flights) watch(ctx context.Context, u *work.Unit, kind string, fl uuid.UUID, at time.Time) error {
	if f.queue == nil {
		return nil // only where the server has no queue of jobs; the next start of the pipeline does it then (endOverdue)
	}
	_, err := f.queue.EnqueueFor(ctx, u, kind, flightJob{Flight: fl}, jobs.RunAt(at))
	return err
}

// openFlight reads and locks the Flight a job is about; ok is false when it was removed with its pipeline, or has ended.
func openFlight(ctx context.Context, u *work.Unit, raw []byte) (fl pipelinesdb.PipelinesFlight, ok bool, err error) {
	var in flightJob
	if err = json.Unmarshal(raw, &in); err != nil {
		return fl, false, fmt.Errorf("the payload of a job about a Flight: %w", err)
	}
	return lockOpen(ctx, u, in.Flight)
}

// lockOpen locks a Flight and says whether it is there and has not ended.
func lockOpen(ctx context.Context, u *work.Unit, id uuid.UUID) (fl pipelinesdb.PipelinesFlight, ok bool, err error) {
	fl, err = pipelinesdb.New(u.Tx()).LockFlight(ctx, pipelinesdb.LockFlightParams{OrgID: u.Organization(), ID: id})
	if tenancy.IsNoRows(err) {
		return fl, false, nil
	}
	return fl, err == nil && !flight.Status(fl.Status).Final(), err
}

// Deadline is the job of a Flight whose deadline came: a Flight that has not ended is canceled with the cause deadline. One that ended, or
// that is being stopped, is left as it is, and a job that comes before the time is queued for it again.
func (f *Flights) Deadline(ctx context.Context, u *work.Unit, raw []byte) error {
	fl, open, err := openFlight(ctx, u, raw)
	switch {
	case err != nil || !open || fl.IsCancelRequested:
		return err
	case u.Now().Before(fl.DeadlineAt):
		return f.watch(ctx, u, JobDeadline, fl.ID, fl.DeadlineAt)
	}
	return f.stop(ctx, u, fl, Cancel{Cause: CauseDeadline})
}

// CleanUp is the job of a canceled Flight whose clean-up has had its time: the steps of it that have not ended are stopped.
func (f *Flights) CleanUp(ctx context.Context, u *work.Unit, raw []byte) error {
	fl, open, err := openFlight(ctx, u, raw)
	if err != nil || !open || !fl.IsCancelRequested {
		return err
	}
	if fl.CleanUpEndsAt != nil && u.Now().Before(*fl.CleanUpEndsAt) {
		return f.watch(ctx, u, JobCleanUp, fl.ID, *fl.CleanUpEndsAt)
	}
	return f.stopRest(ctx, u, fl)
}

// needsCleanUp says whether a Flight that is to be canceled has a clean-up to run: a step that runs always and has not ended, after a Station
// began an attempt of this Flight. What was taken over from another Flight, that one cleaned up after.
func needsCleanUp(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (bool, error) {
	if fl.DefinitionID == nil {
		return false, nil
	}
	rows, err := pipelinesdb.New(u.Tx()).LatestAttempts(ctx, pipelinesdb.LatestAttemptsParams{OrgID: u.Organization(), FlightID: fl.ID})
	if err != nil {
		return false, err
	}
	def, err := definitionOf(ctx, u, *fl.DefinitionID)
	if err != nil {
		return false, err
	}
	always := map[string]bool{}
	for _, s := range def.Steps {
		always[s.Name] = s.After == definition.AfterAlways
	}
	began, open := false, false
	for _, r := range rows {
		began = began || r.TakenFrom == nil && (r.StartedAt != nil || r.Attempt > 1)
		open = open || always[r.Step] && !flight.StepStatus(r.Status).Final()
	}
	return began && open, nil
}

// cleansUp says whether a step of a canceled Flight is its clean-up and still has time.
func cleansUp(fl pipelinesdb.PipelinesFlight, step definition.Step, now time.Time) bool {
	return step.After == definition.AfterAlways && fl.CleanUpEndsAt != nil && now.Before(*fl.CleanUpEndsAt)
}

// cleanUpOf is the names of the steps that clean up a canceled Flight and still have time at now.
func cleanUpOf(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, now time.Time) (map[string]bool, error) {
	names := map[string]bool{}
	if fl.DefinitionID == nil {
		return names, nil
	}
	def, err := definitionOf(ctx, u, *fl.DefinitionID)
	if err != nil {
		return nil, err
	}
	for _, s := range def.Steps {
		names[s.Name] = cleansUp(fl, s, now)
	}
	return names, nil
}

// afterStop goes on with a canceled Flight once its Stations were told to stop their steps: it waits for them, or, when none was told, goes on
// with the clean-up and ends the Flight when there is none.
func (f *Flights) afterStop(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, stopping int) error {
	if stopping > 0 {
		return f.watch(ctx, u, JobSilent, fl.ID, u.Now().Add(silentAfter))
	}
	return f.settle(ctx, u, fl)
}

// Silent is the job of a canceled Flight some of whose steps ran: those that have not stopped by now are ended without their Station.
func (f *Flights) Silent(ctx context.Context, u *work.Unit, raw []byte) error {
	fl, open, err := openFlight(ctx, u, raw)
	if err != nil || !open || !fl.IsCancelRequested {
		return err
	}
	if fl.CancelRequestedAt != nil && u.Now().Before(fl.CancelRequestedAt.Add(silentAfter)) {
		return f.watch(ctx, u, JobSilent, fl.ID, fl.CancelRequestedAt.Add(silentAfter))
	}
	left, err := f.endSilent(ctx, u, fl)
	if err != nil || left.IsZero() {
		return err
	}
	// The end of the lease ends the wait, and so does a Station that answers again and still does not say that it stopped the step.
	if again := u.Now().Add(silentAfter); again.Before(left) {
		left = again
	}
	return f.watch(ctx, u, JobSilent, fl.ID, left)
}

// endOverdue cancels the Flights of a pipeline that are past their deadline and that no job ended: those that an earlier build started, which
// queued no job for it. It runs before the open Flights are counted, so that none of them holds a place for ever. A Flight that waits
// for older ones that ended, because its job was given up, gets another.
func (f *Flights) endOverdue(ctx context.Context, u *work.Unit, pipeline uuid.UUID) error {
	rows, err := pipelinesdb.New(u.Tx()).LockOverdueFlights(ctx, pipelinesdb.LockOverdueFlightsParams{OrgID: u.Organization(), PipelineID: pipeline, Now: u.Now(), Most: overdueBatch})
	if err != nil {
		return err
	}
	for _, fl := range rows {
		switch {
		case !fl.IsCancelRequested:
			err = f.stop(ctx, u, fl, Cancel{Cause: CauseDeadline})
		case fl.CancelRequestedAt == nil || !u.Now().Before(fl.CancelRequestedAt.Add(silentAfter)):
			_, err = f.endSilent(ctx, u, fl)
		}
		if err != nil {
			return err
		}
	}
	return f.wakeWaiting(ctx, u, pipeline)
}

// stop cancels an open Flight that was not canceled before, as the actor of the unit. What no Station works on ends now: the reading of the
// definition, and the steps that wait or that a Station claimed and did not begin. The Stations of the others are told to stop them. The
// caller holds the Flight's row lock, and takes it before the lock of any item, as every unit that needs both does.
func (f *Flights) stop(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, why Cancel) error {
	db, by := pipelinesdb.New(u.Tx()), u.Actor()
	if by.Kind == entry.ActorStation {
		by = entry.Actor{Kind: entry.ActorSystem} // the Station only brought what the module decided on, as the entry of this unit says
	}
	cleans, err := needsCleanUp(ctx, u, fl)
	if err != nil {
		return err
	}
	params := pipelinesdb.RequestCancelParams{OrgID: u.Organization(), ID: fl.ID, Now: u.Now(), ByKind: string(by.Kind), By: by.Ref, Cause: why.Cause}
	if cleans {
		until := u.Now().Add(cleanUpWithin)
		params.CleanUpEndsAt = &until
	}
	if why.Reason != "" {
		params.Reason = &why.Reason
	}
	if r := why.ReplacedBy; r != nil {
		params.ReplacedBy = &r.ID
	}
	fl, err = db.RequestCancel(ctx, params)
	if err != nil {
		return err
	}
	if fl.PlanItemID != nil && fl.DefinitionID == nil {
		if err = f.dropItem(ctx, u, *fl.PlanItemID); err != nil {
			return err
		}
	}
	stopping, cleaning, err := f.stopSteps(ctx, u, fl)
	if err != nil {
		return err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindCancelRequested, Target: flightTarget(fl.ID), Facts: map[string]any{
		"flight": fl.ID, "cause": why.Cause, "reason_given": why.Reason != "", "stopping": int64(stopping),
	}}); err != nil {
		return err
	}
	if cleaning {
		if err = f.watch(ctx, u, JobCleanUp, fl.ID, *fl.CleanUpEndsAt); err != nil {
			return err
		}
	}
	return f.afterStop(ctx, u, fl, stopping)
}

// stopSteps tells the Station of each step that runs to stop it, ends the other steps that have not ended, and says how many were told. The
// clean-up is left alone while it has time, and cleaning says there is some.
func (f *Flights) stopSteps(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (stopping int, cleaning bool, err error) {
	rows, keep, err := openSteps(ctx, u, fl, u.Now())
	if err != nil {
		return 0, false, err
	}
	for _, r := range rows {
		told, err := f.tellToStop(ctx, u, r)
		if err != nil {
			return 0, false, err
		}
		if told {
			stopping++
			continue
		}
		if err = f.cancelStep(ctx, u, fl, r, "", time.Time{}); err != nil {
			return 0, false, err
		}
	}
	return stopping, keep > 0, nil
}

// openSteps is the attempts of a canceled Flight that have not ended, without those of the clean-up that still has time at now, which kept counts.
func openSteps(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, now time.Time) (open []pipelinesdb.PipelinesStepAttempt, kept int, err error) {
	rows, err := pipelinesdb.New(u.Tx()).LatestAttempts(ctx, pipelinesdb.LatestAttemptsParams{OrgID: u.Organization(), FlightID: fl.ID})
	if err != nil {
		return nil, 0, err
	}
	cleanUp, err := cleanUpOf(ctx, u, fl, now)
	for _, r := range rows {
		switch {
		case flight.StepStatus(r.Status).Final():
		case cleanUp[r.Step]:
			kept++
		default:
			open = append(open, r)
		}
	}
	return open, kept, err
}

// tellToStop asks the Station that runs an attempt to stop it; false when none does.
func (f *Flights) tellToStop(ctx context.Context, u *work.Unit, r pipelinesdb.PipelinesStepAttempt) (bool, error) {
	if r.ItemID == nil || flight.StepStatus(r.Status) != flight.StepRunning {
		return false, nil
	}
	if f.units == nil {
		return false, ErrNoQueue
	}
	told, err := f.units.StopIn(ctx, u, *r.ItemID)
	if errors.Is(err, stations.ErrNotFound) {
		return false, nil
	}
	return told, err
}

// endSilent ends the steps of a canceled Flight that their Stations did not end in time. A Station that answers and does not end its step is
// refused from now on, which has it end the step by force. One that does not answer cannot be told, and runs the step until its lease ends: the
// step is left as it is until then, so that nothing which waits for the Flight runs beside it. The clean-up is left alone until its Stations
// too have had the time to stop it, and goes on when it was waiting for what ended here. left is when the first of those leases ends, zero when
// none is left.
func (f *Flights) endSilent(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (left time.Time, err error) {
	rows, cleaning, err := openSteps(ctx, u, fl, u.Now().Add(-silentAfter))
	if err != nil {
		return left, err
	}
	kept, err := f.keptBy(ctx, u, rows)
	if err != nil {
		return left, err
	}
	var last time.Time
	for _, r := range rows {
		k := kept[r.ID]
		if k.Silent && k.Until.After(u.Now()) {
			if left.IsZero() || k.Until.Before(left) {
				left = k.Until
			}
			if k.Until.After(last) {
				last = k.Until
			}
			continue
		}
		if err = f.cancelStep(ctx, u, fl, r, CauseStationSilent, k.Until); err != nil {
			return left, err
		}
	}
	if cleaning > 0 && !last.IsZero() {
		if fl, err = holdCleanUp(ctx, u, fl, last.Add(cleanUpWithin)); err != nil {
			return left, err
		}
	}
	return left, f.settle(ctx, u, fl)
}

// KindCleanUpHeld is the entry of a canceled Flight whose clean-up waits for a Station that does not answer.
const KindCleanUpHeld entry.Kind = "pipelines.clean_up_held"

// holdCleanUp gives the clean-up of a canceled Flight until a later time: it cannot begin while a Station may still run what is before it, so its
// time counts from the end of that. A Flight that has the time already is left as it is, and so is one whose clean-up has had its time or was stopped
// by a person: it gets no new time.
func holdCleanUp(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, until time.Time) (pipelinesdb.PipelinesFlight, error) {
	if fl.CleanUpEndsAt == nil || !u.Now().Before(*fl.CleanUpEndsAt) || !fl.CleanUpEndsAt.Before(until) {
		return fl, nil
	}
	moved, err := pipelinesdb.New(u.Tx()).MoveCleanUp(ctx, pipelinesdb.MoveCleanUpParams{OrgID: u.Organization(), ID: fl.ID, Until: until})
	if err != nil {
		return fl, err
	}
	return moved, u.Record(ctx, entry.Entry{Kind: KindCleanUpHeld, Target: flightTarget(fl.ID), Facts: map[string]any{"flight": fl.ID, "until": until.UTC().Format(time.RFC3339)}})
}

// KindStopForced is the entry of a canceled Flight that a person ended although a Station that did not answer may still run a step of it.
const KindStopForced entry.Kind = "pipelines.flight_stop_forced"

// Force ends the steps of a canceled Flight whose Stations do not answer, for whoever knows that the machine is gone: a person, or a program that may cancel. The steps may still
// run there: the entry says so and until when, and the same step is not run again in a repeat of the Flight before. A Flight that nobody
// canceled, and one whose Stations answer and that has no clean-up left, are refused: the first cancel is what says that something still runs. The
// clean-up is stopped with it.
func (f *Flights) Force(ctx context.Context, u *work.Unit, id uuid.UUID) (Flight, error) {
	fl, err := pipelinesdb.New(u.Tx()).LockFlight(ctx, pipelinesdb.LockFlightParams{OrgID: u.Organization(), ID: id})
	if err != nil {
		return Flight{}, notFound(err)
	}
	switch s := flight.Status(fl.Status); {
	case s.Final():
		return Flight{}, refuse(ErrEnded, fmt.Sprintf("Flight %d has ended already: it %s", fl.Number, endedAs(s)))
	case !fl.IsCancelRequested:
		return Flight{}, refuse(ErrEnded, fmt.Sprintf("Flight %d was not canceled: cancel it first, and use force only when a Station does not answer", fl.Number))
	}
	ended, until, err := f.endUnanswered(ctx, u, fl)
	if err != nil {
		return Flight{}, err
	}
	fl, stopped, err := endCleanUp(ctx, u, fl)
	if err != nil {
		return Flight{}, err
	}
	if ended == 0 && !stopped {
		return Flight{}, refuse(ErrEnded, fmt.Sprintf("the Stations of Flight %d answer and are ending its steps: there is nothing to force", fl.Number))
	}
	if ended > 0 {
		if err = u.Record(ctx, entry.Entry{Kind: KindStopForced, Target: flightTarget(fl.ID), Facts: map[string]any{"flight": fl.ID, "steps": ended, "may_run_until": until.UTC().Format(time.RFC3339)}}); err != nil {
			return Flight{}, err
		}
	}
	if stopped {
		err = f.stopRest(ctx, u, fl)
	} else {
		err = f.settle(ctx, u, fl)
	}
	if err != nil {
		return Flight{}, err
	}
	return f.GetFlight(ctx, u, id)
}

// endUnanswered ends the steps whose Stations do not answer. It says how many, and until when the last of them may still run there.
func (f *Flights) endUnanswered(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (ended int64, until time.Time, err error) {
	rows, err := pipelinesdb.New(u.Tx()).LatestAttempts(ctx, pipelinesdb.LatestAttemptsParams{OrgID: u.Organization(), FlightID: fl.ID})
	if err != nil {
		return 0, until, err
	}
	kept, err := f.keptBy(ctx, u, rows)
	if err != nil {
		return 0, until, err
	}
	for _, r := range rows {
		k, runs := kept[r.ID]
		if !runs || !k.Silent {
			continue
		}
		if err = f.cancelStep(ctx, u, fl, r, CauseStationSilent, k.Until); err != nil {
			return 0, until, err
		}
		if ended++; k.Until.After(until) {
			until = k.Until
		}
	}
	return ended, until, nil
}

// settle goes on with a canceled Flight: with the clean-up when what is before it has ended, and to its end once every step of it has.
func (f *Flights) settle(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) error {
	if fl.DefinitionID == nil {
		return f.finishWhenDone(ctx, u, fl, nil)
	}
	def, err := definitionOf(ctx, u, *fl.DefinitionID)
	if err != nil {
		return err
	}
	pr, err := pipelinesdb.New(u.Tx()).GetPipelineByID(ctx, pipelinesdb.GetPipelineByIDParams{OrgID: u.Organization(), ID: fl.PipelineID})
	if err != nil {
		return fmt.Errorf("the pipeline of a Flight: %w", err)
	}
	return f.advance(ctx, u, fl, pr, def)
}

// cancelStep ends an attempt that has not ended as canceled, and lets go of what a Station wrote for it. why is the cause the attempt keeps
// when it was ended without its Station, and until is when that Station's lease ends; the entry of one that keeps none says what the cancel was for.
func (f *Flights) cancelStep(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, r pipelinesdb.PipelinesStepAttempt, why string, until time.Time) error {
	params := pipelinesdb.CancelStepAttemptParams{OrgID: u.Organization(), ID: r.ID, MayRunUntil: later(until, u.Now())}
	cause := deref(fl.CancelCause)
	if why != "" {
		params.Cause, cause = &why, why
	}
	if n, err := pipelinesdb.New(u.Tx()).CancelStepAttempt(ctx, params); err != nil || n == 0 {
		return err // it had ended
	}
	if r.ItemID != nil {
		if err := errors.Join(f.dropItem(ctx, u, *r.ItemID), f.keepLost(ctx, u, stepOf{attempt: r, flight: fl})); err != nil {
			return err
		}
	}
	return recordStep(ctx, u, fl, r, flight.StepCanceled, cause, false)
}

// dropItem takes an item out of the Stations' queue. One that ended, or that was removed since, is left.
func (f *Flights) dropItem(ctx context.Context, u *work.Unit, item uuid.UUID) error {
	if f.units == nil {
		return ErrNoQueue
	}
	if _, err := f.units.CancelIn(ctx, u, item); err != nil && !errors.Is(err, stations.ErrNotFound) {
		return err
	}
	return nil
}
