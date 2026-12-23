package gitimport

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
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
	bare    string
	made    bool
	storage string
	// branch is the repository's default branch there, main when empty.
	branch  string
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
	branch := f.branch
	if branch == "" {
		branch = "main"
	}
	body := `{"default_branch":"` + branch + `","storage":"` + storage + `","clone_https":"` + f.bare + `","clone_ssh":"git@launchway.example.invalid:acme/x.git"}`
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

func (*fakeSession) Refused(cli.Answer) int { return cli.ExitRefused }
func (f *fakeSession) Say(text string) int {
	f.said.WriteString(text)
	return cli.ExitOK
}
func (f *fakeSession) Log() *slog.Logger  { return slog.New(slog.NewTextHandler(&f.logged, nil)) }
func (*fakeSession) Token() string        { return "the-token" }
func (*fakeSession) Server() string       { return "https://launchway.example.invalid" }
func (*fakeSession) Organization() string { return "acme" }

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
	bare := filepath.Join(t.TempDir(), "there.git")
	gitIn(t, "", "init", "-q", "--bare", bare)
	return &fakeSession{bare: bare}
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
	// Run again, it finds the same, and moves on with the source; a history that was rewritten writes over nothing.
	if code := bring(t, s, from, "payments"); code != cli.ExitOK {
		t.Errorf("again: %d %s", code, s.logged.String())
	}
	gitIn(t, from, "commit", "-q", "--allow-empty", "-m", "moved on")
	if code := bring(t, s, from, "payments"); code != cli.ExitOK || gitIn(t, s.bare, "rev-parse", "trunk") != gitIn(t, from, "rev-parse", "trunk") {
		t.Errorf("once the source moved on: %d %s", code, s.logged.String())
	}
	gitIn(t, from, "commit", "-q", "--amend", "--allow-empty", "-m", "rewritten")
	if code := bring(t, s, from, "payments"); code != cli.ExitRefused {
		t.Errorf("over a repository that differs: %d %s", code, s.logged.String())
	}
}

func TestARefTheServerRefusesIsNamed(t *testing.T) {
	s, from := newSession(t), source(t)
	s.made = true
	gitIn(t, s.bare, "config", "receive.hideRefs", "refs/pull")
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

// limitedGit refuses a push that brings more commits than most, as a proxy refuses a large request, and stops the run after some
// pushes when stopAfter is set.
type limitedGit struct {
	t                  *testing.T
	bare               string
	most, stopAfter    int
	pushes, refusedFor int
}

func (g *limitedGit) Run(ctx context.Context, c Command) error {
	at := slices.Index(c.Args, "push")
	if at < 0 {
		return localGit{}.Run(ctx, c)
	}
	mirror, refs := c.Args[at-1], c.Args[slices.Index(c.Args, "--")+2:]
	count := []string{"rev-list", "--count"}
	for _, ref := range refs {
		src, _, _ := strings.Cut(ref, ":")
		count = append(count, src)
	}
	count = append(count, "--not")
	count = append(count, strings.Fields(said(ctx, g, "-C", g.bare, "for-each-ref", "--format=%(objectname)"))...)
	n, err := strconv.Atoi(said(ctx, g, append([]string{"-C", mirror}, count...)...))
	if err != nil {
		g.t.Fatal(err)
	}
	if n > g.most {
		g.refusedFor++
		_, werr := io.WriteString(c.Stderr, "the call failed: HTTP 413")
		return errors.Join(werr, errors.New("exit status 128"))
	}
	if g.stopAfter > 0 && g.pushes == g.stopAfter {
		return errors.New("the line was lost")
	}
	g.pushes++
	return localGit{}.Run(ctx, c)
}

// said is what a command of Git printed.
func said(ctx context.Context, g *limitedGit, args ...string) string {
	var out bytes.Buffer
	if err := (localGit{}).Run(ctx, Command{Args: args, Env: testlib.Env(g.bare), Stdout: &out, Stderr: io.Discard}); err != nil {
		g.t.Error(args, err)
	}
	return strings.TrimSpace(out.String())
}

// long is a source with a default branch of twenty commits, a branch of its own that forks from it and a tag.
func long(t *testing.T) string {
	t.Helper()
	dir := source(t)
	for i := range 18 {
		gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "commit "+strconv.Itoa(i))
	}
	gitIn(t, dir, "checkout", "-q", "-b", "topic", "trunk~9")
	for i := range 9 {
		gitIn(t, dir, "commit", "-q", "--allow-empty", "-m", "topic "+strconv.Itoa(i))
	}
	gitIn(t, dir, "tag", "-a", "-m", "at the end", "v2")
	gitIn(t, dir, "checkout", "-q", "trunk")
	return dir
}

