package pipelines_test

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/pipelinesdb"
)

const (
	testCommit = "0123456789abcdef0123456789abcdef01234567"
	// threeSteps is two steps that need nothing and one that needs the first.
	threeSteps = "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n  lint: {run: make lint}\n  test: {run: make test, needs: build}\n"
)

// asStation runs fn in a unit of the first Organization, acting as the world's Station.
func (w *flightWorld) asStation(t *testing.T, fn func(ctx context.Context, u *work.Unit) error) error {
	t.Helper()
	return w.units.Do(actortest.Station(t.Context(), w.station.ID, w.station.TokenRef, uuid.New()), w.a, false, fn)
}

func readResult(fence int64, definition string) pipelines.PlanResult {
	return pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeSucceeded, Code: pipelines.CodeRead, Commit: testCommit, RefKind: pipelines.RefBranch, Definition: definition}
}

// report is the Station's report of a plan item.
func (w *flightWorld) report(t *testing.T, item uuid.UUID, in pipelines.PlanResult) (replayed bool, err error) {
	t.Helper()
	err = w.asStation(t, func(ctx context.Context, u *work.Unit) (e error) {
		replayed, e = w.flights.FinishPlan(ctx, u, item, in)
		return e
	})
	return replayed, err
}

// planned starts a Flight of a new pipeline and has the Station claim its plan item.
func (w *flightWorld) planned(t *testing.T, name string) (pipelines.Flight, uuid.UUID, int64) {
	t.Helper()
	made := w.pipeline(t, w.a, name)
	w.mustGrantUse(t, pipelines.UseGit, "vault", "apps/git/*", pipelines.GrantToPipeline, made.ID) // the clone credential is given by a grant
	f := w.mustStart(t, w.a, name, "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	return f, item, fence
}

func (w *flightWorld) flightOf(t *testing.T, id uuid.UUID) pipelines.Flight {
	t.Helper()
	var f pipelines.Flight
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		f, err = w.flights.GetFlight(ctx, u, id)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return f
}

func (w *flightWorld) stepsOf(t *testing.T, id uuid.UUID) map[string]pipelines.Step {
	t.Helper()
	out := map[string]pipelines.Step{}
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		steps, err := w.flights.FlightSteps(ctx, u, id, "", 0, 100)
		for _, s := range steps {
			out[s.Name] = s
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// A Station that read the definition reports its commit and its text: the Flight records the commit and the definition, a row is made
// for each authored step (not the clone step), and the Flight waits for a Station to run them.
func TestAPlannedFlightRecordsItsCommitAndDefinitionHash(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	if replayed, err := w.report(t, item, readResult(fence, threeSteps)); err != nil || replayed {
		t.Fatalf("the report: %v, %v", replayed, err)
	}
	got := w.flightOf(t, f.ID)
	if got.Status != flight.Queued || got.WaitReason != flight.WaitNoStation || got.Commit != testCommit || got.RefKind != pipelines.RefBranch || got.DefinitionID == uuid.Nil {
		t.Fatalf("the planned Flight: %+v", got)
	}
	steps := w.stepsOf(t, f.ID)
	if len(steps) != 3 || steps["checkout"].ID != uuid.Nil {
		t.Fatalf("the steps made: %v", steps)
	}
	planned := w.entriesOf(pipelines.KindFlightPlanned)
	if len(planned) != 1 || !strings.Contains(string(planned[0].Facts), `"steps":3`) {
		t.Errorf("the entries of the planning: %+v", planned)
	}
}

// A run of a file that waits for pull requests says on its page what the check of the file says: they start nothing yet.
func TestARunOfAFileWithAPullRequestTriggerSaysThatItStartsNothingYet(t *testing.T) {
	w := newFlightWorld(t)
	src := "on: { push: {}, pull_request: {} }\n" + diamond
	f := w.planFlight(t, "payments", src)
	got := w.flightOf(t, f.ID)
	if len(got.Problems) != 1 || got.Problems[0].Code != definition.CodeNotStarted || got.Problems[0].Message != "pull requests do not start runs yet" {
		t.Errorf("the run says %+v", got.Problems)
	}
	checked, err := pipelines.Check(t.Context(), src, "", "payments")
	if err != nil || !checked.Valid || !slices.Equal(checked.StartsOn, []string{"push"}) || len(checked.Problems) != 1 {
		t.Errorf("the check says %+v %v", checked, err)
	}
}

// The same text read for two Flights is kept once, under its hash.
func TestTheSameDefinitionIsStoredOnce(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	flights := []pipelines.Flight{w.mustStart(t, w.a, "payments", ""), w.mustStart(t, w.a, "payments", "")}
	var ids []uuid.UUID
	for _, f := range flights { // both plan items are queued before any step item
		item, fence := w.fix.ClaimQueued(t, w.station)
		if _, err := w.report(t, item, readResult(fence, threeSteps)); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, w.flightOf(t, f.ID).DefinitionID)
	}
	if ids[0] == uuid.Nil || ids[0] != ids[1] {
		t.Errorf("the definitions of the two Flights: %v", ids)
	}
}

// A file that does not hold to the format ends the Flight failed with the cause definition_invalid and the problems, each with its line
// and column; the Station's item is finished, and no step is made.
func TestAnInvalidDefinitionFailsTheFlightWithLineAndColumn(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	if _, err := w.report(t, item, readResult(fence, "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build:\n    run: make\n    bogus: 1\n")); err != nil {
		t.Fatal(err)
	}
	got := w.flightOf(t, f.ID)
	if got.Status != flight.Failed || got.Cause != pipelines.CauseDefinitionInvalid || got.FinishedAt == nil || got.WaitReason != "" {
		t.Fatalf("the failed Flight: %+v", got)
	}
	if len(got.Problems) == 0 || got.Problems[0].Line != 5 || got.Problems[0].Column == 0 {
		t.Errorf("the problems: %+v", got.Problems)
	}
	if got.Commit != testCommit {
		t.Errorf("the commit was not kept for a Flight that failed after reading: %q", got.Commit)
	}
	if len(w.stepsOf(t, f.ID)) != 0 {
		t.Error("a failed definition made steps")
	}
}

// A Station that could not read the file ends the Flight failed too, with the reason as a problem.
func TestAStationThatCouldNotReadTheFileFailsTheFlight(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	if _, err := w.report(t, item, pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeNoFile}); err != nil {
		t.Fatal(err)
	}
	got := w.flightOf(t, f.ID)
	if got.Status != flight.Failed || got.Cause != pipelines.CauseDefinitionInvalid || len(got.Problems) != 1 || string(got.Problems[0].Code) != pipelines.CodeNoFile {
		t.Fatalf("the Flight: %+v", got)
	}
}

// Only the steps that need nothing are queued for a Station; the others wait as pending, and each queued attempt names its item.
func TestOnlyTheRootStepsAreQueued(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	if _, err := w.report(t, item, readResult(fence, threeSteps)); err != nil {
		t.Fatal(err)
	}
	steps := w.stepsOf(t, f.ID)
	if steps["build"].Status != flight.StepQueued || steps["lint"].Status != flight.StepQueued || steps["test"].Status != flight.StepPending {
		t.Fatalf("the steps: %+v", steps)
	}
	seen := map[uuid.UUID]bool{}
	for range 2 {
		item, _ := w.fix.ClaimQueued(t, w.station)
		if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
			st, err := w.fix.Units().StateIn(ctx, u, item)
			seen[st.Subject] = st.Kind == pipelines.KindStepItem
			return err
		}); err != nil {
			t.Fatal(err)
		}
	}
	if !seen[steps["build"].ID] || !seen[steps["lint"].ID] || len(seen) != 2 {
		t.Errorf("the queued items are for %v, want the attempts of build and lint", seen)
	}
}

