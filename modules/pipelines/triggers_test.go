package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/definition"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

const (
	pushA  = "1111111111111111111111111111111111111111"
	pushB  = "2222222222222222222222222222222222222222"
	zeroID = "0000000000000000000000000000000000000000"
)

// push is the payload of the job a Git push is handed to, as the kernel writes it for the signal of the Git module.
func push(t *testing.T, event uuid.UUID, repository uuid.UUID, ref, from, to string, changed []string, known bool) []byte {
	t.Helper()
	if changed == nil {
		changed = []string{}
	}
	inner, err := json.Marshal(map[string]any{"repository": repository, "ref": ref, "old": from, "new": to, "changed": changed, "changed_known": known})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(module.SignalBody{Version: 1, Signal: pipelines.SignalRefUpdated, ID: event, Payload: inner})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// onPush runs the job of a push, as the system by way of the job, for the first Organization.
func (w *flightWorld) onPush(t *testing.T, raw []byte) error {
	t.Helper()
	return w.units.Do(actortest.Job(t.Context(), pipelines.JobPush, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		return w.flights.OnPush(ctx, u, raw)
	})
}

// linked makes a pipeline of the world's pool that a repository's pushes start.
func (w *flightWorld) linked(t *testing.T, name string, repository uuid.UUID) pipelines.Pipeline {
	t.Helper()
	in := pipe(name)
	in.PoolID, in.RepositoryID = w.pool, repository
	return w.createPlain(t, w.a, in)
}

func (w *flightWorld) flightsOf(t *testing.T, pipeline string) []pipelines.Flight {
	t.Helper()
	var out []pipelines.Flight
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.flights.ListFlights(ctx, u, pipeline, 0, 100)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	return out
}

// A push starts one Flight of every pipeline linked to the repository, at the pushed commit, and none of any other pipeline; the same
// event delivered again starts nothing more.
func TestAPushStartsOneFlightOfEachLinkedPipelineAndNoMore(t *testing.T) {
	w := newFlightWorld(t)
	repo, other := uuid.New(), uuid.New()
	w.linked(t, "one", repo)
	w.linked(t, "two", repo)
	w.linked(t, "elsewhere", other)
	w.pipeline(t, w.a, "unlinked")
	event := uuid.New()
	raw := push(t, event, repo, "refs/heads/main", pushA, pushB, []string{"a"}, true)
	for range 3 {
		if err := w.onPush(t, raw); err != nil {
			t.Fatal(err)
		}
	}
	for name, want := range map[string]int{"one": 1, "two": 1, "elsewhere": 0, "unlinked": 0} {
		if got := w.flightsOf(t, name); len(got) != want {
			t.Errorf("%s has %d Flights, want %d", name, len(got), want)
		}
	}
	f := w.flightsOf(t, "one")[0]
	if f.Status != flight.Queued || f.Ref != "main" || f.RefKind != pipelines.RefBranch || f.Trigger == nil || f.Trigger.Commit != pushB || f.Trigger.Event != event ||
		!f.Trigger.ChangedKnown || len(f.Trigger.Changed) != 1 {
		t.Errorf("the Flight: %+v %+v", f, f.Trigger)
	}
	// another push is another event, and starts another Flight
	if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushB, pushA, nil, false)); err != nil {
		t.Fatal(err)
	}
	if got := w.flightsOf(t, "one"); len(got) != 2 {
		t.Errorf("%d Flights after a second push", len(got))
	}
}

// What a push moved that no pipeline can run at starts nothing: a ref that is neither a branch nor a tag, a ref the push deleted, and a
// push of a repository no pipeline names.
func TestAPushOfNoBranchOrTagOrOfADeletedRefStartsNothing(t *testing.T) {
	w := newFlightWorld(t)
	repo := uuid.New()
	w.linked(t, "one", repo)
	for _, raw := range [][]byte{
		push(t, uuid.New(), repo, "refs/notes/commits", pushA, pushB, nil, false),
		push(t, uuid.New(), repo, "refs/heads/main", pushA, zeroID, nil, false),
		push(t, uuid.New(), uuid.New(), "refs/heads/main", pushA, pushB, nil, false),
	} {
		if err := w.onPush(t, raw); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.flightsOf(t, "one"); len(got) != 0 {
		t.Errorf("%d Flights", len(got))
	}
	if err := w.onPush(t, []byte(`{"v":2,"signal":"git.ref_updated"}`)); err == nil {
		t.Error("a payload of a version the module does not read was taken")
	}
}

// A pipeline that is archived, or has no pool, or holds its limit of open Flights starts no Flight for a push, and the last two say why.
func TestAPushThatCannotStartAFlightSaysWhy(t *testing.T) {
	w := newFlightWorld(t)
	repo := uuid.New()
	in := pipe("nopool")
	in.RepositoryID = repo
	w.createPlain(t, w.a, in)
	w.linked(t, "fine", repo)
	if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false)); err != nil {
		t.Fatal(err)
	}
	if got := w.flightsOf(t, "fine"); len(got) != 1 {
		t.Fatalf("%d Flights of the pipeline that can start one", len(got))
	}
	rows := w.entriesOf(pipelines.KindTriggerDecided)
	if len(rows) != 1 || !strings.Contains(string(rows[0].Facts), "names no pool") || !strings.Contains(string(rows[0].Facts), pipelines.DecisionSkipped) {
		t.Errorf("the decisions: %v", rows)
	}
}

