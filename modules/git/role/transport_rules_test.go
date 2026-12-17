package role

import (
	"strings"
	"testing"
)

// refused says the push's report refused the ref by name.
func refused(p PushResult, ref string) bool {
	for _, u := range p.Refused {
		if u.Ref == ref {
			return true
		}
	}
	return false
}

// lastObservation is the observation of the last request the harness saw.
func lastObservation(t *testing.T, h *harness) Observation {
	t.Helper()
	seen := h.rec.observed()
	if len(seen) == 0 {
		t.Fatal("no request was observed")
	}
	return seen[len(seen)-1]
}

func TestAForcePushOfTheDefaultBranchIsRefusedInsideGitsReceive(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	first := alice.commit(work, "README", "one\n", "first")
	alice.must(work, "push", "--quiet", "origin", "main")

	// The amended commit has no parent: it does not descend from the one the default branch holds.
	alice.must(work, "commit", "--amend", "--quiet", "-m", "rewritten")
	if _, err := alice.run(work, "push", "--quiet", "--force", "origin", "main"); err == nil {
		t.Fatal("a force push to the default branch was accepted")
	}
	if seen := lastObservation(t, h); seen.Outcome != OutcomeRefsRefused || seen.Push != PushRefused {
		t.Fatalf("the refused force push was observed as %+v", seen)
	}
	if n := len(h.rec.received()); n != 1 {
		t.Fatalf("%d pushes were reported, want the first one only", n)
	}
	if refs := alice.must(work, "ls-remote", "origin", "refs/heads/main"); !strings.HasPrefix(refs, first) {
		t.Fatalf("the default branch moved: %s", refs)
	}
}

func TestAForcePushOfAnotherBranchIsAllowedWhileTheDefaultIsNotMoved(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "README", "one\n", "first")
	alice.must(work, "push", "--quiet", "origin", "main", "main:side")
	alice.must(work, "commit", "--amend", "--quiet", "-m", "rewritten")
	rewritten := strings.TrimSpace(alice.must(work, "rev-parse", "HEAD"))
	alice.must(work, "push", "--quiet", "--force", "origin", "HEAD:refs/heads/side")
	if refs := alice.must(work, "ls-remote", "origin", "refs/heads/side"); !strings.HasPrefix(refs, rewritten) {
		t.Fatalf("the force push to the other branch did not land: %s", refs)
	}
}

// A push that moves the default branch carries Git's refusal of every non-fast-forward update in it, so a non-fast-forward update
// of another branch in the same push is refused too. The transport documents that as a limit, and a user splits the push.
func TestAPushThatMovesTheDefaultBranchRefusesAForceOfAnotherBranchInTheSameBatch(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "README", "one\n", "first")
	alice.must(work, "push", "--quiet", "origin", "main", "main:side")
	bee := alice.commit(work, "README", "two\n", "second")
	alice.must(work, "push", "--quiet", "origin", "main", "HEAD:refs/heads/side")

	// cee rewrites side from a parent it does not share with bee: a force of side. dee moves main forward from bee.
	alice.must(work, "checkout", "--quiet", "-b", "rewrite", "HEAD~1")
	cee := alice.commit(work, "README", "three\n", "third")
	alice.must(work, "checkout", "--quiet", "-b", "tip", bee)
	dee := alice.commit(work, "README", "four\n", "fourth")

	if _, err := alice.run(work, "push", "--quiet", "--force", "origin", cee+":refs/heads/side", dee+":refs/heads/main"); err == nil {
		t.Fatal("the push with a force of side was accepted in full")
	}
	last := h.rec.received()[len(h.rec.received())-1]
	if !refused(last, "refs/heads/side") {
		t.Fatalf("the force of side was not refused in the push that moved main: %+v", last)
	}
	if refs := alice.must(work, "ls-remote", "origin", "refs/heads/side"); !strings.HasPrefix(refs, bee) {
		t.Fatalf("side moved: %s", refs)
	}
	if refs := alice.must(work, "ls-remote", "origin", "refs/heads/main"); !strings.HasPrefix(refs, dee) {
		t.Fatalf("main did not take its fast-forward: %s", refs)
	}
}

func TestTheDefaultBranchCannotBeDeletedByAPushAndOtherBranchesCan(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Gate = NewNameGate(c.Storage) })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "README", "one\n", "first")
	alice.must(work, "push", "--quiet", "origin", "main", "main:side")

	out, err := alice.run(work, "push", "origin", ":main")
	if err == nil || !strings.Contains(out, "default branch of this repository cannot be deleted") {
		t.Fatalf("the deletion of the default branch was not refused in words: %v\n%s", err, out)
	}
	if refs := alice.must(work, "ls-remote", "origin", "refs/heads/main"); refs == "" {
		t.Fatal("the default branch is gone")
	}
	alice.must(work, "push", "--quiet", "origin", ":side")
	if refs := alice.must(work, "ls-remote", "origin", "refs/heads/side"); refs != "" {
		t.Fatalf("a branch that is not the default was not deleted: %s", refs)
	}
}
