package pipelines_test

import (
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// limitOpen sets the most open Flights a pipeline of the first Organization may hold.
func (w *flightWorld) limitOpen(t *testing.T, most string) {
	t.Helper()
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxOpenFlights, most); err != nil {
		t.Fatal(err)
	}
}

// pushHeld has a push find a limit held, and answers the job that looks at its start again.
func (w *flightWorld) pushHeld(t *testing.T, repo uuid.UUID, ref string, order int64) []queuedJob {
	t.Helper()
	if err := w.onPush(t, pushNumbered(t, uuid.New(), repo, ref, order)); err != nil || !w.queuedAgain() {
		t.Fatalf("a push at the limit: %v, queued again %v", err, w.queuedAgain())
	}
	return []queuedJob{w.queued.jobs[1]}
}

// ran is a push to a ref that found room while an older one was held, ran its steps from the definition and ended.
func (w *flightWorld) ran(t *testing.T, repo uuid.UUID, ref string, order int64) {
	t.Helper()
	_, h := w.pushRunning(t, repo, ref, "defaults: {image: 'registry.example/tool:1'}\non: {push: {branches: ['*'], tags: ['*']}}\nsteps:\n  build: {run: make}\n", order)
	w.mustEnd(t, h, okResult(h))
}

// A push held at a limit looks again only now and then, and a newer push to the ref can start and end in between: the older one then starts
// nothing, so that an old commit never runs after a newer one. A tag is not a line of commits, and its push starts all the same.
func TestAHeldPushStartsNothingAfterANewerPushOfItsBranchStarted(t *testing.T) {
	for ref, starts := range map[string]bool{"refs/heads/main": false, "refs/tags/v1": true} {
		t.Run(ref, func(t *testing.T) {
			w := newFlightWorld(t)
			repo := w.repository("repo")
			w.linked(t, "p", repo)
			w.limitOpen(t, "1")
			holder := w.mustStart(t, w.a, "p", "")
			again := w.pushHeld(t, repo, ref, 1)
			w.mustCancel(t, holder.ID, "")
			w.ran(t, repo, ref, 2)
			before := len(w.flightsOf(t, "p"))
			w.runJobs(t, again, w.flights.StartPush)
			w.runJobs(t, again, w.flights.StartPush) // delivered again
			if made := len(w.flightsOf(t, "p")) - before; made != map[bool]int{true: 1}[starts] {
				t.Errorf("the held push made %d Flights", made)
			}
			var skips []string
			for _, row := range w.entriesOf(pipelines.KindTriggerDecided) {
				if strings.Contains(string(row.Facts), pipelines.DecisionSkipped) {
					skips = append(skips, string(row.Facts))
				}
			}
			if !starts && (len(skips) != 1 || !strings.Contains(skips[0], "superseded: a newer push to the ref started first")) {
				t.Errorf("the skips: %v", skips)
			}
		})
	}
}

// A newer push that the pipeline's file does not want ran nothing, so the older push that was held starts.
func TestAHeldPushStartsWhenTheNewerPushWasNotWanted(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	w.limitOpen(t, "1")
	holder := w.mustStart(t, w.a, "p", "")
	again := w.pushHeld(t, repo, "refs/heads/topic", 1)
	w.mustCancel(t, holder.ID, "")
	w.pushPlanned(t, repo, "refs/heads/topic", strings.ReplaceAll(replacing, "['*']", "[release]"), 2)
	before := len(w.flightsOf(t, "p"))
	w.runJobs(t, again, w.flights.StartPush)
	if made := len(w.flightsOf(t, "p")) - before; made != 1 {
		t.Errorf("the held push made %d Flights, decisions %v", made, w.entriesOf(pipelines.KindTriggerDecided))
	}
}

// A newer push that is itself held ends nothing: the older Flight that waits for its definition stays until the newer one can take its place.
func TestAHeldPushEndsNoOlderFlightUntilItStarts(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	holder := w.mustStart(t, w.a, "p", "")
	if err := w.onPush(t, pushNumbered(t, uuid.New(), repo, "refs/heads/main", 1)); err != nil {
		t.Fatal(err)
	}
	older := w.flightsOf(t, "p")[0]
	w.limitOpen(t, "1")
	again := w.pushHeld(t, repo, "refs/heads/main", 2)
	w.wantOpen(t, "the older Flight, while the newer push is held", older.ID)
	w.mustCancel(t, holder.ID, "")
	w.runJobs(t, again, w.flights.StartPush)
	if f := w.flightOf(t, older.ID); f.Cause != pipelines.CauseSuperseded {
		t.Errorf("the older Flight is %s, cause %q, once the newer push had room", f.Status, f.Cause)
	}
	if made := w.flightsOf(t, "p"); made[0].Number <= older.Number {
		t.Errorf("the newer push started nothing: %v", w.entriesOf(pipelines.KindTriggerDecided))
	}
}

