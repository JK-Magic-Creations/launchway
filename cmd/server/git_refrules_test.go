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

// wholeRule gives a rule the fields a test leaves out their old defaults, because the API takes none: a rule says all of what it does.
func wholeRule(body string) json.RawMessage {
	var m map[string]any
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		panic(err)
	}
	for _, name := range []string{"allow_delete", "allow_force", "allow_direct"} {
		if _, ok := m[name]; !ok {
			m[name] = false
		}
	}
	if _, ok := m["allow_create"]; !ok {
		m["allow_create"] = true
	}
	for _, name := range []string{"creators", "bypass"} {
		if _, ok := m[name]; !ok {
			m[name] = []string{}
		}
	}
	if _, ok := m["bypass_reason"]; !ok {
		m["bypass_reason"] = ""
	}
	out, err := json.Marshal(m)
	if err != nil {
		panic(err)
	}
	return out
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
	status, got := w.r.browse(w.session.cookies, "POST", path, wholeRule(body), "Idempotency-Key", uuid.NewString())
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

// tour is a clone of a repository the Owner pushes from, with the checks the tests of the rules make of what the server held or refused.
type tour struct {
	t             *testing.T
	w             *gitTokenWorld
	name          string
	local, remote string
}

// push pushes with the Owner's token and says what Git wrote and whether the push was taken.
func (o *tour) push(args ...string) (string, bool) {
	o.t.Helper()
	out, err := o.w.git(o.t, o.local, o.w.owner.Text, append([]string{"push"}, args...)...)
	return out, err == nil
}

// refused pushes and fails the test unless the push was refused with every one of the words.
func (o *tour) refused(what string, args []string, words ...string) {
	o.t.Helper()
	out, taken := o.push(args...)
	if taken {
		o.t.Fatalf("%s was taken: %s", what, out)
	}
	for _, word := range words {
		if !strings.Contains(out, word) {
			o.t.Fatalf("%s: the refusal does not say %q:\n%s", what, word, out)
		}
	}
}

// taken pushes and fails the test unless the push was taken.
func (o *tour) taken(args ...string) {
	o.t.Helper()
	if out, ok := o.push(append([]string{"-q"}, args...)...); !ok {
		o.t.Fatalf("a push %v was refused: %s", args, out)
	}
}

func (o *tour) git(args ...string) string {
	o.t.Helper()
	return o.w.must(o.t, o.local, "", args...)
}

// held is what the server holds for a ref.
func (o *tour) held(ref string) string { return o.w.remoteRef(o.t, o.local, o.name, ref) }

// stays fails the test unless the server holds for the ref what it held before.
func (o *tour) stays(ref, before string) {
	o.t.Helper()
	if got := o.held(ref); got != before {
		o.t.Fatalf("%s moved: %q, was %q", ref, got, before)
	}
}

// The rules of refs hold every push over the Git door, with a real Git client and a real token: the default branch cannot be deleted or
// forced from the day the repository is made; a rule of the repository refuses a direct push, a deletion or the making of the refs it
// covers, in words that name the ref and the rule, and a push that breaks a rule at one ref moves none of its refs; where no rule covers
// a ref a branch is not forced and a tag is not moved; a rule of the Organization covers every repository; a tag named like a protected
// branch is free of that branch's rule; the one a rule names as able to bypass it moves what it forbids, each use on the trail with the
// rule and the reason; and every push a rule refused is on the trail.
func TestTheRulesOfRefsHoldEveryPushOverTheGitDoor(t *testing.T) {
	w := newGitTokenWorld(t)
	w.repository(t, "shop", gitmodule.Private)
	local, _ := w.local(t)
	o := &tour{t: t, w: w, name: "shop", local: local, remote: w.url("acme", "shop")}
	o.taken(o.remote, "main")
	o.theDefaultBranch()
	o.rulesOfTheRepository()
	o.whereNoRuleCovers()
	o.rulesOfTheOrganizationAndOfForce()
	o.bypassAndTheTrail()
}

func (o *tour) theDefaultBranch() {
	o.w.commitMore(o.t, o.local, "second\n")
	o.taken(o.remote, "main")
	second := o.git("rev-parse", "HEAD")
	o.git("commit", "-q", "--amend", "-m", "rewritten")
	o.refused("a forced update of the default branch", []string{"--force", o.remote, "main"})
	if got := o.held("refs/heads/main"); !strings.HasPrefix(got, second) {
		o.t.Fatalf("the default branch moved: %s", got)
	}
	o.refused("the deletion of the default branch", []string{o.remote, ":main"}, "cannot be deleted")
}

