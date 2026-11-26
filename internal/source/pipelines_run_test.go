package source

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

const (
	defaultPipe = `
pipeline: app
on:
  push: { branches: [main, topic] }
steps:
  test: {image: alpine, run: echo test}
`
	releasePipe = `
pipeline: release
on:
  push: { tags: ["v*"] }
steps:
  ship: {image: alpine, run: echo ship}
`
	nightlyPipe = `
pipeline: nightly
on:
  schedule:
    - { cron: "0 3 * * *" }
steps:
  sweep: {image: alpine, run: echo sweep}
`
)

// pipelinesRepo makes a repository with a default pipeline and the extra ones given.
func pipelinesRepo(t *testing.T, extra map[string]string) (*Manager, *engine.Engine, string) {
	t.Helper()
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	os.MkdirAll(repo, 0o755)
	run(t, repo, "git", "init", "-q", "-b", "main")
	files := map[string]string{".launchway/pipeline.yaml": defaultPipe}
	for k, v := range extra {
		files[".launchway/pipelines/"+k+".yaml"] = v
	}
	commitFiles(t, repo, "first", files)
	m, eng := prManager(t, testdb.New(t), dir, Project{Name: "app", URL: repo})
	pollOnce(t, m) // the first look records where everything is
	return m, eng, repo
}

func fileKeys(runs []*engine.RunSummary) map[string]int {
	out := map[string]int{}
	for _, r := range runs {
		out[r.PipelineFile]++
	}
	return out
}

// A push starts the pipelines whose triggers it matches, each with its key on the run, a tag another pipeline's, and
// a poll tried again starts none twice.
func TestPushesStartEachMatchingPipeline(t *testing.T) {
	m, eng, repo := pipelinesRepo(t, map[string]string{"release": releasePipe, "nightly": nightlyPipe})
	commitFiles(t, repo, "second", map[string]string{"a.txt": "a"})
	pollOnce(t, m)
	if got := fileKeys(runsOf(t, eng)); len(got) != 1 || got[""] != 1 {
		t.Fatalf("a branch push started %v, want only the default", got)
	}
	pollOnce(t, m)
	if n := len(runsOf(t, eng)); n != 1 {
		t.Fatalf("a poll tried again made %d runs", n)
	}
	run(t, repo, "git", "tag", "v1")
	pollOnce(t, m)
	got := fileKeys(runsOf(t, eng))
	if len(got) != 2 || got[""] != 1 || got["release"] != 1 {
		t.Fatalf("a tag started %v, want the release too", got)
	}
	for _, r := range runsOf(t, eng) {
		if r.PipelineFile == "release" && r.Pipeline != "release" {
			t.Fatalf("the release run is of pipeline %q", r.Pipeline)
		}
	}
}

// One push that matches three pipelines starts three runs, once each, and a second server polling the same push
// starts none of them again.
func TestPushStartsThreePipelinesOnce(t *testing.T) {
	all := strings.Replace(releasePipe, `tags: ["v*"]`, `branches: [main]`, 1)
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	os.MkdirAll(repo, 0o755)
	run(t, repo, "git", "init", "-q", "-b", "main")
	commitFiles(t, repo, "first", map[string]string{".launchway/pipeline.yaml": defaultPipe, ".launchway/pipelines/a.yaml": all, ".launchway/pipelines/b.yaml": all})
	addr := testdb.New(t)
	m1, eng := prManager(t, addr, dir, Project{Name: "app", URL: repo})
	pollOnce(t, m1)
	dir2 := t.TempDir()
	m2, _ := prManager(t, addr, dir2, Project{Name: "app", URL: repo})
	commitFiles(t, repo, "second", map[string]string{"a.txt": "a"})
	pollOnce(t, m1)
	pollOnce(t, m2)
	pollOnce(t, m1)
	got := fileKeys(runsOf(t, eng))
	if len(got) != 3 || got[""] != 1 || got["a"] != 1 || got["b"] != 1 {
		t.Fatalf("started %v, want one run each", got)
	}
}

// A broken extra file records its own problem and the default still runs.
func TestBrokenPipelineDoesNotStopTheOthers(t *testing.T) {
	m, eng, repo := pipelinesRepo(t, map[string]string{"broken": "pipeline: [\nsteps"})
	commitFiles(t, repo, "second", map[string]string{"a.txt": "a"})
	pollOnce(t, m)
	if got := fileKeys(runsOf(t, eng)); got[""] != 1 || len(got) != 1 {
		t.Fatalf("started %v", got)
	}
	var found bool
	for _, d := range decisionsOf(t, m) {
		if d.Outcome == "error" && strings.Contains(d.Detail, "the pipeline broken") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no decision names the broken pipeline: %+v", decisionsOf(t, m))
	}
}

