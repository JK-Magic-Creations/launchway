package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// A repository whose default branch has no commit while another branch holds the code says so, and names it, on every read.
func TestAReadOfADefaultBranchWithNoCommitsNamesTheBranchesThereAre(t *testing.T) {
	h := newPullHistory(t)
	base := h.commit("first", map[string]string{"README.md": "# payments\n"})
	h.branch("backup/laptop", base)
	h.commit("kept", map[string]string{"src/a.go": "package a\n"})
	w, id := diskRepository(t)
	refs, pack := h.pack("backup/laptop")
	importInto(t, w, id, "refs/heads/backup/laptop", refs, pack)
	const want = "main, the default branch, has no commits yet; the branches are backup/laptop."
	for _, path := range []string{"tree", "commits", "blob?path=README.md", "blame?path=README.md", "compare?head=backup/laptop"} {
		a := w.call(t, "acme", "GET", "/repositories/payments/"+path, "")
		if a.status != 404 || !strings.Contains(asText(a.body["detail"]), want) {
			t.Errorf("%s: %+v", path, a)
		}
	}
	a := w.call(t, "acme", "GET", "/repositories/payments/tree?ref=nope", "")
	if d := asText(a.body["detail"]); a.status != 404 || !strings.Contains(d, `"nope"; the default branch, main, has no commits yet; the branches are backup/laptop.`) {
		t.Errorf("a ref that is not there: %+v", a)
	}
}

// A repository with no branch at all says that nothing is there to read.
func TestAReadOfARepositoryWithNoBranchSaysSo(t *testing.T) {
	w, _ := diskRepository(t)
	a := w.call(t, "acme", "GET", "/repositories/payments/tree", "")
	if a.status != 404 || !strings.Contains(asText(a.body["detail"]), "this repository has no branch yet") {
		t.Errorf("an empty repository: %+v", a)
	}
}

// A ref that is not there is named, with the default branch and the branches that are.
func TestAReadOfARefThatIsNotThereNamesTheDefaultBranch(t *testing.T) {
	w, id := diskRepository(t)
	refs, pack, _, _ := workRepo(t)
	importInto(t, w, id, "refs/heads/main", refs, pack)
	a := w.call(t, "acme", "GET", "/repositories/payments/commits?ref=nope", "")
	if d := asText(a.body["detail"]); a.status != 404 || !strings.Contains(d, `"nope"; the default branch is main; the branches are feature, main.`) {
		t.Errorf("a ref that is not there: %+v", a)
	}
}

// diskRepository is the repository payments of Organization acme on a real disk, empty, read by the role's own Git.
func diskRepository(t *testing.T) (*diskWorld, uuid.UUID) {
	t.Helper()
	w := newDiskWorld(t, diskOptions{})
	id := w.create(t, "acme", "payments")
	if ok, failed := w.finished(t, 1); ok != 1 || failed != 0 {
		t.Fatalf("the jobs: %d succeeded, %d failed", ok, failed)
	}
	srv, err := role.NewServer(role.Config{Storage: w.storage, Authorizer: denyAll{}, Clock: gitDoorClock{}, Context: t.Context()})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.link.SetBrowser(srv); err != nil {
		t.Fatal(err)
	}
	return w, id
}

func importInto(t *testing.T, w *diskWorld, id uuid.UUID, head string, refs []role.ImportRef, pack []byte) {
	t.Helper()
	in := role.ImportInput{Refs: refs, Head: head, Pack: bytes.NewReader(pack)}
	if _, err := w.storage.Import(t.Context(), w.a.Organization().ID(), id, in); err != nil {
		t.Fatal(err)
	}
}
