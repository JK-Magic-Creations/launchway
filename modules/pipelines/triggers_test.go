package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/keys"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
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

// pushes counts the pushes the tests make, so that each is numbered after the one before, as pushes are in the order their units commit.
var pushes atomic.Int64

// nextPushOrder is the number the next push of a test is given.
func nextPushOrder() int64 { return pushes.Add(1) }

// lastPushOrder is the number of the last push of the tests, or of one after it: tests run side by side.
func lastPushOrder() int64 { return pushes.Load() }

// pusherID is the person who pushes in these tests.
var pusherID = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61")

// fakeRepos answers the Git module's lookup of a repository in the tests of this module, which never import it.
type fakeRepos struct {
	names map[uuid.UUID]string
	// branch is the default branch Git says each repository has; "main" for one not named here.
	branch map[uuid.UUID]string
	// set is when the default branches were last made others, the zero time when they were not.
	set time.Time
	// err is what every look-up fails with, when set, and silent what the question about a commit on a ref fails with.
	err, silent error
	// gone are the commits a ref holds no more, each as the key of the question; asked are the keys that were asked for.
	gone  map[string]bool
	asked []string
	// tags are where the tags are, by the id of the repository and the full name with a space between them. A tag that is not here is not there.
	tags map[string]tagAt
	// last is the number of the last push Git has recorded.
	last int64
}

// tagAt is where a tag is: the id its ref holds, which a push of it says, and the commit that ends at. They are one id for a tag without a message.
type tagAt struct{ object, commit string }

// holds is the answer the Git module gives (its tests ask a real repository): a tag holds the object it points at and the commit it ends at, and a
// branch every commit but those the test took off it.
func (r *fakeRepos) holds(key string) bool {
	parts := strings.Split(key, " ")
	if len(parts) == 3 && strings.HasPrefix(parts[2], "refs/tags/") {
		at, ok := r.tags[parts[0]+" "+parts[2]]
		return ok && (parts[1] == at.object || parts[1] == at.commit)
	}
	return !r.gone[key]
}

func (r *fakeRepos) FindByKey(ctx context.Context, u *work.Unit, kind, key string) (module.Found, bool, error) {
	if kind == pipelines.LookupRepository {
		path, own := strings.CutPrefix(key, "https://git.example.com/"+u.Slug()+"/")
		if !own || r.err != nil {
			return module.Found{}, strings.HasPrefix(key, "https://git.example.com/another-organization/"), r.err
		}
		for id, name := range r.names {
			if name == strings.TrimSuffix(path, ".git") {
				found, _, err := r.Find(ctx, u, kind, id)
				found.Attributes[pipelines.AttributeRepository] = id.String()
				return found, true, err
			}
		}
		return module.Found{}, true, nil
	}
	if kind != pipelines.LookupCommitOnRef {
		return module.Found{}, false, errors.New("an unknown lookup")
	}
	r.asked = append(r.asked, key)
	err := errors.Join(r.err, r.silent)
	return module.Found{}, err == nil && r.holds(key), err
}

func (r *fakeRepos) Find(_ context.Context, u *work.Unit, kind string, id uuid.UUID) (module.Found, bool, error) {
	if r.err != nil {
		return module.Found{}, false, r.err
	}
	name, ok := r.names[id]
	if kind != pipelines.LookupRepository {
		return module.Found{}, false, errors.New("an unknown lookup")
	}
	branch := r.branch[id]
	if branch == "" {
		branch = "main"
	}
	found := module.Found{Name: name, DefaultBranch: branch, Address: "https://git.example.com/" + u.Slug() + "/" + name,
		Attributes: map[string]string{pipelines.AttributeLastPush: strconv.FormatInt(r.last, 10)}}
	if !r.set.IsZero() {
		found.Attributes["default_branch_set_at"] = r.set.Format(time.RFC3339Nano)
	}
	return found, ok, nil
}

// fakeAuth answers what the actor of a unit holds, as the server does, for the tests of this module: everything, except what is denied.
type fakeAuth struct{ denied map[string]bool }

func (a *fakeAuth) Authorize(_ context.Context, _ *work.Unit, permission string) (bool, error) {
	return !a.denied[permission], nil
}

// recordedJobs keeps the jobs the module queues for itself, to be run by the test one at a time, each in a unit of its own.
type recordedJobs struct {
	mu   sync.Mutex
	jobs []queuedJob
	// deadlines are the jobs that end a Flight at its deadline, which every start queues: kept apart from what a test looks for.
	deadlines []queuedJob
	// silent are the jobs that end what a Station did not stop.
	silent []queuedJob
	// replaces are the jobs that cancel the Flights of older pushes.
	replaces []queuedJob
	// starts are the jobs that start a Flight that waits for older ones.
	starts []queuedJob
	// retries are the jobs that end the pause of an attempt.
	retries []queuedJob
	// reads are the jobs that have a definition read again.
	reads []queuedJob
	// cleanUps are the jobs that end the time of the clean-up of a canceled Flight.
	cleanUps []queuedJob
	// again says the queue delivers a job it ran before once more, as it may.
	again bool
}

type queuedJob struct {
	kind    string
	payload []byte
	// options is how many options the job was queued with (a purge is queued with a key that keeps one of it waiting, and a number of tries).
	options int
}