// The schedule of a pipeline fires that pipeline, with its key, and is not the same schedule as another pipeline's.
func TestSchedulesOfSeveralPipelines(t *testing.T) {
	same := strings.Replace(nightlyPipe, "pipeline: nightly", "pipeline: other", 1)
	m, eng, _ := pipelinesRepo(t, map[string]string{"nightly": nightlyPipe, "other": same})
	ctx := context.Background()
	p := m.c().projects["app"]
	t0 := time.Date(2026, 11, 15, 10, 20, 0, 0, time.UTC)
	m.fireDue(ctx, p, t0)
	m.fireDue(ctx, p, t0.Add(24*time.Hour))
	got := fileKeys(runsOf(t, eng))
	if len(got) != 2 || got["nightly"] != 1 || got["other"] != 1 {
		t.Fatalf("the schedules started %v, want one run of each pipeline", got)
	}
	v, err := m.Schedules("app")
	if err != nil || len(v.Schedules) != 2 || v.Schedules[0].Key == v.Schedules[1].Key {
		t.Fatalf("view: %+v %v", v, err)
	}
}

// A webhook name two pipelines declare is refused, and the refusal names both files.
func TestWebhookNameMustBeUnique(t *testing.T) {
	hook := "\npipeline: %s\non:\n  webhook: { name: deploy }\nsteps:\n  s: {image: alpine, run: echo}\n"
	one := strings.Replace(hook, "%s", "one", 1)
	two := strings.Replace(hook, "%s", "two", 1)
	m, _, _ := pipelinesRepo(t, map[string]string{"one": one, "two": two})
	_, _, err := m.StartWebhook(context.Background(), WebhookRequest{Project: "app", Name: "deploy", Body: []byte(`{}`)})
	if !errors.Is(err, engine.ErrConflict) || !strings.Contains(err.Error(), "pipelines/one.yaml") || !strings.Contains(err.Error(), "pipelines/two.yaml") {
		t.Fatalf("a webhook declared twice: %v", err)
	}
	v, _ := m.Schedules("app")
	if !strings.Contains(v.Problem, "pipelines/two.yaml") || len(v.Webhooks) != 0 {
		t.Fatalf("the view says %q with webhooks %+v", v.Problem, v.Webhooks)
	}
	// One pipeline alone declares its webhook, and the run is of that pipeline.
	m2, _, _ := pipelinesRepo(t, map[string]string{"one": one})
	run, _, err := m2.StartWebhook(context.Background(), WebhookRequest{Project: "app", Name: "deploy", Body: []byte(`{}`)})
	if err != nil || run.PipelineFile != "one" {
		t.Fatalf("the webhook of one pipeline: %+v %v", run, err)
	}
}

// A person starts a pipeline by its key; no key is the default, and an unknown key is not found.
func TestManualRunByPipelineKey(t *testing.T) {
	m, _, _ := pipelinesRepo(t, map[string]string{"release": releasePipe})
	ctx := context.Background()
	r, err := m.StartRunWith(ctx, StartRequest{Project: "app", Pipeline: "release"})
	if err != nil || r.PipelineFile != "release" || r.Pipeline != "release" {
		t.Fatalf("by key: %+v %v", r, err)
	}
	if r, err = m.StartRunWith(ctx, StartRequest{Project: "app"}); err != nil || r.PipelineFile != "" || r.Pipeline != "app" {
		t.Fatalf("default: %+v %v", r, err)
	}
	if _, err = m.StartRunWith(ctx, StartRequest{Project: "app", Pipeline: "nope"}); !errors.Is(err, engine.ErrNotFound) || !strings.Contains(err.Error(), "nope") {
		t.Fatalf("unknown key: %v", err)
	}
}

// A repository with only extra pipelines has no default one to run.
func TestOnlyExtraPipelinesHaveNoDefault(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	os.MkdirAll(repo, 0o755)
	run(t, repo, "git", "init", "-q", "-b", "main")
	commitFiles(t, repo, "first", map[string]string{".launchway/pipelines/release.yaml": strings.Replace(releasePipe, `tags: ["v*"]`, `branches: [main]`, 1)})
	m, eng := prManager(t, testdb.New(t), dir, Project{Name: "app", URL: repo})
	pollOnce(t, m)
	commitFiles(t, repo, "second", map[string]string{"a.txt": "a"})
	pollOnce(t, m)
	if got := fileKeys(runsOf(t, eng)); len(got) != 1 || got["release"] != 1 {
		t.Fatalf("started %v", got)
	}
	if _, err := m.StartRunWith(context.Background(), StartRequest{Project: "app"}); !errors.Is(err, engine.ErrNotFound) {
		t.Fatalf("a manual run of the default: %v", err)
	}
}

// A pull request runs each pipeline that the default branch's pipeline of that key asks it to, once.
func TestPullRequestStartsEachAskingPipeline(t *testing.T) {
	ask := "\npipeline: %s\non:\n  pull_request: {}\nsteps:\n  s: {image: alpine, run: echo}\n"
	m, eng, repo := pipelinesRepo(t, map[string]string{"lint": strings.Replace(ask, "%s", "lint", 1), "quiet": nightlyPipe})
	// The default pipeline asks too, in a commit of main.
	commitFiles(t, repo, "ask", map[string]string{".launchway/pipeline.yaml": strings.Replace(defaultPipe, "push: { branches: [main, topic] }", "push: { branches: [main] }\n  pull_request: {}", 1)})
	pollOnce(t, m)
	before := len(runsOf(t, eng))
	run(t, repo, "git", "checkout", "-q", "--detach", "main")
	commitFiles(t, repo, "change", map[string]string{"a.txt": "a"})
	run(t, repo, "git", "update-ref", "refs/pull/7/head", "HEAD")
	run(t, repo, "git", "checkout", "-q", "main")
	pollOnce(t, m)
	pollOnce(t, m)
	got := fileKeys(runsOf(t, eng))
	if len(runsOf(t, eng))-before != 2 || got["lint"] != 1 || got[""] < 1 || got["quiet"] != 0 {
		t.Fatalf("the pull request started %v", got)
	}
}

