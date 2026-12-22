package pipelines_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// flaky is a step that is tried again as the text says, and one that needs it.
func flaky(retry string) string {
	return head + "  flaky: {run: make flaky, retry: " + retry + "}\n  after: {run: make after, needs: flaky}\n"
}

// runRetries runs the jobs that end the pauses of attempts, and forgets them.
func (w *flightWorld) runRetries(t *testing.T) {
	t.Helper()
	due := w.queued.retries
	w.queued.retries = nil
	w.runJobs(t, due, w.flights.Retry)
}

// fails takes the next step and has its Station report the failure.
func (w *flightWorld) fails(t *testing.T, code string) held {
	t.Helper()
	h := w.take(t)
	w.mustEnd(t, h, failResult(h, code))
	return h
}

// wantFlight checks how a Flight ended, how many of its steps failed with leave and how each step stands.
func (w *flightWorld) wantFlight(t *testing.T, id uuid.UUID, status flight.Status, allowed int, steps map[string]flight.StepStatus) {
	t.Helper()
	if f := w.flightOf(t, id); f.Status != status || f.AllowedFailures != allowed {
		t.Errorf("the Flight is %s with %d allowed failures, want %s with %d", f.Status, f.AllowedFailures, status, allowed)
	}
	for name, s := range w.stepsOf(t, id) {
		if s.Status != steps[name] {
			t.Errorf("the step %s is %s, want %q", name, s.Status, steps[name])
		}
	}
}

// A step that is tried again without a pause is queued again at once, in the image the failed attempt ran in; what needs it waits, and goes on
// once an attempt succeeded. Each attempt is kept, and the entry of the first says that it is followed.
func TestAFailedStepIsTriedAgain(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", flaky("2"))
	h := w.take(t)
	in := failResult(h, pipelines.CodeScriptExit)
	in.ImageDigest = testDigest
	w.mustEnd(t, h, in)
	if s := w.stepsOf(t, f.ID); s["flaky"].Attempt != 2 || s["flaky"].Status != flight.StepQueued || s["after"].Status != flight.StepPending || w.flightOf(t, f.ID).Status != flight.Running {
		t.Fatalf("after the first failure: %+v", s)
	}
	again := w.take(t)
	if again.work.Step != "flaky" || again.work.Attempt != 2 || !strings.HasSuffix(again.work.Image.Ref, "@"+testDigest) {
		t.Errorf("the second attempt: %+v", again.work)
	}
	w.mustEnd(t, again, okResult(again))
	if ran := w.runs(t, 1); len(ran) != 1 || ran[0] != "after" {
		t.Errorf("after the second attempt ran %v", ran)
	}
	w.wantFlight(t, f.ID, flight.Succeeded, 0, map[string]flight.StepStatus{"flaky": flight.StepSucceeded, "after": flight.StepSucceeded})
	rows := w.entriesOf(pipelines.KindStepRetried)
	if len(rows) != 1 {
		t.Fatalf("%d entries of a retry, want 1", len(rows))
	}
	if facts := factsIn(t, rows[0]); facts["step"] != "flaky" || facts["attempt"] != float64(1) || facts["next"] != float64(2) || facts["cause"] != pipelines.CodeScriptExit {
		t.Errorf("the entry: %v", facts)
	}
}

// The attempts end with the last retry: the step then failed, and what needs it is skipped.
func TestAStepIsTriedAgainAsOftenAsItSaysAndNoMore(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", flaky("2"))
	for range 3 {
		w.fails(t, pipelines.CodeScriptExit)
	}
	w.wantFlight(t, f.ID, flight.Failed, 0, map[string]flight.StepStatus{"flaky": flight.StepFailed, "after": flight.StepSkipped})
	if s := w.stepsOf(t, f.ID)["flaky"]; s.Attempt != 3 {
		t.Errorf("the last attempt was %d", s.Attempt)
	}
	w.wantNothingToClaim(t)
}

