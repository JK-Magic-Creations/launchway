package gitimport

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api/faces/cli"
	"github.com/jk-magic-creations/launchway-kernel/kernel/proc"
)

type localGit struct{}

func (localGit) Run(ctx context.Context, c Command) error {
	res, err := proc.Run(ctx, proc.Command{Program: "git", Args: c.Args, Env: c.Env, Timeout: proc.MaxTimeout})
	_, oerr := c.Stdout.Write(res.Stdout)
	_, serr := c.Stderr.Write(res.Stderr)
	return errors.Join(err, oerr, serr)
}

// fakeSession is a server whose one repository is a bare repository on this disk. answers replaces what an operation is answered.
type fakeSession struct {
	t       *testing.T
	bare    string
	made    bool
	storage string
	answers map[string]cli.Answer
	fails   map[string]error
	said    strings.Builder
	logged  strings.Builder
}

func (f *fakeSession) repository() cli.Answer {
	storage := f.storage
	if storage == "" {
		storage = "ready"
	}
	body := `{"default_branch":"main","storage":"` + storage + `","clone_https":"` + f.bare + `"}`
	return cli.Answer{Status: http.StatusOK, Header: http.Header{"Etag": {`"1"`}}, Body: []byte(body)}
}

func (f *fakeSession) Call(_ context.Context, verb string, _ faces.Input) (cli.Answer, error) {
	if err := f.fails[verb]; err != nil {
		return cli.Answer{}, err
	}
	if a, ok := f.answers[verb]; ok {
		return a, nil
	}
	switch verb {
	case "create-repository":
		gitIn(f.t, "", "init", "-q", "--bare", f.bare)
		f.made = true
		return cli.Answer{Status: http.StatusCreated}, nil
	case "get-repository":
		if !f.made {
			return cli.Answer{Status: http.StatusNotFound}, nil
		}
		return f.repository(), nil
	default:
		return cli.Answer{Status: http.StatusOK}, nil
	}
}

func (f *fakeSession) Refused(cli.Answer) int { return cli.ExitRefused }
func (f *fakeSession) Say(text string) int {
	f.said.WriteString(text)
	return cli.ExitOK
}
func (f *fakeSession) Log() *slog.Logger    { return slog.New(slog.NewTextHandler(&f.logged, nil)) }
func (f *fakeSession) Token() string        { return "the-token" }
func (f *fakeSession) Server() string       { return "https://launchway.example.invalid" }
func (f *fakeSession) Organization() string { return "acme" }

func environment(t *testing.T) func(string) (string, bool) {
	home := t.TempDir()
	return func(name string) (string, bool) {
		switch name {
		case "HOME":
			return home, true
		case "PATH":
			return filepath.Dir(testlib.NeedTool(t, "git")) + ":/usr/bin:/bin", true
		}
		return "", false
	}
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	all := append([]string{"-c", "user.name=A", "-c", "user.email=a@example.invalid", "-c", "init.defaultBranch=main"}, args...)
	res, err := proc.Run(t.Context(), proc.Command{Program: "git", Args: all, Dir: dir, Env: testlib.Env(dir), Timeout: proc.MaxTimeout})
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, res.Stderr)
	}
	return strings.TrimSpace(string(res.Stdout))
}

