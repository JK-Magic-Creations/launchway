package pipelines_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// watchedBuild is a build and a test, a step that tells of a failure, one that is only for a success and a clean-up at the end.
const watchedBuild = `defaults: {image: 'registry.example/tool:1'}
steps:
  - {name: build, run: make build}
  - {name: test, run: make test}
  - {name: tell, run: make tell, when: failed}
  - {name: publish, run: make publish}
  - {name: clean, run: make clean, when: always}
`

// Without a failure the step that tells of one is skipped, which stops nothing below it, and the clean-up runs last.
func TestAStepForAFailureIsSkippedWithoutOne(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", watchedBuild)
	if ran := w.runs(t, 4); !slices.Equal(ran, []string{"build", "test", "publish", "clean"}) {
		t.Errorf("ran %v", ran)
	}
	w.wantFlight(t, f.ID, flight.Succeeded, 0, map[string]flight.StepStatus{"build": flight.StepSucceeded, "test": flight.StepSucceeded,
		"tell": flight.StepSkipped, "publish": flight.StepSucceeded, "clean": flight.StepSucceeded})
	if s := w.stepsOf(t, f.ID)["tell"]; s.SkipKind != "condition" || s.Cause != pipelines.CauseNothingFailed || pipelines.ExplainStep(s) == "" {
		t.Errorf("the step for a failure: %+v", s)
	}
}

// After a failure, however far above, the step that tells of it and the clean-up run and read what failed. What waits for a success does not
// run behind them, though they succeeded, and the Flight has failed.
func TestAFailureRunsWhatIsForItAndNothingElse(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", watchedBuild)
	w.fails(t, pipelines.CodeScriptExit)
	for _, name := range []string{"tell", "clean"} {
		h := w.take(t)
		if h.work.Step != name || h.work.Env["LAUNCHWAY_FLIGHT_STATE"] != "failed" || h.work.Env["LAUNCHWAY_FAILED_STEPS"] != "build" {
			t.Errorf("want %s, which reads that build failed: %+v", name, h.work)
		}
		w.mustEnd(t, h, okResult(h))
	}
	w.wantNothingToClaim(t)
	w.wantFlight(t, f.ID, flight.Failed, 0, map[string]flight.StepStatus{"build": flight.StepFailed, "test": flight.StepSkipped,
		"tell": flight.StepSucceeded, "publish": flight.StepSkipped, "clean": flight.StepSucceeded})
}

// A clean-up waits for everything before it, also for what still runs beside a failure that already skipped the step it follows.
func TestACleanUpWaitsForEverythingBeforeIt(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", head+"  a: {run: make a}\n  b: {run: make b}\n  join: {run: make join, needs: [a, b]}\n  clean: {run: make clean, when: always}\n")
	a, b := w.take(t), w.take(t)
	w.mustEnd(t, a, failResult(a, pipelines.CodeScriptExit))
	if s := w.stepsOf(t, f.ID); s["join"].Status != flight.StepSkipped || s["clean"].Status != flight.StepPending {
		t.Fatalf("while b runs: %+v", s)
	}
	w.wantNothingToClaim(t)
	w.mustEnd(t, b, okResult(b))
	if ran := w.runs(t, 1); !slices.Equal(ran, []string{"clean"}) {
		t.Errorf("ran %v", ran)
	}
}

// A failure that is allowed, and an attempt that is followed by another, are told apart: the first runs the step for a failure though the
// Flight goes on, the second does not.
func TestAStepForAFailureRunsAfterAnAllowedOneButNotBeforeTheLastAttempt(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", head+"  lint: {run: make lint, retry: 1, on_failure: continue}\n  tell: {run: make tell, needs: lint, when: failed}\n")
	w.fails(t, pipelines.CodeScriptExit)
	if s := w.stepsOf(t, f.ID)["tell"]; s.Status != flight.StepPending {
		t.Fatalf("after the first attempt: %+v", s)
	}
	w.fails(t, pipelines.CodeScriptExit)
	h := w.take(t)
	if h.work.Step != "tell" || h.work.Env["LAUNCHWAY_FLIGHT_STATE"] != "succeeded" || h.work.Env["LAUNCHWAY_FAILED_STEPS"] != "lint" {
		t.Errorf("the step for the failure: %+v", h.work)
	}
	w.mustEnd(t, h, okResult(h))
	w.wantFlight(t, f.ID, flight.Succeeded, 1, map[string]flight.StepStatus{"lint": flight.StepFailed, "tell": flight.StepSucceeded})
}