// A pause is held between the attempts and multiplied by the backoff each time, to an hour at most. No Station gets the step before, also when
// the job of the pause comes too early or twice.
func TestAStepWaitsBetweenItsAttempts(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", flaky("{times: 4, wait: 10m, backoff: 3}"))
	for i, pause := range []time.Duration{10 * time.Minute, 30 * time.Minute, time.Hour, time.Hour} {
		w.fails(t, pipelines.CodeScriptExit)
		s := w.stepsOf(t, f.ID)["flaky"]
		if s.Status != flight.StepPending || s.NotBefore == nil || !s.NotBefore.Equal(w.clk.Now().Add(pause)) {
			t.Fatalf("attempt %d: %s, waits until %v, want a pause of %s", i+2, s.Status, s.NotBefore, pause)
		}
		w.clk.Advance(pause - time.Second)
		w.runRetries(t)
		w.wantNothingToClaim(t)
		w.clk.Advance(time.Second)
		w.queued.retries = append(w.queued.retries, w.queued.retries...)
		w.runRetries(t)
	}
	w.fails(t, pipelines.CodeScriptExit)
	w.wantFlight(t, f.ID, flight.Failed, 0, map[string]flight.StepStatus{"flaky": flight.StepFailed, "after": flight.StepSkipped})
	w.wantNothingToClaim(t)
}

// The causes named decide which failures are tried again; with none named every cause is, but not a refusal, which would be the same the
// next time.
func TestTheCausesOfARetryDecideWhatIsTriedAgain(t *testing.T) {
	w := newFlightWorld(t)
	for _, c := range []struct {
		name, retry, code string
		again             bool
	}{
		{"exit", "{times: 1, on: [timeout]}", pipelines.CodeScriptExit, false},
		{"timeout", "{times: 1, on: [timeout]}", pipelines.CodeTimeout, true},
		{"exit-only", "{times: 1, on: [exit]}", pipelines.CodeTimeout, false},
		{"other", "{times: 1, on: [exit]}", pipelines.CodeOther, true},
		{"all-other", "1", pipelines.CodeOther, false},
		{"infra-other", "{times: 1, on: [infrastructure]}", pipelines.CodeOther, false},
		{"infra", "{times: 1, on: [infrastructure]}", pipelines.CodeCouldNotRun, true},
		{"infra-secret", "{times: 1, on: [infrastructure]}", pipelines.CodeSecretAbsent, true},
		{"infra-exit", "{times: 1, on: [infrastructure]}", pipelines.CodeScriptExit, false},
		{"all-exit", "1", pipelines.CodeScriptExit, true},
		{"all-timeout", "1", pipelines.CodeTimeout, true},
		{"all-infra", "1", pipelines.CodeUnreachable, true},
		{"all-refused", "1", pipelines.CodeRefused, false},
		{"all-credential", "1", pipelines.CodeAccessRefused, false},
		{"infra-refused", "{times: 1, on: [infrastructure]}", pipelines.CodeRefused, true},
		{"zero", "0", pipelines.CodeScriptExit, false},
	} {
		f := w.planFlight(t, c.name, flaky(c.retry))
		w.fails(t, c.code)
		s := w.stepsOf(t, f.ID)["flaky"]
		if again := s.Attempt == 2 && s.Status == flight.StepQueued; again != c.again {
			t.Errorf("%s: retry %s after %s: attempt %d is %s, want another: %v", c.name, c.retry, c.code, s.Attempt, s.Status, c.again)
		}
		if c.again {
			h := w.take(t)
			w.mustEnd(t, h, okResult(h))
			w.runs(t, 1)
		}
	}
}