// A report under a fence the Station does not hold is refused, and changes nothing.
func TestAPlanResultUnderAStaleFenceIsRefused(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	if _, err := w.report(t, item, readResult(fence+1, threeSteps)); !errors.Is(err, stations.ErrFence) {
		t.Fatalf("a report under another fence: %v", err)
	}
	if got := w.flightOf(t, f.ID); got.WaitReason != flight.WaitDefinitionPending || got.Commit != "" {
		t.Errorf("a refused report changed the Flight: %+v", got)
	}
}

// The same report under the same fence answers replayed and changes nothing; another result under that fence is a conflict.
func TestARepeatedPlanResultIsReplayed(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	in := readResult(fence, threeSteps)
	if _, err := w.report(t, item, in); err != nil {
		t.Fatal(err)
	}
	if replayed, err := w.report(t, item, in); err != nil || !replayed {
		t.Fatalf("the repeat: %v, %v", replayed, err)
	}
	if _, err := w.report(t, item, pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeGitFailed}); !errors.Is(err, stations.ErrConflict) {
		t.Errorf("another result under the same fence: %v", err)
	}
	if n := len(w.entriesOf(pipelines.KindFlightPlanned)); n != 1 || len(w.stepsOf(t, f.ID)) != 3 {
		t.Errorf("%d plannings and %d steps after the repeat", n, len(w.stepsOf(t, f.ID)))
	}
}

