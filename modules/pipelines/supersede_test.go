package pipelines_test

import (
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

const replacing = "defaults: {image: 'registry.example/tool:1'}\non: {push: {branches: ['*'], tags: ['*']}}\nsteps:\n  build: {run: make}\n  ship: {run: make, needs: build}\n"

// runReplaces runs the jobs that replace older Flights that were queued so far, and forgets them.
func (w *flightWorld) runReplaces(t *testing.T) {
	t.Helper()
	due := w.queued.replaces
	w.queued.replaces = nil
	w.runJobs(t, due, w.flights.Replace)
}

// runStarts runs the jobs that start the Flights that wait for older ones, and forgets them.
func (w *flightWorld) runStarts(t *testing.T) {
	t.Helper()
	due := w.queued.starts
	w.queued.starts = nil
	w.runJobs(t, due, w.flights.StartWaiting)
}

// pushRunning is the Flight of a push with the number order to a ref, planned from the definition, with its first step running at the Station.
func (w *flightWorld) pushRunning(t *testing.T, repo uuid.UUID, ref, source string, order int64) (pipelines.Flight, held) {
	t.Helper()
	return w.pushPlanned(t, repo, ref, source, order), w.take(t)
}

// pushPlanned is pushRunning without a step at the Station: the Flight may wait for older ones.
func (w *flightWorld) pushPlanned(t *testing.T, repo uuid.UUID, ref, source string, order int64) pipelines.Flight {
	t.Helper()
	if err := w.onPush(t, pushNumbered(t, uuid.New(), repo, ref, order)); err != nil {
		t.Fatal(err)
	}
	made := w.flightsOf(t, "p")[0]
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.reportPushed(t, item, fence, source)
	return made
}

// wantOpen checks that a Flight has not ended and that nobody canceled it.
func (w *flightWorld) wantOpen(t *testing.T, what string, id uuid.UUID) {
	t.Helper()
	if f := w.flightOf(t, id); f.Status.Final() || f.Cancel != nil {
		t.Errorf("%s is %s, canceled %+v", what, f.Status, f.Cancel)
	}
}

// A pipeline whose file says supersede runs the newest push to a branch: once its definition was read, the Flights of older pushes to that
// branch are canceled as by a person, by the system, and say which Flight took their place. A Flight of another branch, of a tag of the same
// name, one that a person started and one that a person repeated are left alone.
func TestANewerPushReplacesTheOlderFlightsOfItsBranch(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	source := "supersede: true\n" + replacing
	older, running := w.pushRunning(t, repo, "refs/heads/topic", source, 1)
	other, _ := w.pushRunning(t, repo, "refs/heads/other", source, 2)
	tag, _ := w.pushRunning(t, repo, "refs/tags/topic", source, 2)
	done, h := w.pushRunning(t, repo, "refs/heads/done", source, 1)
	w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
	repeat := w.mustRerun(t, done.ID, pipelines.RerunSelection{})
	w.take(t)
	w.runReplaces(t)
	if n := len(w.entriesOf(pipelines.KindCancelRequested)); n != 0 {
		t.Fatalf("%d Flights were canceled by a push that is the first of its branch", n)
	}
	w.pushRunning(t, repo, "refs/heads/done", source, 3)
	newer := w.pushPlanned(t, repo, "refs/heads/topic", source, 4)
	w.runReplaces(t)
	c := w.flightOf(t, older.ID).Cancel
	if c == nil || c.Cause != pipelines.CauseReplaced || c.ByKind != entry.ActorSystem || c.ReplacedBy == nil {
		t.Fatalf("the older Flight: canceled %+v, want for Flight %d", c, newer.Number)
	}
	if want := (pipelines.FlightRef{ID: newer.ID, Number: newer.Number}); *c.ReplacedBy != want {
		t.Errorf("the older Flight was replaced by %+v, want %+v", *c.ReplacedBy, want)
	}
	w.wantStopping(t, older.ID, map[string]flight.StepStatus{"build": flight.StepRunning, "ship": flight.StepCanceled})
	w.mustEnd(t, running, stoppedResult(running))
	if f := w.flightOf(t, older.ID); f.Status != flight.Canceled || f.Cause != pipelines.CauseReplaced {
		t.Errorf("the older Flight ended %s, cause %q", f.Status, f.Cause)
	}
	w.runStarts(t)
	if f := w.flightOf(t, newer.ID); f.WaitReason != flight.WaitNoStation || f.Cancel != nil {
		t.Errorf("the newer Flight waits for %q, canceled %+v, want its step queued", f.WaitReason, f.Cancel)
	}
	for what, id := range map[string]uuid.UUID{"a Flight of another branch": other.ID, "a Flight of a tag": tag.ID, "a repeat": repeat.ID} {
		w.wantOpen(t, what, id)
	}
	if n := len(w.entriesOf(pipelines.KindCancelRequested)); n != 1 {
		t.Errorf("%d Flights were canceled, want 1", n)
	}
}

// Without supersede nothing is replaced, and on the default branch, which is the one Git says, only when the file asks for that too.
func TestSupersedeIsOffUnlessTheFileSaysSo(t *testing.T) {
	for name, c := range map[string]struct {
		says, ref string
		replaced  bool
	}{
		"nothing":                             {"", "refs/heads/topic", false},
		"false":                               {"supersede: false\n", "refs/heads/topic", false},
		"true, the default branch":            {"supersede: true\n", "refs/heads/trunk", false},
		"true, a branch that is named main":   {"supersede: true\n", "refs/heads/main", true},
		"the default branch too":              {"supersede: { default_branch: true }\n", "refs/heads/trunk", true},
		"the default branch too, on a branch": {"supersede: { default_branch: true }\n", "refs/heads/topic", true},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFlightWorld(t)
			repo := w.repository("repo")
			w.linked(t, "p", repo)
			w.repos.branch[repo] = "trunk" // renamed since the pipeline was made
			older, _ := w.pushRunning(t, repo, c.ref, c.says+replacing, 1)
			w.pushPlanned(t, repo, c.ref, c.says+replacing, 2)
			w.runReplaces(t)
			if got := w.flightOf(t, older.ID); (got.Cancel != nil) != c.replaced {
				t.Errorf("the older Flight is canceled %+v, want %v", got.Cancel, c.replaced)
			}
		})
	}
}

