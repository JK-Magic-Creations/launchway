package pipelines_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// newOutageWorld is a flightWorld whose queue of Station work and whose units go by one time, which pass moves on.
func newOutageWorld(t *testing.T) *flightWorld {
	t.Helper()
	w := newFlightWorld(t)
	w.fix.AdvanceTo(w.clk.Now())
	return w
}

func (w *flightWorld) pass(d time.Duration) {
	w.clk.Advance(d)
	w.fix.Advance(d)
}

// takeSilent has the Station take the next step and renew once, which tells it how long it keeps the step. It is not heard of after that.
func (w *flightWorld) takeSilent(t *testing.T) (held, stations.Renewal) {
	t.Helper()
	h := w.take(t)
	return h, w.fix.Renew(t, w.station, h.item, h.fence)
}

func (w *flightWorld) force(t *testing.T, id uuid.UUID) (f pipelines.Flight, err error) {
	t.Helper()
	err = w.units.Do(actortest.User(t.Context(), person, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) (e error) {
		f, e = w.flights.Force(ctx, u, id)
		return e
	})
	return f, err
}

const longLease = 30 * time.Minute

const single = "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n"

// A step that nothing repeats by itself when its Station is lost is kept through an outage, for as long as the setting says. One that is
// repeated, or whose definition asks for it, has the common lease, after which another attempt may begin.
func TestHowLongAStationKeepsAStepDependsOnWhetherItIsRepeated(t *testing.T) {
	short := stations.Defaults().Lease
	for name, c := range map[string]struct {
		step, setting string
		want          time.Duration
	}{
		"no retry":                    {"run: make", "", longLease},
		"a retry for other causes":    {"run: make, retry: 2", "", longLease},
		"a retry when it is lost":     {"run: make, retry: {times: 1, on: [infrastructure]}", "", short},
		"no times to repeat it":       {"run: make, retry: {times: 0, on: [infrastructure]}", "", longLease},
		"it asks for the strict form": {"run: make, if_disconnected: stop", "", short},
		"it asks for the default":     {"run: make, if_disconnected: continue", "", longLease},
		"the Organization says less":  {"run: make", "5", 5 * time.Minute},
	} {
		t.Run(name, func(t *testing.T) {
			w := newOutageWorld(t)
			if c.setting != "" {
				if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingSilentStationMinutes, c.setting); err != nil {
					t.Fatal(err)
				}
			}
			w.planFlight(t, "payments", head+"  build: {"+c.step+"}\n")
			if _, got := w.takeSilent(t); got.Lease != c.want {
				t.Errorf("the Station keeps the step for %s, want %s", got.Lease, c.want)
			}
		})
	}
}

// The last attempt of a step that is repeated when it is lost is one that nothing repeats, so it outlasts an outage as any other.
func TestTheLastAttemptIsKeptThroughAnOutage(t *testing.T) {
	w := newOutageWorld(t)
	f := w.planFlight(t, "payments", flaky("{times: 1, on: [infrastructure]}"))
	w.takeSilent(t)
	if err := w.lose(t, w.lostRaw(t, w.stepsOf(t, f.ID)["flaky"].ID, "")); err != nil {
		t.Fatal(err)
	}
	if _, got := w.takeSilent(t); got.Lease != longLease {
		t.Errorf("the second and last attempt is kept for %s, want %s", got.Lease, longLease)
	}
}