// The module's lost job fails a Flight whose plan item was lost, with the cause station_lost; one already planned is left alone.
func TestALostPlanItemFailsTheFlight(t *testing.T) {
	w := newFlightWorld(t)
	f, item, _ := w.planned(t, "payments")
	lost := func(subject uuid.UUID, kind string) error {
		raw := []byte(`{"v":1,"kind":"` + kind + `","subject":"` + subject.String() + `","attempt":3,"fence":3}`)
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return pipelines.PlanLost(ctx, u, raw) })
	}
	if err := lost(f.ID, pipelines.KindStepItem); err == nil {
		t.Error("a lost payload of another kind was accepted")
	}
	if err := lost(f.ID, pipelines.KindPlanItem); err != nil {
		t.Fatal(err)
	}
	if got := w.flightOf(t, f.ID); got.Status != flight.Failed || got.Cause != pipelines.CauseStationLost {
		t.Fatalf("the lost Flight: %+v", got)
	}
	_ = item
	g, item2, fence2 := w.planned(t, "other")
	if _, err := w.report(t, item2, readResult(fence2, threeSteps)); err != nil {
		t.Fatal(err)
	}
	if err := lost(g.ID, pipelines.KindPlanItem); err != nil {
		t.Fatal(err)
	}
	if got := w.flightOf(t, g.ID); got.Status != flight.Queued || got.Cause != "" {
		t.Errorf("a planned Flight was failed by a late loss: %+v", got)
	}
}

// A lost step item fails its attempt with station_lost, skips what needed it, and ends the Flight failed once every step has ended.
func TestALostStepItemFailsTheAttemptAndTheGraphGoesOn(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	if _, err := w.report(t, item, readResult(fence, "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n  test: {run: make test, needs: build}\n")); err != nil {
		t.Fatal(err)
	}
	steps := w.stepsOf(t, f.ID)
	raw := w.lostRaw(t, steps["build"].ID, "")
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.flights.StepLost(ctx, u, raw) }); err != nil {
		t.Fatal(err)
	}
	after := w.stepsOf(t, f.ID)
	if after["build"].Status != flight.StepFailed || after["build"].Cause != pipelines.CauseStationLost ||
		after["test"].Status != flight.StepSkipped || after["test"].SkipKind != "upstream" {
		t.Fatalf("the steps after the loss: %+v", after)
	}
	if got := w.flightOf(t, f.ID); got.Status != flight.Failed || got.Cause != pipelines.CauseStepFailed || got.FinishedAt == nil {
		t.Errorf("the Flight: %+v", got)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error { return w.flights.StepLost(ctx, u, raw) }); err != nil {
		t.Errorf("a loss reported again: %v", err)
	}
	if len(w.entriesOf(pipelines.KindStepLost)) != 1 {
		t.Error("a loss reported again was recorded again")
	}
}

// A step whose condition is false is skipped for it, and a Flight whose every step is skipped ends succeeded.
func TestAStepWhoseConditionIsFalseIsSkipped(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	src := "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  deploy:\n    run: make deploy\n    when: {if: \"flight.branch == 'release'\"}\n  after:\n    run: make after\n    needs: deploy\n"
	if _, err := w.report(t, item, readResult(fence, src)); err != nil {
		t.Fatal(err)
	}
	steps := w.stepsOf(t, f.ID)
	if steps["deploy"].SkipKind != "condition" || steps["after"].SkipKind != "upstream" {
		t.Fatalf("the steps: %+v", steps)
	}
	if got := w.flightOf(t, f.ID); got.Status != flight.Succeeded {
		t.Errorf("the Flight: %+v", got)
	}
}

