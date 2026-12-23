package pipelines_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

const onlyMain = "defaults: {image: 'registry.example/tool:1'}\non: {push: {branches: [main]}}\nsteps:\n  build: {run: make}\n"

// unread has the Station take the read of a definition and report that it failed with a code.
func (w *flightWorld) unread(t *testing.T, code string) {
	t.Helper()
	item, fence := w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, item, pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: code}); err != nil {
		t.Fatal(err)
	}
}

func (w *flightWorld) runReads(t *testing.T) {
	t.Helper()
	due := w.queued.reads
	w.queued.reads = nil
	w.runJobs(t, due, w.flights.ReadAgain)
}

// unreachableToTheEnd has every read of the definition fail because the Git server does not answer, until nothing is asked for again, and says how
// many reads that were.
func (w *flightWorld) unreachableToTheEnd(t *testing.T) int {
	t.Helper()
	for reads := 1; reads < 50; reads++ {
		w.unread(t, pipelines.CodeUnreachable)
		if len(w.queued.reads) == 0 {
			return reads
		}
		w.runReads(t)
	}
	t.Fatal("the definition is read again for ever")
	return 0
}

// A Git server that is away for a moment fails no Flight: the definition is read again after a pause, and the Flight goes on as if nothing had
// been. It says meanwhile what it waits for, and a job that comes twice asks for one read.
func TestADefinitionIsReadAgainWhenTheGitServerDidNotAnswer(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	f := w.mustStart(t, w.a, "payments", "")
	w.unread(t, pipelines.CodeUnreachable)
	got := w.flightOf(t, f.ID)
	if got.Status != flight.Queued || got.WaitReason != flight.WaitGitServer || got.Cause != "" || len(got.Problems) != 0 {
		t.Fatalf("the Flight after a read that failed: %+v", got)
	}
	w.wantNothingToClaim(t)
	job := w.queued.reads
	w.runReads(t)
	w.queued.reads = job
	w.runReads(t)
	if got = w.flightOf(t, f.ID); got.WaitReason != flight.WaitDefinitionPending {
		t.Errorf("after the pause the Flight waits for %q", got.WaitReason)
	}
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.wantNothingToClaim(t)
	if _, err := w.report(t, item, readResult(fence, onlyMain)); err != nil {
		t.Fatal(err)
	}
	if got = w.flightOf(t, f.ID); got.Status != flight.Queued || got.WaitReason != flight.WaitNoStation {
		t.Errorf("the Flight after the read that worked: %+v", got)
	}
	if n := len(w.entriesOf(pipelines.KindReadFailed)); n != 1 {
		t.Errorf("%d entries of a read that failed, want 1", n)
	}
}

// A Git server that stays away fails the Flight after nine reads, with a cause that does not blame the definition.
func TestAFlightFailsWhenTheGitServerStaysAway(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	f := w.mustStart(t, w.a, "payments", "")
	if reads := w.unreachableToTheEnd(t); reads != 9 {
		t.Errorf("the definition was read %d times, want 9", reads)
	}
	if got := w.flightOf(t, f.ID); got.Status != flight.Failed || got.Cause != pipelines.CauseGitUnreachable || len(got.Problems) != 1 || string(got.Problems[0].Code) != pipelines.CodeUnreachable {
		t.Errorf("the Flight: %+v", got)
	}
	var waited int64
	for _, r := range w.entriesOf(pipelines.KindReadFailed) {
		var facts struct {
			Again int64 `json:"again_in_seconds"`
		}
		if err := json.Unmarshal(r.Facts, &facts); err != nil {
			t.Fatal(err)
		}
		waited += facts.Again
	}
	if d := time.Duration(waited) * time.Second; d < 40*time.Minute || d > 45*time.Minute {
		t.Errorf("the Flight waited for the Git server for %s, want 40 to 45 minutes", d)
	}
}

// Any other failure to read is not one that waiting ends.
func TestADefinitionThatIsNotThereOrIsRefusedIsNotReadAgain(t *testing.T) {
	for _, code := range []string{pipelines.CodeNoFile, pipelines.CodeAccessRefused} {
		t.Run(code, func(t *testing.T) {
			w := newFlightWorld(t)
			w.pipeline(t, w.a, "payments")
			f := w.mustStart(t, w.a, "payments", "")
			w.unread(t, code)
			if got := w.flightOf(t, f.ID); got.Status != flight.Failed || got.Cause != pipelines.CauseDefinitionInvalid || len(w.queued.reads) != 0 {
				t.Errorf("the Flight: %+v, and %d reads to come", got, len(w.queued.reads))
			}
		})
	}
}

// A Flight that is canceled in the pause ends at once, and the job of the pause leaves it.
func TestACancelEndsTheWaitForTheGitServer(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	f := w.mustStart(t, w.a, "payments", "")
	w.unread(t, pipelines.CodeUnreachable)
	w.mustCancel(t, f.ID, "")
	w.wantCanceled(t, f.ID, pipelines.CauseCanceled, nil)
	w.runReads(t)
	w.wantNothingToClaim(t)
}

// A push whose file cannot be read fails no Flight on a branch the pipeline does not run on, by its definition as it was read last: nobody asked for
// that one. On a branch it runs on, and when no definition was ever read, the Flight fails and says why.
func TestAPushThatCannotBeReadFailsOnlyWhereThePipelineRuns(t *testing.T) {
	for name, c := range map[string]struct {
		ref, code string
		known     bool
		status    flight.Status
		cause     string
	}{
		"another branch, no answer": {"refs/heads/topic", pipelines.CodeUnreachable, true, flight.Canceled, pipelines.CauseNotTriggered},
		"another branch, no file":   {"refs/heads/topic", pipelines.CodeNoFile, true, flight.Canceled, pipelines.CauseNotTriggered},
		"its branch, no answer":     {"refs/heads/main", pipelines.CodeUnreachable, true, flight.Failed, pipelines.CauseGitUnreachable},
		"its branch, no file":       {"refs/heads/main", pipelines.CodeNoFile, true, flight.Failed, pipelines.CauseDefinitionInvalid},
		"nothing was read before":   {"refs/heads/topic", pipelines.CodeUnreachable, false, flight.Failed, pipelines.CauseGitUnreachable},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFlightWorld(t)
			var repo uuid.UUID
			if c.known {
				_, repo = w.planPush(t, "p", onlyMain)
				w.succeedsAll(t)
			} else {
				repo = w.repository("repo-p")
				w.linked(t, "p", repo)
			}
			if err := w.onPush(t, push(t, uuid.New(), repo, c.ref, pushA, pushB, nil, false)); err != nil {
				t.Fatal(err)
			}
			f := w.flightsOf(t, "p")[0]
			if c.code == pipelines.CodeUnreachable {
				w.unreachableToTheEnd(t)
			} else {
				w.unread(t, c.code)
			}
			if got := w.flightOf(t, f.ID); got.Status != c.status || got.Cause != c.cause {
				t.Errorf("the Flight is %s with the cause %q, want %s and %q", got.Status, got.Cause, c.status, c.cause)
			}
		})
	}
}

// succeedsAll has the one step of the Flight succeed.
func (w *flightWorld) succeedsAll(t *testing.T) {
	t.Helper()
	h := w.take(t)
	w.mustEnd(t, h, okResult(h))
}
