package main

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"

	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// refOps are the operations that write refs without a clone, each on the branch "keep" or the tag "v1".
var refOps = []struct{ method, path, body string }{
	{http.MethodPut, "/branches", `{"name":"more"}`},
	{http.MethodDelete, "/branches?name=keep", ""},
	{http.MethodPut, "/branches/rename", `{"name":"keep","new_name":"elsewhere"}`},
	{http.MethodPut, "/tags", `{"name":"v2"}`},
	{http.MethodDelete, "/tags?name=v1", ""},
	{http.MethodPut, "/commits", `{"branch":"keep","title":"a","changes":[{"action":"add","path":"b","text":"b"}]}`},
}

func refOpsWorld(t *testing.T) (*gitTokenWorld, func() string) {
	t.Helper()
	w := newGitTokenWorld(t)
	w.repository(t, "payments", gitmodule.Private)
	dir, _ := w.local(t)
	p := &pushing{t: t, w: w, dir: dir, url: w.url("acme", "payments")}
	p.push("main")
	const repo = "/repositories/payments"
	for _, made := range []struct{ path, body string }{{"/branches", `{"name":"keep"}`}, {"/tags", `{"name":"v1"}`}} {
		if status, body := w.api(t, http.MethodPut, repo+made.path, made.body); status != http.StatusCreated {
			t.Fatalf("make %s: %d %v", made.path, status, body)
		}
	}
	return w, func() string { return w.must(t, dir, w.owner.Text, "ls-remote", p.url) }
}

// Nothing is written to an archived repository: every one of the operations is refused and the refs stay.
func TestTheOperationsOnRefsAreRefusedOnAnArchivedRepository(t *testing.T) {
	w, refs := refOpsWorld(t)
	before := refs()
	if status, body := w.api(t, http.MethodGet, "/repositories/payments", ""); status != http.StatusOK {
		t.Fatalf("read: %d %v", status, body)
	}
	archive(t, w, "payments")
	for _, op := range refOps {
		if status, body := w.api(t, op.method, "/repositories/payments"+op.path, op.body); status < 400 || status >= 500 {
			t.Errorf("%s %s: %d %v", op.method, op.path, status, body)
		}
	}
	if status, answer := uploadBytes(t, w, "?branch=main&path=c", []byte("c")); status < 400 || status >= 500 {
		t.Errorf("an upload: %d %s", status, answer)
	}
	if got := refs(); got != before {
		t.Errorf("the refs moved:\n%s\nwere:\n%s", got, before)
	}
}

// A branch and a tag a rule protects are not deleted, renamed or committed to by these operations either.
func TestTheOperationsOnRefsAreHeldByTheRulesOfRefs(t *testing.T) {
	w, refs := refOpsWorld(t)
	for _, rule := range []string{`{"pattern":"refs/heads/keep"}`, `{"pattern":"refs/tags/v*"}`} {
		w.makeRule(t, "payments", rule)
	}
	before := refs()
	for _, op := range refOps {
		if op.path == "/branches" || op.path == "/tags" {
			continue // a new branch or tag that no rule covers
		}
		if status, body := w.api(t, op.method, "/repositories/payments"+op.path, op.body); status < 400 || status >= 500 {
			t.Errorf("%s %s: %d %v", op.method, op.path, status, body)
		}
	}
	if status, answer := uploadBytes(t, w, "?branch=keep&path=c", []byte("c")); status < 400 || status >= 500 {
		t.Errorf("an upload: %d %s", status, answer)
	}
	if got := refs(); got != before {
		t.Errorf("the refs moved:\n%s\nwere:\n%s", got, before)
	}
}

// A name too long to keep is refused in words, not with a failure of the server, and a rename that bypasses a rule records it for the
// old name as well as the new one.
func TestARenameRefusesLongNamesAndRecordsEveryBypass(t *testing.T) {
	w, _ := refOpsWorld(t)
	long := strings.Repeat("a", 200)
	for path, body := range map[string]string{
		"/branches/rename": `{"name":"keep","new_name":"` + long + `/` + long[:51] + `"}`, // together more than is kept of a move
		"/tags":            `{"name":"` + long + `/` + long[:49] + `"}`,
	} {
		if status, got := w.api(t, http.MethodPut, "/repositories/payments"+path, body); status != http.StatusUnprocessableEntity {
			t.Errorf("%s with a long name: %d %v", path, status, got)
		}
	}
	member, err := w.svc.SoleOwner(t.Context(), w.acme.Organization().ID())
	if err != nil {
		t.Fatal(err)
	}
	w.makeRule(t, "payments", fmt.Sprintf(`{"pattern":"refs/heads/keep","bypass":[%q],"bypass_reason":"the release manager"}`, member.String()))
	if status, got := w.api(t, http.MethodPut, "/repositories/payments/branches/rename", `{"name":"keep","new_name":"kept"}`); status != http.StatusOK {
		t.Fatalf("the rename: %d %v", status, got)
	}
	used := w.auditEntries(t, "git.ref_rule_bypassed", 1)
	if text := fmt.Sprint(used[0].Facts); !strings.Contains(text, "cmVmcy9oZWFkcy9rZWVw") { // refs/heads/keep, as the facts keep a name
		t.Errorf("the bypass does not name the old branch: %s", text)
	}
}

// archive sets a repository aside, so that it takes no more pushes.
func archive(t *testing.T, w *gitTokenWorld, name string) {
	t.Helper()
	req, err := http.NewRequestWithContext(t.Context(), http.MethodPatch, w.base+"/v1/organizations/acme/git/repositories/"+name, strings.NewReader(`{"archived":true}`))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+w.owner.Text)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", uuid.NewString())
	req.Header.Set("If-Match", "*")
	res, err := w.client.Do(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	if cerr := res.Body.Close(); cerr != nil || res.StatusCode != http.StatusOK {
		t.Fatalf("archive: %d %v", res.StatusCode, cerr)
	}
}