func (r *recordedJobs) EnqueueFor(_ context.Context, _ *work.Unit, kind string, payload any, opts ...jobs.Option) (jobs.JobID, error) {
	raw, err := json.Marshal(payload)
	r.mu.Lock()
	defer r.mu.Unlock()
	list := &r.jobs
	if kind == pipelines.JobDeadline {
		list = &r.deadlines
	}
	if kind == pipelines.JobSilent {
		list = &r.silent
	}
	if kind == pipelines.JobReplace {
		list = &r.replaces
	}
	if kind == pipelines.JobStartWaiting {
		list = &r.starts
	}
	if kind == pipelines.JobReadAgain {
		list = &r.reads
	}
	if kind == pipelines.JobRetry {
		list = &r.retries
	}
	if kind == pipelines.JobCleanUp {
		list = &r.cleanUps
	}
	*list = append(*list, queuedJob{kind, raw, len(opts)})
	return jobs.JobID{}, err
}

// push is the payload of the job a Git push is handed to, as the kernel writes it for the signal of the Git module, from a pusher who
// holds pipelines.run.
func push(t *testing.T, event uuid.UUID, repository uuid.UUID, ref, from, to string, changed []string, known bool) []byte {
	t.Helper()
	return pushAs(t, event, repository, ref, from, to, changed, known, []string{pipelines.PermissionRun})
}

// pushAs is push by a pusher who holds the permissions given.
func pushAs(t *testing.T, event uuid.UUID, repository uuid.UUID, ref, from, to string, changed []string, known bool, holds []string) []byte {
	t.Helper()
	return pushHolding(t, event, repository, ref, from, to, changed, known, holds, false)
}

// pushHolding is pushAs, with whether the pusher's rights could not be read.
func pushHolding(t *testing.T, event uuid.UUID, repository uuid.UUID, ref, from, to string, changed []string, known bool, holds []string, unknown bool) []byte {
	t.Helper()
	if changed == nil {
		changed = []string{}
	}
	inner, err := json.Marshal(map[string]any{"repository": repository, "ref": ref, "old": from, "new": to, "changed": changed, "changed_known": known,
		"push": uuid.New(), "order": nextPushOrder(), "pusher_kind": "person", "pusher": pusherID, "holds": holds, "holds_unknown": unknown})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(module.SignalBody{Version: 1, Signal: pipelines.SignalRefUpdated, ID: event, Payload: inner})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// onPush runs the job of a push as the system by way of the job, for the first Organization, and then each start it queued, one at a
// time, each in a unit of its own. It answers the errors of the starts together: a failing start leaves the others to run.
func (w *flightWorld) onPush(t *testing.T, raw []byte) error {
	t.Helper()
	return w.onPushAfter(t, raw, 0)
}

// onPushAfter is onPush with the clock of the units moved on by delay between the job of the push and the starts it queued.
func (w *flightWorld) onPushAfter(t *testing.T, raw []byte, delay time.Duration) error {
	t.Helper()
	w.queued.jobs = nil
	if err := w.units.Do(actortest.Job(t.Context(), pipelines.JobPush, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		return w.flights.OnPush(ctx, u, raw)
	}); err != nil {
		return err
	}
	w.clk.Advance(delay)
	var errs []error
	for _, j := range w.queued.jobs {
		for range 1 + map[bool]int{true: 1}[w.queued.again] {
			errs = append(errs, w.units.Do(actortest.Job(t.Context(), j.kind, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
				return w.flights.StartPush(ctx, u, j.payload)
			}))
		}
	}
	return errors.Join(errs...)
}

// repository makes the Git module's lookup know a repository of the first Organization.
func (w *flightWorld) repository(name string) uuid.UUID {
	id := uuid.New()
	w.repos.names[id] = name
	return id
}

// linked makes a pipeline of the world's pool that the pushes of a repository start, and that reads it from the address that names it.
func (w *flightWorld) linked(t *testing.T, name string, repository uuid.UUID) pipelines.Pipeline {
	t.Helper()
	if _, ok := w.repos.names[repository]; !ok {
		w.repos.names[repository] = "repo"
	}
	in := pipe(name)
	in.PoolID, in.RepositoryID = w.pool, repository
	in.RepositoryURL = "https://git.example.com/flights-a/" + w.repos.names[repository] + ".git"
	return w.createPlain(t, w.a, in)
}

func (w *flightWorld) flightsOf(t *testing.T, pipeline string) []pipelines.Flight {
	t.Helper()
	var out []pipelines.Flight
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		out, err = w.flights.ListFlights(ctx, u, pipeline, 0, 100, false)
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
	// another push, to another ref, is another event, and starts another Flight
	if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/dev", pushB, pushA, nil, false)); err != nil {
		t.Fatal(err)
	}
	if got := w.flightsOf(t, "one"); len(got) != 2 {
		t.Errorf("%d Flights after a second push to another ref", len(got))
	}
}

