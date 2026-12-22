package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

const (
	testDigest = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	head       = "defaults: {image: 'registry.example/tool:1'}\nsteps:\n"
	// diamond is two roots and one step that needs both.
	diamond = head + "  a: {run: make a}\n  b: {run: make b}\n  c: {run: make c, needs: [a, b]}\n"
	// chain is three steps one after the other.
	chain = head + "  a: {run: make a}\n  b: {run: make b, needs: a}\n  c: {run: make c, needs: b}\n"
)

// planFlight starts a Flight and has the Station report the definition, so its root steps are queued.
func (w *flightWorld) planFlight(t *testing.T, name, src string) pipelines.Flight {
	t.Helper()
	f, item, fence := w.planned(t, name)
	if _, err := w.report(t, item, readResult(fence, src)); err != nil {
		t.Fatal(err)
	}
	return f
}

// held is a step item the Station claimed and read.
type held struct {
	item  uuid.UUID
	fence int64
	work  pipelines.StepWork
}

// take claims the next step item and reads it as the Station does.
func (w *flightWorld) take(t *testing.T) held {
	t.Helper()
	item, fence := w.fix.ClaimQueued(t, w.station)
	h := held{item: item, fence: fence}
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
		h.work, err = w.flights.HeldStep(ctx, u, item, fence)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return h
}

func okResult(h held) pipelines.StepResult {
	zero := 0
	return pipelines.StepResult{Fence: h.fence, Outcome: stations.OutcomeSucceeded, Code: pipelines.CodeStepOk, ExitCode: &zero, ImageDigest: testDigest}
}

func failResult(h held, code string) pipelines.StepResult {
	one := 1
	return pipelines.StepResult{Fence: h.fence, Outcome: stations.OutcomeFailed, Code: code, ExitCode: &one}
}

func (w *flightWorld) endStep(t *testing.T, h held, in pipelines.StepResult) (replayed bool, err error) {
	t.Helper()
	err = w.asStation(t, func(ctx context.Context, u *work.Unit) (e error) {
		replayed, e = w.flights.FinishStep(ctx, u, h.item, in)
		return e
	})
	return replayed, err
}

func (w *flightWorld) mustEnd(t *testing.T, h held, in pipelines.StepResult) {
	t.Helper()
	if _, err := w.endStep(t, h, in); err != nil {
		t.Fatalf("the report of %s: %v", h.work.Step, err)
	}
}

// The first read of a step item answers what to run, moves the attempt to running with the Station that took it, and starts the Flight;
// a read again is refused: a step runs once.
func TestAStepItemIsReadAsWorkAndMarksTheAttemptAndTheFlightRunning(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", diamond)
	h := w.take(t)
	checkStepWork(t, h.work, f.ID)
	got := w.flightOf(t, f.ID)
	steps := w.stepsOf(t, f.ID)
	if got.Status != flight.Running || got.StartedAt == nil || got.WaitReason != "" || steps["a"].Status != flight.StepRunning || steps["a"].StationID != w.station.ID || steps["a"].StartedAt == nil {
		t.Fatalf("the Flight %+v and the step %+v", got, steps["a"])
	}
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.HeldStep(ctx, u, h.item, h.fence)
		return err
	}); !errors.Is(err, pipelines.ErrNotHeld) {
		t.Errorf("a read again of a step that runs: %v", err)
	}
}

func checkStepWork(t *testing.T, w pipelines.StepWork, flightID uuid.UUID) {
	t.Helper()
	if w.Step != "a" || w.Commit != testCommit || w.Run != "make a" || w.Image.Ref != "registry.example/tool:1" || w.Attempt != 1 || w.FlightID != flightID {
		t.Fatalf("the work: %+v", w)
	}
	if w.Credential == nil || w.Credential.Store != "vault" || !w.Checkout.Enabled {
		t.Fatalf("the credential and the clone: %+v", w)
	}
}

