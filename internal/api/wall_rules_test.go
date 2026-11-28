package api

import (
	"encoding/json"
	"github.com/jk-magic-creations/launchway/internal/forge/webhooks"
	"github.com/jk-magic-creations/launchway/internal/store"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
	tags := func(base string) string {
		return g.mustAs(t, base, "GET", "/api/v1/repositories/ops/web/protected-tags", "")
	}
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
	if got := branches("bravo", "bravo-only/vault"); strings.Contains(got, `"patterns":["x"]`) {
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
	// B redelivers A's real delivery through B's own hook: the answer of a delivery that does not exist, and nothing is sent.
	bout := g.mustAs(t, "bravo", "POST", "/api/v1/repositories/ops/web/hooks", `{"name":"bravo-ci","url":"https://hooks.example.com/bravo-ci","events":["push"]}`)
	var bh created
	if err := json.Unmarshal([]byte(bout), &bh); err != nil || bh.Hook.ID == "" {
		t.Fatalf("creating B's hook: %s %v", bout, err)
	}
	if err := g.eng.ForgeRows().AddDelivery(g.scope["acme"], store.DeliveryRow{ID: "dlv_acme_real", HookID: hook.ID, Event: "push", Payload: "{}", CreatedAt: 1, State: "failed", NextAttempt: 1}); err != nil {
		t.Fatal(err)
	}
	code, body := g.as(t, "bravo", "POST", "/api/v1/repositories/ops/web/hooks/"+bh.Hook.ID+"/deliveries/dlv_acme_real/redeliver", "")
	ctl, ctlBody := g.as(t, "bravo", "POST", "/api/v1/repositories/ops/web/hooks/"+bh.Hook.ID+"/deliveries/dlv_nowhere/redeliver", "")
	if code != 404 || code != ctl || strings.ReplaceAll(body, "dlv_acme_real", "D") != strings.ReplaceAll(ctlBody, "dlv_nowhere", "D") {
		t.Errorf("redelivering A's delivery from B: %d %s, but a delivery that does not exist is %d %s", code, body, ctl, ctlBody)
	}
	if ds := g.mustAs(t, "bravo", "GET", "/api/v1/repositories/ops/web/hooks/"+bh.Hook.ID+"/deliveries", ""); strings.Contains(ds, "dlv_acme_real") {
		t.Errorf("B's log shows A's delivery: %s", ds)
	}
	// Redelivering it through A's own hook (a different id in the path than the delivery's hook) is refused too.
	if code, _ := g.as(t, "bravo", "POST", "/api/v1/repositories/ops/web/hooks/"+hook.ID+"/deliveries/dlv_acme_real/redeliver", ""); code != 404 {
		t.Errorf("B redelivering through A's hook id: %d", code)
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

// A push to an Organization's repository queues deliveries for that Organization's hooks (the repository's and its
// owner's) and no other's, and the delivery worker, walking the Organizations through the hosting wiring, sends each with
// the secret of its own Organization.
func TestAPushDeliversToItsOwnOrganizationsHooksOnly(t *testing.T) {
	g := newWallGit(t)
	g.create(t, "acme", "ops", "web", "ACME-CANARY")
	g.create(t, "bravo", "ops", "web", "BRAVO-CANARY")
	rcv := map[string]*whReceiver{}
	ownerRcv := map[string]*whReceiver{}
	for _, base := range []string{"acme", "bravo"} {
		rcv[base], ownerRcv[base] = newWhReceiver(t), newWhReceiver(t)
		g.mustAs(t, base, "POST", "/api/v1/repositories/ops/web/hooks", `{"name":"ci","url":"`+rcv[base].srv.URL+`","events":["push","create"],"secret":"secret-`+base+`"}`)
		g.mustAs(t, base, "POST", "/api/v1/owners/ops/hooks", `{"name":"owner","url":"`+ownerRcv[base].srv.URL+`","events":["push"],"secret":"owner-`+base+`"}`)
	}

	// A push to B's ops/web.
	src := t.TempDir()
	g.mustGit(t, "bravo", src, "init", "-q")
	if err := os.WriteFile(filepath.Join(src, "x.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	g.mustGit(t, "bravo", src, "add", "-A")
	g.mustGit(t, "bravo", src, "commit", "-q", "-m", "x")
	g.mustGit(t, "bravo", src, "push", "-q", g.remote("bravo", "ops/web"), "HEAD:refs/heads/topic")

	// Queued in B only.
	due := func(base string) int {
		ids, err := g.eng.ForgeRows().DueDeliveries(g.scope[base], "pending", time.Now().Add(time.Hour).UnixMilli(), 50)
		if err != nil {
			t.Fatal(err)
		}
		return len(ids)
	}
	if a, b := due("acme"), due("bravo"); a != 0 || b != 3 {
		t.Fatalf("deliveries queued: acme %d (want 0), bravo %d (want 3: create and push for the repository, push for the owner)", a, b)
	}

	// The worker walks the Organizations and sends each delivery with its own Organization's secret.
	for i := 0; i < 100 && (rcv["bravo"].count() < 2 || ownerRcv["bravo"].count() < 1); i++ {
		g.h.Hooks.Sweep(t.Context())
		time.Sleep(10 * time.Millisecond)
	}
	if rcv["bravo"].count() != 2 || ownerRcv["bravo"].count() != 1 {
		t.Fatalf("B's receivers: %d and %d", rcv["bravo"].count(), ownerRcv["bravo"].count())
	}
	if rcv["acme"].count() != 0 || ownerRcv["acme"].count() != 0 {
		t.Errorf("A's receivers heard B's push: %d and %d", rcv["acme"].count(), ownerRcv["acme"].count())
	}
	for _, c := range []struct {
		r      *whReceiver
		secret string
	}{{rcv["bravo"], "secret-bravo"}, {ownerRcv["bravo"], "owner-bravo"}} {
		last := c.r.last()
		if got, want := last.header.Get("X-Launchway-Signature-256"), webhooks.Sign(c.secret, last.body); got != want {
			t.Errorf("a delivery of B's was signed %q, want %q (B's own secret)", got, want)
		}
		if strings.Contains(string(last.body), "ACME") {
			t.Errorf("B's delivery carries A's content: %s", last.body)
		}
	}
	if due("bravo") != 0 {
		t.Errorf("B still has deliveries due after the sweep")
	}
}