// The start of a push can wait for room, and its definition can be read after an outage, when a newer one runs already: the newer still wins, and
// nothing of the older one is queued beside it.
func TestAnOlderPushThatStartsLateIsReplacedAtOnce(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	newer, _ := w.pushRunning(t, repo, "refs/heads/topic", "supersede: true\n"+replacing, 5)
	w.runReplaces(t)
	// Whether the older one replaces others does not matter: the newer one decides.
	for order, source := range map[int64]string{3: "supersede: true\n" + replacing, 4: replacing} {
		late := w.pushPlanned(t, repo, "refs/heads/topic", source, order)
		f := w.flightOf(t, late.ID)
		if c := f.Cancel; f.Status != flight.Canceled || c == nil || c.Cause != pipelines.CauseReplaced || c.ByKind != entry.ActorSystem || c.ReplacedBy == nil || c.ReplacedBy.ID != newer.ID {
			t.Errorf("the older Flight %d that was planned late is %s, canceled %+v", order, f.Status, c)
		}
		if steps := w.stepsOf(t, late.ID); len(steps) != 0 {
			t.Errorf("the older Flight %d that was planned late has the steps %v", order, steps)
		}
	}
	w.wantNothingToClaim(t) // no step of them was ever queued
	w.wantOpen(t, "the newer Flight", newer.ID)
}

