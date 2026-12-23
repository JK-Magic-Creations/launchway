package pipelines_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/moduletest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/projects"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

const pullAndPush = "on: {push: {}, pull_request: {}}\ndefaults: {image: 'registry.example/tool:1'}\nsteps:\n  build: {run: make}\n"

// The definition of a pull request is read at the target's commit, or at the change's own, and never at the merge its steps run: the file is
// shown with where it was read. And it is not the pipeline's file, so a call that names no ref is not given it.
func TestTheFileOfAPullRequestRunIsShownWithTheCommitItWasReadAt(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	p := w.linked(t, "p", repo)
	w.onPull(t, pullOf(t, repo, 1, ownFile(p)))
	w.readAll(t, 2, map[string]string{pullBase: pullAndPush, pullHead: "# mine\n" + pullAndPush})
	target, own := w.lanes(t)
	for _, c := range []struct {
		what              string
		number            int64
		ref, kind, commit string
	}{
		{"the target's", target.Number, "main", pipelines.RefBranch, pullBase},
		{"the change's own", own.Number, pullHead, pipelines.RefCommit, pullHead},
	} {
		file, err := w.fileOf(t, w.a, "p", "", c.number)
		if err != nil {
			t.Fatalf("%s: %v", c.what, err)
		}
		if fmt.Sprint(file.Ref, file.RefKind, file.Commit) != fmt.Sprint(c.ref, c.kind, c.commit) {
			t.Errorf("%s file was read at %s %q, commit %s; want %s %q, commit %s", c.what, file.RefKind, file.Ref, file.Commit, c.kind, c.ref, c.commit)
		}
	}
	for _, ref := range []string{"", "main"} {
		if file, err := w.fileOf(t, w.a, "p", ref, 0); !errors.Is(err, pipelines.ErrNoFile) {
			t.Errorf("the pipeline's file at %q: that of Flight %+v, %v", ref, file.Flight, err)
		}
	}
}

// A Flight for a pull request is never given the credential the pipeline names, so what it could not read is not told as a grant that is missing.
func TestAPullRequestRunIsNotToldToGrantACredential(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	w.onPull(t, pullOf(t, repo, 1, nil))
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.heldPlanOf(t, item, fence)
	if _, err := w.report(t, item, pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeAccessRefused}); err != nil {
		t.Fatal(err)
	}
	f := w.flightsOf(t, "p")[0]
	if len(f.Problems) != 1 {
		t.Fatalf("the problems of the Flight: %+v", f.Problems)
	}
	if said := f.Problems[0].Message; strings.Contains(said, "Grant it") || !strings.Contains(said, "never given the credential the pipeline names") {
		t.Errorf("told: %s", said)
	}
}

// Git that failed is told as that, not as a matter of the credential.
func TestAPullRequestRunWhoseGitFailedSaysThatGitFailed(t *testing.T) {
	w := newFlightWorld(t)
	repo := w.repository("repo")
	w.linked(t, "p", repo)
	w.onPull(t, pullOf(t, repo, 1, nil))
	item, fence := w.fix.ClaimQueued(t, w.station)
	w.heldPlanOf(t, item, fence)
	if _, err := w.report(t, item, pipelines.PlanResult{Fence: fence, Outcome: stations.OutcomeFailed, Code: pipelines.CodeGitFailed}); err != nil {
		t.Fatal(err)
	}
	f := w.flightsOf(t, "p")[0]
	if len(f.Problems) != 1 || !strings.HasSuffix(f.Problems[0].Message, "Git failed.") {
		t.Errorf("the problems of the Flight: %+v", f.Problems)
	}
}

// A repeat is told to the sums when it starts, as any Flight is, so that what is reported and what is counted anew agree while it runs. A repeat
// of a run of a pull request is told to nobody.
func TestARepeatIsInTheSumsFromItsStart(t *testing.T) {
	w := newFlightWorld(t)
	sums := w.sums(t)
	repo := w.repository("repo")
	p := w.linked(t, "p", repo)
	first, h := w.pushRunning(t, repo, "refs/heads/main", pullAndPush, 1)
	w.mustEnd(t, h, okResult(h))
	want := func(what string, number int64, status string, runs, failed int64, failing bool) {
		t.Helper()
		for _, how := range []string{"as reported", "counted anew"} {
			if how == "counted anew" {
				w.recount(t, p.ID)
			}
			got := sums(p.ID)
			if got.LastRunNumber != number || got.LastRunStatus != status || got.Runs != runs || got.Failed != failed || got.IsFailing != failing {
				t.Errorf("%s, %s: newest run %d %q, %d runs, %d failed, failing %v; want %d %q, %d, %d, %v", what, how,
					got.LastRunNumber, got.LastRunStatus, got.Runs, got.Failed, got.IsFailing, number, status, runs, failed, failing)
			}
		}
	}
	again := w.mustRerun(t, first.ID, pipelines.RerunSelection{})
	want("while the repeat runs", again.Number, "", 1, 0, false)
	h = w.take(t)
	w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
	want("after the repeat failed", again.Number, "failed", 2, 1, true)
	pull := w.pullPlanned(t, pullOf(t, repo, 1, nil), pullAndPush)
	h = w.take(t)
	w.mustEnd(t, h, okResult(h))
	w.mustRerun(t, pull.ID, pipelines.RerunSelection{})
	want("while a pull request's repeat runs", again.Number, "failed", 2, 1, true)
	h = w.take(t)
	w.mustEnd(t, h, okResult(h))
	want("after it", again.Number, "failed", 2, 1, true)
}

