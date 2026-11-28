package api

import (
	"net/http"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/pipeline"
	"github.com/jk-magic-creations/launchway/internal/source"
)

const formsPipeline = `
pipeline: app
inputs:
  branch:
    type: choice
    options_from: { source: git.branches }
  ticket:
    type: string
    pattern: '^[A-Z]+-[0-9]+$'
    message: Use a ticket such as OPS-12
    when: inputs.branch == "main"
steps:
  gate: {kind: approval, message: "Ship it?"}
  ask:
    kind: input
    needs: gate
    message: Which version?
    inputs:
      version: { type: string, pattern: '^v[0-9]+$', default: v1 }
`

func TestRunFormResolveValidateAndStart(t *testing.T) {
	dir := t.TempDir()
	e := setupAuth(t, envOpts{projects: []source.Project{
		{Name: "pay-forms", URL: gitRepo(t, filepath.Join(dir, "forms"), formsPipeline), Poll: time.Hour},
	}})
	otto := e.signIn(t, "otto")
	base := e.srv.URL + "/api/v1/projects/pay-forms"

	var st pipeline.FormState
	r := otto.do(http.MethodPost, base+"/inputs/resolve", `{"ref":"main","inputs":{"branch":"main"}}`)
	if r.status != 200 {
		t.Fatalf("resolve: %d %s", r.status, r.body)
	}
	r.json(t, &st)
	if len(st.Fields) != 2 || !st.Fields[1].Visible || st.Fields[0].Options == nil || len(st.Fields[0].Options.Options) == 0 ||
		st.Fields[0].Options.Options[0].Value != "main" {
		t.Fatalf("form: %s", r.body)
	}
	r = otto.do(http.MethodPost, base+"/inputs/resolve", `{"ref":"main","inputs":{"branch":"nonesuch"}}`)
	r.json(t, &st)
	if st.Fields[0].Given || st.Fields[0].Cleared == "" {
		t.Fatalf("a branch that is not an option should be cleared: %s", r.body)
	}

	r = otto.do(http.MethodPost, base+"/inputs/validate", `{"ref":"main","inputs":{"branch":"nonesuch"}}`)
	if r.status != 200 || !strings.Contains(string(r.body), `"valid":false`) {
		t.Fatalf("validate: %d %s", r.status, r.body)
	}
	r = otto.do(http.MethodPost, base+"/inputs/validate", `{"ref":"main","inputs":{"branch":"main","ticket":"OPS-1"}}`)
	if !strings.Contains(string(r.body), `"valid":true`) {
		t.Fatalf("validate: %s", r.body)
	}
	if r = otto.get(base + "/inputs/schema?ref=main"); r.status != 200 || !strings.Contains(string(r.body), `"ticket"`) {
		t.Fatalf("schema: %d %s", r.status, r.body)
	}

	// Starting checks the choice against the options now, and the pattern.
	r = otto.do(http.MethodPost, base+"/runs", `{"ref":"main","inputs":{"branch":"nonesuch"}}`)
	if r.status != http.StatusUnprocessableEntity || !strings.Contains(string(r.body), "not one of the options") {
		t.Fatalf("start with a bad branch: %d %s", r.status, r.body)
	}
	r = otto.do(http.MethodPost, base+"/runs", `{"ref":"main","inputs":{"branch":"main","ticket":"nope"}}`)
	if r.status != http.StatusUnprocessableEntity {
		t.Fatalf("start with a bad ticket: %d %s", r.status, r.body)
	}
	r = otto.do(http.MethodPost, base+"/runs", `{"ref":"main","inputs":{"branch":"main","ticket":"OPS-1"}}`)
	if r.status != http.StatusCreated {
		t.Fatalf("start: %d %s", r.status, r.body)
	}

	var run struct {
		ID string `json:"id"`
	}
	r.json(t, &run)
	ru := e.srv.URL + "/api/v1/runs/" + run.ID
	// The approval comes first; then the input step waits and is answered.
	admin := e.signIn(t, "ada")
	if r = admin.do(http.MethodPost, ru+"/steps/gate/approve", `{}`); r.status != 200 {
		t.Fatalf("approve: %d %s", r.status, r.body)
	}
	r = otto.do(http.MethodPost, ru+"/steps/ask/inputs/resolve", `{"inputs":{"version":"latest"}}`)
	r.json(t, &st)
	if r.status != 200 || st.Valid || st.Fields[0].Error == "" {
		t.Fatalf("resolve the input step: %d %s", r.status, r.body)
	}
	if r = otto.do(http.MethodPost, ru+"/steps/ask/answer", `{"inputs":{"version":"latest"}}`); r.status != http.StatusUnprocessableEntity {
		t.Fatalf("a bad answer: %d %s", r.status, r.body)
	}
	if r = otto.do(http.MethodPost, ru+"/steps/ask/answer", `{"inputs":{"version":"v9"}}`); r.status != 200 {
		t.Fatalf("answer: %d %s", r.status, r.body)
	}
	if r = otto.do(http.MethodPost, ru+"/steps/ask/answer", `{"inputs":{"version":"v9"}}`); r.status != http.StatusConflict {
		t.Fatalf("answered twice: %d %s", r.status, r.body)
	}
}