// A report for a Flight that is no longer queued finishes the item and changes nothing else.
func TestAPlanResultForAFlightThatEndedChangesNothing(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		return pipelines.PlanLost(ctx, u, []byte(`{"v":1,"kind":"pipelines.plan","subject":"`+f.ID.String()+`","attempt":1,"fence":1}`))
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.report(t, item, readResult(fence, threeSteps)); err != nil {
		t.Fatal(err)
	}
	if got := w.flightOf(t, f.ID); got.Status != flight.Failed || got.Cause != pipelines.CauseStationLost || got.DefinitionID != uuid.Nil || len(w.stepsOf(t, f.ID)) != 0 {
		t.Errorf("the Flight after a late report: %+v", got)
	}
}

// What a Station reads of the work is a reference to a credential and never a value: the answer holds the store, the key and the field,
// and the repository address, the ref and the path.
func TestTheStationGetsAReferenceAndNeverAValue(t *testing.T) {
	w := newFlightWorld(t)
	made := w.pipeline(t, w.a, "payments")
	w.mustGrantUse(t, pipelines.UseGit, "vault", "apps/git/*", pipelines.GrantToPipeline, made.ID)
	w.mustStart(t, w.a, "payments", "")
	item, fence := w.fix.ClaimQueued(t, w.station)
	var got pipelines.PlanWork
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
		got, err = w.flights.HeldPlan(ctx, u, item, fence)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if got.Credential == nil || got.Credential.Store != "vault" || got.Credential.Key != "apps/git/robot" || got.Credential.Field != "token" ||
		got.Ref != "main" || !strings.HasSuffix(got.RepositoryURL, "/payments.git") || got.DefinitionPath == "" {
		t.Errorf("the plan work: %+v", got)
	}
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.HeldPlan(ctx, u, item, fence+1)
		return err
	}); !errors.Is(err, stations.ErrFence) {
		t.Errorf("a read under another fence: %v", err)
	}
}

// A report that fails after it wrote leaves nothing behind: the unit is rolled back, so the Flight, its steps, its definition and the
// item are as they were, and the same report made again is applied.
func TestPlanningWritesEverythingOrNothing(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	boom := errors.New("a failure after the writes")
	err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		if _, e := w.flights.FinishPlan(ctx, u, item, readResult(fence, threeSteps)); e != nil {
			return e
		}
		return boom
	})
	if !errors.Is(err, boom) {
		t.Fatalf("the unit: %v", err)
	}
	if got := w.flightOf(t, f.ID); got.WaitReason != flight.WaitDefinitionPending || got.DefinitionID != uuid.Nil || len(w.stepsOf(t, f.ID)) != 0 || len(w.entriesOf(pipelines.KindFlightPlanned)) != 0 {
		t.Fatalf("the rolled back Flight: %+v", got)
	}
	if replayed, err := w.report(t, item, readResult(fence, threeSteps)); err != nil || replayed {
		t.Errorf("the report made again: %v, %v", replayed, err)
	}
}

// A result that is neither of the two forms is refused before anything is written.
func TestAMalformedPlanResultIsRefused(t *testing.T) {
	w := newFlightWorld(t)
	_, item, fence := w.planned(t, "payments")
	bad := []pipelines.PlanResult{
		{Fence: fence, Outcome: "maybe", Code: "read"},
		{Fence: fence, Outcome: stations.OutcomeSucceeded, Code: "no_file", Commit: testCommit, RefKind: "branch"},
		{Fence: fence, Outcome: stations.OutcomeSucceeded, Code: "read", Commit: "main", RefKind: "branch"},
		{Fence: fence, Outcome: stations.OutcomeSucceeded, Code: "read", Commit: testCommit, RefKind: "weird"},
		{Fence: fence, Outcome: stations.OutcomeSucceeded, Code: "read", Commit: testCommit, RefKind: "branch", Definition: strings.Repeat("a", 256<<10+1)},
		{Fence: fence, Outcome: stations.OutcomeFailed, Code: "boom"},
		{Fence: fence, Outcome: stations.OutcomeFailed, Code: "no_file", Definition: "x"},
	}
	for i, in := range bad {
		if _, err := w.report(t, item, in); !errors.Is(err, pipelines.ErrInvalid) {
			t.Errorf("malformed report %d: %v", i, err)
		}
	}
	if _, err := w.report(t, item, readResult(fence, threeSteps)); err != nil {
		t.Errorf("the item was spoiled by the refused reports: %v", err)
	}
}

