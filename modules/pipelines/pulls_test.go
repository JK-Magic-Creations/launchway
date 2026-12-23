package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// The commits of a pull request of a test: its own, the target's, and the two merged.
const (
	pullHead  = "1111111111111111111111111111111111111111"
	pullBase  = "2222222222222222222222222222222222222222"
	pullMerge = "3333333333333333333333333333333333333333"
)

const pullSteps = "defaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make, secrets: {TOKEN: {store: vault, key: k}}}\n"

// pullOf is what the Git module says of the pull request 12 into main, at the revision order, with the members of with in place of its own.
func pullOf(t *testing.T, repo uuid.UUID, order int64, with map[string]any) []byte {
	t.Helper()
	in := map[string]any{"repository": repo, "number": 12, "order": order, "ref": "refs/launchway/pull/12/merge", "head": pullHead, "base": pullBase, "into": "main", "commit": pullMerge,
		"changed": []string{"web/a.ts"}, "changed_known": true, "pusher_kind": "person", "pusher": pusherID, "holds": []string{pipelines.PermissionRun}}
	for k, v := range with {
		in[k] = v
	}
	inner, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := json.Marshal(module.SignalBody{Version: 1, Signal: pipelines.SignalPullMerged, ID: uuid.New(), Payload: inner})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// onPull runs the job of a pull request and the starts it queued.
func (w *flightWorld) onPull(t *testing.T, raw []byte) {
	t.Helper()
	w.queued.jobs = nil
	if err := w.units.Do(actortest.Job(t.Context(), pipelines.JobPull, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		return w.flights.OnPull(ctx, u, raw)
	}); err != nil {
		t.Fatal(err)
	}
	for _, j := range w.queued.jobs {
		if err := w.units.Do(actortest.Job(t.Context(), j.kind, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
			return w.flights.StartPush(ctx, u, j.payload)
		}); err != nil {
			t.Fatal(err)
		}
	}
}

// pullPlanned starts a Flight of the pipeline p for the pull request and gives it the definition, read at the target's commit.
func (w *flightWorld) pullPlanned(t *testing.T, raw []byte, source string) pipelines.Flight {
	t.Helper()
	w.onPull(t, raw)
	made := w.flightsOf(t, "p")[0]
	item, fence := w.fix.ClaimQueued(t, w.station)
	var plan pipelines.PlanWork
	if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
		plan, err = w.flights.HeldPlan(ctx, u, item, fence)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if plan.Ref != pullBase {
		t.Errorf("the definition is read at %q, want the target's commit", plan.Ref)
	}
	r := readResult(fence, source)
	r.Commit, r.RefKind = pullBase, pipelines.RefCommit
	if _, err := w.report(t, item, r); err != nil {
		t.Fatal(err)
	}
	return w.flightOf(t, made.ID)
}

// A pull request runs what the target will hold: the definition is the target's, the steps have the merge checked out and are told which pull
// request it is, no step is given a secret, and a repeat of the Flight is no way round that.
func TestAPullRequestRunsTheMergeByTheTargetsDefinitionWithoutSecrets(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	p := w.linked(t, "p", repo)
	w.mustGrantUse(t, pipelines.UseSecret, "vault", "k", pipelines.GrantToPipeline, p.ID)
	f := w.pullPlanned(t, pullOf(t, repo, 1, nil), "on: {pull_request: {into: [main]}}\n"+pullSteps)
	want := pipelines.PullTrigger{Repository: repo, Number: 12, Head: pullHead, Base: pullBase, Into: "main", Order: 1}
	if f.Pull == nil || *f.Pull != want || fmt.Sprint(f.Commit, f.Event, f.RefKind, f.SecretsWithheld) != fmt.Sprint(pullMerge, pipelines.EventPullRequest, pipelines.RefPull, pipelines.WithheldPull) {
		t.Fatalf("the Flight: %+v %+v", f, f.Pull)
	}
	for range 2 {
		h := w.take(t)
		if fmt.Sprint(h.work.Commit, h.work.Ref, h.work.RefKind) != fmt.Sprint(pullMerge, "refs/launchway/pull/12/merge", pipelines.RefPull) {
			t.Errorf("the step runs at %s, %s %s", h.work.Commit, h.work.RefKind, h.work.Ref)
		}
		if len(h.work.Secrets) != 0 || h.work.SecretsWithheld != pipelines.WithheldPull {
			t.Errorf("the step is given %v, withheld %q", h.work.Secrets, h.work.SecretsWithheld)
		}
		for name, value := range map[string]string{"LAUNCHWAY_PULL_REQUEST": "12", "LAUNCHWAY_PULL_REQUEST_INTO": "main", "LAUNCHWAY_PULL_REQUEST_HEAD": pullHead,
			"LAUNCHWAY_BRANCH": "", "LAUNCHWAY_TAG": "", "LAUNCHWAY_COMMIT": pullMerge, "LAUNCHWAY_EVENT": "pull_request", "LAUNCHWAY_REF": "refs/launchway/pull/12/merge"} {
			if got, ok := h.work.Env[name]; !ok || got != value {
				t.Errorf("%s is %q (there: %v), want %q", name, got, ok, value)
			}
		}
		w.mustEnd(t, h, okResult(h))
		if f.RerunOf == nil {
			f = w.mustRerun(t, f.ID, pipelines.RerunSelection{})
			if f.Pull == nil || *f.Pull != want || f.SecretsWithheld != pipelines.WithheldPull {
				t.Errorf("the repeat is for %+v, its secrets withheld for %q", f.Pull, f.SecretsWithheld)
			}
		}
	}
}

// What kind of run it is comes before the ref: a Flight for a pull request is given no secret even when nothing was kept on it that says so, and
// when the secrets are allowed on the very ref it runs at. Any other Flight at that ref would be given them.
func TestTheEventAloneKeepsAPullRequestFromSecrets(t *testing.T) {
	const ref = "refs/launchway/pull/12/merge"
	for _, patterns := range [][]string{nil, {"refs/**"}, {"refs/*/*/*/*"}, {"refs/launchway/pull/*/merge"}, {ref}} {
		if got := pipelines.WithheldOn(pipelines.EventPullRequest, ref, patterns...); got != pipelines.WithheldPull {
			t.Errorf("a pull request, secrets allowed on %q: withheld for %q", patterns, got)
		}
	}
	for _, event := range []string{pipelines.EventPush, pipelines.EventManual} {
		if got := pipelines.WithheldOn(event, ref, "refs/*/*/*/*"); got != "" {
			t.Errorf("a %s at that ref: withheld for %q, so the ref would have hidden the loss of the rule", event, got)
		}
	}
}

// A Flight for a pull request is given nothing of ours: no secret, though it is granted and allowed on every branch and tag, and not the
// credential the pipeline names to clone with, but the run's own, which reads that one repository. So it is for its clean-up step, for the
// next attempt of a step and for a repeat; a Flight of a push of the same pipeline is given both. By its ref nobody can start one by hand.
func TestAPullRequestIsGivenNothingOfOursOnAnyWay(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	p := w.linked(t, "p", repo)
	w.change(t, p, pipelines.Change{SecretRefs: &[]string{"refs/heads/*", "refs/heads/*/*/*/*/*", "refs/tags/*"}, Proof: proved})
	w.mustGrantUse(t, pipelines.UseSecret, "vault", "k", pipelines.GrantToPipeline, p.ID)
	w.mustGrantUse(t, pipelines.UseGit, p.Credential.Store, p.Credential.Key, pipelines.GrantToPipeline, p.ID)
	secret := "secrets: {TOKEN: {store: vault, key: k}}"
	source := "on: {push: {}, pull_request: {}}\ndefaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make, retry: 1, " + secret + "}\n  clean: {run: make clean, when: always, needs: [build], " + secret + "}\n"
	f := w.pullPlanned(t, pullOf(t, repo, 1, nil), source)
	bare := func(what string, h held) {
		t.Helper()
		if len(h.work.Secrets) != 0 || h.work.SecretsWithheld != pipelines.WithheldPull || h.work.Credential != nil || h.work.CloneToken == "" || h.work.Event != pipelines.EventPullRequest {
			t.Errorf("%s, step %s: secrets %v withheld %q, credential %v, its own %v, event %q", what, h.work.Step, h.work.Secrets, h.work.SecretsWithheld, h.work.Credential, h.work.CloneToken != "", h.work.Event)
		}
		if grant, err := w.reads(t, w.a, h.work.CloneToken); err != nil || grant.Repository != repo {
			t.Errorf("%s: the run's own credential reads %v: %v", what, grant.Repository, err)
		}
	}
	for _, what := range []string{"the Flight", "its repeat"} {
		h := w.take(t)
		bare(what, h)
		w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
		w.runRetries(t)
		h = w.take(t)
		if h.work.Attempt != 2 {
			t.Fatalf("%s: the next attempt is %+v", what, h.work)
		}
		bare(what+", again", h)
		w.mustEnd(t, h, okResult(h))
		h = w.take(t)
		bare(what+", clean-up", h)
		w.mustEnd(t, h, okResult(h))
		if what == "the Flight" {
			w.mustRerun(t, f.ID, pipelines.RerunSelection{})
		}
	}
	if _, h := w.pushRunning(t, repo, "refs/heads/main", source, 9); len(h.work.Secrets) != 1 || h.work.Credential == nil {
		t.Errorf("a push of the same pipeline: secrets %v withheld %q, credential %v: the rule for pull requests is not what is tried", h.work.Secrets, h.work.SecretsWithheld, h.work.Credential)
	}
	for _, ref := range []string{"refs/launchway/pull/12/merge", "refs/pull/12/head"} {
		if _, err := w.start(t, w.a, "p", ref); !errors.Is(err, pipelines.ErrInvalid) {
			t.Errorf("a start by hand at %s: %v", ref, err)
		}
	}
}

// The target's definition decides which pull requests start a Flight: by the target branch, and by the paths the pull request changes.
func TestOnPullRequestSaysWhichPullRequestsRun(t *testing.T) {
	for _, c := range []struct {
		name, on string
		with     map[string]any
		runs     bool
	}{
		{"every pull request", "{pull_request: {}}", nil, true},
		{"no such trigger", "{push: {}}", nil, false},
		{"another target", "{pull_request: {into: ['release/*']}}", nil, false},
		{"a target by a pattern", "{pull_request: {into: ['release/*']}}", map[string]any{"into": "release/2"}, true},
		{"a path it changes", "{pull_request: {paths: ['web/**']}}", nil, true},
		{"no path it changes", "{pull_request: {paths: ['docs/**']}}", nil, false},
		{"only paths left out", "{pull_request: {paths_ignore: ['web/**']}}", nil, false},
		{"paths that are not known", "{pull_request: {paths: ['docs/**']}}", map[string]any{"changed_known": false}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newFlightWorld(t)
			repo := w.repository("repo")
			w.linked(t, "p", repo)
			f := w.pullPlanned(t, pullOf(t, repo, 1, c.with), "on: "+c.on+"\n"+pullSteps)
			if runs := f.Cause != pipelines.CauseNotTriggered; runs != c.runs {
				t.Errorf("it runs: %v (%s, cause %q), want %v", runs, f.Status, f.Cause, c.runs)
			}
		})
	}
}