// succeeds has the next step succeed.
func (w *flightWorld) succeeds(t *testing.T) {
	t.Helper()
	h := w.take(t)
	w.mustEnd(t, h, okResult(h))
}

// runCleanUp runs the jobs that end the time of a clean-up, and forgets them.
func (w *flightWorld) runCleanUp(t *testing.T) {
	t.Helper()
	due := w.queued.cleanUps
	w.queued.cleanUps = nil
	w.runJobs(t, due, w.flights.CleanUp)
}

// canceledInTest is a Flight of the watched build that was canceled while its test ran.
func (w *flightWorld) canceledInTest(t *testing.T) (id uuid.UUID, test held) {
	t.Helper()
	f := w.planFlight(t, "payments", watchedBuild)
	w.succeeds(t)
	test = w.take(t)
	w.mustCancel(t, f.ID, "")
	return f.ID, test
}

var cleanedUp = map[string]flight.StepStatus{"build": flight.StepSucceeded, "test": flight.StepCanceled, "tell": flight.StepCanceled, "publish": flight.StepCanceled, "clean": flight.StepSucceeded}

// A canceled Flight cleans up: once what ran has stopped, the steps that run always run, and nothing else does. They are not told to stop, and
// the Flight then ends canceled.
func TestACanceledFlightCleansUp(t *testing.T) {
	w := newFlightWorld(t)
	id, test := w.canceledInTest(t)
	w.wantNothingToClaim(t)
	w.mustEnd(t, test, stoppedResult(test))
	h := w.take(t)
	if h.work.Step != "clean" || h.work.Env["LAUNCHWAY_FLIGHT_STATE"] != "canceled" {
		t.Errorf("the clean-up: %+v", h.work)
	}
	if s := w.stepsOf(t, id)["clean"]; s.Stopping || w.leaseStops(t, h) {
		t.Errorf("the clean-up is being stopped: %+v", s)
	}
	w.clk.Advance(3 * time.Minute)
	w.runSilent(t)
	w.mustEnd(t, h, okResult(h))
	w.wantCanceled(t, id, pipelines.CauseCanceled, cleanedUp)
}

// A Station that does not stop its step holds the clean-up up for two minutes, not for good.
func TestACleanUpRunsAfterASilentStation(t *testing.T) {
	w := newFlightWorld(t)
	id, _ := w.canceledInTest(t)
	w.clk.Advance(2 * time.Minute)
	w.runSilent(t)
	if ran := w.runs(t, 1); !slices.Equal(ran, []string{"clean"}) {
		t.Errorf("ran %v", ran)
	}
	w.wantCanceled(t, id, pipelines.CauseCanceled, cleanedUp)
}

// A Station that does not answer may run its step until its lease ends, half an hour on. The clean-up waits for that end and has its whole
// fifteen minutes from there. A person who forces the end stops the clean-up with it.
func TestACleanUpWaitsForTheLeaseOfASilentStation(t *testing.T) {
	waiting := func(t *testing.T) (*flightWorld, uuid.UUID) {
		w := newOutageWorld(t)
		f := w.planFlight(t, "payments", watchedBuild)
		w.succeeds(t)
		w.takeSilent(t)
		w.pass(time.Minute)
		w.mustCancel(t, f.ID, "")
		for range 14 {
			w.pass(2 * time.Minute)
			w.runSilent(t)
			w.runCleanUp(t)
		}
		w.wantNothingToClaim(t)
		return w, f.ID
	}
	t.Run("the lease ends", func(t *testing.T) {
		w, id := waiting(t)
		w.pass(time.Minute)
		w.runSilent(t)
		w.pass(14 * time.Minute)
		w.runCleanUp(t)
		if ran := w.runs(t, 1); !slices.Equal(ran, []string{"clean"}) {
			t.Errorf("ran %v", ran)
		}
		w.wantCanceled(t, id, pipelines.CauseCanceled, cleanedUp)
	})
	t.Run("a person forces it", func(t *testing.T) {
		w, id := waiting(t)
		if _, err := w.force(t, id); err != nil {
			t.Fatal(err)
		}
		w.wantNothingToClaim(t)
		w.wantCanceled(t, id, pipelines.CauseCanceled, map[string]flight.StepStatus{"build": flight.StepSucceeded, "test": flight.StepCanceled,
			"tell": flight.StepCanceled, "publish": flight.StepCanceled, "clean": flight.StepCanceled})
	})
}