// A step whose Station does not answer shows since when, and until when its result is taken; nobody else is given it. The late report counts,
// once, and the Flight goes on.
func TestTheLateReportOfASilentStationIsTakenOnce(t *testing.T) {
	w := newOutageWorld(t)
	f := w.planFlight(t, "payments", chain)
	h, _ := w.takeSilent(t)
	heard := w.clk.Now()
	w.pass(20 * time.Second)
	if s := w.stepsOf(t, f.ID)["a"]; s.Silent != nil {
		t.Errorf("a Station that missed one renewal is called silent since %s", s.Silent.Renewed)
	}
	w.pass(20 * time.Minute)
	s := w.stepsOf(t, f.ID)["a"]
	if s.Status != flight.StepRunning || s.Silent == nil || !s.Silent.Renewed.Equal(heard) || !s.Silent.Until.Equal(heard.Add(longLease)) {
		t.Fatalf("the step is %s and silent %+v, want one that runs and is silent since %s", s.Status, s.Silent, heard)
	}
	if words := pipelines.ExplainStep(s); !strings.Contains(words, "has not answered since 2026-01-02 03:04 UTC") || !strings.Contains(words, "until 2026-01-02 03:34 UTC") {
		t.Errorf("the step says %q", words)
	}
	w.wantNothingToClaim(t)
	for i, want := range []bool{false, true} {
		if replayed, err := w.endStep(t, h, okResult(h)); err != nil || replayed != want {
			t.Fatalf("report %d: replayed %v, %v", i+1, replayed, err)
		}
	}
	if s = w.stepsOf(t, f.ID)["a"]; s.Status != flight.StepSucceeded || s.Silent != nil || s.MayRunUntil != nil {
		t.Errorf("the step after its report: %+v", s)
	}
	if n := len(w.entriesOf(pipelines.KindStepFinished)); n != 1 {
		t.Errorf("%d entries of the end of the step, want 1", n)
	}
	w.runs(t, 2)
}

// A Flight that is canceled, by a person or at its deadline, while the Station of a step does not answer goes on stopping until the Station
// answers or its lease is over: only then nothing of it runs any more. The step says so.
func TestACanceledFlightWaitsForASilentStationUntilItsLeaseIsOver(t *testing.T) {
	for name, c := range map[string]struct {
		cause string
		stop  func(w *flightWorld, t *testing.T, id uuid.UUID)
	}{
		"a person":     {pipelines.CauseCanceled, func(w *flightWorld, t *testing.T, id uuid.UUID) { t.Helper(); w.mustCancel(t, id, "") }},
		"the deadline": {pipelines.CauseDeadline, func(w *flightWorld, t *testing.T, _ uuid.UUID) { t.Helper(); w.runDeadlines(t) }},
	} {
		t.Run(name, func(t *testing.T) {
			w := newOutageWorld(t)
			f := w.planFlight(t, "payments", diamond)
			h := w.take(t)
			w.pass(24*time.Hour - 10*time.Minute)
			until := w.fix.Renew(t, w.station, h.item, h.fence).LeaseExpires
			w.pass(10 * time.Minute)
			c.stop(w, t, f.ID)
			for w.clk.Now().Before(until.Add(-3 * time.Minute)) {
				w.pass(2 * time.Minute)
				w.runSilent(t)
			}
			stopping := map[string]flight.StepStatus{"a": flight.StepRunning, "b": flight.StepCanceled, "c": flight.StepCanceled}
			w.wantStopping(t, f.ID, stopping)
			s := w.stepsOf(t, f.ID)["a"]
			if words := pipelines.ExplainStep(s); !strings.Contains(words, "could not be told to stop the step") || !strings.Contains(words, "by 2026-01-03 03:24 UTC at the latest") || !strings.Contains(words, "with force") {
				t.Errorf("the step that is stopped says %q", words)
			}
			w.pass(until.Sub(w.clk.Now()) - time.Second)
			w.runSilent(t)
			w.wantStopping(t, f.ID, stopping)
			w.pass(time.Second)
			w.runSilent(t)
			w.wantCanceled(t, f.ID, c.cause, allCanceled)
			if s = w.stepsOf(t, f.ID)["a"]; s.Cause != pipelines.CauseStationSilent || s.MayRunUntil != nil {
				t.Errorf("the step ended with the cause %q, and may run until %v", s.Cause, s.MayRunUntil)
			}
		})
	}
}

