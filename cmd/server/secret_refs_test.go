package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access"
	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/pipelines"
)

// secretRefs names the refs for the secrets of a pipeline in the Owner's browser, and returns what the answer says they cover.
func (w *gitTokenWorld) secretRefs(t *testing.T, pipeline string, refs ...string) map[string]any {
	t.Helper()
	if refs == nil {
		refs = []string{}
	}
	return obj(w.decide(t, pipeline, "secret-refs", map[string]any{"refs": refs})["secret_refs_cover"])
}

// decide makes one of the decisions about the secrets of a pipeline in the Owner's browser, for the pipeline as it reads now, and returns it.
func (w *gitTokenWorld) decide(t *testing.T, pipeline, what string, body map[string]any) map[string]any {
	t.Helper()
	w.session.stepUp(t, w.r)
	path := "/v1/organizations/acme/pipelines/" + pipeline
	_, now := w.callAs(t, w.owner.Text, http.MethodGet, path, "", "")
	body["repository_url"] = now["repository_url"]
	status, raw := w.r.browse(w.session.cookies, "PUT", path+"/"+what, body, "If-Match", w.etagOf(t, path), "Idempotency-Key", uuid.NewString())
	got := map[string]any{}
	if err := json.Unmarshal(raw, &got); status != http.StatusOK || err != nil {
		t.Fatalf("%s of %s: %d %s", what, pipeline, status, raw)
	}
	return got
}

// Naming refs for the secrets of a pipeline takes them from developers, over the Git door and through the API, until they are named no more.
// The answer says what they cover, and the trail keeps the commit each was at. It holds with the memory of rights off, since the question is
// asked inside the unit that judges.
func TestNamingRefsForSecretsTakesThemFromDevelopers(t *testing.T) {
	w := gitTokenWorldWired(t, publicGitURL, wiring{memoryOff: true})
	w.repository(t, "payments", gitmodule.Private)
	local, first := w.local(t)
	remote := w.url("acme", "payments")
	dev, lead := w.joins(t, "Dana Example", access.RoleDeveloper), w.joins(t, "Morgan Example", access.RoleMaintainer)
	w.must(t, local, w.owner.Text, "push", remote, "HEAD:refs/heads/main", "HEAD:refs/heads/live", "HEAD:refs/heads/topic")
	w.must(t, local, dev.token, "push", remote, "HEAD:refs/heads/mine")
	w.makePipelines(t, "payments", "build")
	w.commitMore(t, local, "second")

	cover := w.secretRefs(t, "build", "refs/heads/live", "refs/tags/v*")
	if num(cover["branches"]) != 1 || num(cover["all_branches"]) != 4 || num(cover["tags"]) != 0 || strings.Contains(fmt.Sprint(cover["note"]), "every branch") {
		t.Errorf("what the refs cover: %v", cover)
	}
	w.auditEntries(t, string(pipelines.KindSecretRefsSet), 1)
	if e := w.auditEntries(t, string(pipelines.KindSecretRefCovered), 1); !strings.Contains(fmt.Sprint(e[0].Facts), "refs/heads/live") || !strings.Contains(fmt.Sprint(e[0].Facts), first) {
		t.Errorf("the entry of the ref: %v", e[0].Facts)
	}
	for _, to := range []string{"refs/heads/live", "refs/tags/v1"} {
		if out, err := w.git(t, local, dev.token, "push", remote, "HEAD:"+to); err == nil || !strings.Contains(out, "it is a ref that may use secrets") {
			t.Errorf("a developer's push to %s: %v\n%s", to, err, out)
		}
	}
	save := fmt.Sprintf(`{"branch":"live","base":%q,"title":"Add a file","changes":[{"action":"add","path":"new.txt","text":"new\n"}]}`, first)
	if status, body := w.saveAs(t, dev.token, save); status != http.StatusUnprocessableEntity || !strings.Contains(fmt.Sprint(body["detail"]), "it is a ref that may use secrets") {
		t.Errorf("a developer's save: %d %v", status, body)
	}
	w.must(t, local, dev.token, "push", remote, "HEAD:refs/heads/topic")
	w.must(t, local, lead.token, "push", remote, "HEAD:refs/heads/live", "HEAD:refs/tags/v1")

	if cover = w.secretRefs(t, "build", "refs/heads/*"); num(cover["branches"]) != 4 || !strings.Contains(fmt.Sprint(cover["note"]), "cover every branch there is") {
		t.Errorf("what refs/heads/* covers: %v", cover)
	}
	if cover = w.secretRefs(t, "build"); cover != nil {
		t.Errorf("no refs cover %v", cover)
	}
	w.commitMore(t, local, "third")
	w.must(t, local, dev.token, "push", remote, "HEAD:refs/heads/live")
}

// The entry of a ref the secrets are given names that ref and its commit, also when the name holds a space Git allows: it is not the branch the
// name begins like.
func TestTheEntryOfARefForSecretsNamesABranchWithASpaceExactly(t *testing.T) {
	const branch = "refs/heads/main\u00a0x"
	w := gitTokenWorldWired(t, publicGitURL, wiring{memoryOff: true})
	w.repository(t, "payments", gitmodule.Private)
	local, first := w.local(t)
	remote := w.url("acme", "payments")
	w.must(t, local, w.owner.Text, "push", remote, "HEAD:"+branch)
	second := w.commitMore(t, local, "second")
	w.must(t, local, w.owner.Text, "push", remote, "HEAD:refs/heads/main")
	w.makePipelines(t, "payments", "build")
	if cover := w.secretRefs(t, "build", "refs/heads/*"); num(cover["branches"]) != 2 || num(cover["all_branches"]) != 2 {
		t.Errorf("what the refs cover: %v", cover)
	}
	got := map[string]string{}
	for _, e := range w.auditEntries(t, string(pipelines.KindSecretRefCovered), 2) {
		facts := map[string]string{}
		for _, f := range e.Facts {
			facts[f.Name] = f.Value
		}
		got[facts["ref"]] = facts["commit"]
	}
	if got[branch] != first || got["refs/heads/main"] != second {
		t.Errorf("the entries of the refs: %q, want %s at %s and main at %s", got, branch, first, second)
	}
}
