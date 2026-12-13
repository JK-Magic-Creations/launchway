package export_test

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
	"github.com/jk-magic-creations/launchway-kernel/tools/judge/export"
)

// git runs git in dir for a fixture, with no configuration of the machine's.
func git(t *testing.T, dir string, args ...string) string {
	t.Helper()
	testlib.NeedTool(t, "git")
	res, err := proc.Run(t.Context(), proc.Command{
		Program: "git", Timeout: proc.MaxTimeout, Args: append([]string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...), Dir: dir,
		Env: []string{"PATH=/usr/local/bin:/usr/bin:/bin", "HOME=" + t.TempDir(), "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1", "GIT_TERMINAL_PROMPT=0"},
	})
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, res.Stderr)
	}
	return strings.TrimSpace(string(res.Stdout))
}

// repo is a fixture repository with main and a branch change checked out.
func repo(t *testing.T) string {
	t.Helper()
	dir := testlib.WriteTree(t, map[string]string{"app.txt": "one\n", "scripts/a.sh": "echo a\n"})
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "base")
	git(t, dir, "checkout", "-q", "-b", "change")
	return dir
}

func commit(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for name, body := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "change")
}

func gitter(t *testing.T) export.Git {
	t.Helper()
	return export.Git{Home: t.TempDir()}
}

// historyCase is a history Check must refuse: prepare changes a fixture repository and returns the checkout to judge.
type historyCase struct {
	name    string
	prepare func(t *testing.T, dir string) string
	ref     string
	want    error
}

