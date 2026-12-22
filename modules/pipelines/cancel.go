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
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// A Flight is canceled in two steps. In the unit that asks for it, everything that no Station works on ends at once, and the Station of each
// step that runs is told to stop it. The Flight stays open, and shows as stopping, until each of those Stations has said that its step
// stopped, so what a step did until then is in its log and nobody reads "canceled" while something still runs. A Station that says nothing
// is given silentAfter; its steps are then ended without it. A person, a deadline and a newer push cancel by this one way.

// JobDeadline is the job that cancels a Flight that has not ended when its deadline comes. It is queued with the Flight, for that time.
// JobSilent is the job that ends the steps of a canceled Flight whose Stations did not say that they stopped.
const (
	JobDeadline = "pipelines.flight_deadline"
	JobSilent   = "pipelines.flight_stop_silent"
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

// silentAfter is how long a Station has to stop a step and to send its log and artifacts. It hears of the stop within the time between two
// renewals (stations.Limits.RenewEvery) and gives the step ten seconds to end by itself; the rest is for the sending.
const silentAfter = 2 * time.Minute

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
}

func cancelOf(r pipelinesdb.PipelinesFlight) *Cancel {
	if !r.IsCancelRequested {
		return nil
	}
	out := &Cancel{At: r.CancelRequestedAt, ByKind: entry.ActorKind(deref(r.CancelRequestedByKind)), By: deref2(r.CancelRequestedBy), Cause: deref(r.CancelCause), Reason: deref(r.CancelReason)}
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

// Cancel cancels a Flight for the actor of the unit, with a reason in their words or none. A Flight that was canceled before is answered as
// it is: who canceled it first, and why, stays. One that ended is ErrEnded, which says how.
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
		return f.GetFlight(ctx, u, id)
	}
	if s := flight.Status(fl.Status); s.Final() {
		return Flight{}, refuse(ErrEnded, fmt.Sprintf("Flight %d has ended already: it %s", fl.Number, endedAs(s)))
	}
	if err = f.stop(ctx, u, fl, Cancel{Cause: CauseCanceled, Reason: reason}); err != nil {
		return Flight{}, err
	}
	return f.GetFlight(ctx, u, id)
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

// Silent is the job of a canceled Flight some of whose steps ran: those that have not stopped by now are ended without their Station.
func (f *Flights) Silent(ctx context.Context, u *work.Unit, raw []byte) error {
	fl, open, err := openFlight(ctx, u, raw)
	if err != nil || !open || !fl.IsCancelRequested {
		return err
	}
	if fl.CancelRequestedAt != nil && u.Now().Before(fl.CancelRequestedAt.Add(silentAfter)) {
		return f.watch(ctx, u, JobSilent, fl.ID, fl.CancelRequestedAt.Add(silentAfter))
	}
	return f.endSilent(ctx, u, fl)
}

// endOverdue cancels the Flights of a pipeline that are past their deadline and that no job ended: those that an earlier build started, which
// queued no job for it. It runs before the open Flights are counted, so that none of them holds a place for ever.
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
			err = f.endSilent(ctx, u, fl)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

// stop cancels an open Flight that was not canceled before, as the actor of the unit. What no Station works on ends now: the reading of the
// definition, and the steps that wait or that a Station claimed and did not begin. The Stations of the others are told to stop them. The
// caller holds the Flight's row lock, and takes it before the lock of any item, as every unit that needs both does.
func (f *Flights) stop(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, why Cancel) error {
	db, by := pipelinesdb.New(u.Tx()), u.Actor()
	params := pipelinesdb.RequestCancelParams{OrgID: u.Organization(), ID: fl.ID, Now: u.Now(), ByKind: string(by.Kind), By: by.Ref, Cause: why.Cause}
	if why.Reason != "" {
		params.Reason = &why.Reason
	}
	if r := why.ReplacedBy; r != nil {
		params.ReplacedBy = &r.ID
	}
	fl, err := db.RequestCancel(ctx, params)
	if err != nil {
		return err
	}
	if fl.PlanItemID != nil && fl.DefinitionID == nil {
		if err = f.dropItem(ctx, u, *fl.PlanItemID); err != nil {
			return err
		}
	}
	stopping, err := f.stopSteps(ctx, u, fl)
	if err != nil {
		return err
	}
	if err = u.Record(ctx, entry.Entry{Kind: KindCancelRequested, Target: flightTarget(fl.ID), Facts: map[string]any{
		"flight": fl.ID, "cause": why.Cause, "reason_given": why.Reason != "", "stopping": int64(stopping),
	}}); err != nil {
		return err
	}
	if stopping > 0 {
		return f.watch(ctx, u, JobSilent, fl.ID, u.Now().Add(silentAfter))
	}
	return f.settle(ctx, u, fl)
}

// stopSteps tells the Station of each step that runs to stop it, ends the other steps that have not ended, and says how many were told.
func (f *Flights) stopSteps(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) (stopping int, err error) {
	rows, err := pipelinesdb.New(u.Tx()).LatestAttempts(ctx, pipelinesdb.LatestAttemptsParams{OrgID: u.Organization(), FlightID: fl.ID})
	if err != nil {
		return 0, err
	}
	for _, r := range rows {
		if flight.StepStatus(r.Status).Final() {
			continue
		}
		told, err := f.tellToStop(ctx, u, r)
		if err != nil {
			return 0, err
		}
		if told {
			stopping++
			continue
		}
		if err = f.cancelStep(ctx, u, fl, r, ""); err != nil {
			return 0, err
		}
	}
	return stopping, nil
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

// endSilent ends what is left of a canceled Flight without its Stations, which are refused from then on.
func (f *Flights) endSilent(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) error {
	rows, err := pipelinesdb.New(u.Tx()).LatestAttempts(ctx, pipelinesdb.LatestAttemptsParams{OrgID: u.Organization(), FlightID: fl.ID})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if flight.StepStatus(r.Status).Final() {
			continue
		}
		if err = f.cancelStep(ctx, u, fl, r, CauseStationSilent); err != nil {
			return err
		}
	}
	return f.settle(ctx, u, fl)
}

// settle ends a canceled Flight if every step of it has ended.
func (f *Flights) settle(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) error {
	rows, err := pipelinesdb.New(u.Tx()).LatestAttempts(ctx, pipelinesdb.LatestAttemptsParams{OrgID: u.Organization(), FlightID: fl.ID})
	if err != nil {
		return err
	}
	status := make(map[string]flight.StepStatus, len(rows))
	for _, r := range rows {
		status[r.Step] = flight.StepStatus(r.Status)
	}
	return f.finishWhenDone(ctx, u, fl, rows, status)
}

// cancelStep ends an attempt that has not ended as canceled, and lets go of what a Station wrote for it. why is the cause the attempt keeps
// when it was ended without its Station; the entry of one that keeps none says what the cancel was for.
func (f *Flights) cancelStep(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, r pipelinesdb.PipelinesStepAttempt, why string) error {
	params := pipelinesdb.CancelStepAttemptParams{OrgID: u.Organization(), ID: r.ID}
	cause := deref(fl.CancelCause)
	if why != "" {
		params.Cause, cause = &why, why
	}
	if n, err := pipelinesdb.New(u.Tx()).CancelStepAttempt(ctx, params); err != nil || n == 0 {
		return err // it had ended
	}
	if r.ItemID != nil {
		if err := errors.Join(f.dropItem(ctx, u, *r.ItemID), f.letGoOf(ctx, u, *r.ItemID)); err != nil {
			return err
		}
	}
	return recordStep(ctx, u, fl, r, flight.StepCanceled, cause)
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