// A push made before a pipeline was linked starts nothing, however late its signal comes and whatever the clocks say; the next push does. A
// pipeline linked by an earlier build says nothing of the pushes before it, and every push starts it.
func TestAPushFromBeforeTheLinkStartsNothing(t *testing.T) {
	w := newFlightWorld(t)
	repo := uuid.New()
	w.linked(t, "old", repo)
	before := push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, true)
	w.repos.last = lastPushOrder()
	made := w.linked(t, "new", repo)
	w.clk.Advance(time.Hour)
	if err := w.onPush(t, before); err != nil {
		t.Fatal(err)
	}
	if old, late := w.flightsOf(t, "old"), w.flightsOf(t, "new"); len(old) != 1 || len(late) != 0 {
		t.Errorf("a push from before the second link started %d and %d Flights, want 1 and none", len(old), len(late))
	}
	if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushB, pushA, nil, true)); err != nil {
		t.Fatal(err)
	}
	if late := w.flightsOf(t, "new"); len(late) != 1 {
		t.Errorf("a push after the link started %d Flights, want 1", len(late))
	}
	// A change that leaves the link as it is does not move it, and a new link counts from its own moment.
	between := push(t, uuid.New(), repo, "refs/heads/dev", pushA, pushB, nil, true)
	w.repos.last = lastPushOrder()
	address, none := strings.TrimSuffix(made.RepositoryURL, ".git"), uuid.Nil
	made = w.change(t, made, pipelines.Change{RepositoryURL: &address, RepositoryID: &repo})
	if err := w.onPush(t, between); err != nil {
		t.Fatal(err)
	}
	if late := w.flightsOf(t, "new"); len(late) != 2 {
		t.Errorf("a push before a change that kept the link left %d Flights, want 2", len(late))
	}
	made = w.change(t, made, pipelines.Change{RepositoryID: &none})
	between = push(t, uuid.New(), repo, "refs/heads/other", pushA, pushB, nil, true)
	w.repos.last = lastPushOrder()
	w.change(t, made, pipelines.Change{RepositoryID: &repo})
	if err := w.onPush(t, between); err != nil {
		t.Fatal(err)
	}
	if late := w.flightsOf(t, "new"); len(late) != 2 {
		t.Errorf("a push made while there was no link left %d Flights, want 2", len(late))
	}
}

// A pipeline that is linked anew after a push was handed to it, and before its Flight was started, is not started by that push.
func TestALinkMadeAnewBeforeTheStartKeepsAnOlderPushOut(t *testing.T) {
	w := newFlightWorld(t)
	repo, other := uuid.New(), uuid.New()
	made := w.linked(t, "one", repo)
	w.repos.names[other] = "repo"
	raw := push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, true)
	w.queued.jobs = nil
	if err := w.units.Do(actortest.Job(t.Context(), pipelines.JobPush, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		return w.flights.OnPush(ctx, u, raw)
	}); err != nil || len(w.queued.jobs) != 1 {
		t.Fatalf("the push queued %d starts: %v", len(w.queued.jobs), err)
	}
	w.repos.last = lastPushOrder()
	w.change(t, made, pipelines.Change{RepositoryID: &other})
	if err := w.units.Do(actortest.Job(t.Context(), pipelines.JobPushStart, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		return w.flights.StartPush(ctx, u, w.queued.jobs[0].payload)
	}); err != nil {
		t.Fatal(err)
	}
	if got := w.flightsOf(t, "one"); len(got) != 0 {
		t.Errorf("a push to the repository the pipeline left started %d Flights", len(got))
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
	repo := w.repository("repo")
	in := pipe("nopool")
	in.RepositoryID, in.RepositoryURL = repo, "https://git.example.com/flights-a/repo.git"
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
		"a branch far below **":     {"on: {push: {branches: ['release/**']}}\n", "refs/heads/release/1/2", nil, false, true, "matches on.push"},
		"a branch far below *":      {"on: {push: {branches: ['release/*']}}\n", "refs/heads/release/1/2", nil, false, false, "none of on.push.branches"},
		"a tag far below **":        {"on: {push: {tags: ['v/**']}}\n", "refs/tags/v/1/2", nil, false, true, "on.push.tags"},
		"a path far below **":       {"on: {push: {paths: ['src/**']}}\n", "refs/heads/main", []string{"src/a/b/c.go"}, true, true, "on.push.paths"},
		"a deep path ignored by **": {"on: {push: {paths_ignore: ['docs/**']}}\n", "refs/heads/main", []string{"docs/a/b.md"}, true, false, "paths_ignore"},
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
			w.checkDecision(t, got, c.wanted)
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
			if plan.Event != c.event || c.ref != "" && plan.FlightRef != c.ref {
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
			if c.ref != "" && h.work.Ref != c.ref || h.work.RefKind != c.kind || h.work.Event != c.event {
				t.Errorf("the step work: ref %q kind %q event %q, want kind %q event %q", h.work.Ref, h.work.RefKind, h.work.Event, c.kind, c.event)
			}
		})
	}
}