// A newer revision of a pull request replaces the Flight of the one before, unless the file says that it does not. Another pull request, and a branch whose name
// is that of the ref the merge is kept under, are left alone.
func TestANewerRevisionReplacesTheFlightOfTheOneBefore(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	source := "on: {push: {}, pull_request: {}}\n" + pullSteps
	apart := map[string]any{"number": 14, "ref": "refs/launchway/pull/14/merge"}
	running := func(raw []byte, source string) pipelines.Flight {
		t.Helper()
		f := w.pullPlanned(t, raw, source)
		w.take(t)
		return f
	}
	kept := running(pullOf(t, repo, 1, apart), "supersede: false\n"+source)
	running(pullOf(t, repo, 2, apart), "supersede: false\n"+source)
	branch, _ := w.pushRunning(t, repo, "refs/heads/refs/launchway/pull/12/merge", source, 1)
	other := running(pullOf(t, repo, 1, map[string]any{"number": 13, "ref": "refs/launchway/pull/13/merge"}), source)
	older := running(pullOf(t, repo, 2, nil), source)
	newer := w.pullPlanned(t, pullOf(t, repo, 3, nil), source)
	w.runReplaces(t)
	if c := w.flightOf(t, older.ID).Cancel; c == nil || c.Cause != pipelines.CauseReplaced || c.ReplacedBy == nil || c.ReplacedBy.ID != newer.ID {
		t.Errorf("the older revision: canceled %+v", c)
	}
	w.wantOpen(t, "the newer revision", newer.ID)
	w.wantOpen(t, "another pull request", other.ID)
	w.wantOpen(t, "one whose file keeps every run", kept.ID)
	w.wantOpen(t, "a branch of that name", branch.ID)
}