// A Station that answers again during a cancel hears of it at its next renewal, and what it reports ends the Flight.
func TestASilentStationThatComesBackHearsOfTheCancel(t *testing.T) {
	w := newOutageWorld(t)
	f := w.planFlight(t, "payments", diamond)
	h, _ := w.takeSilent(t)
	w.pass(3 * time.Minute)
	w.mustCancel(t, f.ID, "")
	w.pass(2 * time.Minute)
	w.runSilent(t)
	if !w.leaseStops(t, h) {
		t.Fatal("the Station that answers again does not hear that the step is stopped")
	}
	w.mustEnd(t, h, stoppedResult(h))
	w.wantCanceled(t, f.ID, pipelines.CauseCanceled, allCanceled)
}

// A Station that answers and does not end the step has two minutes, as before.
func TestAStationThatAnswersAndDoesNotStopIsRefusedAfterTwoMinutes(t *testing.T) {
	w := newOutageWorld(t)
	f := w.planFlight(t, "payments", diamond)
	h, _ := w.takeSilent(t)
	w.mustCancel(t, f.ID, "")
	w.pass(2 * time.Minute)
	until := w.fix.Renew(t, w.station, h.item, h.fence).LeaseExpires
	w.runSilent(t)
	w.wantCanceled(t, f.ID, pipelines.CauseCanceled, allCanceled)
	if s := w.stepsOf(t, f.ID)["a"]; s.MayRunUntil == nil || !s.MayRunUntil.Equal(until) {
		t.Errorf("the step may run until %v, want the end of its lease %s", s.MayRunUntil, until)
	}
	if _, err := w.endStep(t, h, stoppedResult(h)); !errors.Is(err, stations.ErrFence) {
		t.Errorf("a report after that: %v, want a refusal", err)
	}
}

// Whoever knows that a machine is gone ends a canceled Flight by force. The entry names them and says until when the step may still run, and
// so does the step; the same step of a repeat waits for that time. Before the cancel, and while the Station answers, force is refused.
func TestForceEndsAFlightWhoseStationDoesNotAnswer(t *testing.T) {
	w := newOutageWorld(t)
	f := w.planFlight(t, "payments", diamond)
	h, _ := w.takeSilent(t)
	if _, err := w.force(t, f.ID); !errors.Is(err, pipelines.ErrEnded) || !strings.Contains(refusal(err), "was not canceled") {
		t.Errorf("force on a Flight nobody canceled: %v", err)
	}
	w.mustCancel(t, f.ID, "")
	if _, err := w.force(t, f.ID); !errors.Is(err, pipelines.ErrEnded) || !strings.Contains(refusal(err), "nothing to force") {
		t.Errorf("force while the Station answers: %v", err)
	}
	w.pass(5 * time.Minute)
	ends := w.clk.Now().Add(longLease - 5*time.Minute)
	if got, err := w.force(t, f.ID); err != nil || got.Status != flight.Canceled {
		t.Fatalf("force: %s, %v", got.Status, err)
	}
	w.wantCanceled(t, f.ID, pipelines.CauseCanceled, allCanceled)
	rows := w.entriesOf(pipelines.KindStopForced)
	if len(rows) != 1 || rows[0].Actor.Ref != person || factsIn(t, rows[0])["may_run_until"] != ends.Format(time.RFC3339) {
		t.Errorf("the entries of the force: %+v", rows)
	}
	s := w.stepsOf(t, f.ID)["a"]
	if s.MayRunUntil == nil || !s.MayRunUntil.Equal(ends) || !strings.Contains(pipelines.ExplainStep(s), "may still have been running there until 2026-01-02 03:34 UTC") {
		t.Errorf("the step may run until %v and says %q", s.MayRunUntil, pipelines.ExplainStep(s))
	}
	if err := w.endStepErr(t, h, okResult(h)); !errors.Is(err, stations.ErrFence) {
		t.Errorf("a late report after the force: %v, want a refusal", err)
	}
	if _, err := w.force(t, f.ID); !errors.Is(err, pipelines.ErrEnded) {
		t.Errorf("force on a Flight that ended: %v", err)
	}
	w.repeatsWait(t, f.ID, ends)
}