// A condition reads what started the Flight: a step for pushes runs after a push and is skipped in a Flight started by hand, and a step
// for Flights started by hand the other way round, also once the steps before them have ended.
func TestAConditionReadsTheEventThatStartedTheFlight(t *testing.T) {
	const source = head + "  first: {run: make}\n  pushed: {run: make, needs: first, when: {if: \"flight.event == 'push'\"}}\n  byhand: {run: make, needs: first, when: {if: \"flight.event == 'manual'\"}}\n" +
		"on: {push: {}}\n"
	for event, skipped := range map[string]string{pipelines.EventPush: "byhand", pipelines.EventManual: "pushed"} {
		t.Run(event, func(t *testing.T) {
			w := newFlightWorld(t)
			var f pipelines.Flight
			if event == pipelines.EventPush {
				repo := uuid.New()
				w.linked(t, "p", repo)
				if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, testCommit, nil, false)); err != nil {
					t.Fatal(err)
				}
				f = w.flightsOf(t, "p")[0]
				item, fence := w.fix.ClaimQueued(t, w.station)
				in := readResult(fence, source)
				in.RefKind = pipelines.RefCommit
				if _, err := w.report(t, item, in); err != nil {
					t.Fatal(err)
				}
			} else {
				f = w.planFlight(t, "p", source)
			}
			h := w.take(t)
			w.mustEnd(t, h, okResult(h))
			for name, s := range w.stepsOf(t, f.ID) {
				if name != "first" && (s.SkipKind == "condition") != (name == skipped) {
					t.Errorf("%s: %s %q", name, s.Status, s.SkipKind)
				}
			}
		})
	}
}

// A Flight a push started runs as the one who pushed, and a push by someone who does not hold pipelines.run starts none and says why: the
// right to push is not the right to run what the pushed file names.
func TestAPushStartsAFlightOnlyAsAPusherWhoMayRunIt(t *testing.T) {
	w := newFlightWorld(t)
	repo := uuid.New()
	w.linked(t, "p", repo)
	if err := w.onPush(t, pushAs(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false, []string{})); err != nil {
		t.Fatal(err)
	}
	if got := w.flightsOf(t, "p"); len(got) != 0 {
		t.Fatalf("a pusher who may not run started %d Flights", len(got))
	}
	rows := w.entriesOf(pipelines.KindTriggerDecided)
	if len(rows) != 1 || !strings.Contains(string(rows[0].Facts), "pusher_may_not_run") {
		t.Fatalf("the decisions: %v", rows)
	}
	// A pusher whose rights could not be read starts nothing either, and the decision says so.
	if err := w.onPush(t, pushHolding(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false, []string{}, true)); err != nil {
		t.Fatal(err)
	}
	if rows = w.entriesOf(pipelines.KindTriggerDecided); len(rows) != 2 || !strings.Contains(string(rows[1].Facts), "pusher_rights_unreadable") || len(w.flightsOf(t, "p")) != 0 {
		t.Fatalf("the decisions after a push whose rights could not be read: %v", rows)
	}
	if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false)); err != nil {
		t.Fatal(err)
	}
	got := w.flightsOf(t, "p")
	if len(got) != 1 || got[0].StartedBy != pusherID || got[0].StartedByKind != entry.ActorPerson {
		t.Errorf("the Flight of a pusher who may run: %+v", got)
	}
}

// Flights that wait for their definition after a push are not open Flights, so unwanted pushes do not crowd wanted ones out; the waiting
// have a cap of their own for the repository, past which a start is refused with an error and so retried, and takes no Flight number.
func TestWaitingPushesAreNotOpenFlightsAndHaveACapOfTheirOwn(t *testing.T) {
	w := newFlightWorld(t)
	repo := uuid.New()
	w.linked(t, "p", repo)
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxOpenFlights, "1"); err != nil {
		t.Fatal(err)
	}
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxWaitingPushes, "2"); err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"refs/heads/one", "refs/heads/two"} {
		if err := w.onPush(t, push(t, uuid.New(), repo, ref, pushA, pushB, nil, false)); err != nil {
			t.Fatalf("%s: %v", ref, err)
		}
	}
	if got := w.flightsOf(t, "p"); len(got) != 2 {
		t.Fatalf("two pushes that wait are %d Flights with a limit of one open Flight", len(got))
	}
	if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/three", pushA, pushB, nil, false)); err != nil || !w.queuedAgain() {
		t.Fatalf("a push past the cap of waiting Flights: %v, queued again %v", err, w.queuedAgain())
	}
	if got := w.flightsOf(t, "p"); len(got) != 2 {
		t.Errorf("%d Flights after a held start", len(got))
	}
}

// A newer push to the same ref replaces an older one that still waits for its definition: the older ends canceled with the cause
// superseded, and the default list leaves it out unless it is asked for.
func TestANewerPushToTheSameRefSupersedesOneThatWaits(t *testing.T) {
	w := newFlightWorld(t)
	repo := uuid.New()
	w.linked(t, "p", repo)
	for range 3 {
		if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false)); err != nil {
			t.Fatal(err)
		}
	}
	if got := w.flightsOf(t, "p"); len(got) != 1 || got[0].Number != 3 {
		t.Fatalf("the default list holds %+v, want only the newest", got)
	}
	var all []pipelines.Flight
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		all, err = w.flights.ListFlights(ctx, u, "p", 0, 100, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 || all[1].Status != flight.Canceled || all[1].Cause != pipelines.CauseSuperseded || all[2].Cause != pipelines.CauseSuperseded {
		t.Errorf("the list with the skipped: %+v", all)
	}
}

