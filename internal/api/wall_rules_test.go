package api

import (
	"encoding/json"
	"strings"
	"testing"
)

// The wall, stage S3 (schema 87): the protected branches, the pipeline writers, the protected tags and the webhooks of a
// repository belong to its Organization. Two Organizations hold repositories of the same path; A's credentials against
// B's hook or repository answer exactly like one that does not exist, for read, list, write and delete.

func TestRulesAndHooksAreOneOrganizationsOwn(t *testing.T) {
	g := newWallGit(t)
	for _, base := range []string{"acme", "bravo"} {
		g.mustAs(t, base, "POST", "/api/v1/repositories", `{"owner":"ops","name":"web"}`)
	}
	g.mustAs(t, "bravo", "POST", "/api/v1/repositories", `{"owner":"bravo-only","name":"vault"}`)

	// The same repository path, different rules in each Organization.
	g.mustAs(t, "acme", "PUT", "/api/v1/repositories/ops/web/protected-branches", `{"patterns":["main","acme-*"],"pipeline_writers":[{"branch":"main","projects":["acme-proj"],"files":["a.yaml"]}]}`)
	g.mustAs(t, "bravo", "PUT", "/api/v1/repositories/ops/web/protected-branches", `{"patterns":["release/*"]}`)
	g.mustAs(t, "acme", "PUT", "/api/v1/repositories/ops/web/protected-tags", `{"rules":[{"pattern":"acme-v*"}]}`)
	g.mustAs(t, "bravo", "PUT", "/api/v1/repositories/ops/web/protected-tags", `{"rules":[{"pattern":"bravo-v*"}]}`)

	branches := func(base, repo string) string {
		return g.mustAs(t, base, "GET", "/api/v1/repositories/"+repo+"/protected-branches", "")
	}
	if a := branches("acme", "ops/web"); !strings.Contains(a, "acme-*") || strings.Contains(a, "release/*") || strings.Contains(a, "bravo") {
		t.Errorf("acme's protected branches: %s", a)
	}
	if b := branches("bravo", "ops/web"); !strings.Contains(b, "release/*") || strings.Contains(b, "acme") {
		t.Errorf("bravo's protected branches: %s", b)
	}
	tags := func(base string) string { return g.mustAs(t, base, "GET", "/api/v1/repositories/ops/web/protected-tags", "") }
	if a, b := tags("acme"), tags("bravo"); !strings.Contains(a, "acme-v*") || strings.Contains(a, "bravo") || !strings.Contains(b, "bravo-v*") || strings.Contains(b, "acme") {
		t.Errorf("protected tags: %s | %s", a, b)
	}

	// A's credential against B's repository (which A does not have), and against one that is nowhere: the same answer.
	for _, c := range []struct{ method, suffix, body string }{
		{"GET", "/protected-branches", ""}, {"PUT", "/protected-branches", `{"patterns":["x"]}`},
		{"GET", "/protected-tags", ""}, {"PUT", "/protected-tags", `{"rules":[{"pattern":"x*"}]}`},
		{"GET", "/hooks", ""}, {"POST", "/hooks", `{"url":"https://hooks.example.com/x","events":["push"]}`},
	} {
		code, body := g.as(t, "acme", c.method, "/api/v1/repositories/bravo-only/vault"+c.suffix, c.body)
		ctl, ctlBody := g.as(t, "acme", c.method, "/api/v1/repositories/nothing/there"+c.suffix, c.body)
		if code != 404 || code != ctl || strings.ReplaceAll(body, "bravo-only/vault", "R") != strings.ReplaceAll(ctlBody, "nothing/there", "R") {
			t.Errorf("%s %s: %d %s, but a repository that is nowhere is %d %s", c.method, c.suffix, code, body, ctl, ctlBody)
		}
	}
	if got := branches("bravo", "bravo-only/vault"); strings.Contains(got, "x") && strings.Contains(got, `"patterns":["x"]`) {
		t.Errorf("A protected B's repository: %s", got)
	}

	// Webhooks: A makes one on ops/web and one for the owner ops; B's ops/web and owner ops show none of them.
	type created struct {
		Hook struct {
			ID string `json:"id"`
		} `json:"hook"`
	}
	var hook, ownerHook struct{ ID string }
	mk := func(path, body string) string {
		var c created
		out := g.mustAs(t, "acme", "POST", path, body)
		if err := json.Unmarshal([]byte(out), &c); err != nil || c.Hook.ID == "" {
			t.Fatalf("creating a hook: %s %v", out, err)
		}
		return c.Hook.ID
	}
	hook.ID = mk("/api/v1/repositories/ops/web/hooks", `{"name":"acme-ci","url":"https://hooks.example.com/acme","events":["push"],"secret":"s3cret-acme"}`)
	ownerHook.ID = mk("/api/v1/owners/ops/hooks", `{"name":"acme-owner","url":"https://hooks.example.com/acme-owner","events":["push"]}`)
	_ = 0
	for _, c := range []struct{ base, path string }{
		{"bravo", "/api/v1/repositories/ops/web/hooks"}, {"bravo", "/api/v1/owners/ops/hooks"},
		{"empty", "/api/v1/owners/ops/hooks"},
	} {
		got := g.mustAs(t, c.base, "GET", c.path, "")
		if strings.Contains(got, "acme") || strings.Contains(got, hook.ID) || strings.Contains(got, ownerHook.ID) {
			t.Errorf("%s lists %s: %s", c.base, c.path, got)
		}
	}
	if got := g.mustAs(t, "acme", "GET", "/api/v1/repositories/ops/web/hooks", ""); !strings.Contains(got, hook.ID) || strings.Contains(got, "s3cret") {
		t.Errorf("acme's hooks: %s", got)
	}

	// B asks for A's hook by its id, on every route: the answer of a hook that does not exist, for read, write and delete.
	for _, c := range []struct{ method, tail, body string }{
		{"PATCH", "", `{"name":"taken"}`}, {"DELETE", "", ""}, {"POST", "/test", ""}, {"GET", "/deliveries", ""},
		{"POST", "/deliveries/dlv/redeliver", ""},
	} {
		for _, base := range []string{"repositories/ops/web/hooks/", "owners/ops/hooks/"} {
			id := hook.ID
			if strings.HasPrefix(base, "owners") {
				id = ownerHook.ID
			}
			code, body := g.as(t, "bravo", c.method, "/api/v1/"+base+id+c.tail, c.body)
			ctl, ctlBody := g.as(t, "bravo", c.method, "/api/v1/"+base+"hok_nothere"+c.tail, c.body)
			if code != 404 || code != ctl || strings.ReplaceAll(body, id, "ID") != strings.ReplaceAll(ctlBody, "hok_nothere", "ID") {
				t.Errorf("%s %s%s%s from another Organization: %d %s, but a hook that does not exist is %d %s", c.method, base, id, c.tail, code, body, ctl, ctlBody)
			}
		}
	}
	// A's hooks are as they were, and the secret and address are sealed in the row.
	if got := g.mustAs(t, "acme", "GET", "/api/v1/repositories/ops/web/hooks", ""); !strings.Contains(got, "acme-ci") || strings.Contains(got, "taken") {
		t.Errorf("acme's hooks after bravo's attempts: %s", got)
	}
	var base, secret, url string
	row := g.eng.Database().QueryRow(t.Context(), `SELECT base_id, secret_sealed, url FROM repo_webhooks WHERE id = ?`, hook.ID)
	if err := row.Scan(&base, &secret, &url); err != nil {
		t.Fatal(err)
	}
	if base != string(g.scope["acme"].ID()) {
		t.Errorf("the hook is stored for %q, not for acme", base)
	}
	if strings.Contains(secret, "s3cret-acme") || strings.Contains(url, "hooks.example.com/acme") {
		t.Errorf("the hook's secret or address is stored in the clear: %q %q", secret, url)
	}

	// B's own hook with the same name, and deleting A's hook as A, leaves B's.
	g.mustAs(t, "bravo", "POST", "/api/v1/repositories/ops/web/hooks", `{"name":"acme-ci","url":"https://hooks.example.com/bravo","events":["push"]}`)
	if code, _ := g.as(t, "acme", "DELETE", "/api/v1/repositories/ops/web/hooks/"+hook.ID, ""); code != 204 && code != 200 {
		t.Errorf("acme deleting its own hook: %d", code)
	}
	if got := g.mustAs(t, "bravo", "GET", "/api/v1/repositories/ops/web/hooks", ""); !strings.Contains(got, "acme-ci") {
		t.Errorf("bravo's own hook is gone: %s", got)
	}
}
