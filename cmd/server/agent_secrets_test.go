package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// agentSecrets is an Organization with two repositories and a pipeline of the first, a person in their browser, and an agent that uses the
// tools with a token of another Owner.
type agentSecrets struct {
	*gitTokenWorld
	token, first string
}

func newAgentSecrets(t *testing.T) agentSecrets {
	t.Helper()
	w := agentSecrets{gitTokenWorld: gitTokenWorldWired(t, publicGitURL, wiring{})}
	local, first := w.local(t)
	for _, name := range []string{"trusted", "playground"} {
		w.repository(t, name, gitmodule.Private)
		w.must(t, local, w.owner.Text, "push", "-q", w.url("acme", name), "main")
	}
	w.makePipelines(t, "trusted", "deploy")
	w.first, w.token = first, w.colleague(t, "Sam Example").token
	return w
}

// tool calls a tool as the agent, and says whether it was done and what was answered.
func (w agentSecrets) tool(t *testing.T, name string, args map[string]any) (bool, string) {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	_, body, _ := w.sendAs(t, withToken(w.token), "POST", "/mcp", fmt.Sprintf(`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":%q,"arguments":%s}}`, name, raw), "")
	result := obj(body["result"])
	return result != nil && !is(result["isError"], true), fmt.Sprint(body)
}

// grant grants a secret in the person's browser.
func (w agentSecrets) grant(t *testing.T, kind string, id any, more map[string]any) (int, string) {
	t.Helper()
	w.session.stepUp(t, w.r)
	body := map[string]any{"store": "vault", "key": "apps/deploy", "target": map[string]any{"kind": kind, "id": id}}
	for k, v := range more {
		body[k] = v
	}
	status, raw := w.r.browse(w.session.cookies, "POST", "/v1/organizations/acme/secret-grants", body, "Idempotency-Key", uuid.NewString())
	return status, string(raw)
}

func (w agentSecrets) read(t *testing.T, path string) (map[string]any, string) {
	t.Helper()
	status, got, etag := w.sendAs(t, withToken(w.owner.Text), "GET", path, "", "")
	if status != http.StatusOK {
		t.Fatalf("read %s: %d %v", path, status, got)
	}
	return got, etag
}

// An agent may link a pipeline to another repository while nothing is granted. A person who looked at the pipeline before, and grants it a
// secret after, is told that it reads from elsewhere now, and nothing is granted; nor is a file the agent added to a repository covered by a
// grant that does not name it.
func TestAnAgentDoesNotChooseWhereASecretGoesThatAPersonGrants(t *testing.T) {
	w := newAgentSecrets(t)
	seen, etag := w.read(t, "/pipelines/deploy")
	other, _ := w.read(t, "/git/repositories/playground")
	if done, said := w.tool(t, "pipelines_update_pipeline", map[string]any{"pipeline": "deploy", "if_match": etag, "idempotency_key": "agent-links-0001",
		"body": map[string]any{"repository_url": publicGitURL + "/acme/playground.git", "repository_id": other["id"]}}); !done {
		t.Fatalf("the agent links the pipeline to another repository: %s", said)
	}
	was := map[string]any{"repository_url": seen["repository_url"], "definition_path": seen["definition_path"]}
	if status, said := w.grant(t, "pipeline", seen["id"], was); status != http.StatusConflict || !strings.Contains(said, "than the one you were shown") {
		t.Errorf("a grant to what the pipeline was: %d %s", status, said)
	}
	if status, said := w.grant(t, "pipeline", seen["id"], nil); status != http.StatusUnprocessableEntity {
		t.Errorf("a grant that does not say what was seen: %d %s", status, said)
	}
	if status, said := w.grant(t, "repository", other["id"], nil); status != http.StatusUnprocessableEntity || !strings.Contains(said, "definition_paths") {
		t.Errorf("a grant that does not say which files: %d %s", status, said)
	}
	now, _ := w.read(t, "/pipelines/deploy")
	if status, said := w.grant(t, "pipeline", seen["id"], map[string]any{"repository_url": now["repository_url"], "definition_path": now["definition_path"]}); status != http.StatusCreated {
		t.Errorf("a grant to what it is: %d %s", status, said)
	}
}