// A step whose needs are not all met is not queued when one of them finishes; it is when the last does.
func TestAFinishedStepQueuesOnlyTheStepsWhoseNeedsAllSucceeded(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", diamond)
	a, b := w.take(t), w.take(t)
	w.mustEnd(t, a, okResult(a))
	if got := w.stepsOf(t, f.ID)["c"].Status; got != flight.StepPending {
		t.Fatalf("c after one need: %s", got)
	}
	w.mustEnd(t, b, okResult(b))
	if got := w.stepsOf(t, f.ID)["c"].Status; got != flight.StepQueued {
		t.Fatalf("c after both needs: %s", got)
	}
	if c := w.take(t); c.work.Step != "c" {
		t.Errorf("the queued item is for %s", c.work.Step)
	}
}

// A failed step skips every step after it, however far, and the Flight ends failed.
func TestAFailedStepSkipsEverythingDownstream(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	a := w.take(t)
	w.mustEnd(t, a, failResult(a, pipelines.CodeScriptExit))
	steps := w.stepsOf(t, f.ID)
	if steps["a"].Status != flight.StepFailed || steps["a"].Cause != pipelines.CodeScriptExit || steps["a"].ExitCode == nil || *steps["a"].ExitCode != 1 ||
		steps["b"].SkipKind != "upstream" || steps["c"].SkipKind != "upstream" {
		t.Fatalf("the steps: %+v", steps)
	}
	if got := w.flightOf(t, f.ID); got.Status != flight.Failed || got.Cause != pipelines.CauseStepFailed || got.FinishedAt == nil {
		t.Errorf("the Flight: %+v", got)
	}
}

// The last step to finish finishes the Flight, and not before.
func TestTheLastFinishedStepFinishesTheFlight(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	for _, name := range []string{"a", "b", "c"} {
		if got := w.flightOf(t, f.ID); got.FinishedAt != nil {
			t.Fatalf("the Flight ended before %s", name)
		}
		h := w.take(t)
		if h.work.Step != name {
			t.Fatalf("the next step is %s, want %s", h.work.Step, name)
		}
		w.mustEnd(t, h, okResult(h))
	}
	if got := w.flightOf(t, f.ID); got.Status != flight.Succeeded || got.FinishedAt == nil || got.Cause != "" {
		t.Errorf("the Flight: %+v", got)
	}
	if n := len(w.entriesOf(pipelines.KindFlightFinished)); n != 1 {
		t.Errorf("%d entries of the Flight's end", n)
	}
}

// The digest of the image a step ran in is kept on its attempt.
func TestTheImageDigestIsRecordedOnTheAttempt(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	a := w.take(t)
	w.mustEnd(t, a, okResult(a))
	if got := w.stepsOf(t, f.ID)["a"]; got.ImageDigest != testDigest || got.ExitCode == nil || *got.ExitCode != 0 {
		t.Errorf("the attempt: %+v", got)
	}
}

// A result under a fence the Station does not hold is refused and changes nothing.
func TestAStepResultUnderAStaleFenceIsRefused(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	a := w.take(t)
	in := okResult(a)
	in.Fence++
	if _, err := w.endStep(t, a, in); !errors.Is(err, stations.ErrFence) {
		t.Fatalf("a report under another fence: %v", err)
	}
	if got := w.stepsOf(t, f.ID)["a"].Status; got != flight.StepRunning {
		t.Errorf("the step after a refused report: %s", got)
	}
}

// The same report again answers replayed and records nothing more; another result under that fence is a conflict.
func TestARepeatedStepResultIsReplayed(t *testing.T) {
	w := newFlightWorld(t)
	w.planFlight(t, "payments", chain)
	a := w.take(t)
	w.mustEnd(t, a, okResult(a))
	if replayed, err := w.endStep(t, a, okResult(a)); err != nil || !replayed {
		t.Fatalf("the repeat: %v, %v", replayed, err)
	}
	if _, err := w.endStep(t, a, failResult(a, pipelines.CodeOther)); !errors.Is(err, stations.ErrConflict) {
		t.Errorf("another result under the same fence: %v", err)
	}
	if n := len(w.entriesOf(pipelines.KindStepFinished)); n != 1 {
		t.Errorf("%d entries of the step's end after a repeat", n)
	}
}

