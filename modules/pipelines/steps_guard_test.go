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

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/stationsfix"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// asOther runs fn as another Station of the same Organization.
func (w *flightWorld) asOther(t *testing.T, st stationsfix.Station, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	return w.units.Do(actortest.Station(t.Context(), st.ID, st.TokenRef, uuid.New()), w.a, false, fn)
}

func (w *flightWorld) readAs(t *testing.T, st stationsfix.Station, item uuid.UUID, fence int64) error {
	t.Helper()
	return w.asOther(t, st, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.HeldStep(ctx, u, item, fence)
		return err
	})
}

// A step item that its Station read is not handed back: the step may have had effects, so no claim of the item runs it again. The read
// of an attempt that is running is refused for the Station that took it, as for any other.
func TestAStepThatWasReadIsNotHandedBackNorReadAgain(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	h := w.take(t)
	if err := w.fix.TryRelease(t, w.station, h.item, h.fence); !errors.Is(err, stations.ErrBegun) {
		t.Fatalf("the hand-back of a step that was read: %v", err)
	}
	if err := w.readAs(t, w.station, h.item, h.fence); !errors.Is(err, pipelines.ErrNotHeld) {
		t.Errorf("the Station that took the step read it again: %v", err)
	}
	if got := w.stepsOf(t, f.ID)["a"]; got.Status != flight.StepRunning || got.StationID != w.station.ID {
		t.Errorf("the attempt: %+v", got)
	}
	if n := len(w.entriesOf(pipelines.KindStepStarted)); n != 1 {
		t.Errorf("%d step_started entries", n)
	}
	w.mustEnd(t, h, okResult(h)) // the Station still reports it under the claim it holds
}

// A step item handed back before anyone read it is read by the Station that claims it next, and by that one only: the first Station's
// claim is gone.
func TestAStepHandedBackBeforeTheReadIsReadByTheNextStation(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	other := w.fix.JoinPool(t, w.station.Pool)
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.fix.Release(t, w.station, item, fence)
	second, secondFence := w.fix.ClaimQueued(t, other)
	if second != item {
		t.Fatalf("the other Station claimed %v, want %v", second, item)
	}
	if err := w.readAs(t, w.station, item, fence); !errors.Is(err, stations.ErrFence) {
		t.Errorf("the first Station read under its old claim: %v", err)
	}
	if err := w.readAs(t, other, second, secondFence); err != nil {
		t.Fatalf("the next Station read it: %v", err)
	}
	if got := w.stepsOf(t, f.ID)["a"]; got.Status != flight.StepRunning || got.StationID != other.ID {
		t.Errorf("the attempt: %+v", got)
	}
}

// The revocation of a Station that is running a step ends the attempt as failed with the cause station_revoked: the step is not
// offered to another Station, and the Station's late report is refused.
func TestARevokedStationsRunningStepFailsAsRevoked(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	h := w.take(t)
	if n := w.fix.ReleaseStation(t, w.station); n != 1 {
		t.Fatalf("the revocation changed %d items", n)
	}
	if _, err := w.endStep(t, h, okResult(h)); err == nil {
		t.Error("a revoked Station reported its step")
	}
	raw := w.lostRaw(t, w.stepsOf(t, f.ID)["a"].ID, pipelines.CauseStationRevoked)
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.flights.StepLost(ctx, u, raw) }); err != nil {
		t.Fatal(err)
	}
	if got := w.stepsOf(t, f.ID)["a"]; got.Status != flight.StepFailed || got.Cause != pipelines.CauseStationRevoked {
		t.Errorf("the attempt: %+v", got)
	}
	if got := w.flightOf(t, f.ID); got.Status != flight.Failed {
		t.Errorf("the Flight: %+v", got)
	}
}

// A lost job fails the attempt only when the item it names is the attempt's own: an item that stands for another attempt changes nothing.
func TestALostJobForAnotherItemFailsNothing(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	h := w.take(t)
	var in stations.LostPayload
	if err := json.Unmarshal(w.lostRaw(t, w.stepsOf(t, f.ID)["a"].ID, ""), &in); err != nil {
		t.Fatal(err)
	}
	in.Item = uuid.New()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.flights.StepLost(ctx, u, raw) }); err != nil {
		t.Fatal(err)
	}
	if got := w.stepsOf(t, f.ID)["a"]; got.Status != flight.StepRunning {
		t.Errorf("the attempt: %+v", got)
	}
	w.mustEnd(t, h, okResult(h))
}