func TestALargeRepositoryIsWrittenInPartsAndARunThatStoppedGoesOn(t *testing.T) {
	s, from := newSession(t), long(t)
	g := &limitedGit{t: t, bare: s.bare, most: 4, stopAfter: 2}
	run := func() int { return importFrom(t.Context(), s, g, environment(t), []string{from, "payments"}) }
	if code := run(); code != cli.ExitFailure || !strings.Contains(s.logged.String(), "incomplete") {
		t.Fatalf("a run that stops: %d %s", code, s.logged.String())
	}
	if got := gitIn(t, s.bare, "rev-list", "--count", "trunk"); got == "20" || got == "0" {
		t.Errorf("after two parts trunk has %s commits", got)
	}
	g.stopAfter = 0
	if code := run(); code != cli.ExitOK {
		t.Fatalf("the run again: %d %s", code, s.logged.String())
	}
	want := gitIn(t, from, "for-each-ref", "--format=%(objectname) %(refname)", "refs/heads", "refs/pull", "refs/tags")
	if got := gitIn(t, s.bare, "for-each-ref", "--format=%(objectname) %(refname)"); got != want {
		t.Errorf("there:\n%s\nwant:\n%s", got, want)
	}
	if g.refusedFor == 0 {
		t.Error("no push was refused for its size")
	}
}

// What no smaller push can carry is said with the limit and the way round it.
func TestACommitThatIsTooLargeByItselfSaysTheWayRound(t *testing.T) {
	for name, most := range map[string]int{"the default branch": 0, "a tag alone": 4} {
		s, from := newSession(t), long(t)
		if name == "a tag alone" {
			gitIn(t, from, "checkout", "-q", "--orphan", "apart")
			for i := range 6 {
				gitIn(t, from, "commit", "-q", "--allow-empty", "-m", "apart "+strconv.Itoa(i))
			}
			gitIn(t, from, "tag", "far")
			gitIn(t, from, "checkout", "-q", "trunk")
			gitIn(t, from, "branch", "-q", "-D", "apart")
		}
		g := &limitedGit{t: t, bare: s.bare, most: most}
		code := importFrom(t.Context(), s, g, environment(t), []string{from, "payments"})
		if code != cli.ExitFailure || !strings.Contains(s.logged.String(), "100 MB") || !strings.Contains(s.logged.String(), "git@launchway.example.invalid:acme/x.git") {
			t.Errorf("%s: %d %s", name, code, s.logged.String())
		}
	}
}

func TestADefaultBranchThatWasChosenHereIsKept(t *testing.T) {
	s, from := newSession(t), long(t)
	if code := bring(t, s, from, "payments"); code != cli.ExitOK {
		t.Fatalf("%d %s", code, s.logged.String())
	}
	s.branch, s.fails = "topic", map[string]error{"update-repository": errors.New("it was changed")}
	s.said.Reset()
	if code := bring(t, s, from, "payments"); code != cli.ExitOK || !strings.Contains(s.said.String(), "topic, left as it is") {
		t.Errorf("%d %s %s", code, s.said.String(), s.logged.String())
	}
}

func TestTheCopyNeedsRoomAndACacheFolder(t *testing.T) {
	if err := enoughRoom(leastRoom-1, true); !errors.Is(err, errNoRoom) {
		t.Error(err)
	}
	if err := errors.Join(enoughRoom(leastRoom, true), enoughRoom(0, false)); err != nil {
		t.Error(err)
	}
	cache := t.TempDir()
	env := func(name string) (string, bool) { return cache, name == "XDG_CACHE_HOME" }
	left := filepath.Join(cache, "launchway", "import-left")
	if err := os.MkdirAll(filepath.Join(left, "mirror"), 0o700); err != nil {
		t.Fatal(err)
	}
	dir, release, err := workFolder(env)
	if err != nil || filepath.Dir(dir) != filepath.Join(cache, "launchway") {
		t.Fatalf("%s %v", dir, err)
	}
	if _, err = os.Stat(left); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a folder a run left is still there: %v", err)
	}
	// A second run leaves the folder of one that lives.
	other, done, err := workFolder(env)
	if err != nil || other == dir {
		t.Fatalf("%s %v", other, err)
	}
	if _, err = os.Stat(dir); err != nil {
		t.Errorf("the folder of a run that lives is gone: %v", err)
	}
	if err = errors.Join(release(), done()); err != nil {
		t.Error(err)
	}
	if _, _, err := workFolder(func(string) (string, bool) { return "", false }); err == nil {
		t.Error("a folder with no home")
	}
}

func TestASourceSSHCannotSignInToSaysWhatToDo(t *testing.T) {
	failed := &gitError{err: errors.New("exit status 128"), said: "Host key verification failed"}
	for source, hinted := range map[string]bool{"git@example.invalid:a/b.git": true, "ssh://git@example.invalid/a": true, "https://example.invalid/a.git": false} {
		if got := sshHint(source, failed); strings.Contains(got, "ssh-add") != hinted {
			t.Errorf("%s: %q", source, got)
		}
	}
}

func TestAnAddressThatReadsAsAnOptionOrCarriesASecretIsRefused(t *testing.T) {
	for _, bad := range []string{"", "-x", "a\nb", "https://u:p@example.invalid/a", "ssh://u:p@example.invalid/a", "://x", "https://example.invalid/a.git?private_token=x"} {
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
