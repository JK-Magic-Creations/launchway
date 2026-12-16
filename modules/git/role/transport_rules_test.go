package role

import (
	"strings"
	"testing"

	"github.com/google/uuid"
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

// seed puts the work's first commit on the repository's disk, as a push of the person who runs the server would. The transport
// refuses every write to a public repository without a sign-in, so the tests that read anonymously seed through the path.
func seed(t *testing.T, h *harness, org, repo uuid.UUID, c *client, work string) {
	t.Helper()
	bare, err := h.storage.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	c.must(work, "push", "--quiet", bare, "main")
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

func TestAnonymousCloneOfAPublicRepositoryIsServedAndAPrivateAndAMissingOneAreAnsweredAlike(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Authorizer = PublicOnly(c.Storage) })
	org, repo, private, missing := newID(t), newID(t), newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	h.repository(org, private, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "README", "hello\n", "first")
	seed(t, h, org, repo, alice, work)
	if err := h.storage.SetPublic(org, repo, true); err != nil {
		t.Fatal(err)
	}

	anon := h.client("")
	anon.must(t.TempDir(), "clone", "--quiet", h.url(org, repo), "copy")

	probe := func(r uuid.UUID) (int, string) {
		status, _, body := h.raw(t, "GET", h.url(org, r)+"/info/refs?service=git-upload-pack", nil, nil)
		return status, body
	}
	privStatus, privBody := probe(private)
	missStatus, missBody := probe(missing)
	if privStatus != 401 || privStatus != missStatus || privBody != missBody {
		t.Fatalf("a private repository answers %d %q and a missing one %d %q", privStatus, privBody, missStatus, missBody)
	}
	if _, err := anon.run(t.TempDir(), "clone", "--quiet", h.url(org, private), "x"); err == nil {
		t.Fatal("an anonymous clone of a private repository succeeded")
	}
}

func TestAnonymousPushIsRefusedWhateverTheRepositoryAndAsksForASignIn(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Authorizer = PublicOnly(c.Storage) })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	if err := h.storage.SetPublic(org, repo, true); err != nil {
		t.Fatal(err)
	}
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "README", "hello\n", "first")
	if _, err := alice.run(work, "push", "--quiet", "origin", "main"); err == nil {
		t.Fatal("a push to a public repository without a sign-in was accepted")
	}
	status, _, body := h.raw(t, "POST", h.url(org, repo)+"/git-receive-pack", map[string]string{"Content-Type": "application/x-git-receive-pack-request"}, []byte("0000"))
	if status != 401 || !strings.Contains(body, "Authentication is required") {
		t.Fatalf("a write without a sign-in answered %d %q", status, body)
	}
	if len(h.rec.received()) != 0 {
		t.Fatal("a refused push was reported as received")
	}
}

func TestAPublicRepositoryTurnedPrivateIsRefusedAgainAndADeletedOneLosesItsProjection(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Authorizer = PublicOnly(c.Storage) })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "README", "hello\n", "first")
	seed(t, h, org, repo, alice, work)
	if err := h.storage.SetPublic(org, repo, true); err != nil {
		t.Fatal(err)
	}
	anon := h.client("")
	anon.must(t.TempDir(), "clone", "--quiet", h.url(org, repo), "one")
	if err := h.storage.SetPublic(org, repo, false); err != nil {
		t.Fatal(err)
	}
	if _, err := anon.run(t.TempDir(), "clone", "--quiet", h.url(org, repo), "two"); err == nil {
		t.Fatal("the clone of a repository that is no longer public succeeded")
	}
	if err := h.storage.SetPublic(org, repo, true); err != nil {
		t.Fatal(err)
	}
	if err := h.storage.Delete(t.Context(), org, repo); err != nil {
		t.Fatal(err)
	}
	if public, err := h.storage.Public(org, repo); err != nil || public {
		t.Fatalf("a deleted repository is still public: %v %v", public, err)
	}
}

func TestAProjectionThatHoldsMoreThanThePublicMarkIsNotPublic(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{})
	if err := h.storage.SetPublic(org, repo, true); err != nil {
		t.Fatal(err)
	}
	if err := h.storage.dirs.WriteFile(visibilityPath(org, repo), []byte("public\nand more\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if public, err := h.storage.Public(org, repo); err != nil || public {
		t.Fatalf("a projection with more than the mark is public: %v %v", public, err)
	}
}