// A plan route answers only for plan work: a step item is refused on it, and not finished.
func TestAStepItemIsNotFinishedThroughThePlanRoute(t *testing.T) {
	w := newFlightWorld(t)
	_, item, fence := w.planned(t, "payments")
	if _, err := w.report(t, item, readResult(fence, threeSteps)); err != nil {
		t.Fatal(err)
	}
	stepItem, stepFence := w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, stepItem, readResult(stepFence, threeSteps)); !errors.Is(err, pipelines.ErrNotHeld) {
		t.Errorf("a step item finished as plan work: %v", err)
	}
	err := w.asStation(t, func(ctx context.Context, u *work.Unit) error {
		_, e := w.flights.HeldPlan(ctx, u, stepItem, stepFence)
		return e
	})
	if !errors.Is(err, pipelines.ErrNotHeld) {
		t.Errorf("a step item read as plan work: %v", err)
	}
}

// stationCtx is the world's Station as the identity part knows it.
func (w *flightWorld) stationCtx(t *testing.T) context.Context {
	t.Helper()
	return actortest.Station(t.Context(), w.station.ID, w.station.TokenRef, uuid.New())
}

// A definition is held to the ref the Flight was asked for: a Flight at a full commit id is read at that commit and says commit; any
// other ref is never reported as a commit.
func TestAReportedCommitAndKindMustMatchTheRef(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	pinned := w.mustStart(t, w.a, "payments", testCommit)
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.pipeline(t, w.a, "other")
	w.mustStart(t, w.a, "other", "")
	item2, fence2 := w.fix.ClaimQueued(t, w.station)
	other := readResult(fence, threeSteps)
	other.Commit, other.RefKind = strings.Repeat("ab", 20), pipelines.RefCommit
	if _, err := w.report(t, item, other); !errors.Is(err, pipelines.ErrInvalid) {
		t.Errorf("another commit than the one asked for: %v", err)
	}
	if _, err := w.report(t, item, readResult(fence, threeSteps)); !errors.Is(err, pipelines.ErrInvalid) {
		t.Errorf("a commit ref reported as a branch: %v", err)
	}
	right := readResult(fence, threeSteps)
	right.RefKind = pipelines.RefCommit
	if _, err := w.report(t, item, right); err != nil {
		t.Fatalf("the commit that was asked for: %v", err)
	}
	if got := w.flightOf(t, pinned.ID); got.Commit != testCommit || got.RefKind != pipelines.RefCommit {
		t.Errorf("the Flight: %+v", got)
	}
	as := readResult(fence2, threeSteps)
	as.RefKind = pipelines.RefCommit
	if _, err := w.report(t, item2, as); !errors.Is(err, pipelines.ErrInvalid) {
		t.Errorf("a branch reported as a commit: %v", err)
	}
}

// A second plan item for a Flight that was planned already is a conflict, and makes no second set of steps.
func TestASecondPlanResultForAPlannedFlightIsAConflict(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "payments")
	f := w.mustStart(t, w.a, "payments", "")
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.fix.Units().EnqueueIn(ctx, u, stations.Item{Pool: w.pool, Kind: pipelines.KindPlanItem, Subject: f.ID})
		return err
	}); err != nil {
		t.Fatal(err)
	}
	first, fence1 := w.fix.ClaimQueued(t, w.station)
	second, fence2 := w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, first, readResult(fence1, threeSteps)); err != nil {
		t.Fatal(err)
	}
	if _, err := w.report(t, second, readResult(fence2, threeSteps)); !errors.Is(err, pipelines.ErrNotHeld) {
		t.Errorf("the second result: %v", err)
	}
	if len(w.stepsOf(t, f.ID)) != 3 || len(w.entriesOf(pipelines.KindFlightPlanned)) != 1 {
		t.Error("the second result made steps")
	}
}

