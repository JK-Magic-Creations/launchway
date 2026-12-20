package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"
)

// The rules of refs hold a push over SSH as they hold one over HTTPS: a rule of the repository that forbids a direct push, a deletion or
// the forcing of a tag refuses the push in words that name the ref and the rule, nothing of it moves, and the refusal is on the trail.
func TestTheRulesOfRefsHoldEveryPushOverSSH(t *testing.T) {
	w := startSSHWorld(t)
	w.waitRepository()
	work := filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(work, 0o700); err != nil {
		t.Fatal(err)
	}
	must := func(args ...string) string {
		t.Helper()
		out, err := w.git(work, w.keyFile, args...)
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return out
	}
	remote := w.url("acme/payments.git")
	must("init")
	must("commit", "--allow-empty", "-m", "first")
	must("push", remote, "HEAD:refs/heads/main")
	for _, rule := range []string{`{"pattern":"refs/heads/frozen","allow_direct":false}`, `{"pattern":"refs/tags/pinned-*","allow_delete":true,"allow_direct":true}`, `{"pattern":"refs/heads/keep","allow_force":true,"allow_direct":true}`} {
		if status, body := w.call("POST", "/v1/organizations/acme/git/repositories/payments/ref-rules", json.RawMessage(rule), "Idempotency-Key", uuid.NewString()); status != 201 {
			t.Fatalf("make the rule %s: %d %s", rule, status, body)
		}
	}

	out, err := w.git(work, w.keyFile, "push", remote, "HEAD:refs/heads/frozen")
	if err == nil || !strings.Contains(out, "refs/heads/frozen") || !strings.Contains(out, "pushed to directly") {
		t.Fatalf("a direct push to a protected branch over SSH: %v\n%s", err, out)
	}
	if got := must("ls-remote", remote, "refs/heads/frozen"); got != "" {
		t.Fatalf("the refused push made a ref: %s", got)
	}
	must("push", remote, "HEAD:refs/heads/keep")
	if out, err = w.git(work, w.keyFile, "push", remote, ":refs/heads/keep"); err == nil || !strings.Contains(out, "may not be deleted") {
		t.Fatalf("the deletion of a branch the rule keeps, over SSH: %v\n%s", err, out)
	}
	if got := must("ls-remote", remote, "refs/heads/keep"); got == "" {
		t.Fatal("the refused deletion removed the branch")
	}

	must("tag", "pinned-1")
	must("push", remote, "refs/tags/pinned-1")
	pinned := must("ls-remote", remote, "refs/tags/pinned-1")
	must("commit", "--allow-empty", "-m", "second")
	must("tag", "-f", "pinned-1")
	if out, err = w.git(work, w.keyFile, "push", "--force", remote, "refs/tags/pinned-1"); err == nil || !strings.Contains(out, "may not be forced") {
		t.Fatalf("the forced update of a pinned tag over SSH: %v\n%s", err, out)
	}
	if got := must("ls-remote", remote, "refs/tags/pinned-1"); got != pinned {
		t.Fatalf("the pinned tag moved: %s, was %s", got, pinned)
	}
	status, body := w.call("GET", "/v1/organizations/acme/audit-trail?kind=git.push_refused", nil)
	if status != 200 || strings.Count(string(body), `"kind":"git.push_refused"`) != 3 {
		t.Fatalf("the refused pushes on the trail: %d %s", status, body)
	}
}