// A Flight that was canceled before it replaced the older ones replaces none: who canceled it may want the older one.
func TestACanceledFlightReplacesNothing(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	older, _ := w.pushRunning(t, repo, "refs/heads/topic", "supersede: true\n"+replacing, 1)
	newer := w.pushPlanned(t, repo, "refs/heads/topic", "supersede: true\n"+replacing, 2)
	w.mustCancel(t, newer.ID, "")
	w.runReplaces(t)
	w.wantOpen(t, "the older Flight", older.ID)
	middle, _ := w.pushRunning(t, repo, "refs/heads/other", "supersede: true\n"+replacing, 9)
	w.mustCancel(t, middle.ID, "")
	late, _ := w.pushRunning(t, repo, "refs/heads/other", "supersede: true\n"+replacing, 8)
	w.runReplaces(t)
	w.wantOpen(t, "the older Flight that started after the newer one was canceled", late.ID)
}

// A newer push that the pipeline's file does not want runs nothing, so an older one that started after it stays.
func TestAPushThatIsNotWantedReplacesNothing(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	if err := w.onPush(t, pushNumbered(t, uuid.New(), repo, "refs/heads/topic", 5)); err != nil {
		t.Fatal(err)
	}
	unwanted := w.flightsOf(t, "p")[0]
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.reportPushed(t, item, fence, "supersede: true\n"+strings.ReplaceAll(replacing, "['*']", "[release]"))
	if f := w.flightOf(t, unwanted.ID); f.Cause != pipelines.CauseNotTriggered {
		t.Fatalf("the newer push started a Flight that is %s, cause %q", f.Status, f.Cause)
	}
	older, _ := w.pushRunning(t, repo, "refs/heads/topic", "supersede: true\n"+replacing, 3)
	w.runReplaces(t)
	w.wantOpen(t, "the older Flight", older.ID)
}

// Many older Flights are canceled a few in each unit, until none is left.
func TestManyOlderFlightsAreReplacedInSmallUnits(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	const older = 12
	for i := range int64(older) {
		w.pushRunning(t, repo, "refs/heads/topic", replacing, i+1)
	}
	w.pushPlanned(t, repo, "refs/heads/topic", "supersede: true\n"+replacing, older+1)
	for run, want := range []int{10, older, older} {
		w.runReplaces(t)
		if n := len(w.entriesOf(pipelines.KindCancelRequested)); n != want {
			t.Errorf("after run %d of the job %d Flights are canceled, want %d", run+1, n, want)
		}
	}
	if len(w.queued.replaces) != 0 || len(w.queued.starts) != 1 {
		t.Errorf("%d jobs that cancel are left and %d that start, want only the one by which the newest waits for the others to stop", len(w.queued.replaces), len(w.queued.starts))
	}
}

// The definition of the newer push decides whether it takes the place of an older one, also when the older one starts late: a push that took
// supersede out of the file replaces nothing, and one before it that has it does.
func TestAnOlderPushThatStartsLateIsReplacedOnlyByOneThatReplaces(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	source := "supersede: true\n" + replacing
	w.pushRunning(t, repo, "refs/heads/topic", replacing, 9)
	late, _ := w.pushRunning(t, repo, "refs/heads/topic", source, 3)
	w.runReplaces(t)
	w.wantOpen(t, "the older push, whose newer one replaces nothing", late.ID)
	between := w.pushPlanned(t, repo, "refs/heads/topic", source, 5)
	w.runReplaces(t)
	w.wantOpen(t, "the push between them", between.ID)
	later := w.pushPlanned(t, repo, "refs/heads/topic", source, 4)
	w.runReplaces(t)
	for _, id := range []uuid.UUID{late.ID, later.ID} {
		if c := w.flightOf(t, id).Cancel; c == nil || c.ReplacedBy == nil || c.ReplacedBy.ID != between.ID {
			t.Errorf("a push before the one that replaces: canceled %+v, want for Flight %d", c, between.Number)
		}
	}
}