// The clean-up of a canceled Flight has fifteen minutes: what is left of it is then stopped, and ended without its Station when that is silent.
func TestACleanUpHasATime(t *testing.T) {
	left := map[string]flight.StepStatus{"build": flight.StepSucceeded, "test": flight.StepCanceled, "tell": flight.StepCanceled, "publish": flight.StepCanceled, "clean": flight.StepCanceled}
	t.Run("nobody takes it", func(t *testing.T) {
		w := newFlightWorld(t)
		id, test := w.canceledInTest(t)
		w.mustEnd(t, test, stoppedResult(test))
		w.clk.Advance(15*time.Minute - time.Second)
		w.runCleanUp(t)
		if s := w.stepsOf(t, id)["clean"]; s.Status != flight.StepQueued {
			t.Fatalf("before its time is over: %+v", s)
		}
		w.clk.Advance(time.Second)
		w.runCleanUp(t)
		w.wantCanceled(t, id, pipelines.CauseCanceled, left)
		w.wantNothingToClaim(t)
	})
	t.Run("it does not end", func(t *testing.T) {
		w := newFlightWorld(t)
		id, test := w.canceledInTest(t)
		w.mustEnd(t, test, stoppedResult(test))
		h := w.take(t)
		w.clk.Advance(15 * time.Minute)
		w.runCleanUp(t)
		if !w.leaseStops(t, h) || !w.stepsOf(t, id)["clean"].Stopping {
			t.Error("the Station of the clean-up is not told to stop")
		}
		// The job of the cancel itself, for the test that ran then, comes late: the Station of the clean-up still has its two minutes.
		told := slices.Clone(w.queued.silent)
		w.clk.Advance(time.Minute)
		w.runSilent(t)
		if s := w.stepsOf(t, id)["clean"]; s.Status != flight.StepRunning {
			t.Fatalf("a minute after its Station was told to stop: %+v", s)
		}
		w.queued.silent = told
		w.clk.Advance(time.Minute)
		w.runSilent(t)
		w.wantCanceled(t, id, pipelines.CauseCanceled, left)
	})
}

// A clean-up that is lost, or fails, in a canceled Flight is tried again as its definition says, while there is time.
func TestACleanUpIsTriedAgainInACanceledFlight(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", head+"  a: {run: make a}\n  clean: {run: make clean, when: always, retry: {times: 2, wait: 10m, on: [exit, infrastructure]}}\n")
	a := w.take(t)
	w.mustCancel(t, f.ID, "")
	w.mustEnd(t, a, stoppedResult(a))
	w.take(t)
	if err := w.lose(t, w.lostRaw(t, w.stepsOf(t, f.ID)["clean"].ID, "")); err != nil {
		t.Fatal(err)
	}
	w.clk.Advance(10 * time.Minute)
	w.runRetries(t)
	w.fails(t, pipelines.CodeScriptExit)
	w.wantCanceled(t, f.ID, pipelines.CauseCanceled, map[string]flight.StepStatus{"a": flight.StepCanceled, "clean": flight.StepFailed})
}