// sums gives the world a register of Projects and answers what it holds of a pipeline.
func (w *flightWorld) sums(t *testing.T) func(pipeline uuid.UUID) projects.Work {
	t.Helper()
	set := moduletest.Start(t, pipelines.Module{}, gitStub{}).Set
	kept := recordtest.Memory(entry.WithClock(w.clk))
	if err := projects.DeclareKinds(kept.Registry()); err != nil {
		t.Fatal(err)
	}
	places, err := projects.New(projects.Config{Recorder: kept, Clock: w.clk, Kinds: set.ResourceKinds(), Hooks: set.ProjectHooks()})
	if err != nil {
		t.Fatal(err)
	}
	w.records.WithRegister(places.Units(), nil)
	return func(pipeline uuid.UUID) (out projects.Work) {
		t.Helper()
		if err := wall.InOrg(t.Context(), w.a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
			all, err := places.WorkOf(ctx, tx, w.a, []uuid.UUID{pipeline})
			out = all[pipeline]
			return err
		}); err != nil {
			t.Fatal(err)
		}
		return out
	}
}

// recount runs the job that counts the Flights of a pipeline anew.
func (w *flightWorld) recount(t *testing.T, pipeline uuid.UUID) {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"pipeline": pipeline})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.units.Do(actortest.Job(t.Context(), pipelines.KindCount, uuid.New()), w.a, false, func(ctx context.Context, u *work.Unit) error {
		return w.records.CountJob(ctx, u, raw)
	}); err != nil {
		t.Fatal(err)
	}
}

// Runs of pull requests try what nobody has agreed to: they are not the pipeline's newest run and are not counted in its runs and failures,
// while they are listed with the others. So it is when a run is reported and when the pipeline is counted anew.
func TestRunsOfPullRequestsAreNotCountedInAPipelinesSums(t *testing.T) {
	w := newFlightWorld(t)
	sums := w.sums(t)
	repo := w.repository("repo")
	p := w.linked(t, "p", repo)
	mine, h := w.pushRunning(t, repo, "refs/heads/main", pullAndPush, 1)
	w.mustEnd(t, h, okResult(h))
	want := func(what string) {
		t.Helper()
		got := sums(p.ID)
		if got.LastRunNumber != mine.Number || got.LastRunStatus != "succeeded" || got.Runs != 1 || got.Failed != 0 {
			t.Errorf("%s: newest run %d %q, %d runs, %d failed; want %d \"succeeded\", 1, 0", what, got.LastRunNumber, got.LastRunStatus, got.Runs, got.Failed, mine.Number)
		}
	}
	want("before a pull request")
	pull := w.pullPlanned(t, pullOf(t, repo, 1, nil), pullAndPush)
	want("while a pull request runs")
	w.recount(t, p.ID)
	want("counted while a pull request runs")
	h = w.take(t)
	w.mustEnd(t, h, failResult(h, pipelines.CodeScriptExit))
	want("after it failed")
	w.recount(t, p.ID)
	want("counted after it failed")
	if all := w.flightsOf(t, "p"); len(all) != 2 || all[0].ID != pull.ID {
		t.Errorf("the Flights listed: %+v", all)
	}
}

// A file is not read at a ref a pull request is kept under, as no Flight is started there.
func TestAReadIsNotAskedForAtTheRefOfAPullRequest(t *testing.T) {
	w := newFlightWorld(t)
	w.linked(t, "p", w.repository("repo"))
	for _, ref := range []string{"refs/launchway/pull/12/merge", "refs/pull/12/head"} {
		if _, _, err := w.askRead(t, w.a, "p", ref); !errors.Is(err, pipelines.ErrInvalid) {
			t.Errorf("a read at %s: %v", ref, err)
		}
	}
}