// A success is reported only for an attempt that was read: one that never started cannot succeed, and a success with an exit code that
// is not zero is refused whether or not it started.
func TestASuccessNeedsAStartAndAZeroExit(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	item, fence := w.fix.ClaimQueued(t, w.station)
	if _, err := w.endStep(t, held{item: item, fence: fence}, pipelines.StepResult{Fence: fence, Outcome: stations.OutcomeSucceeded, Code: pipelines.CodeStepOk, ImageDigest: testDigest}); err == nil {
		t.Fatal("a step that was never read succeeded")
	}
	if got := w.stepsOf(t, f.ID)["a"]; got.Status.Final() {
		t.Fatalf("the attempt ended: %+v", got)
	}
	h := held{item: item, fence: fence} // the refused report rolled back; the Station still holds the item and reads it now
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (e error) {
		h.work, e = w.flights.HeldStep(ctx, u, item, fence)
		return e
	}); err != nil {
		t.Fatal(err)
	}
	two := 2
	bad := okResult(h)
	bad.ExitCode = &two
	if _, err := w.endStep(t, h, bad); !errors.Is(err, pipelines.ErrInvalid) {
		t.Errorf("a success with exit code 2: %v", err)
	}
	w.mustEnd(t, h, okResult(h))
}

// A failure may come for an attempt that was not read: the Station could not even start it.
func TestAFailureMayComeBeforeTheRead(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.mustEnd(t, held{item: item, fence: fence}, pipelines.StepResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeCouldNotRun})
	if got := w.flightOf(t, f.ID); got.Status != flight.Failed {
		t.Errorf("the Flight: %+v", got)
	}
}

// A chain of steps goes on one step at a time, and a wide fan is queued at once by the step it needs.
// It guards the walk of advance (the whole graph is followed from the finished step) on a long chain and a wide fan; it passes with any
// correct walk and fails if the walk stops, loops or loses steps.
func TestALongChainAndAWideFanGoOn(t *testing.T) {
	w := newFlightWorld(t)
	var b strings.Builder
	b.WriteString(head + "  s000: {run: make}\n")
	for i := 1; i < 100; i++ {
		fmt.Fprintf(&b, "  s%03d: {run: make, needs: s%03d}\n", i, i-1)
	}
	f := w.planFlight(t, "chain", b.String())
	for range 100 {
		h := w.take(t)
		w.mustEnd(t, h, okResult(h))
	}
	if got := w.flightOf(t, f.ID); got.Status != flight.Succeeded {
		t.Fatalf("the chain: %+v", got)
	}
	var fan strings.Builder
	fan.WriteString(head + "  root: {run: make}\n")
	for i := range 100 {
		fmt.Fprintf(&fan, "  leaf%03d: {run: make, needs: root}\n", i)
	}
	g := w.planFlight(t, "fan", fan.String())
	h := w.take(t)
	w.mustEnd(t, h, okResult(h))
	queued := 0
	for _, s := range w.stepsOf(t, g.ID) {
		if s.Status == flight.StepQueued {
			queued++
		}
	}
	if queued != 100 {
		t.Errorf("%d leaves queued, want 100", queued)
	}
}

// Skipping and queueing leave an entry each: a step skipped for its condition or for an upstream failure says so, and a step queued says so.
func TestSkippingAndQueueingAreRecorded(t *testing.T) {
	w := newFlightWorld(t)
	src := head + "  a: {run: make}\n  b: {run: make, needs: a}\n  c: {run: make, when: {if: \"flight.branch == 'release'\"}}\n"
	w.planFlight(t, "payments", src)
	if n := len(w.entriesOf(pipelines.KindStepQueued)); n != 1 {
		t.Fatalf("%d step_queued entries after the plan, want 1 (a)", n)
	}
	h := w.take(t)
	w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
	var skipped []string
	for _, r := range w.entriesOf(pipelines.KindStepFinished) {
		if strings.Contains(string(r.Facts), `"skipped"`) {
			skipped = append(skipped, string(r.Facts))
		}
	}
	if len(skipped) != 2 || !strings.Contains(strings.Join(skipped, " "), "upstream") || !strings.Contains(strings.Join(skipped, " "), "condition") {
		t.Errorf("the skips: %v", skipped)
	}
}