// A repeat of the failed steps runs the clean-up behind them again, and the step for a failure decides anew.
func TestARepeatCleansUpAgain(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", watchedBuild)
	w.succeeds(t)
	w.fails(t, pipelines.CodeScriptExit)
	w.runs(t, 2)
	again := w.mustRerun(t, f.ID, pipelines.RerunSelection{Failed: true})
	if ran := w.runs(t, 3); !slices.Equal(ran, []string{"test", "publish", "clean"}) {
		t.Errorf("the repeat ran %v", ran)
	}
	w.wantFlight(t, again.ID, flight.Succeeded, 0, map[string]flight.StepStatus{"build": flight.StepSucceeded, "test": flight.StepSucceeded,
		"tell": flight.StepSkipped, "publish": flight.StepSucceeded, "clean": flight.StepSucceeded})
}

// A Flight no Station began a step of has nothing to clean up: a cancel ends all its steps, those that run always too.
func TestACancelBeforeAnyStepBeganRunsNoCleanUp(t *testing.T) {
	w := newFlightWorld(t)
	f := w.planFlight(t, "payments", watchedBuild)
	w.mustCancel(t, f.ID, "")
	w.wantNothingToClaim(t)
	w.wantCanceled(t, f.ID, pipelines.CauseCanceled, map[string]flight.StepStatus{"build": flight.StepCanceled, "test": flight.StepCanceled,
		"tell": flight.StepCanceled, "publish": flight.StepCanceled, "clean": flight.StepCanceled})
}

// A newer push that is replaced while it waits for an older Flight never runs its clean-up, which would run beside that older one.
func TestAReplacedFlightThatWaitedRunsNoCleanUp(t *testing.T) {
	w := newOutageWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	source := "supersede: true\n" + replacing + "  clean: {run: make clean, when: always}\n"
	older, h := w.pushRunning(t, repo, "refs/heads/topic", source, 1)
	waits := w.pushPlanned(t, repo, "refs/heads/topic", source, 2)
	w.runReplaces(t)
	if got := w.flightOf(t, waits.ID); got.WaitReason != flight.WaitOlderStopping {
		t.Fatalf("the second Flight waits for %q", got.WaitReason)
	}
	w.pushPlanned(t, repo, "refs/heads/topic", source, 3)
	w.runReplaces(t)
	w.wantNothingToClaim(t)
	w.wantCanceled(t, waits.ID, pipelines.CauseReplaced, map[string]flight.StepStatus{"build": flight.StepCanceled, "ship": flight.StepCanceled, "clean": flight.StepCanceled})
	w.mustEnd(t, h, stoppedResult(h))
	if c := w.take(t); c.work.Step != "clean" || w.stepsOf(t, older.ID)["clean"].Status != flight.StepRunning {
		t.Errorf("the older Flight began a step and cleans up first, not %+v", c.work)
	}
}