// source is a repository with a default branch of its own, a tag, a ref of its host's, one a server wrote and a branch with large
// files.
func source(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", ".")
	gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "first")
	gitIn(t, dir, "branch", "-M", "trunk")
	gitIn(t, dir, "tag", "v1")
	gitIn(t, dir, "update-ref", "refs/pull/1/head", "HEAD")
	gitIn(t, dir, "update-ref", "refs/launchway/pull/1/merge", "HEAD")
	if err := os.WriteFile(filepath.Join(dir, ".gitattributes"), []byte("*.bin filter=lfs\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "add", ".gitattributes")
	gitIn(t, dir, "commit", "-q", "-m", "large files")
	return dir
}

func newSession(t *testing.T) *fakeSession {
	return &fakeSession{t: t, bare: filepath.Join(t.TempDir(), "there.git")}
}

func bring(t *testing.T, s *fakeSession, args ...string) int {
	t.Helper()
	return importFrom(t.Context(), s, localGit{}, environment(t), args)
}

func TestARepositoryIsBroughtOverAndWhatIsLeftIsNamed(t *testing.T) {
	s, from := newSession(t), source(t)
	if code := bring(t, s, from, "payments"); code != cli.ExitOK {
		t.Fatalf("%d %s", code, s.logged.String())
	}
	for _, said := range []string{"3 refs", "Default branch: trunk", "refs/launchway/pull/1/merge", "Git LFS"} {
		if !strings.Contains(s.said.String(), said) {
			t.Errorf("it did not say %q: %s", said, s.said.String())
		}
	}
	if got := gitIn(t, s.bare, "for-each-ref", "--format=%(refname)"); got != "refs/heads/trunk\nrefs/pull/1/head\nrefs/tags/v1" {
		t.Errorf("there: %q", got)
	}
	// Run again, it finds the same; once the source has moved on, it writes over nothing.
	if code := bring(t, s, from, "payments"); code != cli.ExitOK {
		t.Errorf("again: %d %s", code, s.logged.String())
	}
	gitIn(t, from, "commit", "-q", "--allow-empty", "-m", "moved on")
	if code := bring(t, s, from, "payments"); code != cli.ExitRefused {
		t.Errorf("over a repository that differs: %d %s", code, s.logged.String())
	}
}

func TestARefTheServerRefusesIsNamed(t *testing.T) {
	s, from := newSession(t), source(t)
	s.made = true
	gitIn(t, "", "init", "-q", "--bare", s.bare)
	hook := "#!/bin/sh\ncase \"$1\" in refs/pull/*) exit 1;; esac\n"
	if err := os.WriteFile(filepath.Join(s.bare, "hooks", "update"), []byte(hook), 0o700); err != nil {
		t.Fatal(err)
	}
	if code := bring(t, s, from, "payments"); code != cli.ExitFailure || !strings.Contains(s.logged.String(), "refs/pull/1/head") {
		t.Errorf("%d %s", code, s.logged.String())
	}
}

func TestWhatCannotBeDoneSaysSo(t *testing.T) {
	from, empty := source(t), t.TempDir()
	gitIn(t, empty, "init", "-q", ".")
	broken := errors.New("no answer")
	denied := cli.Answer{Status: http.StatusForbidden}
	for name, c := range map[string]struct {
		change func(*fakeSession)
		args   []string
		code   int
		said   string
	}{
		"no name":                {args: []string{from}, code: cli.ExitUsage, said: "takes the address"},
		"a token in the address": {args: []string{"https://t@example.invalid/a.git", "x"}, code: cli.ExitUsage, said: "do not put"},
		"no source":              {args: []string{filepath.Join(empty, "nothing"), "x"}, code: cli.ExitFailure, said: "nothing was made"},
		"an empty source":        {args: []string{empty, "x"}, code: cli.ExitRefused, said: "no ref"},
		"the server is not there": {change: func(f *fakeSession) { f.fails = map[string]error{"get-repository": broken} },
			code: cli.ExitFailure, said: "could not be asked"},
		"not allowed to look": {change: func(f *fakeSession) { f.answers = map[string]cli.Answer{"get-repository": denied} }, code: cli.ExitRefused},
		"not known whether it was made": {change: func(f *fakeSession) { f.fails = map[string]error{"create-repository": broken} },
			code: cli.ExitFailure, said: "not known"},
		"not allowed to make": {change: func(f *fakeSession) { f.answers = map[string]cli.Answer{"create-repository": denied} }, code: cli.ExitRefused},
		"never ready":         {change: func(f *fakeSession) { f.storage = "failed" }, code: cli.ExitFailure, said: "not ready"},
		"its refs cannot be read": {change: func(f *fakeSession) {
			f.made, f.bare = true, filepath.Join(empty, "gone.git")
		}, code: cli.ExitFailure, said: "cannot be read"},
		"the default branch is not set": {change: func(f *fakeSession) {
			f.answers = map[string]cli.Answer{"update-repository": {Status: http.StatusPreconditionFailed}}
		}, code: cli.ExitFailure, said: "default branch"},
	} {
		s := newSession(t)
		if c.change != nil {
			c.change(s)
		}
		args := c.args
		if args == nil {
			args = []string{from, "x"}
		}
		if code := bring(t, s, args...); code != c.code || !strings.Contains(s.logged.String(), c.said) {
			t.Errorf("%s: %d %s", name, code, s.logged.String())
		}
	}
}

func TestAnAddressThatReadsAsAnOptionOrCarriesASecretIsRefused(t *testing.T) {
	for _, bad := range []string{"", "-x", "a\nb", "https://u:p@example.invalid/a", "ssh://u:p@example.invalid/a", "://x"} {
		if err := checkSource(bad); err == nil {
			t.Errorf("%q was taken", bad)
		}
	}
	for _, good := range []string{"git@example.invalid:a/b.git", "ssh://git@example.invalid/a", "/some/folder", "https://example.invalid/a.git"} {
		if err := checkSource(good); err != nil {
			t.Errorf("%q: %v", good, err)
		}
	}
	l := Local(localGit{}, func(string) (string, bool) { return "", false })
	if l.Area != "git" || l.Verb != "import" || l.Run == nil {
		t.Errorf("the command: %+v", l.Verb)
	}
	if _, err := io.WriteString(io.Discard, some(make([]string, 12))); err != nil {
		t.Error(err)
	}
}