// The credential of a pipeline reads the file at its path, and whoever may see the pipeline sees that file. So an agent, and a token, do not
// choose another path, whatever role they have; a person with a fresh passkey does. A pipeline without a credential is changed as before.
func TestAnAgentDoesNotChooseWhichFileACredentialReads(t *testing.T) {
	w := newAgentSecrets(t)
	w.session.stepUp(t, w.r)
	const at = "/v1/organizations/acme/pipelines"
	made := map[string]any{"name": "outside", "repository_url": "https://git.example.net/acme/shop.git", "credential": map[string]any{"store": "vault", "key": "apps/git/robot", "field": "token"}}
	if status, raw := w.r.browse(w.session.cookies, "POST", at, made, "Idempotency-Key", uuid.NewString()); status != http.StatusCreated {
		t.Fatalf("make the pipeline: %d %s", status, raw)
	}
	path := map[string]any{"definition_path": "config/production.env"}
	byAgent := func(name string) (bool, string) {
		_, etag := w.read(t, "/pipelines/"+name)
		return w.tool(t, "pipelines_update_pipeline", map[string]any{"pipeline": name, "if_match": etag, "idempotency_key": "agent-path-" + name, "body": path})
	}
	if done, said := byAgent("outside"); done {
		t.Errorf("the agent chooses the file: %s", said)
	}
	_, etag := w.read(t, "/pipelines/outside")
	if status, said, _ := w.sendAs(t, withToken(w.token), "PATCH", "/pipelines/outside", `{"definition_path":"config/production.env"}`, etag); status != http.StatusUnauthorized && status != http.StatusForbidden {
		t.Errorf("a token chooses the file: %d %v", status, said)
	}
	if now, _ := w.read(t, "/pipelines/outside"); now["definition_path"] != ".launchway/pipeline.yaml" {
		t.Errorf("the path after them: %v", now["definition_path"])
	}
	if status, raw := w.r.browse(w.session.cookies, "PATCH", at+"/outside", path, "If-Match", etag, "Idempotency-Key", uuid.NewString()); status != http.StatusOK {
		t.Errorf("a person with a passkey: %d %s", status, raw)
	}
	if done, said := byAgent("deploy"); !done {
		t.Errorf("the agent and a pipeline with no credential: %s", said)
	}
}

// Once a secret is granted, an agent writes to the default branch of the repository only when a person set the rule of it: until then it is
// told to push another branch, and it may. The same token over the plain API is a person's.
func TestAnAgentWritesNoCodeThatIsGivenSecrets(t *testing.T) {
	w := newAgentSecrets(t)
	n, tip := 0, w.first
	body := func(branch string) map[string]any {
		n++
		return map[string]any{"branch": "main", "new_branch": branch, "base": tip, "title": "Add a step", "changes": []any{map[string]any{"action": "add", "path": fmt.Sprintf("f%d.txt", n), "text": "x\n"}}}
	}
	commit := func(branch string) (bool, string) {
		t.Helper()
		in := body(branch)
		if branch == "" {
			delete(in, "new_branch")
		}
		done, said := w.tool(t, "git_commit_files", map[string]any{"repository": "trusted", "body": in})
		if done && branch == "" {
			_, tip = w.head(t, "trusted")
		}
		return done, said
	}
	if done, said := commit(""); !done {
		t.Fatalf("before anything is granted: %s", said)
	}
	seen, _ := w.read(t, "/pipelines/deploy")
	if status, said := w.grant(t, "pipeline", seen["id"], map[string]any{"repository_url": seen["repository_url"], "definition_path": seen["definition_path"]}); status != http.StatusCreated {
		t.Fatalf("the grant: %d %s", status, said)
	}
	if done, said := commit(""); done || !strings.Contains(said, "push another branch and open a pull request") {
		t.Errorf("the agent writes what is given the secret: %v %s", done, said)
	}
	w.auditEntries(t, string(gitmodule.KindPushRefused), 1)
	if done, said := commit("topic"); !done {
		t.Errorf("the agent pushes another branch: %s", said)
	}
	in := body("")
	delete(in, "new_branch")
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	if status, said, _ := w.sendAs(t, withToken(w.token), "PUT", "/git/repositories/trusted/commits", string(raw), ""); status != http.StatusCreated {
		t.Errorf("the token over the plain API: %d %v", status, said)
	}
	_, tip = w.head(t, "trusted")
	w.setDefaultRule(t, "trusted", `{"pattern":"refs/heads/main","allow_direct":true}`)
	if done, said := commit(""); !done {
		t.Errorf("a branch a person set the rule of: %s", said)
	}
}

// setDefaultRule is the person's change, in their browser, of the one rule a repository was made with.
func (w agentSecrets) setDefaultRule(t *testing.T, repository, body string) {
	t.Helper()
	path := "/git/repositories/" + repository + "/ref-rules"
	_, raw := w.r.browse(w.session.cookies, "GET", "/v1/organizations/acme"+path, nil)
	rules := map[string]any{}
	if err := json.Unmarshal(raw, &rules); err != nil {
		t.Fatalf("the rules of %s: %v", repository, err)
	}
	items, ok := rules["items"].([]any)
	if !ok || len(items) != 1 || !is(obj(items[0])["default"], true) {
		t.Fatalf("the rules of %s: %v", repository, rules)
	}
	w.session.stepUp(t, w.r)
	if status, got := w.r.browse(w.session.cookies, "PUT", "/v1/organizations/acme"+path+"/"+text(obj(items[0])["id"]), wholeRule(body)); status != http.StatusOK {
		t.Fatalf("the change of the rule: %d %s", status, got)
	}
}

// head is the branch main of a repository and its commit, as the server says them.
func (w agentSecrets) head(t *testing.T, repository string) (string, string) {
	t.Helper()
	out := strings.Fields(w.must(t, t.TempDir(), w.owner.Text, "ls-remote", w.url("acme", repository), "refs/heads/main"))
	if len(out) != 2 {
		t.Fatalf("the tip of %s: %v", repository, out)
	}
	return out[1], out[0]
}