// A start refused at the pipeline's limit of open Flights takes no Flight number, as the unit of the job that is refused and tries again
// rolls back: the Flight started once there is room has the number next after the last.
func TestAStartRefusedAtTheLimitOfOpenFlightsTakesNoNumber(t *testing.T) {
	w := newFlightWorld(t)
	w.pipeline(t, w.a, "p")
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxOpenFlights, "1"); err != nil {
		t.Fatal(err)
	}
	first := w.mustStart(t, w.a, "p", "")
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.flights.Start(ctx, u, "p", "")
		return err
	}); !errors.Is(err, pipelines.ErrFlightLimit) {
		t.Fatalf("the start past the limit: %v", err)
	}
	item, fence := w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, item, pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeNoRef}); err != nil {
		t.Fatal(err)
	}
	if got := w.flightOf(t, first.ID); !got.Status.Final() {
		t.Fatalf("the first Flight: %+v", got)
	}
	if second := w.mustStart(t, w.a, "p", ""); second.Number != 2 {
		t.Errorf("the next Flight is number %d, want 2", second.Number)
	}
}

// A pipeline is linked only to a repository of the Organization, which the Git module says exists, by an address that names it; a link
// to none, or to a repository the address does not name, is refused, when the pipeline is made and when it is changed.
func TestAPipelineIsLinkedOnlyToARepositoryItsAddressNames(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("tools")
	try := func(change func(*pipelines.NewPipeline)) error {
		in := pipe("q")
		in.PoolID = w.pool
		change(&in)
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			_, err := w.records.Create(ctx, u, in)
			return err
		})
	}
	if err := try(func(in *pipelines.NewPipeline) {
		in.RepositoryID, in.RepositoryURL = uuid.New(), "https://git.example.com/flights-a/tools.git"
	}); !errors.Is(err, pipelines.ErrNoRepository) {
		t.Errorf("a link to no repository: %v", err)
	}
	if err := try(func(in *pipelines.NewPipeline) {
		in.RepositoryID, in.RepositoryURL = repo, "https://git.example.com/flights-a/other.git"
	}); !errors.Is(err, pipelines.ErrInvalid) {
		t.Errorf("an address that names another repository: %v", err)
	}
	if err := try(func(in *pipelines.NewPipeline) {
		in.RepositoryID, in.RepositoryURL = repo, "https://git.example.com/globex/tools.git"
	}); !errors.Is(err, pipelines.ErrInvalid) {
		t.Errorf("an address that names another Organization's: %v", err)
	}
	if err := try(func(in *pipelines.NewPipeline) {
		in.RepositoryID, in.RepositoryURL = repo, "https://git.example.com/flights-a/tools"
	}); err != nil {
		t.Errorf("a link to a repository its address names: %v", err)
	}
	made := w.createPlain(t, w.a, pipe("plain"))
	other := uuid.New()
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.records.Update(ctx, u, made.ID, made.Version, pipelines.Change{RepositoryID: &other})
		return err
	}); !errors.Is(err, pipelines.ErrNoRepository) {
		t.Errorf("a change to a link to no repository: %v", err)
	}
}

// The address of the repository is the one the server writes (its own host and prefix, the Organization and the name), whole and not as
// a suffix: another host that ends the same way is refused. The pipeline's default branch must be the repository's, a repository the
// caller may not read is one that is not there, and the refs secrets may be used on are not set when a pipeline is made.
func TestALinkIsHeldToTheServersOwnAddressTheBranchAndTheCallersRight(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("tools")
	try := func(change func(*pipelines.NewPipeline)) error {
		in := pipe("q")
		in.PoolID, in.RepositoryID, in.RepositoryURL = w.pool, repo, "https://git.example.com/flights-a/tools.git"
		change(&in)
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			_, err := w.records.Create(ctx, u, in)
			return err
		})
	}
	for name, c := range map[string]struct {
		change func(*pipelines.NewPipeline)
		want   error
	}{
		"another host with the same ending": {func(in *pipelines.NewPipeline) {
			in.RepositoryURL = "https://evil.example.org/git.example.com/flights-a/tools.git"
		}, pipelines.ErrInvalid},
		"the ssh form of the address": {func(in *pipelines.NewPipeline) { in.RepositoryURL = "git@git.example.com:flights-a/tools.git" }, pipelines.ErrInvalid},
		"another default branch":      {func(in *pipelines.NewPipeline) { in.DefaultBranch = "my-feature" }, pipelines.ErrInvalid},
		"secret refs at the making":   {func(in *pipelines.NewPipeline) { in.SecretRefs = []string{"refs/heads/*"} }, pipelines.ErrInvalid},
	} {
		if err := try(c.change); !errors.Is(err, c.want) {
			t.Errorf("%s: %v", name, err)
		}
	}
	w.auth.denied[pipelines.PermissionGitRead] = true
	if err := try(func(*pipelines.NewPipeline) {}); !errors.Is(err, pipelines.ErrNoRepository) {
		t.Errorf("a repository the caller may not read: %v", err)
	}
}

