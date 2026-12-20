package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// denyAll is the Authorizer of a Git server that serves no request of its own: the reads of these tests come through the API.
type denyAll struct{}

func (denyAll) Authorize(context.Context, role.Access) (role.Decision, error) {
	return role.Decision{Verdict: role.NotFound}, nil
}

// workRepo makes a work directory with two commits, one directory and a tag, runs git there and returns the pack and the refs for the
// import of its history.
func workRepo(t *testing.T) (refs []role.ImportRef, pack []byte, tip, first string) {
	t.Helper()
	bin := testlib.NeedTool(t, "git")
	dir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.CommandContext(t.Context(), "/bin/true")
		cmd.Path, cmd.Args = bin, append([]string{bin, "-c", "user.name=Ann", "-c", "user.email=ann@example.invalid", "-c", "init.defaultBranch=main"}, args...)
		cmd.Dir = dir
		cmd.Env = append(testlib.Env(dir), "HOME="+dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	write := func(name, body string) { writeFile(t, dir, name, body) }
	run("init", "--quiet")
	write("README.md", "# payments\n")
	write("src/a.go", "package a\n")
	run("add", "-A")
	run("commit", "--quiet", "-m", "first")
	first = run("rev-parse", "HEAD")
	run("tag", "v1")
	write("src/a.go", "package a\n\nfunc A() {}\n")
	run("add", "-A")
	run("commit", "--quiet", "-m", "second")
	tip = run("rev-parse", "HEAD")
	run("checkout", "--quiet", "-b", "feature")
	write("src/b.go", "package b\n")
	run("add", "-A")
	run("commit", "--quiet", "-m", "feature work")
	feature := run("rev-parse", "HEAD")
	cmd := exec.CommandContext(t.Context(), "/bin/true")
	cmd.Path, cmd.Args = bin, []string{bin, "pack-objects", "--revs", "--stdout"}
	cmd.Dir = dir
	cmd.Env = append(testlib.Env(dir), "HOME="+dir, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1")
	cmd.Stdin = strings.NewReader("refs/heads/main\nrefs/heads/feature\nrefs/tags/v1\n")
	var out bytes.Buffer
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	refs = []role.ImportRef{{Name: "refs/heads/main", ID: tip}, {Name: "refs/heads/feature", ID: feature}, {Name: "refs/tags/v1", ID: first}}
	return refs, out.Bytes(), tip, first
}

// The read operations through the whole server: a repository made through the API, its history brought onto the disk, and the routes read
// it with the role's own Git. Another Organization's repository of the same name holds nothing of it.
func TestTheReadsOfARepositoryOnDiskThroughTheAPI(t *testing.T) {
	w := newDiskWorld(t, diskOptions{})
	idA := w.create(t, "acme", "payments")
	w.create(t, "other", "payments")
	if ok, failed := w.finished(t, 2); ok != 2 || failed != 0 {
		t.Fatalf("the jobs: %d succeeded, %d failed", ok, failed)
	}
	srv, err := role.NewServer(role.Config{Storage: w.storage, Authorizer: denyAll{}, Clock: gitDoorClock{}, Context: t.Context()})
	if err != nil {
		t.Fatal(err)
	}
	if err = w.link.SetBrowser(srv); err != nil {
		t.Fatal(err)
	}
	refs, pack, tip, first := workRepo(t)
	if _, err = w.storage.Import(t.Context(), w.a.Organization().ID(), idA, role.ImportInput{Refs: refs, Head: "refs/heads/main", Pack: bytes.NewReader(pack)}); err != nil {
		t.Fatal(err)
	}
	branches := w.call(t, "acme", "GET", "/repositories/payments/refs", "")
	if branches.status != 200 || len(itemsOf(t, branches)) != 2 {
		t.Fatalf("the branches: %+v", branches)
	}
	main := object(t, itemsOf(t, branches)[1])
	if main["name"] != "main" || !isDefaultBranch(main["is_default"]) || object(t, main["tip"])["id"] != tip {
		t.Errorf("main: %v", main)
	}
	if feature := object(t, itemsOf(t, branches)[0]); feature["ahead"] != float64(1) || feature["behind"] != float64(0) {
		t.Errorf("feature: %v", feature)
	}
	readsOfTheHistory(t, w, tip, first)
	refusedAndSeparate(t, w)
}

// refusedAndSeparate checks that a path outside the repository is refused and that another Organization's repository of the same name is
// its own: no branch, no file of this one.
func refusedAndSeparate(t *testing.T, w *diskWorld) {
	t.Helper()
	if a := w.call(t, "acme", "GET", "/repositories/payments/blob?path=../x", ""); a.status != 422 {
		t.Errorf("a path outside the repository: %+v", a)
	}
	// Another Organization's repository of the same name is its own: no branch, no history of this one.
	other := w.call(t, "other", "GET", "/repositories/payments/refs", "")
	if other.status != 200 || len(itemsOf(t, other)) != 0 {
		t.Errorf("the other Organization's repository: %+v", other)
	}
	if a := w.call(t, "other", "GET", "/repositories/payments/blob?path=src/a.go", ""); a.status != 404 {
		t.Errorf("a file of another Organization's repository: %+v", a)
	}
}

// readsOfTheHistory reads the log (in two pages), the root of the tree, a file and a comparison of the repository of Organization acme.
func readsOfTheHistory(t *testing.T, w *diskWorld, tip, first string) {
	t.Helper()
	commits := w.call(t, "acme", "GET", "/repositories/payments/commits?limit=1", "")
	if commits.status != 200 || len(itemsOf(t, commits)) != 1 || commits.body["next_cursor"] == nil {
		t.Fatalf("the log: %+v", commits)
	}
	next := w.call(t, "acme", "GET", "/repositories/payments/commits?limit=1&cursor="+fmt.Sprint(commits.body["next_cursor"]), "")
	if next.status != 200 || object(t, itemsOf(t, next)[0])["id"] != first {
		t.Errorf("the second page: %+v", next)
	}
	tree := w.call(t, "acme", "GET", "/repositories/payments/tree?last_commits=true", "")
	if tree.status != 200 || len(itemsOf2(t, tree, "entries")) != 2 {
		t.Fatalf("the tree: %+v", tree)
	}
	blob := w.call(t, "acme", "GET", "/repositories/payments/blob?path=src/a.go", "")
	if blob.status != 200 || blob.body["content"] != "package a\n\nfunc A() {}\n" || blob.body["encoding"] != "utf8" {
		t.Errorf("the file: %+v", blob)
	}
	cmp := w.call(t, "acme", "GET", "/repositories/payments/compare?base=main&head=feature&path=src/b.go", "")
	if cmp.status != 200 || cmp.body["merge_base"] != tip || object(t, cmp.body["patch"])["text"] == nil {
		t.Errorf("the comparison: %+v", cmp)
	}
	refusedAndSeparate(t, w)
}

func itemsOf(t *testing.T, a diskAnswer) []any { return itemsOf2(t, a, "items") }

func itemsOf2(t *testing.T, a diskAnswer, key string) []any {
	t.Helper()
	list, ok := a.body[key].([]any)
	if !ok {
		t.Fatalf("no %s in %+v", key, a)
	}
	return list
}

func object(t *testing.T, v any) map[string]any {
	t.Helper()
	m, ok := v.(map[string]any)
	if !ok {
		t.Fatalf("not an object: %v", v)
	}
	return m
}

func isDefaultBranch(v any) bool { b, ok := v.(bool); return ok && b }

// writeFile writes a file under dir, with the directories it needs.
func writeFile(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}