// A rule of the repository, with no direct push to release branches and none making a tag named v*.
func (o *tour) rulesOfTheRepository() {
	o.w.makeRule(o.t, o.name, `{"pattern":"refs/heads/release/**","allow_direct":false}`)
	o.w.makeRule(o.t, o.name, `{"pattern":"refs/tags/v*","allow_create":false}`)
	o.refused("a push to a protected branch", []string{o.remote, "main:refs/heads/release/1"}, "refs/heads/release/1", "pushed to directly", "refs/heads/release/**")
	o.stays("refs/heads/release/1", "")
	// A push of many refs that breaks the rule at one moves none, and names only the one.
	out, taken := o.push(o.remote, "main:refs/heads/fine", "main:refs/heads/release/2")
	if taken || !strings.Contains(out, "refs/heads/release/2") || strings.Contains(out, "refs/heads/fine:") {
		o.t.Fatalf("a push of many refs with one that breaks a rule: taken %v\n%s", taken, out)
	}
	o.stays("refs/heads/fine", "")
	o.taken(o.remote, "main:refs/heads/fine")
	// A tag the rule forbids to make, and a tag named like a protected branch, which no rule of the branch covers.
	o.git("tag", "v1")
	o.refused("the making of a tag the rule forbids", []string{o.remote, "v1"}, "may not be made")
	o.git("tag", "release/1")
	o.taken(o.remote, "refs/tags/release/1")
}

// Where no rule covers a ref, a branch is not forced either, and a tag is not moved: a rule is the way to allow it.
func (o *tour) whereNoRuleCovers() {
	o.git("checkout", "-q", "-b", "side", "main~1")
	o.w.commitMore(o.t, o.local, "side\n")
	fine := o.held("refs/heads/fine")
	o.refused("a forced update of a branch no rule covers", []string{"--force", o.remote, "side:refs/heads/fine"})
	o.stays("refs/heads/fine", fine)
	o.git("tag", "loose")
	o.taken(o.remote, "refs/tags/loose")
	o.git("tag", "-f", "loose", "main")
	o.refused("the move of a tag no rule covers", []string{"--force", o.remote, "refs/tags/loose"}, "may not be forced", "no rule covers this tag")
	o.git("checkout", "-q", "main")
}

func (o *tour) rulesOfTheOrganizationAndOfForce() {
	// The Organization's rule covers every repository: the tags may not be deleted.
	o.w.makeRule(o.t, "", `{"pattern":"refs/tags/**","allow_force":true,"allow_direct":true}`)
	o.refused("the deletion of a tag the Organization protects", []string{o.remote, ":refs/tags/release/1"}, "the Organization")
	// A branch no rule lets be forced: the rule's answer is that Git runs with the refusal of non-fast-forward updates, so Git itself refuses.
	o.w.makeRule(o.t, o.name, `{"pattern":"refs/heads/steady","allow_delete":true,"allow_direct":true}`)
	o.taken(o.remote, "main:refs/heads/steady")
	steady := o.held("refs/heads/steady")
	o.git("checkout", "-q", "-b", "other", "main~1")
	o.w.commitMore(o.t, o.local, "diverged\n")
	o.refused("a forced update of a branch the rule keeps from being forced", []string{"--force", o.remote, "other:refs/heads/steady"})
	o.stays("refs/heads/steady", steady)
	o.git("checkout", "-q", "main")
	// A tag that no rule lets be forced stays where it is: Git's own check of fast-forward is for branches only, so this is held by name.
	o.w.makeRule(o.t, o.name, `{"pattern":"refs/tags/pinned-*","allow_delete":true,"allow_direct":true}`)
	o.git("tag", "pinned-1")
	o.taken(o.remote, "refs/tags/pinned-1")
	pinned := o.held("refs/tags/pinned-1")
	o.w.commitMore(o.t, o.local, "third\n")
	o.git("tag", "-f", "pinned-1")
	o.refused("the forced update of a tag the rule pins", []string{"--force", o.remote, "refs/tags/pinned-1"}, "may not be forced")
	o.stays("refs/tags/pinned-1", pinned)
}

// The one the rule names bypasses it, and the use is on the trail; so is each push a rule refused.
func (o *tour) bypassAndTheTrail() {
	w, t := o.w, o.t
	member, err := w.svc.SoleOwner(t.Context(), w.acme.Organization().ID())
	if err != nil {
		t.Fatal(err)
	}
	w.makeRule(t, o.name, fmt.Sprintf(`{"pattern":"refs/heads/frozen","allow_direct":false,"bypass":[%q],"bypass_reason":"the release manager"}`, member.String()))
	o.taken(o.remote, "main:refs/heads/frozen")
	used := w.auditEntries(t, "git.ref_rule_bypassed", 1)
	if len(used) != 1 {
		t.Fatalf("the uses of a bypass on the trail: %d", len(used))
	}
	// The ref was made and pushed to directly, which the rule forbade and which is known by name: that is what is recorded, and no force.
	if text := fmt.Sprint(used[0].Facts); !strings.Contains(text, "direct") || strings.Contains(text, "force") || !strings.Contains(text, "the release manager") {
		t.Errorf("the facts of the bypass: %s", text)
	}
	w.auditEntries(t, "git.ref_rule_created", 7) // the default rule, and the six made here
	// Each refusal of a rule (the default branch's deletion is the storage's own, before the rules) is on the trail, as the act of the token
	// that pushed, with the rule that refused and what it forbade.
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
