package role

import (
	"strings"
	"testing"
)

// atomicIsRefusedWhole pushes atomically with refs of the server's, the name of the namespace among them, sees nothing move, and
// gives the refs of the server's it tried.
func atomicIsRefusedWhole(t *testing.T, alice *client, work string) []string {
	t.Helper()
	own := []string{"main:refs/launchway/pulls/1/merge", "main:refs/launchway/x"}
	out, err := alice.run(work, append([]string{"push", "--atomic", "origin", "main"}, own...)...)
	if err == nil || !strings.Contains(out, "all or nothing") {
		t.Fatalf("an atomic push with a ref of the server's: %v\n%s", err, out)
	}
	if refs := alice.must(work, "ls-remote", "origin"); strings.Contains(refs, "refs/") {
		t.Fatalf("a refused atomic push moved a ref:\n%s", refs)
	}
	// The name of the namespace itself is the server's too.
	out, err = alice.run(work, "push", "--atomic", "origin", "main", "main:refs/launchway")
	if refs := alice.must(work, "ls-remote", "origin"); err == nil || !strings.Contains(out, "all or nothing") || strings.Contains(refs, "refs/") {
		t.Fatalf("an atomic push that names the namespace: %v\n%s\n%s", err, out, refs)
	}
	return own
}

// A push writes any name under refs/ but the server's own: each ref of the server's is refused by itself, the rest of the push follows
// as Git does it, an atomic push that names one moves nothing, and none is deleted.
func TestAPushWritesEveryNameButTheServersOwn(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "a")
	own := atomicIsRefusedWhole(t, alice, work)
	theirs := []string{"refs/heads/main", "refs/tags/v1", "refs/notes/x", "refs/pull/1/head", "refs/changes/01/1/1", "refs/imported/x", "refs/custom/foo"}
	args := []string{"push", "origin"}
	for _, ref := range theirs {
		args = append(args, "main:"+ref)
	}
	out, err := alice.run(work, append(args, own...)...)
	if err == nil || strings.Count(out, "[remote rejected]") != len(own) || !strings.Contains(out, "is the server's own") {
		t.Errorf("the push: %v\n%s", err, out)
	}
	wantRefs(t, alice.must(work, "ls-remote", "origin"), theirs)
	got := h.rec.received()
	if len(got) != 1 || len(got[0].Updates) != len(theirs) {
		t.Errorf("the pushes told of: %+v", got)
	}
	// One that the server wrote itself is not deleted by a push.
	path, err := h.storage.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	alice.must(path, "update-ref", "refs/launchway/pulls/1/merge", "refs/heads/main")
	if out, err = alice.run(work, "push", "origin", ":refs/launchway/pulls/1/merge"); err == nil {
		t.Errorf("a ref of the server's was deleted:\n%s", out)
	}
	if refs := alice.must(work, "ls-remote", "origin"); !strings.Contains(refs, "refs/launchway/pulls/1/merge") {
		t.Errorf("the server's ref is gone:\n%s", refs)
	}
}

// wantRefs holds a listing to every name a pusher wrote and none of the server's.
func wantRefs(t *testing.T, refs string, want []string) {
	t.Helper()
	for _, ref := range want {
		if !strings.Contains(refs, ref) {
			t.Errorf("%s was not written:\n%s", ref, refs)
		}
	}
	if strings.Contains(refs, "refs/launchway") {
		t.Errorf("a ref of the server's was written:\n%s", refs)
	}
}