func untrusted() []historyCase {
	return []historyCase{
		{"a base that is not main", func(_ *testing.T, dir string) string { return dir }, "refs/heads/change", export.ErrBaseRef},
		{"a base that is not there", func(_ *testing.T, dir string) string { return dir }, "refs/remotes/origin/main", export.ErrNoBase},
		{"uncommitted changes", func(t *testing.T, dir string) string {
			if err := os.WriteFile(filepath.Join(dir, "app.txt"), []byte("dirty\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			return dir
		}, "refs/heads/main", export.ErrUncommitted},
		{"a branch forked before main moved", func(t *testing.T, dir string) string {
			git(t, dir, "checkout", "-q", "main")
			commit(t, dir, map[string]string{"app.txt": "main moved\n"})
			git(t, dir, "checkout", "-q", "change")
			return dir
		}, "refs/heads/main", export.ErrNotAncestor},
		{"a replace ref", func(t *testing.T, dir string) string {
			commit(t, dir, map[string]string{"app.txt": "two\n"})
			git(t, dir, "replace", "HEAD", "main")
			return dir
		}, "refs/heads/main", export.ErrReplace},
		{"a grafts file", func(t *testing.T, dir string) string {
			if err := os.WriteFile(filepath.Join(dir, ".git", "info", "grafts"), []byte("\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			return dir
		}, "refs/heads/main", export.ErrGrafts},
		{"a shallow clone", func(t *testing.T, dir string) string {
			commit(t, dir, map[string]string{"app.txt": "two\n"})
			clone := filepath.Join(t.TempDir(), "clone")
			git(t, dir, "clone", "-q", "--depth=1", "--no-local", "file://"+dir, clone)
			git(t, clone, "fetch", "-q", "--depth=1", "origin", "main:refs/heads/main")
			return clone
		}, "refs/heads/main", export.ErrShallow},
	}
}

func TestCheckRefusesAHistoryItCannotTrust(t *testing.T) {
	for _, c := range untrusted() {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := c.prepare(t, repo(t))
			_, _, err := export.Source{Git: gitter(t), Dir: dir}.Check(t.Context(), c.ref, false)
			if !errors.Is(err, c.want) {
				t.Fatalf("got %v, want %v", err, c.want)
			}
		})
	}
	t.Run("a history it can trust", func(t *testing.T) {
		dir := repo(t)
		commit(t, dir, map[string]string{"app.txt": "two\n"})
		base, head, err := export.Source{Git: gitter(t), Dir: filepath.Join(dir, "scripts")}.Check(t.Context(), "refs/heads/main", false)
		if err != nil || base != git(t, dir, "rev-parse", "main") || head != git(t, dir, "rev-parse", "HEAD") {
			t.Fatalf("got %s %s %v", base, head, err)
		}
	})
	t.Run("the probe takes the merge base and allows what is uncommitted", func(t *testing.T) {
		dir := repo(t)
		fork := git(t, dir, "rev-parse", "main")
		git(t, dir, "checkout", "-q", "main")
		commit(t, dir, map[string]string{"app.txt": "main moved\n"})
		git(t, dir, "checkout", "-q", "change")
		if err := os.WriteFile(filepath.Join(dir, "app.txt"), []byte("dirty\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		base, _, err := export.Source{Git: gitter(t), Dir: dir}.Check(t.Context(), "refs/heads/main", true)
		if err != nil || base != fork {
			t.Fatalf("got %s %v, want %s", base, err, fork)
		}
	})
}

// open makes the judge's repository from a fixture whose change adds files that attributes would convert or hide.
func open(t *testing.T) (*export.Repo, string, string, string) {
	t.Helper()
	dir := repo(t)
	commit(t, dir, map[string]string{
		".gitattributes": "* text eol=crlf\nscripts/ export-ignore\n*.txt filter=x\n",
		"app.txt":        "two\nlines\n",
		"blob.dat":       "a\x00b\n",
	})
	script := filepath.Join(dir, "scripts", "a.sh")
	info, err := os.Stat(script)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Chmod(script, info.Mode().Perm()|0o100); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "add", "-A")
	git(t, dir, "commit", "-q", "-m", "mode")
	g := gitter(t)
	src := export.Source{Git: g, Dir: dir}
	base, head, err := src.Check(t.Context(), "refs/heads/main", false)
	if err != nil {
		t.Fatal(err)
	}
	r, err := export.Open(t.Context(), src, t.TempDir(), base, head)
	if err != nil {
		t.Fatal(err)
	}
	return r, dir, base, head
}

func TestOpenCopiesTheHistoryAndNeverReadsTheSourceAgain(t *testing.T) {
	r, dir, base, head := open(t)
	if err := os.RemoveAll(dir); err != nil {
		t.Fatal(err)
	}
	entries, err := r.Tree(t.Context(), head)
	if err != nil {
		t.Fatal(err)
	}
	paths := make([]string, 0, len(entries))
	for _, e := range entries {
		paths = append(paths, e.Path)
	}
	if !slices.Equal(paths, []string{".gitattributes", "app.txt", "blob.dat", "scripts/a.sh"}) {
		t.Fatalf("paths %q", paths)
	}
	if e := entries[3]; e.Mode != export.Executable || e.Type != "blob" || len(e.Object) != 40 {
		t.Fatalf("entry %+v", e)
	}
	text, ok, err := r.Show(t.Context(), base, "app.txt")
	if err != nil || !ok || string(text) != "one\n" {
		t.Fatalf("show: %q %v %v", text, ok, err)
	}
	if blob, err := r.Blob(t.Context(), entries[1].Object); err != nil || string(blob) != "two\nlines\n" {
		t.Fatalf("blob: %q %v", blob, err)
	}
	if _, ok, err := r.Show(t.Context(), base, "blob.dat"); err != nil || ok {
		t.Fatalf("a missing file: %v %v", ok, err)
	}
}

func TestExportWritesGitObjectsWithNoConversion(t *testing.T) {
	r, _, base, head := open(t)
	entries, err := r.Tree(t.Context(), head)
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(t.TempDir(), "tree")
	if err = r.Export(t.Context(), dir, entries, &export.History{Base: base, Head: head, Objects: r.Objects()}); err != nil {
		t.Fatal(err)
	}
	checkContent(t, dir)
	if info, err := os.Stat(filepath.Join(dir, "scripts", "a.sh")); err != nil || info.Mode()&0o100 == 0 {
		t.Errorf("the mode was not kept: %v %v", info, err)
	}
	if got := git(t, dir, "rev-parse", "HEAD", "main"); got != head+"\n"+base {
		t.Errorf("the history of the export: %q", got)
	}
	if got := git(t, dir, "ls-tree", "-r", "--name-only", head); !strings.Contains(got, "blob.dat") {
		t.Errorf("the objects are not readable: %q", got)
	}
	if err := r.Export(t.Context(), dir, entries, nil); !errors.Is(err, export.ErrExists) {
		t.Errorf("an export into a directory that exists: %v", err)
	}
	plain := filepath.Join(t.TempDir(), "plain")
	if err := r.Export(t.Context(), plain, entries[:1], nil); err != nil {
		t.Fatal(err)
	}
	if names, err := os.ReadDir(plain); err != nil || len(names) != 1 || names[0].Name() != ".gitattributes" {
		t.Errorf("a plain export holds more than its entries: %v %v", names, err)
	}
}

// checkContent checks that an export holds the bytes of the Git objects.
func checkContent(t *testing.T, dir string) {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	}()
	for name, want := range map[string]string{"app.txt": "two\nlines\n", "blob.dat": "a\x00b\n", "scripts/a.sh": "echo a\n"} {
		got, err := root.ReadFile(name)
		if err != nil || !bytes.Equal(got, []byte(want)) {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}

func TestDiffShowsEveryChangeOfThePaths(t *testing.T) {
	r, _, base, head := open(t)
	diff, err := r.Diff(t.Context(), base, head, []string{"app.txt", ".gitattributes", "scripts/"})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"+two", "+* text eol=crlf", "old mode 100644", "new mode 100755"} {
		if !strings.Contains(string(diff), want) {
			t.Errorf("the diff lacks %q:\n%s", want, diff)
		}
	}
	if strings.Contains(string(diff), "blob.dat") {
		t.Errorf("the diff holds a path it was not given:\n%s", diff)
	}
}

func TestWorkingTreeOfTheProbe(t *testing.T) {
	dir := repo(t)
	if err := os.WriteFile(filepath.Join(dir, "scripts", "new.sh"), []byte("x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	src := export.Source{Git: gitter(t), Dir: dir}
	tree, err := src.WorkingTree(t.Context(), "HEAD", filepath.Join(t.TempDir(), "index"))
	if err != nil {
		t.Fatal(err)
	}
	entries, err := src.Tree(t.Context(), tree)
	if err != nil || !slices.ContainsFunc(entries, func(e export.Entry) bool { return e.Path == "scripts/new.sh" }) {
		t.Fatalf("the untracked file is not in the tree: %v %v", entries, err)
	}
}

// A file of a revision is read from the source and from the judge's repository; a missing one is no error, and a
// failing git command names itself and what git printed.
func TestReadingFilesAndObjects(t *testing.T) {
	r, dir, base, head := open(t)
	src := export.Source{Git: gitter(t), Dir: dir}
	if text, ok, err := src.Show(t.Context(), head, "app.txt"); err != nil || !ok || string(text) != "two\nlines\n" {
		t.Fatalf("source show: %q %v %v", text, ok, err)
	}
	if _, ok, err := src.Show(t.Context(), base, "missing.txt"); err != nil || ok {
		t.Fatalf("source show of a missing file: %v %v", ok, err)
	}
	if id, ok, err := r.Object(t.Context(), head, "scripts"); err != nil || !ok || len(id) != 40 {
		t.Fatalf("object: %q %v %v", id, ok, err)
	}
	if _, ok, err := r.Object(t.Context(), head, "missing"); err != nil || ok {
		t.Fatalf("object of a missing path: %v %v", ok, err)
	}
}

// A failing git command names itself and what git printed; a directory that is no repository does not open.
func TestAFailingGitCommand(t *testing.T) {
	r, _, base, head := open(t)
	_, err := r.Tree(t.Context(), "no-such-revision")
	var gitErr *export.GitError
	if !errors.As(err, &gitErr) || errors.Unwrap(gitErr) == nil || !slices.Contains(gitErr.Args, "ls-tree") || gitErr.Stderr == "" {
		t.Fatalf("a failing git command: %v", err)
	}
	if _, err := export.Open(t.Context(), export.Source{Git: gitter(t), Dir: t.TempDir()}, t.TempDir(), base, head); err == nil {
		t.Fatal("a directory that is no repository opened")
	}
}

// A repository is known by the root commits of a revision's history: the one commit with no parent here, whichever
// revision of it is asked about.
func TestRootsAreTheCommitsWithNoParent(t *testing.T) {
	r, dir, base, head := open(t)
	want := strings.TrimSpace(git(t, dir, "rev-list", "--max-parents=0", "HEAD"))
	for _, rev := range []string{base, head} {
		roots, err := r.Roots(t.Context(), rev)
		if err != nil || !slices.Equal(roots, []string{want}) {
			t.Fatalf("roots of %s: %q %v, want %q", rev, roots, err, want)
		}
	}
	if _, err := r.Roots(t.Context(), "refs/heads/none"); err == nil {
		t.Fatal("the roots of a revision that is not there")
	}
}