// A push that is older than one that waits for the same ref does not replace it, whatever order the jobs arrive in: it is skipped and says
// so, and the newer push keeps its Flight.
func TestAnOlderPushDoesNotReplaceANewerOne(t *testing.T) {
	w := newFlightWorld(t)
	repo := uuid.New()
	w.linked(t, "p", repo)
	if err := w.onPush(t, pushNumbered(t, uuid.New(), repo, "refs/heads/main", 1000)); err != nil {
		t.Fatal(err)
	}
	if err := w.onPush(t, pushNumbered(t, uuid.New(), repo, "refs/heads/main", 999)); err != nil {
		t.Fatal(err)
	}
	got := w.flightsOf(t, "p")
	if len(got) != 1 || got[0].Trigger == nil || got[0].Trigger.Order != 1000 {
		t.Fatalf("the Flights: %+v", got)
	}
	if rows := w.entriesOf(pipelines.KindTriggerDecided); len(rows) != 1 || !strings.Contains(string(rows[0].Facts), "superseded") {
		t.Errorf("the decisions: %v", rows)
	}
}

// pushNumbered is a push that was given the number given in its Organization.
func pushNumbered(t *testing.T, event, repo uuid.UUID, ref string, order int64) []byte {
	t.Helper()
	inner, err := json.Marshal(map[string]any{"repository": repo, "ref": ref, "old": pushA, "new": pushB, "changed": []string{}, "changed_known": false,
		"push": uuid.New(), "order": order, "pusher_kind": "person", "pusher": pusherID, "holds": []string{pipelines.PermissionRun}})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(module.SignalBody{Version: 1, Signal: pipelines.SignalRefUpdated, ID: event, Payload: inner})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// A job that is delivered again does not record the skip a second time.
func TestASkipIsRecordedOnceHoweverOftenTheJobIsDelivered(t *testing.T) {
	w := newFlightWorld(t)
	repo := uuid.New()
	w.linked(t, "p", repo)
	raw := pushAs(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false, []string{})
	for range 3 {
		if err := w.onPush(t, raw); err != nil {
			t.Fatal(err)
		}
		w.queued.again = true
	}
	if rows := w.entriesOf(pipelines.KindTriggerDecided); len(rows) != 1 {
		t.Errorf("%d decisions for one push", len(rows))
	}
}

// queuedAgain says whether a start the last push queued was queued once more, as one that finds a limit held is.
func (w *flightWorld) queuedAgain() bool {
	return len(w.queued.jobs) == 2 && w.queued.jobs[1].kind == pipelines.JobPushStart
}

// A start that finds a limit held is queued again until the time the setting allows, and then given up with the reason recorded.
func TestAStartAtALimitIsRetriedAndThenGivenUpWithItsReason(t *testing.T) {
	w := newFlightWorld(t)
	repo := uuid.New()
	w.linked(t, "p", repo)
	if err := w.cell.SetModuleSetting(t.Context(), w.a.Organization(), pipelines.Name, pipelines.SettingMaxOpenFlights, "1"); err != nil {
		t.Fatal(err)
	}
	w.mustStart(t, w.a, "p", "")
	if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false)); err != nil || !w.queuedAgain() {
		t.Fatalf("a start at the limit, soon: %v, queued again %v", err, w.queuedAgain())
	}
	if rows := w.entriesOf(pipelines.KindTriggerDecided); len(rows) != 0 {
		t.Fatalf("a start at the limit, soon, was decided: %v", rows)
	}
	late := pushNumbered(t, uuid.New(), repo, "refs/heads/main", nextPushOrder())
	if err := w.onPushAfter(t, late, 3*time.Hour); err != nil {
		t.Fatalf("a start at the limit, past the time: %v", err)
	}
	if rows := w.entriesOf(pipelines.KindTriggerDecided); len(rows) != 1 || !strings.Contains(string(rows[0].Facts), "gave_up") {
		t.Errorf("the decisions: %v", rows)
	}
}

// A repository removed for good unlinks the pipelines linked to it, and each says why in the ledger.
func TestARemovedRepositoryUnlinksItsPipelines(t *testing.T) {
	w := newFlightWorld(t)
	repo := uuid.New()
	w.linked(t, "p", repo)
	w.linked(t, "q", repo)
	other := w.linked(t, "kept", uuid.New())
	inner, err := json.Marshal(map[string]any{"repository": repo})
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(module.SignalBody{Version: 1, Signal: pipelines.SignalRemoved, ID: repo, Payload: inner})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.units.Do(actortest.Job(t.Context(), pipelines.JobUnlink, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		return pipelines.Unlink(ctx, u, raw)
	}); err != nil {
		t.Fatal(err)
	}
	if rows := w.entriesOf(pipelines.KindUnlinked); len(rows) != 2 || !strings.Contains(string(rows[0].Facts), "removed for good") {
		t.Errorf("the entries: %v", rows)
	}
	for _, name := range []string{"p", "q"} {
		var p pipelines.Pipeline
		if err = w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (e error) {
			p, e = w.records.Find(ctx, u, name)
			return e
		}); err != nil || p.RepositoryID != uuid.Nil {
			t.Errorf("%s: %+v %v", name, p, err)
		}
	}
	if err = w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) error {
		p, e := w.records.Find(ctx, u, other.Name)
		if e == nil && p.RepositoryID == uuid.Nil {
			t.Error("the pipeline of another repository was unlinked")
		}
		return e
	}); err != nil {
		t.Fatal(err)
	}
}