// Each attempt that ends by a report is one entry, with its status, cause, exit code and digest.
func TestOneEntryPerStepAttemptFinish(t *testing.T) {
	w := newFlightWorld(t)
	w.planFlight(t, "payments", diamond)
	a, b := w.take(t), w.take(t)
	w.mustEnd(t, a, okResult(a))
	w.mustEnd(t, b, failResult(b, pipelines.CodeTimeout))
	entries := w.entriesOf(pipelines.KindStepFinished)
	if len(entries) != 3 { // the two reports, and c skipped behind the failure
		t.Fatalf("%d entries", len(entries))
	}
	if f := string(entries[0].Facts); !strings.Contains(f, `"status":"succeeded"`) || !strings.Contains(f, testDigest) {
		t.Errorf("the first entry: %s", f)
	}
	if f := string(entries[1].Facts); !strings.Contains(f, `"cause":"timeout"`) || !strings.Contains(f, `"status":"failed"`) {
		t.Errorf("the second entry: %s", f)
	}
}

// Two results at once advance the Flight once: the step that needs both is queued, one time, whichever result came last. Without the row
// lock on the Flight each result would see the other's step still running and neither would queue it, so many Flights are run at once.
func TestTwoResultsAtOnceAdvanceTheFlightOnce(t *testing.T) {
	w := newFlightWorld(t)
	const flights = 12
	var all []pipelines.Flight
	for i := range flights { // every plan item is queued before any step item, so each claim below is a plan item
		name := fmt.Sprintf("pay-%02d", i)
		w.pipeline(t, w.a, name)
		all = append(all, w.mustStart(t, w.a, name, ""))
	}
	for range flights {
		item, fence := w.fix.ClaimQueued(t, w.station)
		if _, err := w.report(t, item, readResult(fence, diamond)); err != nil {
			t.Fatal(err)
		}
	}
	var items []held
	for range 2 * flights {
		items = append(items, w.take(t))
	}
	var wg sync.WaitGroup
	errs := make(chan error, len(items))
	for _, h := range items {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := w.endStep(t, h, okResult(h))
			errs <- err
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range all {
		if got := w.stepsOf(t, f.ID)["c"]; got.Status != flight.StepQueued {
			t.Fatalf("c of %s: %+v", f.ID, got)
		}
	}
	for range flights {
		if c := w.take(t); c.work.Step != "c" {
			t.Errorf("the item is for %s", c.work.Step)
		}
	}
}

// A step item is not read or finished through another kind's route, a plan item is not read as a step, and another Organization's
// Station is refused as for an item that is not there.
func TestAStepRouteAnswersOnlyForStepWork(t *testing.T) {
	w := newFlightWorld(t)
	_, item, fence := w.planned(t, "payments")
	err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		_, e := w.flights.HeldStep(ctx, u, item, fence)
		return e
	})
	if !errors.Is(err, pipelines.ErrNotHeld) {
		t.Errorf("a plan item read as a step: %v", err)
	}
	if _, err = w.endStep(t, held{item: item, fence: fence}, okResult(held{fence: fence})); !errors.Is(err, pipelines.ErrNotHeld) {
		t.Errorf("a plan item finished as a step: %v", err)
	}
	if _, err = w.report(t, item, readResult(fence, chain)); err != nil {
		t.Fatal(err)
	}
	h := w.take(t)
	err = w.units.Do(w.stationCtx(t), w.b, false, func(ctx context.Context, u *work.Unit) error {
		_, e := w.flights.HeldStep(ctx, u, h.item, h.fence)
		return e
	})
	if !errors.Is(err, stations.ErrFence) && !errors.Is(err, api.ErrUnauthenticated) {
		t.Errorf("a step of another Organization: %v", err)
	}
}

// A step attempt that ended before the report (it was failed as lost) is a conflict on a read, and a report for it finishes the item and
// changes nothing else.
func TestAReportForAnAttemptThatEndedChangesNothing(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	a := w.take(t)
	raw := w.lostRaw(t, w.stepsOf(t, f.ID)["a"].ID, "")
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.flights.StepLost(ctx, u, raw) }); err != nil {
		t.Fatal(err)
	}
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		_, e := w.flights.HeldStep(ctx, u, a.item, a.fence)
		return e
	}); !errors.Is(err, pipelines.ErrNotHeld) {
		t.Errorf("a read of an attempt that ended: %v", err)
	}
	w.mustEnd(t, a, okResult(a))
	if got := w.stepsOf(t, f.ID)["a"]; got.Status != flight.StepFailed || got.Cause != pipelines.CauseStationLost {
		t.Errorf("the attempt after a late report: %+v", got)
	}
}