// Files past the limit are one problem, not one decision each; two files that share a key each keep their problem.
func TestPipelineProblemsAreCollapsedAndKept(t *testing.T) {
	extra := map[string]string{"dup": "pipeline: [\nsteps"}
	for i := 0; i < maxPipelines+5; i++ {
		extra["x"+strings.Repeat("a", i%7)+strings.Repeat("b", i/7)] = releasePipe
	}
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	os.MkdirAll(repo, 0o755)
	run(t, repo, "git", "init", "-q", "-b", "main")
	files := map[string]string{".launchway/pipeline.yaml": defaultPipe, ".launchway/pipelines/dup.yml": "pipeline: [\nsteps"}
	for k, v := range extra {
		files[".launchway/pipelines/"+k+".yaml"] = v
	}
	commitFiles(t, repo, "first", files)
	m, eng := prManager(t, testdb.New(t), dir, Project{Name: "app", URL: repo})
	pollOnce(t, m)
	commitFiles(t, repo, "second", map[string]string{"a.txt": "a"})
	pollOnce(t, m)
	var over, dup int
	for _, d := range decisionsOf(t, m) {
		if strings.Contains(d.Detail, "past the limit") {
			over++
		}
		if d.Outcome == "error" && strings.Contains(d.Detail, "dup.y") {
			dup++
		}
	}
	if over != 1 || dup < 1 {
		t.Fatalf("%d decisions about the limit, %d about the shared key: %+v", over, dup, decisionsOf(t, m))
	}
	if got := fileKeys(runsOf(t, eng)); got[""] != 1 || len(got) != 1 {
		t.Fatalf("started %v", got)
	}
}

// A repository running the pipeline configured on the server says so when it gains a file in the pipelines folder.
func TestServerPipelineShadowIsSaid(t *testing.T) {
	dir := t.TempDir()
	repo := filepath.Join(dir, "repo")
	os.MkdirAll(repo, 0o755)
	run(t, repo, "git", "init", "-q", "-b", "main")
	commitFiles(t, repo, "first", map[string]string{"README": "x"})
	m, _ := prManager(t, testdb.New(t), dir, Project{Name: "app", URL: repo, Pipeline: &ProjectPipeline{Detect: true}})
	pollOnce(t, m)
	commitFiles(t, repo, "second", map[string]string{".launchway/pipelines/release.yaml": releasePipe})
	pollOnce(t, m)
	for _, d := range decisionsOf(t, m) {
		if strings.Contains(d.Detail, "configured on the server") && strings.Contains(d.Detail, "does not run") {
			return
		}
	}
	t.Fatalf("no decision says the server's pipeline stopped: %+v", decisionsOf(t, m))
}

// A webhook that only a broken file could declare is a conflict, not "no such webhook".
func TestWebhookInBrokenFileIsAConflict(t *testing.T) {
	m, _, _ := pipelinesRepo(t, map[string]string{"broken": "pipeline: [\nsteps"})
	_, _, err := m.StartWebhook(context.Background(), WebhookRequest{Project: "app", Name: "deploy", Body: []byte(`{}`)})
	if !errors.Is(err, engine.ErrConflict) {
		t.Fatalf("a webhook while a file is broken: %v", err)
	}
}

// The inputs form of a pipeline are those of its own file.
func TestInputsOfAPipeline(t *testing.T) {
	withInput := "\npipeline: rel\ninputs:\n  channel: { default: beta }\non:\n  push: { tags: [\"v*\"] }\nsteps:\n  s: {image: alpine, run: echo}\n"
	m, _, _ := pipelinesRepo(t, map[string]string{"rel": withInput})
	ctx := context.Background()
	info, err := m.InputsOf(ctx, "app", "main", "rel")
	if err != nil || len(info.Inputs) != 1 || info.Inputs[0].Name != "channel" {
		t.Fatalf("inputs of rel: %+v %v", info, err)
	}
	if info, err = m.InputsOf(ctx, "app", "main", ""); err != nil || len(info.Inputs) != 0 {
		t.Fatalf("inputs of the default: %+v %v", info, err)
	}
	if _, err = m.InputsOf(ctx, "app", "main", "nope"); !errors.Is(err, engine.ErrNotFound) {
		t.Fatalf("unknown pipeline: %v", err)
	}
	if _, err = m.StartRunWith(ctx, StartRequest{Project: "app", Pipeline: "Bad Key"}); !errors.Is(err, engine.ErrInvalid) {
		t.Fatalf("a key that is not one: %v", err)
	}
}
