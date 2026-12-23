package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Over SSH too a push writes every name but the server's own.
func TestOverSSHAPushWritesEveryNameButTheServersOwn(t *testing.T) {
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
	out, err := w.git(dir, w.keyFile, "push", remote, "HEAD:refs/heads/main", "HEAD:refs/pull/1/head", "HEAD:refs/launchway/x")
	if err == nil || !strings.Contains(out, "[remote rejected]") || !strings.Contains(out, "is the server's own") {
		t.Errorf("the push of a ref of the server's: %v\n%s", err, out)
	}
	out, err = w.git(dir, w.keyFile, "push", "--atomic", remote, "HEAD:refs/heads/other", "HEAD:refs/launchway/y")
	if err == nil || !strings.Contains(out, "all or nothing") {
		t.Errorf("an atomic push with a ref of the server's: %v\n%s", err, out)
	}
	refs, err := w.git(dir, w.keyFile, "ls-remote", remote)
	if err != nil || !strings.Contains(refs, "refs/heads/main") || !strings.Contains(refs, "refs/pull/1/head") || strings.Contains(refs, "refs/launchway") || strings.Contains(refs, "refs/heads/other") {
		t.Errorf("the refs: %v %q", err, refs)
	}
}
