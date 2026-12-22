package pipelines_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// runDeadlines runs the deadline jobs that were queued so far, each in a unit of its own, and forgets them.
func (w *flightWorld) runDeadlines(t *testing.T) {
	t.Helper()
	due := w.queued.deadlines
	w.queued.deadlines = nil
	for _, j := range due {
		if err := w.units.Do(actortest.Job(t.Context(), j.kind, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
			return w.flights.Deadline(ctx, u, j.payload)
		}); err != nil {
			t.Fatalf("the job of a deadline: %v", err)
		}
	}
}

// wantCanceled checks that a Flight ended canceled for the cause, once, and that each of its steps has the status given.
func (w *flightWorld) wantCanceled(t *testing.T, id uuid.UUID, cause string, steps map[string]flight.StepStatus) {
	t.Helper()
	if f := w.flightOf(t, id); f.Status != flight.Canceled || f.Cause != cause || f.FinishedAt == nil || f.WaitReason != "" {
		t.Errorf("the Flight: %s, cause %q, finished %v, waits for %q", f.Status, f.Cause, f.FinishedAt, f.WaitReason)
	}
	for name, s := range w.stepsOf(t, id) {
		if s.Status != steps[name] {
			t.Errorf("the step %s is %s, want %q", name, s.Status, steps[name])
		}
	}
	if n := len(w.entriesOf(pipelines.KindFlightFinished)); n != 1 {
		t.Errorf("%d entries say that the Flight ended, want 1", n)
	}
}

// A Flight that has not ended at its deadline is canceled with its steps: what ran, what waited for a Station and what waited for another
// step. The Station that ran a step is refused from then on, and nothing of the Flight is left for a Station to take. Before the time, and
// for a Flight that ended, the job changes nothing.
func TestAFlightIsCanceledAtItsDeadline(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", diamond)
	h := w.take(t)
	if len(w.queued.deadlines) != 1 || w.queued.deadlines[0].options != 1 {
		t.Fatalf("the start queued %+v, want one job for the time of the deadline", w.queued.deadlines)
	}
	w.clk.Advance(24*time.Hour - time.Second)
	w.runDeadlines(t)
	if got := w.flightOf(t, f.ID); got.Status != flight.Running || len(w.queued.deadlines) != 1 {
		t.Fatalf("a job before the time left the Flight %s and queued %d jobs, want running and one for the time", got.Status, len(w.queued.deadlines))
	}
	w.clk.Advance(time.Second)
	w.runDeadlines(t)
	all := map[string]flight.StepStatus{"a": flight.StepCanceled, "b": flight.StepCanceled, "c": flight.StepCanceled}
	w.wantCanceled(t, f.ID, pipelines.CauseDeadline, all)
	if _, err := w.endStep(t, h, okResult(h)); !errors.Is(err, stations.ErrFence) {
		t.Errorf("the report of the step that ran: %v, want a refusal", err)
	}
	w.wantNothingToClaim(t)
	if n := len(w.entriesOf(pipelines.KindStepFinished)); n != 3 {
		t.Errorf("%d entries say that a step ended, want 3", n)
	}

	w.mustStart(t, w.a, "payments", "")
	w.runDeadlines(t) // it is not due
	w.clk.Advance(24 * time.Hour)
	w.runDeadlines(t)
	w.queued.deadlines = append(w.queued.deadlines, queuedJob{pipelines.JobDeadline, []byte(`{"flight":"` + f.ID.String() + `"}`), 1})
	w.runDeadlines(t)
	if n := len(w.entriesOf(pipelines.KindFlightFinished)); n != 2 {
		t.Errorf("%d entries of an end after the deadline of two Flights, one of them twice, want 2", n)
	}
}

// wantNothingToClaim checks that no item is left for the Station to take.
func (w *flightWorld) wantNothingToClaim(t *testing.T) {
	t.Helper()
	w.fix.Claim2(t, w.station)
}

// A Flight whose definition no Station has read is canceled at its deadline too, and its item leaves the queue. A Station that holds the
// item by then is refused the work and the report.
func TestAFlightThatWaitsForItsDefinitionIsCanceledAtItsDeadline(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	w.clk.Advance(24 * time.Hour)
	w.runDeadlines(t)
	w.wantCanceled(t, f.ID, pipelines.CauseDeadline, nil)
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.HeldPlan(ctx, u, item, fence)
		return err
	}); !errors.Is(err, stations.ErrFence) {
		t.Errorf("the work of a canceled Flight: %v, want a refusal", err)
	}
	if _, err := w.report(t, item, readResult(fence, chain)); !errors.Is(err, stations.ErrFence) {
		t.Errorf("the report of its definition: %v, want a refusal", err)
	}
	w.wantNothingToClaim(t)
}

// A Flight past its deadline that no job ended holds no place among the open Flights: the next start of its pipeline ends it.
func TestAStartEndsTheFlightsThatArePastTheirDeadline(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	old := w.mustStart(t, w.a, "payments", "")
	w.clk.Advance(23 * time.Hour)
	young := w.mustStart(t, w.a, "payments", "")
	w.clk.Advance(2 * time.Hour)
	w.mustStart(t, w.a, "payments", "")
	if got := w.flightOf(t, young.ID); got.Status != flight.Queued {
		t.Errorf("a Flight within its deadline is %s", got.Status)
	}
	w.wantCanceled(t, old.ID, pipelines.CauseDeadline, nil)
}