// The definition read at the pushed commit decides whether the push was wanted: a push its on.push matches is planned, and one it does
// not match ends the Flight canceled with the cause not_triggered; either way the decision is recorded with its reason.
func TestTheDefinitionReadAtThePushedCommitDecidesWhetherThePushWasWanted(t *testing.T) {
	for name, c := range map[string]struct {
		on     string
		ref    string
		paths  []string
		known  bool
		wanted bool
		reason string
	}{
		"the branch listed":         {"on: {push: {branches: [main]}}\n", "refs/heads/main", nil, false, true, "matches on.push"},
		"another branch":            {"on: {push: {branches: [release]}}\n", "refs/heads/main", nil, false, false, "none of on.push.branches"},
		"no on.push":                {"on: {pull_request: {}}\n", "refs/heads/main", nil, false, false, "no on.push"},
		"paths that match":          {"on: {push: {paths: ['src/*']}}\n", "refs/heads/main", []string{"src/a.go"}, true, true, "on.push.paths"},
		"paths that do not":         {"on: {push: {paths: ['src/*']}}\n", "refs/heads/main", []string{"docs/a.md"}, true, false, "no changed path"},
		"paths unknown":             {"on: {push: {paths: ['src/*']}}\n", "refs/heads/main", nil, false, true, "unknown"},
		"every path ignored":        {"on: {push: {paths_ignore: ['docs/*']}}\n", "refs/heads/main", []string{"docs/a.md"}, true, false, "paths_ignore"},
		"one path not ignored":      {"on: {push: {paths_ignore: ['docs/*']}}\n", "refs/heads/main", []string{"docs/a.md", "x.go"}, true, true, "not in on.push.paths_ignore"},
		"a tag that is listed":      {"on: {push: {tags: ['v*']}}\n", "refs/tags/v1", nil, false, true, "on.push.tags"},
		"a tag that is not":         {"on: {push: {branches: [main]}}\n", "refs/tags/v1", nil, false, false, "none of on.push.tags"},
		"any branch when no lists":  {"on: {push: {}}\n", "refs/heads/feature", nil, false, true, "matches on.push"},
		"a branch when only tags":   {"on: {push: {tags: ['v*']}}\n", "refs/heads/main", nil, false, false, "none of on.push.branches"},
		"paths do not narrow a tag": {"on: {push: {tags: ['v*'], paths: ['src/*']}}\n", "refs/tags/v1", []string{"x"}, true, true, "on.push.tags"},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFlightWorld(t)
			repo := uuid.New()
			w.linked(t, "p", repo)
			if err := w.onPush(t, push(t, uuid.New(), repo, c.ref, pushA, pushB, c.paths, c.known)); err != nil {
				t.Fatal(err)
			}
			f := w.flightsOf(t, "p")[0]
			item, fence := w.fix.ClaimQueued(t, w.station)
			var plan pipelines.PlanWork
			if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (e error) {
				plan, e = w.flights.HeldPlan(ctx, u, item, fence)
				return e
			}); err != nil {
				t.Fatal(err)
			}
			if plan.Ref != pushB {
				t.Fatalf("the Station is told to read at %q, want the pushed commit", plan.Ref)
			}
			in := readResult(fence, "defaults: {image: 'registry.example/tool:1'}\n"+c.on+"steps:\n  build: {run: make}\n")
			in.Commit, in.RefKind = pushB, pipelines.RefCommit
			if _, err := w.report(t, item, in); err != nil {
				t.Fatal(err)
			}
			got := w.flightOf(t, f.ID)
			rows := w.entriesOf(pipelines.KindTriggerDecided)
			if len(rows) != 1 || !strings.Contains(string(rows[0].Facts), c.reason) {
				t.Fatalf("the decision: %v, want the reason %q", rows, c.reason)
			}
			if c.wanted && (got.Status.Final() || got.Commit != pushB || got.DefinitionID == uuid.Nil) {
				t.Errorf("a push that was wanted: %+v", got)
			}
			if !c.wanted && (got.Status != flight.Canceled || got.Cause != pipelines.CauseNotTriggered) {
				t.Errorf("a push that was not wanted: %+v", got)
			}
		})
	}
}

