package pipelines

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

// JobDeadline is the job that cancels a Flight that has not ended when its deadline comes. It is queued with the Flight, for that time.
const JobDeadline = "pipelines.flight_deadline"

// CauseDeadline is the cause of a Flight that was canceled because it had not ended at its deadline.
const CauseDeadline = "deadline"

// overdueBatch is how many Flights past their deadline a start ends on its way (endOverdue).
const overdueBatch = 10

// deadlineJob is the payload of JobDeadline.
type deadlineJob struct {
	Flight uuid.UUID `json:"flight"`
}

// watchDeadline queues the job that ends a Flight at its deadline.
func (f *Flights) watchDeadline(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight) error {
	if f.queue == nil {
		return nil // only where the server has no queue of jobs; the next start of the pipeline ends the Flight then (endOverdue)
	}
	_, err := f.queue.EnqueueFor(ctx, u, JobDeadline, deadlineJob{Flight: fl.ID}, jobs.RunAt(fl.DeadlineAt))
	return err
}

// Deadline is the job of a Flight whose deadline came: a Flight that has not ended is canceled with the cause deadline. One that ended is
// left as it is, and a job that comes before the time is queued for it again.
func (f *Flights) Deadline(ctx context.Context, u *work.Unit, raw []byte) error {
	var in deadlineJob
	if err := json.Unmarshal(raw, &in); err != nil {
		return fmt.Errorf("the payload of a deadline: %w", err)
	}
	fl, err := pipelinesdb.New(u.Tx()).LockFlight(ctx, pipelinesdb.LockFlightParams{OrgID: u.Organization(), ID: in.Flight})
	if err = notFound(err); errors.Is(err, ErrNoFlight) {
		return nil // removed with its pipeline
	}
	switch {
	case err != nil:
		return err
	case flight.Status(fl.Status).Final():
		return nil
	case u.Now().Before(fl.DeadlineAt):
		return f.watchDeadline(ctx, u, fl)
	}
	return f.cancelNow(ctx, u, fl, CauseDeadline)
}

// endOverdue ends the Flights of a pipeline that are past their deadline and that no job ended: those that an earlier build started, which
// queued no job for it. It runs before the open Flights are counted, so that none of them holds a place for ever.
func (f *Flights) endOverdue(ctx context.Context, u *work.Unit, pipeline uuid.UUID) error {
	rows, err := pipelinesdb.New(u.Tx()).LockOverdueFlights(ctx, pipelinesdb.LockOverdueFlightsParams{OrgID: u.Organization(), PipelineID: pipeline, Now: u.Now(), Most: overdueBatch})
	if err != nil {
		return err
	}
	for _, fl := range rows {
		if err = f.cancelNow(ctx, u, fl, CauseDeadline); err != nil {
			return err
		}
	}
	return nil
}

// cancelNow ends an open Flight as canceled with everything in it: its work is taken out of the Stations' queue, and a Station that holds
// some of it is refused from then on, which makes it stop. The caller holds the Flight's row lock, and takes it before the lock of any
// item, as every unit that needs both does.
func (f *Flights) cancelNow(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, cause string) error {
	if fl.PlanItemID != nil && fl.DefinitionID == nil {
		if err := f.dropItem(ctx, u, *fl.PlanItemID); err != nil {
			return err
		}
	}
	rows, err := pipelinesdb.New(u.Tx()).LatestAttempts(ctx, pipelinesdb.LatestAttemptsParams{OrgID: u.Organization(), FlightID: fl.ID})
	if err != nil {
		return err
	}
	for _, r := range rows {
		if flight.StepStatus(r.Status).Final() {
			continue
		}
		if err = f.cancelStep(ctx, u, fl, r, cause); err != nil {
			return err
		}
	}
	return endFlight(ctx, u, fl, flight.Canceled, cause, nil, "", "")
}

// cancelStep ends an attempt that has not ended as canceled, and lets go of what a Station wrote for it.
func (f *Flights) cancelStep(ctx context.Context, u *work.Unit, fl pipelinesdb.PipelinesFlight, r pipelinesdb.PipelinesStepAttempt, cause string) error {
	if _, err := pipelinesdb.New(u.Tx()).CancelStepAttempt(ctx, pipelinesdb.CancelStepAttemptParams{OrgID: u.Organization(), ID: r.ID}); err != nil {
		return err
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
