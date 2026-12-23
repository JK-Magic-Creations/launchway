package pipelines_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// runDeadlines runs the deadline jobs that were queued so far, each in a unit of its own, and forgets them.
func (w *flightWorld) runDeadlines(t *testing.T) {
	t.Helper()
	due := w.queued.deadlines
	w.queued.deadlines = nil
	w.runJobs(t, due, w.flights.Deadline)
}

// runSilent is runDeadlines for the jobs that end what a Station did not stop.
func (w *flightWorld) runSilent(t *testing.T) {
	t.Helper()
	due := w.queued.silent
	w.queued.silent = nil
	w.runJobs(t, due, w.flights.Silent)
}

func (w *flightWorld) runJobs(t *testing.T, due []queuedJob, run func(context.Context, *work.Unit, []byte) error) {
	t.Helper()
	for _, j := range due {
		if err := w.units.Do(actortest.Job(t.Context(), j.kind, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
			return run(ctx, u, j.payload)
		}); err != nil {
			t.Fatalf("the job %s: %v", j.kind, err)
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

// A Flight that has not ended at its deadline is canceled with its steps: what waited for a Station or for another step at once, and what ran
// when its Station says that it stopped. Nothing of the Flight is left for a Station to take. Before the time, and for a Flight that ended,
// the job changes nothing.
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
	w.wantStopping(t, f.ID, map[string]flight.StepStatus{"a": flight.StepRunning, "b": flight.StepCanceled, "c": flight.StepCanceled})
	w.wantNothingToClaim(t)
	w.mustEnd(t, h, stoppedResult(h))
	w.wantCanceled(t, f.ID, pipelines.CauseDeadline, allCanceled)
	if c := w.flightOf(t, f.ID).Cancel; c == nil || c.ByKind != entry.ActorSystem || c.Cause != pipelines.CauseDeadline || c.At == nil || c.Reason != "" {
		t.Errorf("who canceled it: %+v, want the system, for the deadline", c)
	}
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
	w.fix.NothingQueued(t, w.station)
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

var allCanceled = map[string]flight.StepStatus{"a": flight.StepCanceled, "b": flight.StepCanceled, "c": flight.StepCanceled}

// stoppedResult is what a Station reports of a step it was told to stop.
func stoppedResult(h held) pipelines.StepResult {
	return pipelines.StepResult{Fence: h.fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeCanceled, ImageDigest: testDigest}
}

func (w *flightWorld) cancel(t *testing.T, by uuid.UUID, id uuid.UUID, reason string) (pipelines.Flight, error) {
	t.Helper()
	var f pipelines.Flight
	err := w.units.Do(actortest.User(t.Context(), by, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) (err error) {
		f, err = w.flights.Cancel(ctx, u, id, reason)
		return err
	})
	return f, err
}

func (w *flightWorld) mustCancel(t *testing.T, id uuid.UUID, reason string) pipelines.Flight {
	t.Helper()
	f, err := w.cancel(t, person, id, reason)
	if err != nil {
		t.Fatalf("the cancel: %v", err)
	}
	return f
}

// wantStopping checks that a canceled Flight is open and stopping, that its steps have the statuses given, and that those which run, and no
// others, are shown as stopping.
func (w *flightWorld) wantStopping(t *testing.T, id uuid.UUID, steps map[string]flight.StepStatus) {
	t.Helper()
	if f := w.flightOf(t, id); f.Status != flight.Running || !f.Stopping() || f.FinishedAt != nil {
		t.Errorf("the Flight is %s, stopping %v, finished %v, want one that is stopping", f.Status, f.Stopping(), f.FinishedAt)
	}
	for name, s := range w.stepsOf(t, id) {
		if s.Status != steps[name] || s.Stopping != (s.Status == flight.StepRunning) {
			t.Errorf("the step %s is %s, stopping %v, want %s", name, s.Status, s.Stopping, steps[name])
		}
	}
}

// leaseStops says whether the Station hears at its next renewal that a step it holds was stopped.
func (w *flightWorld) leaseStops(t *testing.T, h held) bool {
	t.Helper()
	return w.fix.Renew(t, w.station, h.item, h.fence).Stop
}

// A cancel ends at once what no Station works on, and has the Stations of the steps that run stop them. The Flight is stopping until the last
// of them says so, and then canceled, with who canceled it, when and why.
func TestACancelStopsWhatRunsAndEndsTheRestAtOnce(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", diamond)
	a, b := w.take(t), w.take(t)
	if w.leaseStops(t, a) {
		t.Fatal("a step of a Flight nobody canceled is told to stop")
	}
	got := w.mustCancel(t, f.ID, "  The change was withdrawn. ")
	if c := got.Cancel; c == nil || c.By != person || c.ByKind != entry.ActorPerson || c.Cause != pipelines.CauseCanceled || c.Reason != "The change was withdrawn." || c.At == nil {
		t.Errorf("who canceled the Flight, and why: %+v", c)
	}
	w.wantStopping(t, f.ID, map[string]flight.StepStatus{"a": flight.StepRunning, "b": flight.StepRunning, "c": flight.StepCanceled})
	if !w.leaseStops(t, a) || !w.leaseStops(t, b) {
		t.Error("the Station of a step that runs does not hear of the stop when it renews its lease")
	}
	w.mustEnd(t, a, stoppedResult(a))
	w.wantStopping(t, f.ID, map[string]flight.StepStatus{"a": flight.StepCanceled, "b": flight.StepRunning, "c": flight.StepCanceled})
	w.mustEnd(t, b, stoppedResult(b))
	w.wantCanceled(t, f.ID, pipelines.CauseCanceled, allCanceled)
	w.wantNothingToClaim(t)
	rows := w.entriesOf(pipelines.KindCancelRequested)
	if len(rows) != 1 || rows[0].Actor.Ref != person || strings.Contains(string(rows[0].Facts), "withdrawn") || !strings.Contains(string(rows[0].Facts), `"reason_given":true`) || !strings.Contains(string(rows[0].Facts), `"stopping":2`) {
		t.Errorf("the entries of the cancel: %+v, want one by the person that says a reason was given and not which", rows)
	}
}

// A Flight none of whose steps runs is canceled in the same unit: one whose definition nobody has read, and one whose steps wait or were
// claimed and not begun.
func TestACancelOfAFlightThatRunsNothingEndsIt(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	if got := w.mustCancel(t, f.ID, ""); got.Status != flight.Canceled || got.Stopping() || got.Cancel.Reason != "" {
		t.Errorf("a Flight without steps is %s, stopping %v", got.Status, got.Stopping())
	}
	if _, err := w.report(t, item, readResult(fence, chain)); !errors.Is(err, stations.ErrFence) {
		t.Errorf("the report of its definition: %v, want a refusal", err)
	}
	g := w.planFlight(t, "orders", diamond)
	claimed, at := w.fix.ClaimQueued(t, w.station)
	if got := w.mustCancel(t, g.ID, ""); got.Status != flight.Canceled {
		t.Errorf("a Flight whose step was claimed and not begun is %s", got.Status)
	}
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.HeldStep(ctx, u, claimed, at)
		return err
	}); !errors.Is(err, stations.ErrFence) {
		t.Errorf("the read of a step of a canceled Flight: %v, want a refusal", err)
	}
	w.wantNothingToClaim(t)
	if len(w.queued.silent) != 0 {
		t.Error("a job waits for Stations that have nothing to stop")
	}
}

// The first cancel stands: a second one is answered with the Flight as it is and changes nothing, while it is stopping and after. A Flight
// that ended by itself is refused, and the refusal says how it ended.
func TestTheFirstCancelStandsAndAnEndedFlightIsRefused(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", diamond)
	h := w.take(t)
	w.mustCancel(t, f.ID, "first")
	for _, end := range []func(){func() {}, func() { w.mustEnd(t, h, stoppedResult(h)) }} {
		end()
		got, err := w.cancel(t, uuid.New(), f.ID, "second")
		if err != nil || got.Cancel.By != person || got.Cancel.Reason != "first" {
			t.Errorf("a second cancel: %v, %+v", err, got.Cancel)
		}
	}
	if n := len(w.entriesOf(pipelines.KindCancelRequested)); n != 1 {
		t.Errorf("%d entries of a cancel, want 1", n)
	}
	g := w.planFlight(t, "orders", head+"  a: {run: make a}\n")
	h = w.take(t)
	w.mustEnd(t, h, okResult(h))
	if _, err := w.cancel(t, person, g.ID, ""); !errors.Is(err, pipelines.ErrEnded) || !strings.Contains(refusal(err), "succeeded") {
		t.Errorf("a cancel of a Flight that succeeded: %v", err)
	}
	if _, err := w.cancel(t, person, uuid.New(), ""); !errors.Is(err, pipelines.ErrNoFlight) {
		t.Errorf("a cancel of no Flight: %v", err)
	}
}

func refusal(err error) string {
	if r := (*pipelines.Refusal)(nil); errors.As(err, &r) {
		return r.Detail
	}
	return ""
}

// The reason is one line of text of at most two hundred characters, whatever the alphabet.
func TestTheReasonOfACancelIsOneShortLine(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", diamond)
	for _, bad := range []string{"two\nlines", "a bell\a", strings.Repeat("é", 201), "\xff", "no\u202elonger", "no\u200blonger", "no\u2028longer"} {
		if _, err := w.cancel(t, person, f.ID, bad); !errors.Is(err, pipelines.ErrInvalid) {
			t.Errorf("the reason %q: %v, want a refusal", bad, err)
		}
	}
	if got := w.mustCancel(t, f.ID, strings.Repeat("é", 200)); len([]rune(got.Cancel.Reason)) != 200 {
		t.Errorf("a reason of 200 characters is kept as %q", got.Cancel.Reason)
	}
}

// A step that ends by itself while the Flight is being stopped keeps its result, and nothing starts after it. The Flight is canceled when the
// cancel ended any step, also beside one that failed; when it ended none, the Flight ends as its steps did.
func TestAStepThatEndsBeforeItIsStoppedKeepsItsResult(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", diamond)
	a, b := w.take(t), w.take(t)
	w.mustCancel(t, f.ID, "")
	w.mustEnd(t, a, okResult(a))
	w.mustEnd(t, b, failResult(b, pipelines.CodeScriptExit))
	w.wantCanceled(t, f.ID, pipelines.CauseCanceled, map[string]flight.StepStatus{"a": flight.StepSucceeded, "b": flight.StepFailed, "c": flight.StepCanceled})
	w.wantNothingToClaim(t)

	g := w.planFlight(t, "orders", head+"  a: {run: make a}\n")
	h := w.take(t)
	w.mustCancel(t, g.ID, "")
	w.mustEnd(t, h, okResult(h))
	if got := w.flightOf(t, g.ID); got.Status != flight.Succeeded || got.Cancel == nil || got.Stopping() {
		t.Errorf("a Flight whose only step succeeded before it was stopped is %s, with the cancel %+v", got.Status, got.Cancel)
	}
}

// A Station that does not say that it stopped is waited for two minutes. Then its steps end without it, with that cause, and it is refused.
func TestAStationThatDoesNotStopIsWaitedForTwoMinutes(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", diamond)
	h := w.take(t)
	w.mustCancel(t, f.ID, "")
	w.clk.Advance(2*time.Minute - time.Second)
	w.runSilent(t)
	w.wantStopping(t, f.ID, map[string]flight.StepStatus{"a": flight.StepRunning, "b": flight.StepCanceled, "c": flight.StepCanceled})
	w.clk.Advance(time.Second)
	w.runSilent(t)
	w.wantCanceled(t, f.ID, pipelines.CauseCanceled, allCanceled)
	if s := w.stepsOf(t, f.ID); s["a"].Cause != pipelines.CauseStationSilent || s["b"].Cause != "" {
		t.Errorf("the causes: a %q, b %q, want the silent Station for a and none for b", s["a"].Cause, s["b"].Cause)
	}
	if _, err := w.endStep(t, h, stoppedResult(h)); !errors.Is(err, stations.ErrFence) {
		t.Errorf("a report after that: %v, want a refusal", err)
	}
	w.queued.silent = append(w.queued.silent, queuedJob{pipelines.JobSilent, []byte(`{"flight":"` + f.ID.String() + `"}`), 1})
	w.runSilent(t)
	if n := len(w.entriesOf(pipelines.KindFlightFinished)); n != 1 {
		t.Errorf("%d entries of an end after the job came twice, want 1", n)
	}
}

// A step whose Station is lost while it is stopped ends canceled, not failed.
func TestAStepLostWhileItIsStoppedIsCanceled(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", diamond)
	h := w.take(t)
	w.mustCancel(t, f.ID, "")
	raw := w.lostRaw(t, w.stepsOf(t, f.ID)[h.work.Step].ID, "")
	for range 2 {
		if err := w.lose(t, raw); err != nil {
			t.Fatal(err)
		}
	}
	w.wantCanceled(t, f.ID, pipelines.CauseCanceled, allCanceled)
	if n := len(w.entriesOf(pipelines.KindStepFinished)); n != 3 {
		t.Errorf("%d entries of a step that ended, want 3", n)
	}
}

// A Station reports a step as canceled only when somebody canceled the Flight.
func TestAStationCannotCancelAStepByItself(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", diamond)
	h := w.take(t)
	if _, err := w.endStep(t, h, stoppedResult(h)); !errors.Is(err, pipelines.ErrInvalid) {
		t.Errorf("a step nobody canceled, reported as canceled: %v, want a refusal", err)
	}
	if s := w.stepsOf(t, f.ID)["a"]; s.Status != flight.StepRunning {
		t.Errorf("the step is %s", s.Status)
	}
}

// A Flight that is stopping past its deadline is not canceled again, and a start ends it once its Stations had their two minutes.
func TestAStartEndsAStoppingFlightWhoseStationsAreSilent(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", diamond)
	w.take(t)
	w.clk.Advance(24*time.Hour - time.Second)
	w.mustCancel(t, f.ID, "mine")
	w.clk.Advance(time.Minute)
	w.runDeadlines(t)
	w.mustStart(t, w.a, "payments", "")
	w.wantStopping(t, f.ID, map[string]flight.StepStatus{"a": flight.StepRunning, "b": flight.StepCanceled, "c": flight.StepCanceled})
	w.clk.Advance(time.Minute)
	w.mustStart(t, w.a, "payments", "")
	w.wantCanceled(t, f.ID, pipelines.CauseCanceled, allCanceled)
}

// A step that is canceled while its Station is silent keeps the log as far as it came, and nothing else the Station wrote.
func TestAStepThatEndsWithoutItsStationKeepsItsLogAndNothingElse(t *testing.T) {
	b := newBytesWorld(t, "payments")
	log := b.store.put(b.held.item, b.held.fence, "log", newObject("half a log", false))
	other := b.store.put(b.held.item, b.held.fence, "artifact-1", newObject("a tar file", true))
	b.store.current[b.held.item] = b.held.fence
	b.mustCancel(t, b.flight.ID, "")
	b.clk.Advance(2 * time.Minute)
	b.runSilent(t)
	if !slices.Equal(b.store.discarded, []int64{b.held.fence}) || !slices.Contains(b.store.released, other) || slices.Contains(b.store.released, log) {
		t.Errorf("the store let go of all but fence %v, and %v", b.store.discarded, b.store.released)
	}
	if s := b.stepsOf(t, b.flight.ID)["build"]; s.Status != flight.StepCanceled || !s.HasLog || s.Artifacts != 0 {
		t.Errorf("the step: %+v", s)
	}
	if got, err := b.askText(t, 0, 0, 0); err != nil || got.Text != "half a log"+lostNote {
		t.Errorf("its log: %+v, %v", got, err)
	}
}
