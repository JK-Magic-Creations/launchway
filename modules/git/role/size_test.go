package role

import (
	"crypto/rand"
	"strings"
	"testing"
)

// A repository that is at its size limit takes no more objects, and still takes the deletion of a branch.
func TestAFullRepositoryTakesNoMoreAndStillTakesADeletion(t *testing.T) {
	h := newHarness(t, func(c *Config) { c.Limits.MaxRepositoryBytes = 64 << 10 })
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "a")
	alice.must(work, "push", "--quiet", "origin", "main", "main:side")
	// Bytes that do not compress, more than the room that is left.
	big := make([]byte, 128<<10)
	if _, err := rand.Read(big); err != nil {
		t.Fatal(err)
	}
	alice.commit(work, "big", string(big), "big")
	if out, err := alice.run(work, "push", "origin", "main"); err == nil || !strings.Contains(out, "size") {
		t.Fatalf("a push past the room left was taken: %v\n%s", err, out)
	}
	h2 := h.storage
	path, err := h2.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	if err = h2.maintain(t.Context(), org, repo, 1, 1); err != nil {
		t.Fatal(err)
	}
	// Filled past the limit from inside, so that the next push meets the limit itself.
	alice.must(path, "fetch", "--quiet", work, "main:refs/heads/filled")
	if out, perr := alice.run(work, "push", "origin", "main:other"); perr == nil || !strings.Contains(out, "reached its size limit") {
		t.Fatalf("a push to a full repository: %v\n%s", perr, out)
	}
	alice.must(work, "push", "--quiet", "origin", ":side")
}
