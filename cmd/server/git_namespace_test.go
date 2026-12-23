package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Over SSH too a push writes branches, tags and notes and nothing else.
func TestOverSSHAPushWritesOnlyBranchesTagsAndNotes(t *testing.T) {
	w := startSSHWorld(t)
	w.waitRepository()
	dir := filepath.Join(t.TempDir(), "work")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	remote := w.url("acme/payments.git")
	for _, args := range [][]string{{"init"}, {"commit", "--allow-empty", "-m", "first"}} {
		if out, err := w.git(dir, w.keyFile, args...); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	out, err := w.git(dir, w.keyFile, "push", remote, "HEAD:refs/heads/main", "HEAD:refs/notes/x", "HEAD:refs/pull/1/head")
	if err == nil || !strings.Contains(out, "[remote rejected]") || !strings.Contains(out, "can be pushed here") {
		t.Errorf("the push of a ref that is neither: %v\n%s", err, out)
	}
	out, err = w.git(dir, w.keyFile, "push", "--atomic", remote, "HEAD:refs/heads/other", "HEAD:refs/pull/1/head")
	if err == nil || !strings.Contains(out, "all or nothing") {
		t.Errorf("an atomic push with a name nobody may push: %v\n%s", err, out)
	}
	refs, err := w.git(dir, w.keyFile, "ls-remote", remote)
	if err != nil || !strings.Contains(refs, "refs/heads/main") || !strings.Contains(refs, "refs/notes/x") || strings.Contains(refs, "refs/pull") || strings.Contains(refs, "refs/heads/other") {
		t.Errorf("the refs: %v %q", err, refs)
	}
}
