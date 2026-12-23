package role

import (
	"strings"
	"testing"
)

// A push writes branches, tags and notes and nothing else: every other name is refused on its own, the rest of the push follows as Git does it,
// and an atomic push with one such name moves nothing.
func TestAPushWritesBranchesTagsAndNotesAndNothingElse(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "a")
	others := []string{"main:refs/pull/1/head", "main:refs/imported/x", "main:refs/foo"}
	if out, err := alice.run(work, append([]string{"push", "--atomic", "origin", "main"}, others...)...); err == nil || !strings.Contains(out, "all or nothing") {
		t.Fatalf("an atomic push with other names was taken:\n%s", out)
	}
	if refs := alice.must(work, "ls-remote", "origin"); strings.Contains(refs, "refs/") {
		t.Fatalf("a refused atomic push moved a ref:\n%s", refs)
	}
	out, err := alice.run(work, append([]string{"push", "origin", "main", "main:refs/tags/v1", "main:refs/notes/x"}, others...)...)
	if err == nil || strings.Count(out, "[remote rejected]") != len(others) {
		t.Errorf("the push: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Only refs/heads/, refs/tags/ and refs/notes/ can be pushed here") {
		t.Errorf("the refusal does not name what is taken:\n%s", out)
	}
	refs := alice.must(work, "ls-remote", "origin")
	for _, want := range []string{"refs/heads/main", "refs/tags/v1", "refs/notes/x"} {
		if !strings.Contains(refs, want) {
			t.Errorf("%s was not written:\n%s", want, refs)
		}
	}
	for _, not := range []string{"refs/pull", "refs/imported", "refs/foo"} {
		if strings.Contains(refs, not) {
			t.Errorf("%s was written:\n%s", not, refs)
		}
	}
	got := h.rec.received()
	if len(got) != 1 || len(got[0].Updates) != 3 {
		t.Errorf("the pushes told of: %+v", got)
	}
}