// A pull request by one who may not run pipelines starts nothing, as a push by them does not, and a signal that names no merge is refused.
func TestAPullRequestStartsNothingWithoutTheRightToRun(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	w.onPull(t, pullOf(t, repo, 1, map[string]any{"holds": []string{}}))
	if got := w.flightsOf(t, "p"); len(got) != 0 {
		t.Errorf("%d Flights", len(got))
	}
	if all := w.entriesOf(pipelines.KindTriggerDecided); len(all) != 1 || !strings.Contains(string(all[0].Facts), "pusher_may_not_run") {
		t.Errorf("the entries: %+v", all)
	}
	for _, wrong := range []map[string]any{{"commit": "main"}, {"head": ""}, {"base": ""}, {"into": ""}, {"number": 0}} {
		err := w.units.Do(actortest.Job(t.Context(), pipelines.JobPull, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
			return w.flights.OnPull(ctx, u, pullOf(t, repo, 1, wrong))
		})
		if err == nil {
			t.Errorf("%v was taken", wrong)
		}
	}
}

// The check of a file says that pull requests start it, with no warning.
func TestTheCheckSaysThatPullRequestsStartIt(t *testing.T) {
	got, err := pipelines.Check(t.Context(), "on: { push: {}, pull_request: {} }\n"+diamond, "", "payments")
	if err != nil || !got.Valid || !slices.Equal(got.StartsOn, []string{"push", "pull_request"}) || len(got.Problems) != 0 {
		t.Errorf("the check says %+v %v", got, err)
	}
}