// A Flight that is canceled does not wait for an attempt, and tries nothing again that fails while it is being stopped.
func TestACanceledFlightTriesNothingAgain(t *testing.T) {
	canceled := map[string]flight.StepStatus{"flaky": flight.StepCanceled, "after": flight.StepCanceled}
	t.Run("in the pause", func(t *testing.T) {
		w := newFlightWorld(t)
		f := w.planFlight(t, "payments", flaky("{times: 2, wait: 1m}"))
		w.fails(t, pipelines.CodeScriptExit)
		w.mustCancel(t, f.ID, "")
		w.wantCanceled(t, f.ID, pipelines.CauseCanceled, canceled)
		w.clk.Advance(time.Minute)
		w.runRetries(t)
		w.wantNothingToClaim(t)
	})
	t.Run("while it is stopped", func(t *testing.T) {
		w := newFlightWorld(t)
		f := w.planFlight(t, "payments", head+"  flaky: {run: make flaky, retry: 2, on_failure: continue}\n  after: {run: make after, needs: flaky}\n")
		h := w.take(t)
		w.mustCancel(t, f.ID, "")
		w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
		if s := w.stepsOf(t, f.ID)["flaky"]; s.Attempt != 1 || s.FailureAllowed {
			t.Errorf("the step after the cancel: %+v", s)
		}
		w.wantNothingToClaim(t)
	})
}

// An attempt that could not begin before the Flight's deadline is not made: the step failed, and the Flight says so now.
func TestNoAttemptWaitsPastTheDeadline(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", flaky("{times: 2, wait: 1h}"))
	h := w.take(t)
	w.clk.Advance(23*time.Hour + time.Minute)
	w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
	w.wantFlight(t, f.ID, flight.Failed, 0, map[string]flight.StepStatus{"flaky": flight.StepFailed, "after": flight.StepSkipped})
}

// A step whose Station was lost is repeated when its definition asks for it, and only then. The one that is not repeated says what happened
// and how to have it repeated.
func TestALostStepIsRepeatedOnlyWhenItsDefinitionAsks(t *testing.T) {
	w := newFlightWorld(t)
	for _, c := range []struct {
		name, src, code string
		again           bool
	}{
		{"asks", flaky("{times: 1, on: [exit, infrastructure]}"), "", true},
		{"asks-for-any", flaky("1"), "", false}, // it does not say that the step may run twice
		{"asks-for-any-revoked", flaky("1"), pipelines.CauseStationRevoked, false},
		{"asks-revoked", flaky("{times: 1, on: [infrastructure]}"), pipelines.CauseStationRevoked, true},
		{"asks-for-exit", flaky("{times: 1, on: [exit]}"), "", false},
		{"silent", chain, "", false},
		{"silent-revoked", chain, pipelines.CauseStationRevoked, false},
	} {
		f := w.planFlight(t, c.name, c.src)
		h := w.take(t)
		if err := w.lose(t, w.lostRaw(t, w.stepsOf(t, f.ID)[h.work.Step].ID, c.code)); err != nil {
			t.Fatal(err)
		}
		s := w.stepsOf(t, f.ID)[h.work.Step]
		if c.again {
			if s.Attempt != 2 || s.Status != flight.StepQueued {
				t.Errorf("%s: attempt %d is %s", c.name, s.Attempt, s.Status)
			}
			w.runs(t, 2)
			continue
		}
		words := pipelines.ExplainStep(s)
		if s.Attempt != 1 || s.Status != flight.StepFailed || !strings.Contains(words, "nobody knows how far it got") || !strings.Contains(words, "write retry: { times: 1, on: [infrastructure] } in the step") {
			t.Errorf("%s: attempt %d is %s and says %q", c.name, s.Attempt, s.Status, words)
		}
	}
}