// The work a step is handed carries only that step's own variables and secret references, not the other steps'.
func TestAStepIsHandedOnlyItsOwnEnvironmentAndSecrets(t *testing.T) {
	w := newFlightWorld(t)
	src := head + "  a: {run: make, env: {ONLY_A: one}, secrets: {TOKEN_A: {store: vault, key: ka}}}\n  b: {run: make, env: {ONLY_B: two}, secrets: {TOKEN_B: {store: vault, key: kb}}}\n"
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	w.mustGrant(t, "vault", "ka", pipelines.GrantToRepository, repo)
	w.mustGrant(t, "vault", "kb", pipelines.GrantToRepository, repo)
	w.startedByPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false), "on: {push: {}}\n"+src)
	for range 2 {
		h := w.take(t)
		own, other := "ONLY_A", "ONLY_B"
		if h.work.Step == "b" {
			own, other = other, own
		}
		if len(h.work.Env) != 1 || h.work.Env[own] == "" || h.work.Env[other] != "" || len(h.work.Secrets) != 1 {
			t.Errorf("step %s: env %v secrets %v", h.work.Step, h.work.Env, h.work.Secrets)
		}
		for name := range h.work.Secrets {
			if !strings.HasSuffix(name, strings.ToUpper(h.work.Step)) {
				t.Errorf("step %s holds %s", h.work.Step, name)
			}
		}
	}
}

// A Station that is not the holder reads and reports nothing of the item, though it is of the same Organization and pool.
// It guards the queue's existing holder check (the fence), which refuses before this module's own checks are reached.
func TestAStationThatDoesNotHoldTheItemIsRefused(t *testing.T) {
	w := newFlightWorld(t)
	w.planFlight(t, "payments", chain)
	other := w.fix.JoinPool(t, w.station.Pool)
	item, fence := w.fix.ClaimQueued(t, w.station)
	if err := w.readAs(t, other, item, fence); !errors.Is(err, stations.ErrFence) {
		t.Errorf("the other Station read it: %v", err)
	}
	err := w.asOther(t, other, func(ctx context.Context, u *work.Unit) error {
		_, e := w.flights.FinishStep(ctx, u, item, pipelines.StepResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeOther})
		return e
	})
	if !errors.Is(err, stations.ErrFence) {
		t.Errorf("the other Station reported it: %v", err)
	}
}

// A lease that ran out ends the item as lost; the Station that held it is refused its late report, and the lost job fails the step.
// It guards the queue's existing fence and lease checks: it passes without this slice's changes, and fails if the queue accepts a late report.
func TestALateReportAfterTheLeaseRanOutIsRefused(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	h := w.take(t)
	w.fix.Advance(10 * time.Minute)
	other := w.fix.JoinPool(t, w.station.Pool)
	w.fix.Claim2(t, other) // a claim past the lease's end fails the item as lost
	if _, err := w.endStep(t, h, okResult(h)); !errors.Is(err, stations.ErrFence) && !errors.Is(err, stations.ErrConflict) && !errors.Is(err, stations.ErrNotFound) {
		t.Fatalf("the late report: %v", err)
	}
	if got := w.stepsOf(t, f.ID)["a"]; got.Status != flight.StepRunning {
		t.Errorf("the attempt: %+v", got)
	}
}

// A report and the lost job of the same step at once leave one outcome: the step ends once, and the Flight with it.
// It guards the Flight's row lock, which both units take: it passes unless that lock is removed or the attempt is read before the lock (loadStep).
func TestAReportRacingTheLostJobEndsTheStepOnce(t *testing.T) {
	w := newFlightWorld(t)
	for i := range 8 {
		f := w.planFlight(t, fmt.Sprintf("race-%d", i), chain)
		h := w.take(t)
		raw := w.lostRaw(t, w.stepsOf(t, f.ID)["a"].ID, "")
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); note(t, w.endStepErr(t, h, okResult(h))) }()
		go func() { defer wg.Done(); note(t, w.lose(t, raw)) }()
		wg.Wait()
		if n := countFinished(w.entriesOf(pipelines.KindStepFinished), f.ID, "a"); n > 1 {
			t.Fatalf("flight %d: step a ended %d times", i, n)
		}
		if w.stepsOf(t, f.ID)["b"].Status == flight.StepQueued {
			w.take(t) // the report won: b's item is the one left, drained so the next Flight's items are the next claims
		}
	}
}