// A push can wait hours for room or for a Station: when its first step is read by then, Git is asked whether the commit is still on its ref, as
// for a later attempt, so that a branch deleted meanwhile is given no secret.
func TestTheFirstStepOfAnOldPushIsGivenSecretsOnlyWhileItsCommitIsStillOnItsRef(t *testing.T) {
	const source = "defaults: {image: 'registry.example/tool:1'}\non: {push: {branches: ['*']}}\nsteps:\n  deploy: {run: make, secrets: {TOKEN: {store: vault, key: k}}}\n"
	w := newFlightWorld(t)
	w.clk.Advance(w.now(t).Sub(w.clk.Now())) // the clock of the units at that of the database, which dates the grants
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	w.mustGrant(t, "vault", "k", pipelines.GrantToRepository, repo)
	w.clk.Advance(time.Minute)
	if err := w.onPush(t, recordedAt(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false), w.clk.Now())); err != nil {
		t.Fatal(err)
	}
	w.clk.Advance(time.Hour)
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.reportPushed(t, item, fence, source)
	w.repos.gone = map[string]bool{repo.String() + " " + pushB + " refs/heads/main": true}
	if h := w.take(t); len(h.work.Secrets) != 0 || h.work.SecretsWithheld != pipelines.WithheldCommit {
		t.Errorf("the commit was taken off its ref while the push waited: %+v", h.work)
	}
}

// The push of a tag with a message is known by the id of the tag's own object, which is no commit. A tag that is where it was keeps its secrets
// however old the push is: in the first run, in a later attempt and in a repeat. From the moment it is made again elsewhere they are withheld, also
// when the new one ends at the same commit.
func TestAnOldPushOfATagWithAMessageKeepsItsSecretsWhileTheTagIsWhereItWas(t *testing.T) {
	const source = "defaults: {image: 'registry.example/tool:1'}\non: {push: {tags: ['*']}}\nsteps:\n  deploy: {run: make, retry: 2, secrets: {TOKEN: {store: vault, key: k}}}\n"
	object, commit := strings.Repeat("a", 40), strings.Repeat("c", 40)
	times := []string{"the first run", "a later attempt", "a repeat"}
	for moved, when := range append(times, "never") {
		t.Run("moved before "+when, func(t *testing.T) {
			w := newFlightWorld(t)
			w.clk.Advance(w.now(t).Sub(w.clk.Now()))
			repo := w.repository("repo")
			w.setSecretRefs(t, w.linked(t, "p", repo), []string{"refs/tags/v*"})
			w.mustGrant(t, "vault", "k", pipelines.GrantToRepository, repo)
			w.clk.Advance(time.Minute)
			tag := repo.String() + " refs/tags/v1"
			w.repos.tags = map[string]tagAt{tag: {object: object, commit: commit}}
			if err := w.onPush(t, recordedAt(t, push(t, uuid.New(), repo, "refs/tags/v1", zeroID, object, nil, false), w.clk.Now())); err != nil {
				t.Fatal(err)
			}
			first := w.flightsOf(t, "p")[0]
			w.clk.Advance(time.Hour)
			item, fence := w.fix.ClaimQueued(t, w.station)
			read := readResult(fence, source)
			read.Commit, read.RefKind = object, pipelines.RefCommit
			if _, err := w.report(t, item, read); err != nil {
				t.Fatal(err)
			}
			for i, now := range times {
				if i == moved {
					w.repos.tags[tag] = tagAt{object: strings.Repeat("b", 40), commit: commit}
				}
				if i == 2 {
					w.mustRerun(t, first.ID, pipelines.RerunSelection{})
				}
				h := w.take(t)
				given, why := 1, ""
				if i >= moved {
					given, why = 0, pipelines.WithheldCommit
				}
				if len(h.work.Secrets) != given || h.work.SecretsWithheld != why {
					t.Errorf("%s: %d secrets, withheld %q, want %d and %q", now, len(h.work.Secrets), h.work.SecretsWithheld, given, why)
				}
				if i == 0 {
					w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
				} else {
					w.mustEnd(t, h, okResult(h))
				}
			}
		})
	}
}