// repeatsWait checks that the step a of a repeat of a repeat of the Flight waits until the time, and its step b for nothing.
func (w *flightWorld) repeatsWait(t *testing.T, id uuid.UUID, ends time.Time) {
	t.Helper()
	first := w.mustRerun(t, id, pipelines.RerunSelection{})
	w.mustCancel(t, first.ID, "")
	g := w.mustRerun(t, first.ID, pipelines.RerunSelection{}) // a repeat of a repeat waits for the first Flight too
	if again := w.stepsOf(t, g.ID); again["a"].Status != flight.StepPending || again["a"].NotBefore == nil || !again["a"].NotBefore.Equal(ends) || again["b"].Status != flight.StepQueued {
		t.Fatalf("the repeat: a is %s until %v, b is %s; want a to wait until %s and b not", again["a"].Status, again["a"].NotBefore, again["b"].Status, ends)
	}
	if words := pipelines.ExplainStep(w.stepsOf(t, g.ID)["a"]); !strings.Contains(words, "may still be running this step") {
		t.Errorf("the step that waits says %q", words)
	}
	w.runs(t, 1) // b, and nothing else
	w.pass(ends.Sub(w.clk.Now()))
	w.runRetries(t)
	w.runs(t, 2)
}

// A Flight is repeated twice, and the first repeat is stopping while its Station does not answer: the step of the second waits until the Station
// said how it ended, or its lease is over, whichever comes first.
func TestASecondRepeatWaitsForTheFirstThatIsStopping(t *testing.T) {
	for name, end := range map[string]func(w *flightWorld, t *testing.T, h held, until time.Time){
		"its Station answers": func(w *flightWorld, t *testing.T, h held, _ time.Time) {
			t.Helper()
			w.fix.Renew(t, w.station, h.item, h.fence)
			w.mustEnd(t, h, stoppedResult(h))
		},
		"its lease ends": func(w *flightWorld, t *testing.T, _ held, until time.Time) {
			t.Helper()
			for w.clk.Now().Before(until.Add(-time.Minute)) {
				w.pass(time.Minute)
				w.runRetries(t)
				w.wantNothingToClaim(t)
			}
			w.pass(until.Sub(w.clk.Now()))
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newOutageWorld(t)
			f := w.planFlight(t, "payments", single)
			w.runs(t, 1)
			g := w.mustRerun(t, f.ID, pipelines.RerunSelection{})
			h, lease := w.takeSilent(t)
			w.pass(5 * time.Minute)
			w.mustCancel(t, g.ID, "")
			again := w.mustRerun(t, f.ID, pipelines.RerunSelection{})
			w.wantNothingToClaim(t)
			if s := w.stepsOf(t, again.ID)["build"]; s.Status != flight.StepPending || s.NotBefore == nil || !s.NotBefore.Equal(lease.LeaseExpires) || !strings.Contains(pipelines.ExplainStep(s), "at the latest") {
				t.Errorf("the step of the second repeat is %s until %v and says %q, want it to wait for %s at the latest", s.Status, s.NotBefore, pipelines.ExplainStep(s), lease.LeaseExpires)
			}
			w.pass(10 * time.Second)
			w.runRetries(t)
			w.wantNothingToClaim(t)
			end(w, t, h, lease.LeaseExpires)
			w.pass(10 * time.Second)
			w.runRetries(t)
			if s := w.stepsOf(t, again.ID)["build"]; s.Status != flight.StepQueued {
				t.Errorf("the step of the second repeat is %s until %v, want it queued", s.Status, s.NotBefore)
			}
			if name == "its lease ends" {
				w.wantNothingToClaim(t) // this claim finds the item of the first repeat lost
			}
			w.runs(t, 1)
		})
	}
}

