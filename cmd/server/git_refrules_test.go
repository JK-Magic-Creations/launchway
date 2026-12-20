package main

import (
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// remoteRef is what the server holds for a ref, or the empty string when it holds none.
func (w *gitTokenWorld) remoteRef(t *testing.T, dir, name, ref string) string {
	t.Helper()
	return w.must(t, dir, w.owner.Text, "ls-remote", w.url("acme", name), ref)
}

// makeRule makes a rule of refs of a repository (or, with no repository, of the Organization) with the Owner's token.
func (w *gitTokenWorld) makeRule(t *testing.T, repository, body string) {
	t.Helper()
	path := "/v1/organizations/acme/git/ref-rules"
	if repository != "" {
		path = "/v1/organizations/acme/git/repositories/" + repository + "/ref-rules"
	}
	if status, got := w.callAs(t, w.owner.Text, "POST", path, body, fmt.Sprintf("rule-%s-%x", repository, len(body))); status != http.StatusCreated {
		t.Fatalf("the rule %s: %d %v", body, status, got)
	}
}

// commitMore makes another commit on the branch checked out.
func (w *gitTokenWorld) commitMore(t *testing.T, dir, text string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, "README"), []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	w.must(t, dir, "", "commit", "-q", "-am", text)
	return w.must(t, dir, "", "rev-parse", "HEAD")
}

// The rules of refs hold every push over the Git door, with a real Git client and a real token: the default branch cannot be deleted or
// forced from the day the repository is made; a rule of the repository refuses a direct push, a deletion or the making of the refs it
// covers, in words that name the ref and the rule, and a push that breaks a rule at one ref moves none of its refs; a rule of the
// Organization covers every repository; a tag named like a protected branch is free of that branch's rule; and the one a rule names as
// able to bypass it moves what it forbids, each use on the trail with the rule and the reason.
func TestTheRulesOfRefsHoldEveryPushOverTheGitDoor(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "shop", gitmodule.Private)
	remote := w.url("acme", "shop")
	local, first := w.local(t)
	w.must(t, local, w.owner.Text, "push", "-q", remote, "main")

	// The default branch, from the rule made with the repository.
	w.commitMore(t, local, "second\n")
	w.must(t, local, "", "commit", "-q", "--amend", "-m", "rewritten")
	if out, err := w.git(t, local, w.owner.Text, "push", "-q", "--force", remote, "main"); err == nil {
		t.Fatalf("a forced update of the default branch was taken: %s", out)
	}
	if got := w.remoteRef(t, local, "shop", "refs/heads/main"); !strings.HasPrefix(got, first) {
		t.Fatalf("the default branch moved: %s", got)
	}
	if out, err := w.git(t, local, w.owner.Text, "push", remote, ":main"); err == nil || !strings.Contains(out, "main") {
		t.Fatalf("the deletion of the default branch: %v\n%s", err, out)
	}

	// A rule of the repository, with no direct push to release branches and none making a tag named v*.
	w.makeRule(t, "shop", `{"pattern":"refs/heads/release/**","allow_direct":false}`)
	w.makeRule(t, "shop", `{"pattern":"refs/tags/v*","allow_create":false}`)
	out, err := w.git(t, local, w.owner.Text, "push", remote, "main:refs/heads/release/1")
	if err == nil || !strings.Contains(out, "refs/heads/release/1") || !strings.Contains(out, "pushed to directly") || !strings.Contains(out, "refs/heads/release/**") {
		t.Fatalf("a push to a protected branch: %v\n%s", err, out)
	}
	if got := w.remoteRef(t, local, "shop", "refs/heads/release/1"); got != "" {
		t.Fatalf("the refused push made a ref: %s", got)
	}
	// A push of many refs that breaks the rule at one moves none, and names only the one.
	out, err = w.git(t, local, w.owner.Text, "push", remote, "main:refs/heads/fine", "main:refs/heads/release/2")
	if err == nil || !strings.Contains(out, "refs/heads/release/2") || strings.Contains(out, "refs/heads/fine:") {
		t.Fatalf("a push of many refs with one that breaks a rule: %v\n%s", err, out)
	}
	if got := w.remoteRef(t, local, "shop", "refs/heads/fine"); got != "" {
		t.Fatalf("a ref of a push the rules refused was made: %s", got)
	}
	w.must(t, local, w.owner.Text, "push", "-q", remote, "main:refs/heads/fine")

	// A tag the rule forbids to make, and a tag named like a protected branch, which no rule of the branch covers.
	w.must(t, local, "", "tag", "v1")
	if out, err = w.git(t, local, w.owner.Text, "push", remote, "v1"); err == nil || !strings.Contains(out, "may not be made") {
		t.Fatalf("the making of a tag the rule forbids: %v\n%s", err, out)
	}
	w.must(t, local, "", "tag", "release/1")
	w.must(t, local, w.owner.Text, "push", "-q", remote, "refs/tags/release/1")

	// The Organization's rule covers every repository: the tags may not be deleted.
	w.makeRule(t, "", `{"pattern":"refs/tags/**","allow_delete":false}`)
	if out, err = w.git(t, local, w.owner.Text, "push", remote, ":refs/tags/release/1"); err == nil || !strings.Contains(out, "the Organization") {
		t.Fatalf("the deletion of a tag the Organization protects: %v\n%s", err, out)
	}

	// The one the rule names bypasses it, and the use is on the trail.
	member, err := w.svc.SoleOwner(t.Context(), w.acme.Organization().ID())
	if err != nil {
		t.Fatal(err)
	}
	w.makeRule(t, "shop", fmt.Sprintf(`{"pattern":"refs/heads/frozen","allow_direct":false,"bypass":[%q],"bypass_reason":"the release manager"}`, member.String()))
	w.must(t, local, w.owner.Text, "push", "-q", remote, "main:refs/heads/frozen")
	used := w.auditEntries(t, "git.ref_rule_bypassed", 1)
	if len(used) != 1 {
		t.Fatalf("the uses of a bypass on the trail: %d", len(used))
	}
	w.auditEntries(t, "git.ref_rule_created", 4) // the default rule, and the three made here
}