// A report after the item was canceled or lost is refused by the queue, and a Station that is not the holder, or of another
// Organization, is refused as for an item that is not there.
func TestAPlanReportFromTheWrongPlaceIsRefused(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	stranger := actortest.Station(t.Context(), uuid.New(), uuid.NewString(), uuid.New())
	if err := w.units.Do(stranger, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.FinishPlan(ctx, u, item, readResult(fence, threeSteps))
		return err
	}); err == nil {
		t.Error("a Station that does not hold the item finished it")
	}
	if err := w.units.Do(w.stationCtx(t), w.b, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.FinishPlan(ctx, u, item, readResult(fence, threeSteps))
		return err
	}); !errors.Is(err, stations.ErrNotFound) && !errors.Is(err, stations.ErrFence) {
		t.Errorf("another Organization: %v", err)
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.fix.Units().CancelIn(ctx, u, item)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := w.report(t, item, readResult(fence, threeSteps)); !errors.Is(err, stations.ErrFence) && !errors.Is(err, stations.ErrConflict) {
		t.Errorf("a report after the item was canceled: %v", err)
	}
	if got := w.flightOf(t, f.ID); got.WaitReason != flight.WaitDefinitionPending || got.DefinitionID != uuid.Nil {
		t.Errorf("the Flight changed: %+v", got)
	}
}

// The same text read in two Organizations is two rows, one for each: a definition is never shared across the wall.
func TestTheSameTextInTwoOrganizationsMakesTwoDefinitions(t *testing.T) {
	w := newFlightWorld(t)
	sum := sha256.Sum256([]byte(threeSteps))
	ids := map[uuid.UUID]bool{}
	for _, scope := range []tenancy.Scope{w.a, w.b} {
		if err := w.do(t, scope, false, func(ctx context.Context, u *work.Unit) error {
			id, err := pipelinesdb.New(u.Tx()).KeepDefinition(ctx, pipelinesdb.KeepDefinitionParams{OrgID: u.Organization(), ID: uuid.New(), Sha256: sum[:], Body: []byte("{}"), SchemaVersion: 1})
			ids[id] = true
			if err != nil {
				return err
			}
			return u.Record(ctx, entry.Entry{Kind: pipelines.KindFlightStarted, Target: entry.Ref{Kind: pipelines.TargetFlight, ID: uuid.New()},
				Facts: map[string]any{"flight": uuid.New(), "pipeline": uuid.New(), "number": int64(1), "ref": "main"}})
		}); err != nil {
			t.Fatal(err)
		}
	}
	if len(ids) != 2 {
		t.Errorf("%d definitions for two Organizations", len(ids))
	}
}

// A chain of steps written against the order the module reads them in is settled in one advance: every step after a skipped root is
// skipped, and the Flight ends, in the unit of the report.
func TestALongChainOfSkippedStepsIsSettledInOneAdvance(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	var b strings.Builder
	b.WriteString("defaults: {image: 'registry.example/tool:1'}\nsteps:\n  s99: {run: make, when: {if: \"flight.branch == 'release'\"}}\n")
	for i := 98; i >= 0; i-- {
		fmt.Fprintf(&b, "  s%02d: {run: make, needs: s%02d}\n", i, i+1)
	}
	if _, err := w.report(t, item, readResult(fence, b.String())); err != nil {
		t.Fatal(err)
	}
	steps := w.stepsOf(t, f.ID)
	if len(steps) != 100 || steps["s00"].SkipKind != "upstream" || steps["s99"].SkipKind != "condition" {
		t.Fatalf("%d steps, s00 %+v", len(steps), steps["s00"])
	}
	if got := w.flightOf(t, f.ID); got.Status != flight.Succeeded {
		t.Errorf("the Flight: %+v", got)
	}
}

// A condition that cannot be decided fails its step with the cause condition_error, records the end of the attempt, skips what needs
// it, and ends the Flight failed.
func TestAConditionThatCannotBeDecidedFailsTheStepAndIsRecorded(t *testing.T) {
	w := newFlightWorld(t)
	f, item, fence := w.planned(t, "payments")
	src := "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  a: {run: make, when: {if: \"int(flight.ref) > 0\"}}\n  b: {run: make, needs: a}\n"
	if _, err := w.report(t, item, readResult(fence, src)); err != nil {
		t.Fatal(err)
	}
	steps := w.stepsOf(t, f.ID)
	if steps["a"].Status != flight.StepFailed || steps["a"].Cause != pipelines.CauseConditionError || steps["b"].SkipKind != "upstream" {
		t.Fatalf("the steps: %+v", steps)
	}
	if got := w.entriesOf(pipelines.KindStepFinished); len(got) != 2 || !strings.Contains(string(got[0].Facts), "condition_error") || !strings.Contains(string(got[1].Facts), "upstream") {
		t.Errorf("the entries of the end of a step: %+v", got)
	}
	if got := w.flightOf(t, f.ID); got.Status != flight.Failed {
		t.Errorf("the Flight: %+v", got)
	}
}