// A newer push waits with its steps until the Flights of older pushes to its branch have ended, and says so. Another branch waits for nothing.
func TestANewerPushWaitsForTheOlderFlightThatIsStopping(t *testing.T) {
	w := newOutageWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	source := "supersede: true\n" + replacing
	older, h := w.pushRunning(t, repo, "refs/heads/topic", source, 1)
	w.fix.Renew(t, w.station, h.item, h.fence)
	w.pass(5 * time.Minute)
	if err := w.onPush(t, pushNumbered(t, uuid.New(), repo, "refs/heads/topic", 2)); err != nil {
		t.Fatal(err)
	}
	newer := w.flightsOf(t, "p")[0]
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.reportPushed(t, item, fence, source)
	w.runReplaces(t)
	w.wantStopping(t, older.ID, map[string]flight.StepStatus{"build": flight.StepRunning, "ship": flight.StepCanceled})
	if got := w.flightOf(t, newer.ID); got.WaitReason != flight.WaitOlderStopping || got.Status != flight.Queued {
		t.Errorf("the newer Flight is %s and waits for %q, want for the older one", got.Status, got.WaitReason)
	}
	w.wantNothingToClaim(t)
	other, _ := w.pushRunning(t, repo, "refs/heads/other", source, 3)
	w.wantOpen(t, "a Flight of another branch", other.ID)
	w.pass(10 * time.Second)
	w.runStarts(t)
	w.wantNothingToClaim(t)
	w.mustEnd(t, h, stoppedResult(h))
	w.pass(10 * time.Second)
	w.runStarts(t)
	if got := w.flightOf(t, newer.ID); got.WaitReason != flight.WaitNoStation {
		t.Errorf("once the older one ended the newer waits for %q", got.WaitReason)
	}
	w.runs(t, 2)
}

// silentOlder is a newer push that waits for an older one whose Station took its step and has not been heard of for five minutes.
func (w *flightWorld) silentOlder(t *testing.T, repo uuid.UUID) (older, newer pipelines.Flight, h held, ends time.Time) {
	t.Helper()
	w.linked(t, "p", repo)
	source := "supersede: true\n" + replacing
	older, h = w.pushRunning(t, repo, "refs/heads/topic", source, 1)
	ends = w.fix.Renew(t, w.station, h.item, h.fence).LeaseExpires
	w.pass(5 * time.Minute)
	newer = w.pushPlanned(t, repo, "refs/heads/topic", source, 2)
	w.runReplaces(t)
	return older, newer, h, ends
}

func (w *flightWorld) wantWaitingForOlder(t *testing.T, id uuid.UUID, want bool) {
	t.Helper()
	if got := w.flightOf(t, id); (got.WaitReason == flight.WaitOlderStopping) != want {
		t.Fatalf("at %s the newer Flight is %s and waits for %q, want it to wait for the older: %v", w.clk.Now().Format(time.TimeOnly), got.Status, got.WaitReason, want)
	}
}

// An older Flight that ended without the word of its Station may still run there: by force, because its Station was revoked, or because the
// Station answers and does not stop. The newer push waits for the end of that lease, not only for the end of the Flight.
func TestANewerPushWaitsForWhatMayStillRunOfAFlightThatEnded(t *testing.T) {
	for name, end := range map[string]func(w *flightWorld, t *testing.T, older pipelines.Flight, h held, ends time.Time) time.Time{
		"by force": func(w *flightWorld, t *testing.T, older pipelines.Flight, _ held, ends time.Time) time.Time {
			t.Helper()
			if _, err := w.force(t, older.ID); err != nil {
				t.Fatal(err)
			}
			return ends
		},
		"its Station was revoked": func(w *flightWorld, t *testing.T, older pipelines.Flight, _ held, ends time.Time) time.Time {
			t.Helper()
			if err := w.lose(t, w.lostUntil(t, w.stepsOf(t, older.ID)["build"].ID, pipelines.CauseStationRevoked, ends)); err != nil {
				t.Fatal(err)
			}
			return ends
		},
		"it answers and does not stop": func(w *flightWorld, t *testing.T, _ pipelines.Flight, h held, _ time.Time) time.Time {
			t.Helper()
			w.pass(2 * time.Minute)
			ends := w.fix.Renew(t, w.station, h.item, h.fence).LeaseExpires
			w.runSilent(t)
			return ends
		},
	} {
		t.Run(name, func(t *testing.T) {
			w := newOutageWorld(t)
			older, newer, h, ends := w.silentOlder(t, w.repository("repo"))
			ends = end(w, t, older, h, ends)
			if got := w.flightOf(t, older.ID); !got.Status.Final() {
				t.Fatalf("the older Flight is %s, want one that ended", got.Status)
			}
			w.pass(10 * time.Second)
			w.runStarts(t)
			w.wantWaitingForOlder(t, newer.ID, true)
			w.wantNothingToClaim(t)
			w.pass(ends.Sub(w.clk.Now()) - time.Second)
			w.runStarts(t)
			w.wantWaitingForOlder(t, newer.ID, true)
			w.pass(time.Second)
			w.runStarts(t)
			w.wantWaitingForOlder(t, newer.ID, false)
			w.runs(t, 2)
		})
	}
}