// A Station that was revoked may not have heard of it, and runs the step until its lease ends. The next attempt begins only then, or when the
// pause of the definition is over if that is later; when it could not begin before the Flight's deadline, it is not made.
func TestTheAttemptAfterARevocationWaitsForTheEndOfTheLease(t *testing.T) {
	for name, c := range map[string]struct {
		pause string
		left  time.Duration // of the lease
		want  time.Duration
	}{
		"the lease is longer":  {"", 80 * time.Second, 80 * time.Second},
		"the pause is longer":  {"wait: 5m, ", 80 * time.Second, 5 * time.Minute},
		"the lease is over":    {"", -time.Second, 0},
		"past the deadline":    {"", 25 * time.Hour, -1},
		"exactly the deadline": {"", 24 * time.Hour, -1},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFlightWorld(t)
			f := w.planFlight(t, "payments", flaky("{times: 1, "+c.pause+"on: [infrastructure]}"))
			w.take(t)
			raw := w.lostUntil(t, w.stepsOf(t, f.ID)["flaky"].ID, pipelines.CauseStationRevoked, w.clk.Now().Add(c.left))
			if err := w.lose(t, raw); err != nil {
				t.Fatal(err)
			}
			s := w.stepsOf(t, f.ID)["flaky"]
			if c.want < 0 {
				if s.Attempt != 1 || s.Status != flight.StepFailed || !strings.Contains(pipelines.ExplainStep(s), "could not begin before the Flight's deadline") {
					t.Errorf("attempt %d is %s and says %q", s.Attempt, s.Status, pipelines.ExplainStep(s))
				}
				return
			}
			if c.want > 0 {
				if s.Attempt != 2 || s.Status != flight.StepPending || s.NotBefore == nil || !s.NotBefore.Equal(w.clk.Now().Add(c.want)) {
					t.Fatalf("attempt %d is %s until %v, want one that waits %s", s.Attempt, s.Status, s.NotBefore, c.want)
				}
				w.wantNothingToClaim(t)
				w.clk.Advance(c.want)
				w.runRetries(t)
			}
			w.runs(t, 2)
		})
	}
}

// A step whose failure is allowed is not among "the failed steps" of its Flight, so a lost one says that it has to be named to run again.
func TestALostStepWhoseFailureIsAllowedSaysHowToRunItAgain(t *testing.T) {
	w := newFlightWorld(t)
	for name, retry := range map[string]string{"never-asked": "", "used-up": ", retry: {times: 0, on: [infrastructure]}"} {
		f := w.planFlight(t, name, head+"  tell: {run: make, on_failure: continue"+retry+"}\n")
		w.take(t)
		if err := w.lose(t, w.lostRaw(t, w.stepsOf(t, f.ID)["tell"].ID, "")); err != nil {
			t.Fatal(err)
		}
		if words := pipelines.ExplainStep(w.stepsOf(t, f.ID)["tell"]); !strings.Contains(words, "name this step to run it again") || strings.Contains(words, "run the failed steps") {
			t.Errorf("%s: the step says %q", name, words)
		}
		if _, err := w.rerun(t, f.ID, pipelines.RerunSelection{Steps: []string{"tell"}}); err != nil {
			t.Errorf("%s: what it says does not work: %v", name, err)
		}
		w.runs(t, 1)
	}
}