// A step is given its pipeline's secrets only at a ref they may be used on: the default branch of the repository the pipeline is linked to,
// as Git says it, and a ref an administrator named in the pipeline; by the whole name of the ref. At any other ref, at a tag that is named
// like the default branch, and for a pipeline that is linked to no repository, it is given none and told why.
func TestAStepIsGivenSecretsOnlyAtARefTheyMayBeUsedOn(t *testing.T) {
	const source = "defaults: {image: 'registry.example/tool:1'}\non: {push: {branches: ['*'], tags: ['*']}}\nsteps:\n  deploy: {run: make, secrets: {TOKEN: {store: vault, key: k}}}\n"
	for name, c := range map[string]struct {
		ref      string
		patterns []string
		given    bool
		why      string
	}{
		"the default branch":            {"refs/heads/main", nil, true, ""},
		"another branch":                {"refs/heads/feature", nil, false, pipelines.WithheldRef},
		"a tag named like the default":  {"refs/tags/main", nil, false, pipelines.WithheldRef},
		"a branch the pipeline names":   {"refs/heads/release", []string{"refs/heads/release"}, true, ""},
		"a pattern the pipeline names":  {"refs/heads/release-1", []string{"refs/heads/release-*"}, true, ""},
		"a tag the pipeline names":      {"refs/tags/v1", []string{"refs/tags/v*"}, true, ""},
		"a branch like a tag rule":      {"refs/heads/v1", []string{"refs/tags/v*"}, false, pipelines.WithheldRef},
		"a pipeline with no repository": {"", []string{"refs/heads/*"}, false, pipelines.WithheldUnlinked},
	} {
		t.Run(name, func(t *testing.T) {
			w := newFlightWorld(t)
			ref := c.ref
			if ref == "" {
				w.unlinkedSecrets(t, source, c.patterns, c.why)
				return
			}
			repo := w.repository("repo")
			made := w.linked(t, "p", repo)
			w.mustGrant(t, "vault", "k", pipelines.GrantToRepository, repo)
			w.setSecretRefs(t, made, c.patterns)
			if err := w.onPush(t, push(t, uuid.New(), repo, ref, pushA, pushB, nil, false)); err != nil {
				t.Fatal(err)
			}
			item, fence := w.fix.ClaimQueued(t, w.station)
			r := readResult(fence, source)
			r.Commit, r.RefKind = pushB, pipelines.RefCommit
			if _, err := w.report(t, item, r); err != nil {
				t.Fatal(err)
			}
			h := w.take(t)
			if h.work.Ref != ref {
				t.Errorf("the step's ref is %q, want the full name %q", h.work.Ref, ref)
			}
			if given := len(h.work.Secrets) == 1; given != c.given || h.work.SecretsWithheld != c.why {
				t.Errorf("secrets %v withheld %q, want given %v withheld %q", h.work.Secrets, h.work.SecretsWithheld, c.given, c.why)
			}
			if !slices.Contains(h.work.SecretRefs, "refs/heads/main") {
				t.Errorf("the patterns the Station is told: %v", h.work.SecretRefs)
			}
		})
	}
}

// setSecretRefs names the refs an administrator lets the pipeline's secrets be used on.
func (w *flightWorld) setSecretRefs(t *testing.T, p pipelines.Pipeline, refs []string) {
	t.Helper()
	if len(refs) == 0 {
		return
	}
	if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
		_, err := w.records.Update(ctx, u, p.ID, p.Version, pipelines.Change{SecretRefs: &refs, Proof: proved})
		return err
	}); err != nil {
		t.Fatal(err)
	}
}

// unlinkedSecrets is the case of a pipeline linked to no repository, which is given no secrets at a ref whatever its patterns say.
func (w *flightWorld) unlinkedSecrets(t *testing.T, source string, patterns []string, why string) {
	t.Helper()
	made := w.pipeline(t, w.a, "loose")
	w.mustGrant(t, "vault", "k", pipelines.GrantToPipeline, made.ID)
	w.setSecretRefs(t, made, patterns)
	w.mustStart(t, w.a, "loose", "main")
	item, fence := w.fix.ClaimQueued(t, w.station)
	if _, err := w.report(t, item, readResult(fence, source)); err != nil {
		t.Fatal(err)
	}
	if h := w.take(t); len(h.work.Secrets) != 0 || h.work.SecretsWithheld != why {
		t.Errorf("secrets %v withheld %q, want none and %q", h.work.Secrets, h.work.SecretsWithheld, why)
	}
}

// The default branch that decides where secrets may be used is the one Git says, not the one a pipeline's row holds: a repository whose
// default branch moved to trunk gives secrets at trunk and no longer at main.
func TestTheDefaultBranchOfSecretsIsTheOneGitSays(t *testing.T) {
	const source = "defaults: {image: 'registry.example/tool:1'}\non: {push: {branches: ['*']}}\nsteps:\n  deploy: {run: make, secrets: {TOKEN: {store: vault, key: k}}}\n"
	for ref, given := range map[string]bool{"refs/heads/trunk": true, "refs/heads/main": false} {
		w := newFlightWorld(t)
		repo := w.repository("repo")
		w.linked(t, "p", repo)
		w.mustGrant(t, "vault", "k", pipelines.GrantToRepository, repo)
		w.repos.branch[repo] = "trunk"
		if err := w.onPush(t, push(t, uuid.New(), repo, ref, pushA, pushB, nil, false)); err != nil {
			t.Fatal(err)
		}
		item, fence := w.fix.ClaimQueued(t, w.station)
		r := readResult(fence, source)
		r.Commit, r.RefKind = pushB, pipelines.RefCommit
		if _, err := w.report(t, item, r); err != nil {
			t.Fatal(err)
		}
		if h := w.take(t); (len(h.work.Secrets) == 1) != given {
			t.Errorf("%s: secrets %v withheld %q, want given %v", ref, h.work.Secrets, h.work.SecretsWithheld, given)
		}
	}
}