// A push that comes after the older Flight was ended by force waits as one that came before.
func TestAPushAfterAForcedEndWaitsForTheLease(t *testing.T) {
	w := newOutageWorld(t)
	repo := w.repository("repo")
	older, _, _, ends := w.silentOlder(t, repo)
	if _, err := w.force(t, older.ID); err != nil {
		t.Fatal(err)
	}
	last := w.pushPlanned(t, repo, "refs/heads/topic", "supersede: true\n"+replacing, 3)
	w.runReplaces(t)
	w.wantWaitingForOlder(t, last.ID, true)
	w.pass(ends.Sub(w.clk.Now()))
	w.runStarts(t)
	w.wantWaitingForOlder(t, last.ID, false)
}

// A Flight that waits is started once the older ones have ended, whatever else changed: its branch became the default one, so that it replaces
// nothing any more; a server before this one took the job that cancels; or the job that starts it was given up, and the next Flight of the
// pipeline finds it.
func TestAFlightThatWaitsForOlderOnesIsAlwaysStarted(t *testing.T) {
	for name, change := range map[string]func(w *flightWorld, t *testing.T, repo uuid.UUID){
		"its branch is the default one now": func(w *flightWorld, _ *testing.T, repo uuid.UUID) { w.repos.branch[repo] = "topic" },
		"an older server took the job":      func(w *flightWorld, _ *testing.T, _ uuid.UUID) { w.queued.replaces = nil },
		"the job was given up":              func(w *flightWorld, _ *testing.T, _ uuid.UUID) { w.queued.starts = nil },
	} {
		t.Run(name, func(t *testing.T) {
			w := newOutageWorld(t)
			repo := w.repository("repo")
			w.linked(t, "p", repo)
			source := "supersede: true\n" + replacing
			_, h := w.pushRunning(t, repo, "refs/heads/topic", source, 1)
			newer := w.pushPlanned(t, repo, "refs/heads/topic", source, 2)
			change(w, t, repo)
			w.runReplaces(t)
			w.runStarts(t)
			w.wantWaitingForOlder(t, newer.ID, true)
			if name == "the job was given up" {
				w.queued.starts = nil
			}
			w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
			w.pass(10 * time.Second)
			if name == "the job was given up" {
				if _, err := w.start(t, w.a, "p", "refs/heads/other"); err != nil {
					t.Fatal(err)
				}
			}
			w.runStarts(t)
			w.wantWaitingForOlder(t, newer.ID, false)
		})
	}
}

// The jobs that a server before this one would do wrongly have names it does not know, and what it queued is still done here.
func TestTheJobsOfAnOutageHaveNamesThatEarlierServersDoNotTake(t *testing.T) {
	w := newOutageWorld(t)
	f := w.planFlight(t, "payments", diamond)
	w.takeSilent(t)
	w.mustCancel(t, f.ID, "")
	const before = "pipelines.flight_stop_silent"
	if n := len(w.queued.silent); n != 1 || w.queued.silent[0].kind == before {
		t.Errorf("the cancel queued %+v, want one job that an earlier server leaves", w.queued.silent)
	}
	known := map[string]bool{}
	for _, j := range (pipelines.Module{}).Manifest().Jobs {
		known[j.Kind] = true
	}
	for _, kind := range []string{before, pipelines.JobSilent, pipelines.JobStartWaiting} {
		if !known[kind] {
			t.Errorf("the module takes no job of the kind %s", kind)
		}
	}
}
