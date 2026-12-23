package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines/flight"
)

// toldCheck is what the Git module is told of a Flight for a pull request.
type toldCheck struct {
	Repository uuid.UUID `json:"repository"`
	Pull       int64     `json:"pull"`
	Head       string    `json:"head"`
	Base       string    `json:"base"`
	Test       int64     `json:"test"`
	Name       string    `json:"name"`
	Step       string    `json:"step"`
	Proposed   bool      `json:"proposed"`
	Run        int64     `json:"run"`
	State      string    `json:"state"`
	EndedAt    *string   `json:"ended_at"`
}

// toldChecks keeps what the Git module is told, or fails when fail is set.
type toldChecks struct {
	all  []toldCheck
	fail error
}

func (r *toldChecks) Send(_ context.Context, _ *work.Unit, kind string, body any) error {
	if kind != pipelines.ReportPullCheck {
		return fmt.Errorf("a report of the kind %q", kind)
	}
	if r.fail != nil {
		return r.fail
	}
	raw, err := json.Marshal(body)
	if err != nil {
		return err
	}
	var c toldCheck
	if err = json.Unmarshal(raw, &c); err == nil {
		r.all = append(r.all, c)
	}
	return err
}

// words are the reports: "name/step state", with a star for the proposed definition.
func (r *toldChecks) words(t *testing.T) string {
	t.Helper()
	out := make([]string, 0, len(r.all))
	for _, c := range r.all {
		if c.State != "withdrawn" && (c.EndedAt == nil) != (c.State == "pending") {
			t.Errorf("the report %+v ends at %v", c, c.EndedAt)
		}
		w := c.Name
		if c.Step != "" {
			w += "/" + c.Step
		}
		if c.Proposed {
			w += "*"
		}
		out = append(out, w+" "+c.State)
	}
	return strings.Join(out, ", ")
}

func (w *flightWorld) wasTold(t *testing.T, label, want string) {
	t.Helper()
	got := w.told.words(t)
	w.told.all = nil
	if got != want {
		t.Errorf("%s: told %q, want %q", label, got, want)
	}
}

// ownFile is a pull request that changes the pipeline's definition.
func ownFile(p pipelines.Pipeline) map[string]any {
	return map[string]any{"changed": []string{"web/a.ts", p.DefinitionPath}}
}

// readAll answers each read of a definition that waits: files holds the text at each commit, and none is a commit without the file.
func (w *flightWorld) readAll(t *testing.T, n int, files map[string]string) {
	t.Helper()
	for range n {
		item, fence := w.fix.ClaimQueued(t, w.station)
		var plan pipelines.PlanWork
		if err := w.asStation(t, func(ctx context.Context, u *work.Unit) (err error) {
			plan, err = w.flights.HeldPlan(ctx, u, item, fence)
			return err
		}); err != nil {
			t.Fatal(err)
		}
		r := pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeNoFile}
		if text, ok := files[plan.Ref]; ok {
			r = readResult(fence, text)
			r.Commit, r.RefKind = plan.Ref, pipelines.RefCommit
		}
		if _, err := w.report(t, item, r); err != nil {
			t.Fatal(err)
		}
	}
}