// The patterns a pipeline names for its secrets are patterns on full refs: anything else is refused.
func TestSecretRefsOfAPipelineAreFullRefPatterns(t *testing.T) {
	w := newFlightWorld(t)
	for _, bad := range [][]string{{"main"}, {"refs/heads/"}, {"refs/heads/[x"}, {"heads/main"}, make([]string, 21)} {
		in := pipe("p")
		in.SecretRefs = bad
		if err := w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			_, err := w.records.Create(ctx, u, in)
			return err
		}); !errors.Is(err, pipelines.ErrInvalid) {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

// checkDecision holds a Flight a push started to what its decision was: planned from the pushed commit and listed when the push was
// wanted; canceled, not triggered and left out of the default list when it was not.
func (w *flightWorld) checkDecision(t *testing.T, got pipelines.Flight, wanted bool) {
	t.Helper()
	listed := len(w.flightsOf(t, "p"))
	switch {
	case wanted && (got.Status.Final() || got.Commit != pushB || got.DefinitionID == uuid.Nil || listed != 1):
		t.Errorf("a push that was wanted: %+v, %d listed", got, listed)
	case !wanted && (got.Status != flight.Canceled || got.Cause != pipelines.CauseNotTriggered || listed != 0):
		t.Errorf("a push that was not wanted: %+v, %d listed", got, listed)
	}
}

// planPush makes a pipeline linked to a repository, has a push to its default branch start a Flight, and has the Station read the
// definition given at the pushed commit, so that its root steps are queued, as planFlight does for a Flight started by hand.
func (w *flightWorld) planPush(t *testing.T, name, source string) (pipelines.Flight, uuid.UUID) {
	t.Helper()
	repo := w.repository("repo-" + name)
	w.linked(t, name, repo)
	if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false)); err != nil {
		t.Fatal(err)
	}
	item, fence := w.fix.ClaimQueued(t, w.station)
	r := readResult(fence, source)
	r.Commit, r.RefKind = pushB, pipelines.RefCommit
	if _, err := w.report(t, item, r); err != nil {
		t.Fatal(err)
	}
	return w.flightsOf(t, name)[0], repo
}

// A pipeline that names only the address of a repository of this server is linked to it, with its default branch, when it is made and when its
// address is changed. One whose address leads to no repository the caller may read is refused at once: no Station could read it.
func TestAnAddressOfTheServersOwnGitLinksThePipelineOrIsRefused(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("tools")
	w.repos.branch = map[uuid.UUID]string{repo: "trunk"}
	var ours string
	if err := w.do(t, w.a, true, func(_ context.Context, u *work.Unit) error { ours = "https://git.example.com/" + u.Slug(); return nil }); err != nil {
		t.Fatal(err)
	}
	own, outside := ours+"/tools.git", "https://code.example.org/acme/tools.git"
	create := func(name, address string) (made pipelines.Pipeline, err error) {
		in := pipe(name)
		in.PoolID, in.RepositoryURL, in.DefaultBranch, in.Credential = w.pool, address, "", keys.SecretRef{}
		return made, w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			p, cerr := w.records.Create(ctx, u, in)
			made = p
			return cerr
		})
	}
	made, err := create("own", own)
	if err != nil || made.RepositoryID != repo || made.DefaultBranch != "trunk" {
		t.Errorf("an own address: %+v, %v", made, err)
	}
	moved, err := create("moved", outside)
	if err != nil || moved.RepositoryID != uuid.Nil || moved.DefaultBranch != pipelines.DefaultBranch {
		t.Errorf("an outside address: %+v, %v", moved, err)
	}
	address, branch := own, "trunk"
	move := func() error {
		return w.do(t, w.a, false, func(ctx context.Context, u *work.Unit) error {
			next, uerr := w.records.Update(ctx, u, moved.ID, moved.Version, pipelines.Change{RepositoryURL: &address, DefaultBranch: &branch})
			if uerr == nil {
				moved = next
			}
			return uerr
		})
	}
	w.auth.denied[pipelines.PermissionGitRead] = true
	const none = "there is no repository there that you may read"
	if err = move(); !refusedWith(err, pipelines.ErrInvalid, none) {
		t.Errorf("a move to one the caller may not read: %v", err)
	}
	if _, err = create("unseen", own); !refusedWith(err, pipelines.ErrInvalid, none) {
		t.Errorf("one the caller may not read: %v", err)
	}
	delete(w.auth.denied, pipelines.PermissionGitRead)
	if err = move(); err != nil || moved.RepositoryID != repo {
		t.Errorf("a move to an own address: %+v, %v", moved, err)
	}
	for name, at := range map[string]string{"no such repository": ours + "/nothing.git", "another Organization's": "https://git.example.com/another-organization/tools.git"} {
		if _, err = create("absent", at); !refusedWith(err, pipelines.ErrInvalid, none) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
