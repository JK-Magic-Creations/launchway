package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	gitmodule "github.com/jk-magic-creations/launchway-kernel/modules/git"
)

// remoteRef is what the server holds for a ref, or the empty string when it holds none.
func (w *gitTokenWorld) remoteRef(t *testing.T, dir, name, ref string) string {
	t.Helper()
	return w.must(t, dir, w.owner.Text, "ls-remote", w.url("acme", name), ref)
}

// makeRule makes a rule of refs of a repository (or, with no repository, of the Organization) as the Owner in a browser who has just
// proven the passkey: a rule is a decision, which a token does not make.
func (w *gitTokenWorld) makeRule(t *testing.T, repository, body string) {
	t.Helper()
	path := "/v1/organizations/acme/git/ref-rules"
	if repository != "" {
		path = "/v1/organizations/acme/git/repositories/" + repository + "/ref-rules"
	}
	w.session.stepUp(t, w.r)
	status, got := w.r.browse(w.session.cookies, "POST", path, json.RawMessage(body), "Idempotency-Key", uuid.NewString())
	if status != http.StatusCreated {
		t.Fatalf("the rule %s: %d %s", body, status, got)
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
	w.must(t, local, w.owner.Text, "push", "-q", remote, "main")
	first = w.must(t, local, "", "rev-parse", "HEAD")
	w.must(t, local, "", "commit", "-q", "--amend", "-m", "rewritten")
	if out, err := w.git(t, local, w.owner.Text, "push", "-q", "--force", remote, "main"); err == nil {
		t.Fatalf("a forced update of the default branch was taken: %s", out)
	}
	if got := w.remoteRef(t, local, "shop", "refs/heads/main"); !strings.HasPrefix(got, first) {
		t.Fatalf("the default branch moved: %s", got)
	}
	if out, err := w.git(t, local, w.owner.Text, "push", remote, ":main"); err == nil || !strings.Contains(out, "cannot be deleted") {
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

	// Where no rule covers a ref, a branch is not forced either, and a tag is not moved: the rule is the way to allow it.
	w.must(t, local, "", "checkout", "-q", "-b", "side", "main~1")
	w.commitMore(t, local, "side\n")
	fine := w.remoteRef(t, local, "shop", "refs/heads/fine")
	if out, err = w.git(t, local, w.owner.Text, "push", "--force", remote, "side:refs/heads/fine"); err == nil {
		t.Fatalf("a forced update of a branch no rule covers was taken: %s", out)
	}
	if got := w.remoteRef(t, local, "shop", "refs/heads/fine"); got != fine {
		t.Fatalf("the uncovered branch moved: %s, was %s", got, fine)
	}
	w.must(t, local, "", "tag", "loose")
	w.must(t, local, w.owner.Text, "push", "-q", remote, "refs/tags/loose")
	w.must(t, local, "", "tag", "-f", "loose", "main")
	if out, err = w.git(t, local, w.owner.Text, "push", "--force", remote, "refs/tags/loose"); err == nil || !strings.Contains(out, "may not be forced") || !strings.Contains(out, "no rule covers this tag") {
		t.Fatalf("the move of a tag no rule covers: %v\n%s", err, out)
	}
	w.must(t, local, "", "checkout", "-q", "main")

	// The Organization's rule covers every repository: the tags may not be deleted.
	w.makeRule(t, "", `{"pattern":"refs/tags/**","allow_force":true,"allow_direct":true}`)
	if out, err = w.git(t, local, w.owner.Text, "push", remote, ":refs/tags/release/1"); err == nil || !strings.Contains(out, "the Organization") {
		t.Fatalf("the deletion of a tag the Organization protects: %v\n%s", err, out)
	}

	// A branch no rule lets be forced: the rule's answer is that Git runs with the refusal of non-fast-forward updates, so Git itself refuses.
	w.makeRule(t, "shop", `{"pattern":"refs/heads/steady","allow_delete":true,"allow_direct":true}`)
	w.must(t, local, w.owner.Text, "push", "-q", remote, "main:refs/heads/steady")
	steady := w.remoteRef(t, local, "shop", "refs/heads/steady")
	w.must(t, local, "", "checkout", "-q", "-b", "other", "main~1")
	w.commitMore(t, local, "diverged\n")
	if out, err = w.git(t, local, w.owner.Text, "push", "--force", remote, "other:refs/heads/steady"); err == nil {
		t.Fatalf("a forced update of a branch the rule keeps from being forced was taken: %s", out)
	}
	if got := w.remoteRef(t, local, "shop", "refs/heads/steady"); got != steady {
		t.Fatalf("the branch moved: %s, was %s", got, steady)
	}
	w.must(t, local, "", "checkout", "-q", "main")

	// A tag that no rule lets be forced stays where it is: Git's own check of fast-forward is for branches only, so this is held by name.
	w.makeRule(t, "shop", `{"pattern":"refs/tags/pinned-*","allow_delete":true,"allow_direct":true}`)
	w.must(t, local, "", "tag", "pinned-1")
	w.must(t, local, w.owner.Text, "push", "-q", remote, "refs/tags/pinned-1")
	pinned := w.remoteRef(t, local, "shop", "refs/tags/pinned-1")
	w.commitMore(t, local, "third\n")
	w.must(t, local, "", "tag", "-f", "pinned-1")
	if out, err = w.git(t, local, w.owner.Text, "push", "--force", remote, "refs/tags/pinned-1"); err == nil || !strings.Contains(out, "may not be forced") {
		t.Fatalf("the forced update of a tag the rule pins: %v\n%s", err, out)
	}
	if got := w.remoteRef(t, local, "shop", "refs/tags/pinned-1"); got != pinned {
		t.Fatalf("the pinned tag moved: %s, was %s", got, pinned)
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
	w.auditEntries(t, "git.ref_rule_created", 6) // the default rule, and the five made here
	// Each refusal of a rule (the default branch's deletion is the storage's own, before the rules) is on the trail, as the act of the token that pushed, with the rule that refused and what it forbade.
	refused := w.auditEntries(t, "git.push_refused", 6)
	if len(refused) != 6 {
		t.Fatalf("the refused pushes on the trail: %d, want 6", len(refused))
	}
	for _, e := range refused {
		if e.Outcome != "denied" || e.Actor.Via != "token" || e.Actor.Token == nil || *e.Actor.Token != w.owner.ID {
			t.Errorf("a refused push on the trail: %+v", e)
		}
	}
}