// A Station that reports another commit than the one the push moved the ref to is refused: the Flight runs at the pushed commit.
func TestAPushedFlightIsPlannedOnlyFromThePushedCommit(t *testing.T) {
	w := newFlightWorld(t)
	repo := uuid.New()
	w.linked(t, "p", repo)
	if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false)); err != nil {
		t.Fatal(err)
	}
	item, fence := w.fix.ClaimQueued(t, w.station)
	in := readResult(fence, "on: {push: {}}\nsteps:\n  build: {run: make}\n")
	in.Commit, in.RefKind = pushA, pipelines.RefCommit
	if _, err := w.report(t, item, in); !errors.Is(err, pipelines.ErrInvalid) {
		t.Errorf("a report of another commit: %v", err)
	}
	in = readResult(fence, "on: {push: {}}\nsteps:\n  build: {run: make}\n")
	in.Commit = pushB // reported as a branch, not as the commit it was asked for
	if _, err := w.report(t, item, in); !errors.Is(err, pipelines.ErrInvalid) {
		t.Errorf("a report of the commit as a branch: %v", err)
	}
}

// The matching alone, over the definition's own types: a missing on.push, and the order of the checks.
func TestDecidePushOverTheDefinitionsOwnTrigger(t *testing.T) {
	trigger := &definition.PushTrigger{Branches: []string{"feature/*"}, Tags: []string{}, Paths: []string{}, PathsIgnore: []string{}}
	for _, c := range []struct {
		kind, name string
		want       bool
	}{
		{pipelines.RefBranch, "feature/x", true},
		{pipelines.RefBranch, "feature/x/y", false}, // * stays within one path segment
		{pipelines.RefBranch, "main", false},
		{pipelines.RefTag, "feature/x", false},
		{pipelines.RefCommit, "main", false},
	} {
		if got, _ := pipelines.DecidePush(trigger, c.kind, c.name, nil, false); got != c.want {
			t.Errorf("%s %s: %v, want %v", c.kind, c.name, got, c.want)
		}
	}
	if got, _ := pipelines.DecidePush(nil, pipelines.RefBranch, "main", nil, false); got {
		t.Error("a definition with no on.push wanted a push")
	}
}

// A push that finds its pipeline holding its limit of open Flights starts none and says so; the push is not retried for it.
func TestAPushPastAPipelinesLimitOfOpenFlightsIsSkippedWithItsReason(t *testing.T) {
	w := newFlightWorld(t)
	repo := uuid.New()
	w.linked(t, "p", repo)
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxOpenFlights, "1"); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false)); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.flightsOf(t, "p"); len(got) != 1 {
		t.Errorf("%d Flights, want 1", len(got))
	}
	rows := w.entriesOf(pipelines.KindTriggerDecided)
	if len(rows) != 1 || !strings.Contains(string(rows[0].Facts), "limit of Flights") {
		t.Errorf("the decisions: %v", rows)
	}
}

// A step of a Flight a push started is told the ref, what the ref is and the event: a push to the branch main gives ref main, kind branch
// and event push; a tag that is named main gives kind tag; a Flight started by hand is told the event manual and, once its definition has
// been read, the kind the Station reported.
func TestAStepIsToldTheRefItsKindAndTheEventThatStartedTheFlight(t *testing.T) {
	const source = "defaults: {image: 'registry.example/tool:1'}\non: {push: {branches: [main], tags: ['*']}}\nsteps:\n  build: {run: make}\n"
	for name, c := range map[string]struct{ ref, kind, event string }{
		"a branch": {"refs/heads/main", pipelines.RefBranch, pipelines.EventPush},
		"a tag":    {"refs/tags/main", pipelines.RefTag, pipelines.EventPush},
		"by hand":  {"", pipelines.RefBranch, pipelines.EventManual},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFlightWorld(t)
			var item uuid.UUID
			var fence int64
			if c.ref == "" {
				_, item, fence = w.planned(t, "p")
			} else {
				repo := uuid.New()
				w.linked(t, "p", repo)
				if err := w.onPush(t, push(t, uuid.New(), repo, c.ref, pushA, pushB, nil, false)); err != nil {
					t.Fatal(err)
				}
				item, fence = w.fix.ClaimQueued(t, w.station)
			}
			var plan pipelines.PlanWork
			if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (e error) {
				plan, e = w.flights.HeldPlan(ctx, u, item, fence)
				return e
			}); err != nil {
				t.Fatal(err)
			}
			if plan.Event != c.event || plan.FlightRef != "main" && c.ref != "" {
				t.Errorf("the plan work: %+v", plan)
			}
			in := readResult(fence, source)
			if c.ref != "" {
				in.Commit, in.RefKind = pushB, pipelines.RefCommit
			}
			if _, err := w.report(t, item, in); err != nil {
				t.Fatal(err)
			}
			h := w.take(t)
			if c.ref != "" && h.work.Ref != "main" || h.work.RefKind != c.kind || h.work.Event != c.event {
				t.Errorf("the step work: ref %q kind %q event %q, want kind %q event %q", h.work.Ref, h.work.RefKind, h.work.Event, c.kind, c.event)
			}
		})
	}
}
