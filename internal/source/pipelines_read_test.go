package source

import (
	"context"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

const releasePipeline = "pipeline: release\non:\n  push: { tags: ['v*'] }\n  schedule:\n    - cron: '0 3 * * *'\nsteps:\n  ship: {image: alpine, run: echo shipped}\n"

func severalFiles() map[string]string {
	return map[string]string{
		".launchway/pipeline.yaml":          onePipeline,
		".launchway/pipelines/release.yaml": releasePipeline,
		".launchway/pipelines/docs.yaml":    "pipeline: docs\nsteps:\n  build: {image: alpine, run: echo docs}\n",
		".launchway/pipelines/broken.yaml":  "pipeline: broken\nsteps:\n  a: {image: x}\n",
	}
}

// ReadPipeline reads the file of the run's own key, not the default.
func TestReadPipelineOfAKey(t *testing.T) {
	m, _, sha, _ := pipelineRepo(t, severalFiles())
	ctx := context.Background()
	for key, want := range map[string]string{"": onePipeline, "release": releasePipeline} {
		got, err := m.ReadPipeline(ctx, "app", sha, key)
		if err != nil || got != want {
			t.Errorf("key %q: %q, %v", key, got, err)
		}
	}
	if _, err := m.ReadPipeline(ctx, "app", sha, "nope"); !errors.Is(err, ErrNoPipeline) {
		t.Errorf("a key with no file: %v", err)
	}
	if _, err := m.ReadPipeline(ctx, "app", sha, "../x"); !errors.Is(err, engine.ErrInvalid) {
		t.Errorf("a bad key: %v", err)
	}
}

func TestListPipelines(t *testing.T) {
	m, _, _, _ := pipelineRepo(t, severalFiles())
	list, err := m.ListPipelines(context.Background(), "app", "")
	if err != nil || len(list) != 4 {
		t.Fatalf("%+v, %v", list, err)
	}
	if list[0].Key != "" || list[0].Name != "app" || list[0].Path != ".launchway/pipeline.yaml" {
		t.Errorf("default: %+v", list[0])
	}
	by := map[string]PipelineInfo{}
	for _, f := range list {
		by[f.Key] = f
	}
	if r := by["release"]; r.Name != "release" || strings.Join(r.Triggers, ",") != "push,schedule" || r.Problem != "" {
		t.Errorf("release: %+v", r)
	}
	if b := by["broken"]; b.Problem == "" || b.Name != "" {
		t.Errorf("broken: %+v", b)
	}
	if d := by["docs"]; d.Problem != "" || len(d.Triggers) != 0 {
		t.Errorf("docs: %+v", d)
	}
}

// The editor reads and saves a file by key; a new key makes the file.
func TestEditorFileKeys(t *testing.T) {
	dir := t.TempDir()
	origin := remoteFiles(t, dir, severalFiles())
	m := manager(t, newTestEngine(t, testdb.New(t)), filepath.Join(dir, "data"), origin, &PushSettings{})
	ctx := context.Background()

	f, err := m.ReadPipelineFileOf(ctx, "app", "", "release")
	if err != nil || !f.Exists || f.Text != releasePipeline || f.Path != ".launchway/pipelines/release.yaml" {
		t.Fatalf("release: %+v, %v", f, err)
	}
	f, err = m.ReadPipelineFileOf(ctx, "app", "", "fresh")
	if err != nil || f.Exists || f.Path != ".launchway/pipelines/fresh.yaml" || f.Text == "" {
		t.Fatalf("fresh: %+v, %v", f, err)
	}
	if _, err := m.ReadPipelineFileOf(ctx, "app", "", "Bad Key"); !errors.Is(err, engine.ErrInvalid) {
		t.Fatalf("bad key: %v", err)
	}
	res, err := m.Save(ctx, SaveRequest{Project: "app", BaseRef: "main", BaseSHA: f.SHA, Text: onePipeline, File: "fresh",
		Now: saveTime, Author: Author{User: "dana"}})
	if err != nil || res.Path != ".launchway/pipelines/fresh.yaml" {
		t.Fatalf("save new: %+v, %v", res, err)
	}
	if got := gitIn(t, origin, "show", res.Branch+":.launchway/pipelines/fresh.yaml"); got+"\n" != onePipeline {
		t.Fatalf("saved %q", got)
	}
	if got := gitIn(t, origin, "show", res.Branch+":.launchway/pipeline.yaml"); got+"\n" != onePipeline {
		t.Fatalf("the default changed: %q", got)
	}
	res, err = m.Save(ctx, SaveRequest{Project: "app", BaseRef: "main", BaseSHA: f.SHA, Text: releasePipeline + "# edited\n", File: "release",
		Now: saveTime.Add(1e9), Author: Author{User: "dana"}})
	if err != nil || res.Path != ".launchway/pipelines/release.yaml" {
		t.Fatalf("save existing: %+v, %v", res, err)
	}
	if _, err := m.Save(ctx, SaveRequest{Project: "app", BaseRef: "main", BaseSHA: f.SHA, Text: onePipeline, File: "a/b",
		Now: saveTime, Author: Author{User: "dana"}}); !errors.Is(err, engine.ErrInvalid) {
		t.Fatalf("bad key save: %v", err)
	}
	r, err := m.StartDraft(ctx, DraftRequest{Project: "app", Ref: "main", Text: releasePipeline, Actor: "dana", File: "release"})
	if err != nil || r.PipelineFile != "release" {
		t.Fatalf("draft: %+v, %v", r, err)
	}
}

// A check of a repository reports each file's problem.
func TestCheckReportsEveryPipelineFile(t *testing.T) {
	allowLocalPaths(t)
	dir := t.TempDir()
	origin := remoteFiles(t, dir, severalFiles())
	out := CheckRepository(context.Background(), origin, "")
	if !out.OK || !out.HasPipelineFile || out.Valid || len(out.Problems) == 0 {
		t.Fatalf("%+v", out)
	}
	for _, p := range out.Problems {
		if !strings.Contains(p.File, "broken") && !strings.Contains(p.Message, "broken") {
			t.Errorf("problem not of the broken file: %+v", p)
		}
	}
}