// A pool that takes only what pull requests start is asked with that event: it runs the pull request's Flight and none of a push, and one that
// takes pushes only is the other way round.
func TestAPoolTakesPullRequestsByTheirOwnEvent(t *testing.T) {
	for event, says := range map[string]string{
		pipelines.EventPullRequest: "takes no work of a push start (it takes pull_request)",
		pipelines.EventPush:        "takes no work of a pull_request start (it takes push)",
	} {
		t.Run(event, func(t *testing.T) {
			w := newFlightWorld(t)
			repo := w.repository("repo")
			p := w.linked(t, "p", repo)
			serves := listing(p)
			serves.Events = []string{event}
			w.fix.Serves(t, w.pool, serves)
			w.onPull(t, pullOf(t, repo, 1, nil))
			if err := w.onPush(t, push(t, uuid.New(), repo, "refs/heads/main", pushA, pushB, nil, false)); err != nil {
				t.Fatal(err)
			}
			var got []string
			for _, f := range w.flightsOf(t, "p") {
				got = append(got, f.Event)
			}
			if !slices.Equal(got, []string{event}) {
				t.Errorf("a pool for %s runs Flights of %v", event, got)
			}
			if rows := w.entriesOf(pipelines.KindTriggerDecided); len(rows) != 1 || !strings.Contains(string(rows[0].Facts), says) {
				t.Errorf("why the other start made no Flight: %s, want %q in it", rows, says)
			}
		})
	}
}

// finished is the ledger of an installation whose upgrade is done.
type finished struct{}

func (finished) Migrated(context.Context, *work.Unit, string) (bool, error) { return true, nil }

// While a server of the older build may run, a pull request starts nothing: that server would have the definition read at the change, and this
// one would report it as the check that counts. The pull request waits, however often it is looked at, and is tested when the upgrade is done.
func TestAPullRequestWaitsUntilTheOlderBuildIsGone(t *testing.T) {
	man := pipelines.Module{}.Manifest()
	source := wall.SourceOf(man.Name, wall.Migrations{FS: man.Migrations.FS, Dir: man.Migrations.Dir})
	for _, held := range []string{"contract_pull_secrets", "contract_validate_pull_secrets"} {
		w := newFlightWorldOn(t, testlib.DatabaseURLAwaiting(t, man.Name, held, source))
		repo := w.repository("repo")
		w.linked(t, "p", repo)
		on := func(raw []byte) []byte {
			t.Helper()
			w.queued.jobs = nil
			if err := w.units.Do(actortest.Job(t.Context(), pipelines.JobPull, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
				return w.flights.OnPull(ctx, u, raw)
			}); err != nil {
				t.Fatal(err)
			}
			if len(w.queued.jobs) != 1 || w.queued.jobs[0].kind != pipelines.JobPull || w.queued.jobs[0].options != 2 {
				t.Fatalf("%s held: queued %+v, want the same pull request, later and once", held, w.queued.jobs)
			}
			return w.queued.jobs[0].payload
		}
		later := on(on(pullOf(t, repo, 1, nil)))
		if got := w.flightsOf(t, "p"); len(got) != 0 {
			t.Errorf("%s held: %d Flights", held, len(got))
		}
		w.wasTold(t, "while it waits", "")
		w.flights.WithLedger(finished{})
		w.onPull(t, later)
		if got := w.flightsOf(t, "p"); len(got) != 1 || got[0].Pull == nil || got[0].Pull.Head != pullHead {
			t.Errorf("%s: after the upgrade the Flights are %+v", held, got)
		}
		w.wasTold(t, "after the upgrade", "p pending")
	}
}