// An attempt that was lost says what followed it, on its own row, whatever the later ones do.
func TestALostStepSaysWhatFollowedIt(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", flaky("{times: 1, on: [infrastructure]}"))
	for range 2 {
		h := w.take(t)
		if err := w.lose(t, w.lostRaw(t, w.stepsOf(t, f.ID)[h.work.Step].ID, "")); err != nil {
			t.Fatal(err)
		}
	}
	said := map[int]string{}
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		steps, err := w.flights.FlightSteps(ctx, u, f.ID, "", 0, 100)
		for _, s := range steps {
			if s.Name == "flaky" {
				said[s.Attempt] = pipelines.ExplainStep(s)
			}
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(said[1], "Another attempt followed") || strings.Contains(said[1], "used up") || !strings.Contains(said[2], "are used up") || strings.Contains(said[2], "followed") {
		t.Errorf("the attempts say %v", said)
	}
	late := w.planFlight(t, "late", flaky("{times: 1, wait: 1h, on: [infrastructure]}"))
	h := w.take(t)
	w.clk.Advance(23*time.Hour + time.Minute)
	if err := w.lose(t, w.lostRaw(t, w.stepsOf(t, late.ID)[h.work.Step].ID, "")); err != nil {
		t.Fatal(err)
	}
	if words := pipelines.ExplainStep(w.stepsOf(t, late.ID)["flaky"]); !strings.Contains(words, "could not begin before the Flight's deadline") {
		t.Errorf("the attempt with no time for another says %q", words)
	}
}

// The files of attempts that failed do not take the room of the one that works: the budget of a Flight counts the latest attempt of a step.
func TestTheFilesOfAnEarlierAttemptTakeNoRoom(t *testing.T) {
	b := newBytesWorldOf(t, "budget", head+"  build: {run: make, retry: 1, artifacts: [{name: dist, paths: [dist/]}]}\n")
	if err := b.cell.SetModuleSetting(t.Context(), b.a.Organization(), pipelines.Name, pipelines.SettingArtifactMaxFlightBytes, fmt.Sprint(1<<20)); err != nil {
		t.Fatal(err)
	}
	dist := pipelines.ArtifactResult{Name: "dist", Manifest: manifestOf("a")}
	b.store.put(b.held.item, b.held.fence, "artifact-1", tarObject(manifestOf("a"), 700<<10))
	in := failResult(b.held, pipelines.CodeScriptExit)
	in.Artifacts = []pipelines.ArtifactResult{dist}
	b.mustEnd(t, b.held, in)
	h := b.take(t)
	b.store.current[h.item] = h.fence
	b.store.put(h.item, h.fence, "artifact-1", tarObject(manifestOf("a"), 700<<10))
	in = okResult(h)
	in.Artifacts = []pipelines.ArtifactResult{dist}
	b.mustEnd(t, h, in)
	if got := b.artifacts(t); len(got) != 2 || b.entries(pipelines.KindArtifactDropped) != 0 {
		t.Errorf("the Flight kept %+v and dropped %d", got, b.entries(pipelines.KindArtifactDropped))
	}
}

// A Station that claims a step and is gone before it read what to run changed nothing: the step goes back to the queue by itself, however
// often that happens, with nothing about it in the definition. Once a Station read it, it is not offered again.
func TestAStepNoStationBeganGoesBackToTheQueue(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", chain)
	for range 5 {
		w.fix.ClaimQueued(t, w.station)
		w.fix.Advance(stations.Defaults().Lease + time.Second)
	}
	if s := w.stepsOf(t, f.ID)["a"]; s.Attempt != 1 || s.Status.Final() {
		t.Fatalf("the step nobody began: %+v", s)
	}
	h := w.take(t)
	w.fix.Advance(stations.Defaults().Lease + time.Second)
	w.wantNothingToClaim(t)
	if h.work.Step != "a" || h.work.Attempt != 1 {
		t.Errorf("the step that was read: %+v", h.work)
	}
}

// A failure the definition allows does not stop the Flight: what needs the step runs, the Flight succeeds and says how many failed.
func TestAnAllowedFailureLeavesTheFlightSucceeded(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", head+"  lint: {run: make lint, on_failure: continue}\n  build: {run: make build, needs: lint}\n")
	w.fails(t, pipelines.CodeScriptExit)
	s := w.stepsOf(t, f.ID)["lint"]
	if !s.FailureAllowed || s.Status != flight.StepFailed || !strings.Contains(pipelines.ExplainStep(s), "on_failure: continue") {
		t.Fatalf("the step that failed: %+v", s)
	}
	w.runs(t, 1)
	w.wantFlight(t, f.ID, flight.Succeeded, 1, map[string]flight.StepStatus{"lint": flight.StepFailed, "build": flight.StepSucceeded})
	facts := factsIn(t, w.entriesOf(pipelines.KindStepFinished)[0])
	if allowed, is := facts["failure_allowed"].(bool); !is || !allowed {
		t.Errorf("the entry of the step: %v", facts)
	}
}

// An allowed failure hides no other, and a step that is tried again has failed with leave only after its last attempt.
func TestAnAllowedFailureHidesNoOther(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", head+"  lint: {run: make lint, on_failure: continue, retry: 1}\n  test: {run: make test, needs: lint}\n  build: {run: make build, needs: test}\n")
	w.fails(t, pipelines.CodeScriptExit)
	if s := w.stepsOf(t, f.ID)["lint"]; s.FailureAllowed || s.Status != flight.StepQueued {
		t.Fatalf("lint has an attempt left: %+v", s)
	}
	w.fails(t, pipelines.CodeScriptExit)
	if s := w.stepsOf(t, f.ID)["lint"]; !s.FailureAllowed || s.Attempt != 2 {
		t.Fatalf("lint after its last attempt: %+v", s)
	}
	w.fails(t, pipelines.CodeScriptExit)
	w.wantFlight(t, f.ID, flight.Failed, 1, map[string]flight.StepStatus{"lint": flight.StepFailed, "test": flight.StepFailed, "build": flight.StepSkipped})
}

// A repeat of the failed steps leaves an allowed failure as it is and takes it over, also one that ended with 0 at its timeout.
func TestARepeatTakesAnAllowedFailureOver(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", head+"  lint: {run: make lint, on_failure: continue}\n  test: {run: make test, needs: lint}\n")
	h, zero := w.take(t), 0
	in := failResult(h, pipelines.CodeTimeout)
	in.ExitCode = &zero
	w.mustEnd(t, h, in)
	w.fails(t, pipelines.CodeScriptExit)
	sel := pipelines.RerunSelection{Failed: true}
	if p, err := w.planRerun(t, f.ID, sel); err != nil || len(p.Notes) != 0 || !slices.Equal(p.Runs, []string{"test"}) || len(p.Taken) != 1 || p.Taken[0].Status != flight.StepFailed {
		t.Errorf("the plan: %+v, %v", p, err)
	}
	again := w.mustRerun(t, f.ID, sel)
	if s := w.stepsOf(t, again.ID)["lint"]; s.Status != flight.StepFailed || !s.FailureAllowed || s.TakenFrom == nil {
		t.Errorf("the step that was taken over: %+v", s)
	}
	w.runs(t, 1)
	w.wantFlight(t, again.ID, flight.Succeeded, 1, map[string]flight.StepStatus{"lint": flight.StepFailed, "test": flight.StepSucceeded})
}

// The API says when the next attempt comes until it is queued, that a failure was allowed, how many were, and what the codes do not say.
func TestTheAPIShowsAttemptsAndAllowedFailures(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", head+"  lint: {run: make lint, on_failure: continue, retry: {times: 1, wait: 1m}}\n")
	w.fails(t, pipelines.CodeScriptExit)
	waits := pipelines.StepAsShown(w.stepsOf(t, f.ID)["lint"])
	if waits.NotBefore == nil || !waits.NotBefore.Equal(w.clk.Now().Add(time.Minute)) || waits.FailureAllowed || !strings.HasPrefix(waits.Explanation, "Attempt 1 failed.") {
		t.Errorf("the attempt that waits: %+v", waits)
	}
	w.clk.Advance(time.Minute)
	w.runRetries(t)
	if queued := pipelines.StepAsShown(w.stepsOf(t, f.ID)["lint"]); queued.NotBefore != nil || queued.Explanation != "" {
		t.Errorf("the attempt that was queued: %+v", queued)
	}
	w.fails(t, pipelines.CodeScriptExit)
	if ended := pipelines.StepAsShown(w.stepsOf(t, f.ID)["lint"]); !ended.FailureAllowed || ended.Explanation != "The Flight goes on without this step, because its definition says on_failure: continue." {
		t.Errorf("the step that failed with leave: %+v", ended)
	}
	clean, err := json.Marshal(pipelines.FlightAsShown(pipelines.Flight{Status: flight.Succeeded}))
	if err != nil || !strings.Contains(string(clean), `"allowed_failures":0`) {
		t.Errorf("a Flight with no such failure does not say so: %s, %v", clean, err)
	}
	if got := pipelines.FlightAsShown(w.flightOf(t, f.ID)); got.AllowedFailures != 1 || got.Status != "succeeded" {
		t.Errorf("the Flight: %+v", got)
	}
}