// A person who cancels once more, or forces the end, stops the clean-up at once, whether it runs, waits for a Station, or waits for a step that
// stops. A program that repeats its request does not.
func TestASecondCancelStopsTheCleanUp(t *testing.T) {
	left := map[string]flight.StepStatus{"build": flight.StepSucceeded, "test": flight.StepCanceled, "tell": flight.StepCanceled, "publish": flight.StepCanceled, "clean": flight.StepCanceled}
	again := map[string]func(*flightWorld, *testing.T, uuid.UUID){
		"a second cancel": func(w *flightWorld, t *testing.T, id uuid.UUID) { w.mustCancel(t, id, "") },
		"force": func(w *flightWorld, t *testing.T, id uuid.UUID) {
			if _, err := w.force(t, id); err != nil {
				t.Fatal(err)
			}
		},
	}
	for name, stop := range again {
		t.Run(name+", while it is queued", func(t *testing.T) {
			w := newFlightWorld(t)
			id, test := w.canceledInTest(t)
			w.mustEnd(t, test, stoppedResult(test))
			stop(w, t, id)
			w.wantNothingToClaim(t)
			w.wantCanceled(t, id, pipelines.CauseCanceled, left)
			if n := len(w.entriesOf(pipelines.KindCleanUpStopped)); n != 1 {
				t.Errorf("%d entries say that the clean-up was stopped, want 1", n)
			}
		})
		t.Run(name+", while it runs", func(t *testing.T) {
			w := newFlightWorld(t)
			id, test := w.canceledInTest(t)
			w.mustEnd(t, test, stoppedResult(test))
			h := w.take(t)
			stop(w, t, id)
			if !w.leaseStops(t, h) || !w.stepsOf(t, id)["clean"].Stopping {
				t.Error("the Station of the clean-up is not told to stop")
			}
			w.mustEnd(t, h, stoppedResult(h))
			w.wantCanceled(t, id, pipelines.CauseCanceled, left)
		})
		t.Run(name+", before its turn", func(t *testing.T) {
			w := newFlightWorld(t)
			id, test := w.canceledInTest(t)
			stop(w, t, id)
			w.mustEnd(t, test, stoppedResult(test))
			w.wantNothingToClaim(t)
			w.wantCanceled(t, id, pipelines.CauseCanceled, left)
		})
	}
	t.Run("a program asks again", func(t *testing.T) {
		w := newFlightWorld(t)
		id, test := w.canceledInTest(t)
		if err := w.units.Do(actortest.Token(t.Context(), uuid.New(), uuid.New(), uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
			_, err := w.flights.Cancel(ctx, u, id, "")
			return err
		}); err != nil {
			t.Fatal(err)
		}
		w.mustEnd(t, test, stoppedResult(test))
		w.runs(t, 1)
		w.wantCanceled(t, id, pipelines.CauseCanceled, cleanedUp)
	})
}

// A clean-up a person stopped gets no new time from a Station that does not answer: its step was told to stop, and nothing of it begins again.
func TestAStoppedCleanUpGetsNoNewTimeFromASilentStation(t *testing.T) {
	w := newOutageWorld(t)
	f := w.planFlight(t, "payments", "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  a: {run: make a}\n  b: {run: make b}\n  clean: {run: make clean, when: always, needs: a}\n")
	a := w.takeNamed(t, "a")
	w.mustEnd(t, a, okResult(a))
	b := w.takeNamed(t, "b")
	w.fix.Renew(t, w.station, b.item, b.fence) // and is not heard of after that
	clean := w.takeNamed(t, "clean")
	w.mustCancel(t, f.ID, "")
	w.mustCancel(t, f.ID, "")
	stopped := w.flightOf(t, f.ID).Cancel.CleanUpEndsAt
	w.pass(time.Minute)
	w.fix.Renew(t, w.station, clean.item, clean.fence)
	w.pass(time.Minute)
	w.runSilent(t)
	if n := len(w.entriesOf(pipelines.KindCleanUpHeld)); n != 0 {
		t.Errorf("%d entries give the clean-up new time", n)
	}
	if now := w.flightOf(t, f.ID).Cancel.CleanUpEndsAt; stopped == nil || now == nil || !now.Equal(*stopped) {
		t.Errorf("the clean-up ends at %v, and was stopped at %v", now, stopped)
	}
}

// The clean-up that waited for a silent Station is tried again within its own fifteen minutes, which began when that Station was given up.
func TestACleanUpIsTriedAgainInItsOwnTime(t *testing.T) {
	w := newOutageWorld(t)
	f := w.planFlight(t, "payments", head+"  a: {run: make a}\n  clean: {run: make clean, when: always, retry: {times: 1, wait: 1m, on: [exit]}}\n")
	w.takeSilent(t)
	w.pass(time.Minute)
	w.mustCancel(t, f.ID, "")
	for range 14 {
		w.pass(2 * time.Minute)
		w.runSilent(t)
		w.runCleanUp(t)
	}
	w.pass(time.Minute)
	w.runSilent(t)
	w.fails(t, pipelines.CodeScriptExit)
	w.pass(time.Minute)
	w.runRetries(t)
	if ran := w.runs(t, 1); !slices.Equal(ran, []string{"clean"}) {
		t.Errorf("ran again %v", ran)
	}
	w.wantCanceled(t, f.ID, pipelines.CauseCanceled, map[string]flight.StepStatus{"a": flight.StepCanceled, "clean": flight.StepSucceeded})
}