func countFinished(rows []entry.Row, flightID uuid.UUID, step string) int {
	n := 0
	for _, r := range rows {
		s := string(r.Facts)
		if strings.Contains(s, flightID.String()) && strings.Contains(s, `"step":"`+step+`"`) {
			n++
		}
	}
	return n
}

// Results of the same Flight from two Stations at once advance it once: the step that needs both is queued once.
func TestResultsFromTwoStationsAtOnceQueueTheNextStepOnce(t *testing.T) {
	w := newFlightWorld(t)
	other := w.fix.JoinPool(t, w.station.Pool)
	for i := range 6 {
		f := w.planFlight(t, fmt.Sprintf("two-%d", i), diamond)
		h1 := w.take(t)
		item, fence := w.fix.ClaimQueued(t, other)
		var h2 held
		if err := w.asOther(t, other, func(ctx context.Context, u *work.Unit) (e error) {
			h2.work, e = w.flights.HeldStep(ctx, u, item, fence)
			return e
		}); err != nil {
			t.Fatal(err)
		}
		h2.item, h2.fence = item, fence
		var wg sync.WaitGroup
		wg.Add(2)
		go func() { defer wg.Done(); note(t, w.endStepErr(t, h1, okResult(h1))) }()
		go func() { defer wg.Done(); note(t, w.finishAsOther(t, other, item, okResult(h2))) }()
		wg.Wait()
		if got := w.stepsOf(t, f.ID)["c"]; got.Status != flight.StepQueued {
			t.Fatalf("flight %d: c is %+v", i, got)
		}
		w.take(t) // c is the one item left: drain it so the next Flight's items are the next claims
	}
}

// An item that stands for an attempt other than the one named in the attempt's own record is not read: only the item the attempt was
// queued with runs it.
func TestAnItemThatIsNotTheAttemptsOwnIsNotRead(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	own, _ := w.fix.ClaimQueued(t, w.station)
	_ = own
	attempt := w.stepsOf(t, f.ID)["a"].ID
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.fix.Units().EnqueueIn(ctx, u, stations.Item{Pool: w.station.Pool, Kind: pipelines.KindStepItem, Subject: attempt, MaxAttempts: 1})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	item, fence := w.fix.ClaimQueued(t, w.station)
	if err := w.readAs(t, w.station, item, fence); !errors.Is(err, pipelines.ErrNotHeld) {
		t.Errorf("a second item for the attempt was read: %v", err)
	}
}

// note logs the refusal of one of two reports that raced: either may be the one refused, and the test reads the outcome.
func note(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Logf("a racing report: %v", err)
	}
}

func (w *flightWorld) endStepErr(t *testing.T, h held, in pipelines.StepResult) error {
	t.Helper()
	_, err := w.endStep(t, h, in)
	return err
}

func (w *flightWorld) finishAsOther(t *testing.T, other stationsfix.Station, item uuid.UUID, in pipelines.StepResult) error {
	t.Helper()
	return w.asOther(t, other, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.FinishStep(ctx, u, item, in)
		return err
	})
}

// A lost job whose payload names no item (the nil id) is taken as the attempt's own: it fails the attempt, and is not dropped.
func TestALostJobWithNoItemIsTheAttemptsOwn(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	w.take(t)
	var in stations.LostPayload
	if err := json.Unmarshal(w.lostRaw(t, w.stepsOf(t, f.ID)["a"].ID, ""), &in); err != nil {
		t.Fatal(err)
	}
	in.Item = uuid.Nil
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if err = w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.flights.StepLost(ctx, u, raw) }); err != nil {
		t.Fatal(err)
	}
	if got := w.stepsOf(t, f.ID)["a"]; got.Status != flight.StepFailed || got.Cause != pipelines.CauseStationLost {
		t.Errorf("the attempt: %+v", got)
	}
}
