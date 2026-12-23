package main

import (
	"context"
	"errors"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces/cli"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces/cli/gitimport"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

// streamedGit runs Git for the import. The server names its clone address at publicGitURL, which nothing answers in a test, so what
// Git is given for it goes to the Git listener instead.
type streamedGit struct{ listener string }

func (g streamedGit) Run(ctx context.Context, c gitimport.Command) error {
	to := strings.NewReplacer(publicGitURL, "http://"+g.listener)
	args, env := slices.Clone(c.Args), slices.Clone(c.Env)
	for i := range args {
		args[i] = to.Replace(args[i])
	}
	for i := range env {
		env[i] = to.Replace(env[i])
	}
	res, err := proc.Run(ctx, proc.Command{Program: "git", Args: args, Env: env, Timeout: min(c.Timeout, proc.MaxTimeout)})
	_, oerr := c.Stdout.Write(res.Stdout)
	_, serr := c.Stderr.Write(res.Stderr)
	return errors.Join(err, oerr, serr)
}

// importSource is a repository of another host: a default branch of its own, a second branch, an annotated tag, a note, a ref of
// its host's own, a ref a Launchway server wrote and a branch that stores large files.
func importSource(t *testing.T, w *gitTokenWorld) string {
	t.Helper()
	source, head := w.local(t)
	git := func(args ...string) { w.must(t, source, "", args...) }
	git("branch", "-M", "trunk")
	git("symbolic-ref", "HEAD", "refs/heads/trunk")
	git("branch", "topic")
	git("tag", "-a", "-m", "The first", "v1")
	git("notes", "add", "-m", "reviewed", head)
	git("update-ref", "refs/pull/1/head", head)
	git("update-ref", "refs/launchway/pull/1/merge", head)
	if err := os.WriteFile(filepath.Join(source, ".gitattributes"), []byte("*.bin filter=lfs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", ".gitattributes")
	git("commit", "-q", "-m", "large files")
	return source
}

// signedInCLI signs the command line in at the API's address and returns a function that runs it, which checks that the token is
// never printed.
func signedInCLI(t *testing.T, w *gitTokenWorld) func(args ...string) (int, string) {
	t.Helper()
	home, config, cache := t.TempDir(), t.TempDir(), t.TempDir()
	env := func(name string) (string, bool) {
		switch name {
		case "HOME":
			return home, true
		case "PATH":
			return os.Getenv("PATH"), true
		}
		return "", false
	}
	run := func(stdin string, args ...string) (int, string) {
		t.Helper()
		var out strings.Builder
		code := cli.Run(t.Context(), cli.Env{
			Stdin: strings.NewReader(stdin), Stdout: &out, Stderr: &out, ConfigDir: config, CacheDir: cache, Version: "test",
			Local: []cli.Local{gitimport.Local(streamedGit{listener: w.addr}, env)},
		}, args)
		if strings.Contains(out.String(), w.owner.Text) {
			t.Errorf("%v printed the token", args)
		}
		return code, out.String()
	}
	if code, out := run(w.owner.Text+"\n", "auth", "login", "--server", w.base, "--org", "acme", "--token-stdin", "--allow-http"); code != 0 {
		t.Fatalf("login: %d %s", code, out)
	}
	return func(args ...string) (int, string) { return run("", args...) }
}

// "launchway git import" brings a repository over with the person's own Git: the same refs with the same ids and
// the same default branch, and it says what it did not carry.
func TestARepositoryIsImportedFromThisMachine(t *testing.T) {
	w := newGitTokenWorld(t)
	source := importSource(t, w)
	run := signedInCLI(t, w)
	code, out := run("git", "import", source, "payments", "--allow-http")
	if code != 0 {
		t.Fatalf("import: %d %s", code, out)
	}
	for _, said := range []string{"5 refs", "refs/launchway/pull/1/merge", "Git LFS", "Default branch: trunk"} {
		if !strings.Contains(out, said) {
			t.Errorf("it did not say %q: %s", said, out)
		}
	}
	wanted := w.must(t, source, "", "for-each-ref", "--format=%(objectname)\t%(refname)", "refs/heads", "refs/notes", "refs/pull", "refs/tags")
	got := w.must(t, source, w.owner.Text, "ls-remote", "--refs", w.url("acme", "payments"))
	if strings.TrimSpace(got) != strings.TrimSpace(wanted) {
		t.Errorf("the refs there:\n%s\nwant:\n%s", got, wanted)
	}
	if status, repo := w.api(t, http.MethodGet, "/repositories/payments", ""); status != http.StatusOK || repo["default_branch"] != "trunk" {
		t.Errorf("the repository: %d %v", status, repo)
	}
}

// An import can be run again, it never writes over a ref, it makes nothing for a source that cannot be read, and it refuses an
// address that carries a secret or reads as an option.
func TestAnImportWritesOverNothingAndRefusesWhatItShould(t *testing.T) {
	w := newGitTokenWorld(t)
	source := importSource(t, w)
	run := signedInCLI(t, w)
	for range 2 {
		if code, out := run("git", "import", source, "payments", "--allow-http"); code != 0 {
			t.Fatalf("import: %d %s", code, out)
		}
	}
	w.must(t, source, "", "checkout", "-q", "topic")
	w.must(t, source, "", "commit", "-q", "--allow-empty", "-m", "moved on")
	if code, out := run("git", "import", source, "payments", "--allow-http"); code != 0 {
		t.Errorf("once the source moved on: %d %s", code, out)
	}
	w.must(t, source, "", "commit", "-q", "--amend", "--allow-empty", "-m", "rewritten")
	if code, out := run("git", "import", source, "payments", "--allow-http"); code != cli.ExitRefused || !strings.Contains(out, "refs/heads/topic") {
		t.Errorf("over a repository that differs: %d %s", code, out)
	}
	for _, refused := range []string{"https://token@example.invalid/a.git", "ssh://me:secret@example.invalid/a.git", "--upload-pack=x"} {
		if code, out := run("git", "import", "--allow-http", "--", refused, "payments"); code != cli.ExitUsage {
			t.Errorf("%s: %d %s", refused, code, out)
		}
	}
	if code, out := run("git", "import", filepath.Join(source, "nothing"), "other", "--allow-http"); code != cli.ExitFailure || !strings.Contains(out, "nothing was made") {
		t.Errorf("a source that is not there: %d %s", code, out)
	}
	if status, _ := w.api(t, http.MethodGet, "/repositories/other", ""); status != http.StatusNotFound {
		t.Errorf("a repository was made for a source that is not there: %d", status)
	}
}
