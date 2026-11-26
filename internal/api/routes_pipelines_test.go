package api

import (
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/source"
)

const releaseFile = "pipeline: release\non:\n  push: { tags: ['v*'] }\nsteps:\n  ship: {image: alpine, run: echo shipped}\n"

// withExtraPipelines commits two more pipeline files and a broken one to the
// pay repository.
func withExtraPipelines(t *testing.T, e *authEnv) {
	t.Helper()
	repo := filepath.Join(e.dir, "repos", "pay")
	files := map[string]string{
		"release.yaml": releaseFile,
		"docs.yaml":    "pipeline: docs\nsteps:\n  build: {image: alpine, run: echo docs}\n",
		"broken.yaml":  "pipeline: broken\nsteps:\n  a: {image: x}\n",
	}
	os.MkdirAll(filepath.Join(repo, ".launchway", "pipelines"), 0o755)
	for name, text := range files {
		os.WriteFile(filepath.Join(repo, ".launchway", "pipelines", name), []byte(text), 0o644)
	}
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-q", "-m", "more pipelines")
}

func TestListPipelinesAndEditByKey(t *testing.T) {
	e := setupAuth(t, envOpts{})
	withExtraPipelines(t, e)
	base := e.srv.URL + "/api/v1/projects/pay-api"
	otto := e.signIn(t, "otto")

	var list []source.PipelineInfo
	if r := otto.get(base + "/pipelines"); r.status != 200 {
		t.Fatalf("list: %d %s", r.status, r.body)
	} else {
		r.json(t, &list)
	}
	if len(list) != 4 || list[0].Key != "" || list[0].Path != ".launchway/pipeline.yaml" {
		t.Fatalf("list %+v", list)
	}
	by := map[string]source.PipelineInfo{}
	for _, f := range list {
		by[f.Key] = f
	}
	if by["release"].Name != "release" || strings.Join(by["release"].Triggers, ",") != "push" || by["broken"].Problem == "" || by["docs"].Problem != "" {
		t.Fatalf("list %+v", list)
	}

	// The same read right as the editor's: a viewer may list, another team may not see it.
	if r := e.signIn(t, "vic").get(base + "/pipelines"); r.status != 200 {
		t.Fatalf("viewer: %d", r.status)
	}
	if r := e.signIn(t, "dana").get(base + "/pipelines"); r.status != http.StatusNotFound {
		t.Fatalf("other team: %d", r.status)
	}

	// Reading by key.
	var f source.PipelineFile
	otto.get(base+"/pipeline?file=release").json(t, &f)
	if f.Text != releaseFile || f.Path != ".launchway/pipelines/release.yaml" || !f.Exists {
		t.Fatalf("release %+v", f)
	}
	otto.get(base+"/pipeline").json(t, &f)
	if f.Path != ".launchway/pipeline.yaml" {
		t.Fatalf("default %+v", f)
	}
	if r := otto.get(base + "/pipeline?file=" + url.QueryEscape("../x")); r.status != http.StatusBadRequest && r.status != http.StatusUnprocessableEntity {
		t.Fatalf("bad key read: %d %s", r.status, r.body)
	}

	// Saving by key: a new file; the same permission as the default file.
	otto.get(base+"/pipeline?file=nightly").json(t, &f)
	if f.Exists || f.Path != ".launchway/pipelines/nightly.yaml" {
		t.Fatalf("new %+v", f)
	}
	body := map[string]any{"base_ref": "main", "base_sha": f.SHA, "pipeline": releaseFile}
	r := otto.do(http.MethodPost, base+"/pipeline?file=nightly", jsonBody(t, body))
	var res source.SaveResult
	r.json(t, &res)
	if r.status != http.StatusCreated || res.Path != ".launchway/pipelines/nightly.yaml" {
		t.Fatalf("save: %d %s", r.status, r.body)
	}
	if r := otto.do(http.MethodPost, base+"/pipeline?file=Bad_Key", jsonBody(t, body)); r.status != http.StatusBadRequest && r.status != http.StatusUnprocessableEntity {
		t.Fatalf("bad key save: %d %s", r.status, r.body)
	}
	if r := e.signIn(t, "vic").do(http.MethodPost, base+"/pipeline?file=nightly", jsonBody(t, body)); r.status != http.StatusForbidden {
		t.Fatalf("viewer saving: %d", r.status)
	}
}

func TestMCPGetProjectListsPipelines(t *testing.T) {
	e := mcpEnv(t, envOpts{})
	withExtraPipelines(t, e)
	cs := mcpSession(t, e.mcpURL(), e.tokenFor(t, "ada", "all"), nil, nil)
	project := mustCall(t, cs, "get_project", map[string]any{"project": "pay-api"})
	got := list(project, "pipelines")
	if len(got) != 4 {
		t.Fatalf("pipelines: %s", asJSON(project["pipelines"]))
	}
	first := got[0].(map[string]any)
	if first["path"] != ".launchway/pipeline.yaml" || str(first, "key") != "" {
		t.Fatalf("first: %v", first)
	}
	if !strings.Contains(asJSON(got), `"key":"release"`) || !strings.Contains(asJSON(got), `"problem"`) {
		t.Fatalf("pipelines: %s", asJSON(got))
	}
}