// lanes are the Flights of the pipeline p: the one of the target's definition, and the one of the pull request's.
func (w *flightWorld) lanes(t *testing.T) (target, own pipelines.Flight) {
	t.Helper()
	var all []pipelines.Flight
	if err := w.do(t, w.a, true, func(ctx context.Context, u *work.Unit) (err error) {
		all, err = w.flights.ListFlights(ctx, u, "p", 0, 100, true)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	for _, f := range all {
		switch {
		case f.Pull == nil:
		case f.Pull.Proposed:
			own = f
		default:
			target = f
		}
	}
	return target, own
}

// A pull request that changes the pipeline file has two runs: the target's file decides, and the change's own is shown beside it. Both run on the
// merge, neither is given a secret, neither replaces the other, and what each came to is told apart.
func TestAChangeOfThePipelineFileRunsBesideTheTargets(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	p := w.linked(t, "p", repo)
	w.mustGrantUse(t, pipelines.UseSecret, "vault", "k", pipelines.GrantToPipeline, p.ID)
	on := "on: {pull_request: {}}\n"
	files := map[string]string{pullBase: on + pullSteps, pullHead: on + strings.ReplaceAll(pullSteps, "build:", "mine:")}
	w.onPull(t, pullOf(t, repo, 4, ownFile(p)))
	first := w.told.all[0]
	if fmt.Sprint(first.Repository, first.Pull, first.Head, first.Base, first.Test) != fmt.Sprint(repo, 12, pullHead, pullBase, 4) || first.Run < 1 {
		t.Errorf("the report names %+v", first)
	}
	w.wasTold(t, "the start", "p pending, p* pending")
	w.readAll(t, 2, files)
	w.runReplaces(t)
	steps := map[string]bool{}
	for range 2 {
		h := w.take(t)
		if h.work.Commit != pullMerge || len(h.work.Secrets) != 0 || h.work.SecretsWithheld != pipelines.WithheldPull {
			t.Errorf("the step %s runs at %s with %v, withheld %q", h.work.Step, h.work.Commit, h.work.Secrets, h.work.SecretsWithheld)
		}
		steps[h.work.Step] = true
		w.mustEnd(t, h, okResult(h))
	}
	if got := slices.Sorted(maps.Keys(steps)); !slices.Equal(got, []string{"build", "mine"}) {
		t.Errorf("the steps %v ran", got)
	}
	for _, want := range []string{"p passed, p/build passed", "p* passed, p/mine* passed"} {
		if got := w.told.words(t); !strings.Contains(got, want) {
			t.Errorf("told %q, want %q in it", got, want)
		}
	}
	target, own := w.lanes(t)
	for name, f := range map[string]pipelines.Flight{"the target's": target, "the change's own": own} {
		if f.Status != flight.Succeeded || f.Cancel != nil {
			t.Errorf("%s Flight %s, canceled %+v", name, f.Status, f.Cancel)
		}
	}
}

// The first pipeline file of a repository is on the pull request only: it runs, as the proposed one, and the target has no check at all. A pull
// request that removes the file is the other way round.
func TestAFileOnOneSideOnlyRunsOnThatSide(t *testing.T) {
	text := "on: {pull_request: {}}\n" + pullSteps
	for _, c := range []struct{ name, at, told string }{
		{"the first file", pullHead, "p withdrawn"},
		{"a file that is removed", pullBase, "p* withdrawn"},
	} {
		t.Run(c.name, func(t *testing.T) {
			w := newFlightWorld(t)
			repo := w.repository("repo")
			p := w.linked(t, "p", repo)
			w.onPull(t, pullOf(t, repo, 1, ownFile(p)))
			w.told.all = nil
			w.readAll(t, 2, map[string]string{c.at: text})
			w.wasTold(t, "the reads", c.told)
			target, own := w.lanes(t)
			gone, runs := target, own
			if c.at == pullBase {
				gone, runs = own, target
			}
			if gone.Status != flight.Canceled || gone.Cause != pipelines.CauseNotTriggered || len(gone.Problems) != 0 {
				t.Errorf("the side without the file: %s, %q, %v", gone.Status, gone.Cause, gone.Problems)
			}
			if h := w.take(t); h.work.Commit != pullMerge || len(h.work.Secrets) != 0 {
				t.Errorf("the step runs at %s with %v", h.work.Commit, h.work.Secrets)
			}
			if runs.Status.Final() {
				t.Errorf("the other side ended %s", runs.Status)
			}
		})
	}
}

// Only the paths of the target's file make a check that does not apply. A file that does not run for the pull request has none.
func TestAPullRequestThatStartsNothingIsTold(t *testing.T) {
	for on, want := range map[string]string{
		"{pull_request: {paths: ['docs/**']}}":                     "p withdrawn, p not_applicable",
		"{push: {}}":                                               "p withdrawn",
		"{pull_request: {into: [other]}}":                          "p withdrawn",
		"{pull_request: {into: [other], paths: ['docs/**']}}":      "p withdrawn",
		"{pull_request: {into: [main], paths_ignore: ['web/**']}}": "p withdrawn, p not_applicable",
	} {
		w := newFlightWorld(t)
		repo := w.repository("repo")
		w.linked(t, "p", repo)
		w.onPull(t, pullOf(t, repo, 1, nil))
		w.wasTold(t, on, "p pending")
		w.readAll(t, 1, map[string]string{pullBase: "on: " + on + "\n" + pullSteps})
		w.wasTold(t, on, want)
	}
}

// A Flight that fails, one that is replaced by a newer change and a repeat are told, and a Flight for no pull request is not. When the Git module
// cannot be told, the Flight does not start: a merge would rest on a check that is not known to be running.
func TestTheEndOfAFlightForAPullRequestIsTold(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	source := "on: {push: {}, pull_request: {}}\n" + pullSteps + "  next: {run: make next, needs: [build]}\n"
	f := w.pullPlanned(t, pullOf(t, repo, 1, nil), source)
	w.wasTold(t, "the start", "p pending")
	h := w.take(t)
	w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
	w.wasTold(t, "the end", "p failed, p/build failed, p/next canceled")
	again := w.mustRerun(t, f.ID, pipelines.RerunSelection{})
	if again.Pull == nil || again.Pull.Order != 1 {
		t.Errorf("the repeat is for %+v", again.Pull)
	}
	w.wasTold(t, "the repeat", "p pending")
	w.take(t)
	w.pullPlanned(t, pullOf(t, repo, 2, nil), source)
	w.take(t)
	w.told.all = nil
	w.told.fail = errors.New("no")
	w.queued.jobs = nil
	job := func(kind string, fn func(ctx context.Context, u *work.Unit) error) error {
		return w.units.Do(actortest.Job(t.Context(), kind, uuid.New()), w.a, false, fn)
	}
	if err := job(pipelines.JobPull, func(ctx context.Context, u *work.Unit) error {
		return w.flights.OnPull(ctx, u, pullOf(t, repo, 3, nil))
	}); err != nil {
		t.Fatal(err)
	}
	starts := w.queued.jobs[0].payload
	if err := job(pipelines.JobPushStart, func(ctx context.Context, u *work.Unit) error { return w.flights.StartPush(ctx, u, starts) }); !errors.Is(err, w.told.fail) {
		t.Errorf("a Flight that the Git module was not told of: %v", err)
	}
	w.told.fail = nil
	w.pushRunning(t, repo, "refs/heads/main", source, 9)
	w.wasTold(t, "a push", "")
}

// A pipeline that is linked to another repository while it runs for a pull request passes nothing: not on the pull request it ran for, whose
// check ends canceled, and not on the one with the same number in the other repository. A repeat after that is told to nobody.
func TestAPipelineLinkedElsewhereMeanwhileVouchesForNoPullRequest(t *testing.T) {
	w := newFlightWorld(t)
	repo, other := w.repository("repo"), w.repository("other")
	p := w.linked(t, "p", repo)
	f := w.pullPlanned(t, pullOf(t, repo, 1, nil), "on: {pull_request: {}}\n"+pullSteps)
	h := w.take(t)
	w.told.all = nil
	w.change(t, p, pipelines.Change{RepositoryID: &other, RepositoryURL: ptr("https://git.example.com/flights-a/other.git")})
	w.mustEnd(t, h, okResult(h))
	if len(w.told.all) != 1 || w.told.all[0].Repository != repo || w.flightOf(t, f.ID).Status != flight.Succeeded {
		t.Errorf("told %+v, want one check of the repository it ran for", w.told.all)
	}
	w.wasTold(t, "the end", "p canceled")
	if _, err := w.rerun(t, f.ID, pipelines.RerunSelection{}); err == nil {
		w.wasTold(t, "a repeat", "")
	}
}

// The target's file that cannot be read makes a check that failed. The definition that was read last may be that of any branch: when its paths do
// not match the change, that is no word of the target, and a check that does not apply would let the change be merged with nothing run.
func TestAPullRequestWhoseTargetCannotBeReadFails(t *testing.T) {
	for _, code := range []string{pipelines.CodeGitFailed, pipelines.CodeAccessRefused, pipelines.CodeUnreachable} {
		w := newFlightWorld(t)
		_, repo := w.planPush(t, "p", "on: {push: {}, pull_request: {into: [main], paths: ['docs/**']}}\n"+pullSteps)
		w.succeedsAll(t)
		w.told.all = nil
		w.onPull(t, pullOf(t, repo, 1, nil))
		if code == pipelines.CodeUnreachable {
			w.unreachableToTheEnd(t)
		} else {
			w.unread(t, code)
		}
		if f := w.flightsOf(t, "p")[0]; f.Pull == nil || f.Status != flight.Failed || len(f.Problems) != 1 {
			t.Errorf("%s: the Flight: %+v", code, f)
		}
		w.wasTold(t, code, "p pending, p failed")
	}
}