// A report that is neither of the two forms is refused before anything is written.
func TestAMalformedStepResultIsRefused(t *testing.T) {
	w := newFlightWorld(t)
	w.planFlight(t, "payments", chain)
	a := w.take(t)
	big := 300
	bad := []pipelines.StepResult{
		{Fence: a.fence, Outcome: "maybe", Code: "ok"},
		{Fence: a.fence, Outcome: stations.OutcomeSucceeded, Code: "ok"},
		{Fence: a.fence, Outcome: stations.OutcomeSucceeded, Code: "script_exit", ImageDigest: testDigest},
		{Fence: a.fence, Outcome: stations.OutcomeSucceeded, Code: "ok", ImageDigest: "latest"},
		{Fence: a.fence, Outcome: stations.OutcomeFailed, Code: "boom"},
		{Fence: a.fence, Outcome: stations.OutcomeFailed, Code: "script_exit", ExitCode: &big},
		{Fence: a.fence, Outcome: stations.OutcomeFailed, Code: "script_exit", ImageDigest: "x"},
	}
	for i, in := range bad {
		if _, err := w.endStep(t, a, in); !errors.Is(err, pipelines.ErrInvalid) {
			t.Errorf("malformed report %d: %v", i, err)
		}
	}
	w.mustEnd(t, a, okResult(a))
}

// Two steps lost at once settle the step that needs both, and the Flight, once: each loss goes on from the Flight under its row lock,
// so the second sees the first. (Station reports from one Station already wait on each other; the lost jobs do not.)
func TestTwoLostStepsAtOnceSettleTheFlight(t *testing.T) {
	w := newFlightWorld(t)
	const flights = 12
	var all []pipelines.Flight
	for i := range flights {
		name := fmt.Sprintf("lost-%02d", i)
		w.pipeline(t, w.a, name)
		all = append(all, w.mustStart(t, w.a, name, ""))
	}
	for range flights {
		item, fence := w.fix.ClaimQueued(t, w.station)
		if _, err := w.report(t, item, readResult(fence, diamond)); err != nil {
			t.Fatal(err)
		}
	}
	var wg sync.WaitGroup
	errs := make(chan error, 2*flights)
	for _, f := range all {
		steps := w.stepsOf(t, f.ID)
		for _, name := range []string{"a", "b"} {
			raw := w.lostRaw(t, steps[name].ID, "")
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs <- w.lose(t, raw)
			}()
		}
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range all {
		if got := w.flightOf(t, f.ID); got.Status != flight.Failed || w.stepsOf(t, f.ID)["c"].SkipKind != "upstream" {
			t.Fatalf("the Flight %+v and c %+v", got, w.stepsOf(t, f.ID)["c"])
		}
	}
}

// lose runs the lost job of a step item in a unit of its own.
func (w *flightWorld) lose(t *testing.T, raw []byte) error {
	t.Helper()
	return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.flights.StepLost(ctx, u, raw) })
}

// lostRaw is the payload of the lost job the queue hands on for the item of a step attempt, as the kernel writes it.
func (w *flightWorld) lostRaw(t *testing.T, attempt uuid.UUID, code string) []byte {
	t.Helper()
	return w.lostUntil(t, attempt, code, time.Time{})
}

// lostUntil is lostRaw for a Station that may work on the item until a time.
func (w *flightWorld) lostUntil(t *testing.T, attempt uuid.UUID, code string, until time.Time) []byte {
	t.Helper()
	var item uuid.UUID
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		row, err := pipelinesdb.New(u.Tx()).GetStepAttempt(ctx, pipelinesdb.GetStepAttemptParams{OrgID: u.Organization(), ID: attempt})
		if err == nil && row.ItemID != nil {
			item = *row.ItemID
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(stations.LostPayload{Version: stations.LostPayloadVersion, Kind: pipelines.KindStepItem, Subject: attempt, Attempt: 1, Fence: 1, Code: code, Item: item, Until: until})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}
