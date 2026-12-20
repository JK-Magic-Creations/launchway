package role

import (
	"slices"
	"testing"
)

// A push that moves a ref from one commit to another is noticed with the paths the move changed; a ref the push made has no list, which
// the notice holds as unknown.
func TestAPushIsNoticedWithTheChangedPathsOfEachMovedRef(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "one", "one")
	alice.must(work, "push", "--quiet", "origin", "main")
	alice.commit(work, "b", "two", "two")
	alice.commit(work, "a", "three", "three")
	alice.must(work, "push", "--quiet", "origin", "main")
	notices := h.rec.received()
	if len(notices) != 2 {
		t.Fatalf("%d notices, want 2", len(notices))
	}
	if _, ok := notices[0].Changed["refs/heads/main"]; ok {
		t.Errorf("a ref the push made has a list of changed paths: %+v", notices[0].Changed)
	}
	got, ok := notices[1].Changed["refs/heads/main"]
	if !ok || !got.Known || !slices.Equal(got.Paths, []string{"a", "b"}) {
		t.Errorf("the changed paths of the second push: %+v", notices[1].Changed)
	}
}

// A move that changed more files than the server reads is told as unknown, never as the part it read.
func TestAMoveOfMoreFilesThanTheServerReadsHasUnknownPaths(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Limits.MaxChangedPaths = 1 })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "one", "one")
	alice.must(work, "push", "--quiet", "origin", "main")
	alice.commit(work, "b", "two", "two")
	alice.commit(work, "c", "three", "three")
	alice.must(work, "push", "--quiet", "origin", "main")
	notices := h.rec.received()
	if got, ok := notices[len(notices)-1].Changed["refs/heads/main"]; ok {
		t.Errorf("two files with a limit of one were told as %+v", got)
	}
}
