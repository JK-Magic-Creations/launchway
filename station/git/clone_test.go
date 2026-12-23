package git

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

// scripted is a runner whose answer to each command comes from a function: the function writes to the command's writers and returns the
// command's error.
type scripted func(c Command) error

func (f scripted) Run(_ context.Context, c Command) error { return f(c) }

// subcommand returns the git subcommand of a command: the first argument that is not a -c setting.
func subcommand(c Command) string {
	for i := 0; i < len(c.Args); i++ {
		if c.Args[i] == "-c" {
			i++
			continue
		}
		return c.Args[i]
	}
	return ""
}

// hasArg reports whether a command has the argument.
func hasArg(c Command, arg string) bool {
	return slicesContains(c.Args, arg)
}

func slicesContains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func TestShallowIsTheDefault(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	c := newClient(t, execRunner{}, nil)
	dir := filepath.Join(t.TempDir(), "ws")
	if _, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: "main"}, dir, Checkout{}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "shallow")); err != nil {
		t.Fatalf("a default checkout is shallow: no .git/shallow: %v", err)
	}
	if got := strings.TrimSpace(gitIn(t, dir, "rev-list", "--count", "HEAD")); got != "1" {
		t.Fatalf("a shallow checkout has one commit, got %s", got)
	}
	if got := strings.Fields(gitIn(t, dir, "for-each-ref", "--format=%(refname)", "refs/remotes")); len(got) != 1 {
		t.Fatalf("a single-branch checkout has one remote branch, got %v", got)
	}
}

func TestFullHistoryHasNoDepth(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	work := t.TempDir()
	gitIn(t, work, "clone", "--quiet", origin, work)
	commitIn(t, work, map[string]string{"a.txt": "two\n"}, "second")
	gitIn(t, work, "push", "--quiet", origin, "HEAD:refs/heads/main")
	c := newClient(t, execRunner{}, nil)
	dir := filepath.Join(t.TempDir(), "ws")
	if _, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: "main"}, dir, Checkout{History: HistoryFull}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "shallow")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a full checkout is not shallow: %v", err)
	}
	if got := strings.TrimSpace(gitIn(t, dir, "rev-list", "--count", "HEAD")); got != "2" {
		t.Fatalf("a full checkout has every commit, got %s", got)
	}
}

// A merge kept under a ref of its own, as that of a pull request is, is in no branch, so a clone does not bring it: it is fetched by its id,
// with the history of both sides.
func TestACommitOfNoBranchIsCheckedOutWithItsHistory(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	work := t.TempDir()
	gitIn(t, work, "clone", "--quiet", origin, work)
	commitIn(t, work, map[string]string{"a.txt": "merged\n"}, "the merge")
	gitIn(t, work, "push", "--quiet", origin, "HEAD:refs/launchway/pull/12/merge")
	merge := strings.TrimSpace(gitIn(t, work, "rev-parse", "HEAD"))
	gitIn(t, origin, "config", "uploadpack.allowAnySHA1InWant", "true")
	c := newClient(t, execRunner{}, nil)
	for history, commits := range map[History]string{HistoryFull: "2", HistoryShallow: "1"} {
		dir := filepath.Join(t.TempDir(), "ws")
		if _, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: merge}, dir, Checkout{History: history}); err != nil {
			t.Fatalf("history %d: %v", history, err)
		}
		if got := mustRead(t, filepath.Join(dir, "a.txt")); got != "merged\n" {
			t.Errorf("history %d: the checkout has %q", history, got)
		}
		if got := strings.TrimSpace(gitIn(t, dir, "rev-list", "--count", "HEAD")); got != commits {
			t.Errorf("history %d: %s commits, want %s", history, got, commits)
		}
	}
}

func TestPartialCloneKeepsTheFilterOnTheRemote(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	gitIn(t, origin, "config", "uploadpack.allowFilter", "true")
	c := newClient(t, execRunner{}, nil)
	dir := filepath.Join(t.TempDir(), "ws")
	if _, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: "main"}, dir, Checkout{History: HistoryPartial}); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(gitIn(t, dir, "config", "remote.origin.partialclonefilter")); got != "blob:none" {
		t.Fatalf("a partial clone filters blobs, got %q", got)
	}
	if got := mustRead(t, filepath.Join(dir, "a.txt")); got != "one\n" {
		t.Fatalf("the checkout has the file: %q", got)
	}
}

// TestPartialFallsBackToShallowWhenTheOriginRefusesFilters simulates the refusal: the origin's error for the filtered clone names the
// filter, and the retry must be the shallow clone of the same ref.
func TestPartialFallsBackToShallowWhenTheOriginRefusesFilters(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	var refused []Command
	r := &recorder{next: scripted(func(c Command) error {
		if hasArg(c, "--filter=blob:none") {
			refused = append(refused, c)
			if _, err := c.Stderr.Write([]byte("fatal: filtering not allowed by the origin\n")); err != nil {
				return err
			}
			return errors.New("exit status 128")
		}
		return execRunner{}.Run(context.Background(), c)
	})}
	c := newClient(t, r, nil)
	dir := filepath.Join(t.TempDir(), "ws")
	if _, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: "main"}, dir, Checkout{History: HistoryPartial}); err != nil {
		t.Fatal(err)
	}
	if len(refused) != 1 {
		t.Fatalf("the filtered clone is tried once, got %d", len(refused))
	}
	var clone *Command
	for _, cmd := range r.calls() {
		if subcommand(cmd) == "clone" && hasArg(cmd, "--depth=1") {
			clone = &cmd
		}
	}
	if clone == nil || !hasArg(*clone, "--single-branch") {
		t.Fatal("after a refusal the clone is retried shallow, on a single branch")
	}
	if got := mustRead(t, filepath.Join(dir, "a.txt")); got != "one\n" {
		t.Fatalf("the fallback checkout has the file: %q", got)
	}
}

func TestSparseCheckoutHasOnlyTheListedPaths(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a/x.txt": "x\n", "b/y.txt": "y\n", "root.txt": "r\n"})
	c := newClient(t, execRunner{}, nil)
	dir := filepath.Join(t.TempDir(), "ws")
	if _, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: "main"}, dir, Checkout{Sparse: []string{"a"}}); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(dir, "a", "x.txt")); got != "x\n" {
		t.Fatalf("a listed directory is checked out: %q", got)
	}
	if _, err := os.Stat(filepath.Join(dir, "b", "y.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("an unlisted directory is not checked out: %v", err)
	}
}

// nestedOrigin returns an origin with one submodule, whose origin is a local repository.
func nestedOrigin(t *testing.T) string {
	t.Helper()
	sub := newOrigin(t, map[string]string{"inner.txt": "inner\n"})
	parent := newOrigin(t, map[string]string{"top.txt": "top\n"})
	work := t.TempDir()
	gitIn(t, work, "clone", "--quiet", parent, work)
	gitIn(t, work, "-c", "protocol.file.allow=always", "submodule", "add", "--quiet", sub, "sub")
	gitIn(t, work, "commit", "--quiet", "-m", "submodule")
	gitIn(t, work, "push", "--quiet", parent, "HEAD:refs/heads/main")
	return parent
}

func TestSubmodulesAreCheckedOut(t *testing.T) {
	parent := nestedOrigin(t)
	c := newClient(t, execRunner{}, nil)
	c.fileSubmodules = true // a submodule in a test is a local repository; production refuses the file transport, see the next test
	dir := filepath.Join(t.TempDir(), "ws")
	if _, err := c.Clone(context.Background(), Source{URL: fileURL(parent), Ref: "main"}, dir, Checkout{History: HistoryFull, Submodules: true}); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(dir, "sub", "inner.txt")); got != "inner\n" {
		t.Fatalf("the submodule is checked out: %q", got)
	}
}

// TestASubmoduleOverTheFileTransportIsRefused is the floor: a submodule that names a local path is not fetched unless the client is
// made for tests.
func TestASubmoduleOverTheFileTransportIsRefused(t *testing.T) {
	parent := nestedOrigin(t)
	c := newClient(t, execRunner{}, nil)
	dir := filepath.Join(t.TempDir(), "ws")
	_, err := c.Clone(context.Background(), Source{URL: fileURL(parent), Ref: "main"}, dir, Checkout{History: HistoryFull, Submodules: true})
	if !errors.Is(err, ErrLocal) {
		t.Fatalf("a submodule over the file transport is refused: %v", err)
	}
	if _, statErr := os.Stat(filepath.Join(dir, "sub", "inner.txt")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("the refused submodule is not checked out: %v", statErr)
	}
}

// TestALocalOriginIsRefusedUnlessAllowed: a local repository, as a plain path or a file:// address, is refused before git runs unless the
// client is configured with AllowLocal. Production never sets it.
func TestALocalOriginIsRefusedUnlessAllowed(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	for _, addr := range []string{fileURL(origin), origin} {
		r := &recorder{next: execRunner{}}
		c, err := New(context.Background(), Config{Runner: versioned{next: r}, Program: testGit, Scratch: t.TempDir()})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := c.Clone(context.Background(), Source{URL: addr, Ref: "main"}, filepath.Join(t.TempDir(), "ws"), Checkout{}); !errors.Is(err, ErrLocal) {
			t.Fatalf("a local origin %s is refused: %v", addr, err)
		}
		if _, err := c.FetchFile(context.Background(), Source{URL: addr, Ref: "main"}, "a.txt", &bytes.Buffer{}); !errors.Is(err, ErrLocal) {
			t.Fatalf("FetchFile refuses a local origin %s: %v", addr, err)
		}
		if n := len(r.calls()); n != 0 {
			t.Fatalf("no git command ran for a local origin %s: %d did", addr, n)
		}
	}
}

// TestALocalOriginIsCheckedOutWhenAllowed: with AllowLocal, both forms of a local address are cloned.
func TestALocalOriginIsCheckedOutWhenAllowed(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	c := newClient(t, execRunner{}, nil)
	for _, addr := range []string{fileURL(origin), origin} {
		dir := filepath.Join(t.TempDir(), "ws")
		if _, err := c.Clone(context.Background(), Source{URL: addr, Ref: "main"}, dir, Checkout{}); err != nil {
			t.Fatalf("a local origin %s is cloned when allowed: %v", addr, err)
		}
		if got := mustRead(t, filepath.Join(dir, "a.txt")); got != "one\n" {
			t.Fatalf("the file of %s is checked out: %q", addr, got)
		}
	}
}

// originWithSubmodule returns a bare origin whose main branch holds a submodule at sub, with the address subURL, at the commit gitlink.
// The commit is not fetched by the tests that refuse the address before the submodule is updated.
func originWithSubmodule(t *testing.T, subURL, gitlink string) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "origin.git")
	gitIn(t, t.TempDir(), "init", "--quiet", "--bare", bare)
	work := t.TempDir()
	gitIn(t, work, "init", "--quiet")
	writeFiles(t, work, map[string]string{".gitmodules": "[submodule \"sub\"]\n\tpath = sub\n\turl = " + subURL + "\n", "top.txt": "top\n"})
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "update-index", "--add", "--cacheinfo", "160000,"+gitlink+",sub")
	gitIn(t, work, "commit", "--quiet", "-m", "submodule")
	gitIn(t, work, "push", "--quiet", bare, "HEAD:refs/heads/main")
	return bare
}

// TestNestedSubmodulesAreCheckedOutLevelByLevel: a submodule of a submodule is checked out, each level after its address is read.
func TestNestedSubmodulesAreCheckedOutLevelByLevel(t *testing.T) {
	inner := newOrigin(t, map[string]string{"inner.txt": "inner\n"})
	middle := originWithSubmodule(t, inner, strings.TrimSpace(gitIn(t, inner, "rev-parse", "main")))
	top := originWithSubmodule(t, middle, strings.TrimSpace(gitIn(t, middle, "rev-parse", "main")))
	c := newClient(t, execRunner{}, nil)
	c.fileSubmodules = true
	dir := filepath.Join(t.TempDir(), "ws")
	if _, err := c.Clone(context.Background(), Source{URL: fileURL(top), Ref: "main"}, dir, Checkout{History: HistoryFull, Submodules: true}); err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(dir, "sub", "sub", "inner.txt")); got != "inner\n" {
		t.Fatalf("the submodule of the submodule is checked out: %q", got)
	}
}

// TestASubmoduleOnAnotherHostIsRefusedBeforeItsUpdate: under a pinned source, a submodule must be on a pinned host and port. It is
// refused before the submodules are updated, so no update of it runs.
func TestASubmoduleOnAnotherHostIsRefusedBeforeItsUpdate(t *testing.T) {
	origin := originWithSubmodule(t, "https://other.example.invalid/sub.git", strings.Repeat("1", 40))
	r := &recorder{next: execRunner{}}
	c := newClient(t, r, nil)
	src := Source{URL: fileURL(origin), Ref: "main", Pin: []string{"git.example.invalid:443:192.0.2.10"}}
	_, err := c.Clone(context.Background(), src, filepath.Join(t.TempDir(), "ws"), Checkout{History: HistoryFull, Submodules: true})
	if !errors.Is(err, ErrSubmoduleHost) {
		t.Fatalf("a submodule on another host is refused: %v", err)
	}
	for _, cmd := range r.calls() {
		if subcommand(cmd) == "submodule" && hasArg(cmd, "update") {
			t.Fatal("no submodule is updated once one is refused")
		}
	}
}

// TestASubmoduleKeepsTheSourcesRules checks the rules a submodule address is held to, at each level: a credentialed source's submodule
// is https, a local submodule is refused, and under a pinned source the host and port must be pinned.
func TestASubmoduleKeepsTheSourcesRules(t *testing.T) {
	c := newClient(t, execRunner{}, nil)
	origin := []pin{{host: "git.example.invalid", port: "443"}}
	listed := []pin{{host: "git.example.invalid", port: "443"}, {host: "libs.example.invalid", port: "8443"}}
	cases := []struct {
		name string
		s    *session
		url  string
		want error
	}{
		{"credentialed, plain http", &session{c: c, auth: true}, "http://git.example.invalid/sub.git", ErrCredentialScheme},
		{"credentialed, https", &session{c: c, auth: true, submoduleHosts: origin}, "https://git.example.invalid/sub.git", nil},
		{"local path", &session{c: c}, "/srv/sub.git", ErrLocal},
		{"user name in the address", &session{c: c}, "https://u:p@git.example.invalid/sub.git", ErrURL},
		{"pinned host and port", &session{c: c, pins: origin, submoduleHosts: origin}, "https://GIT.example.invalid/sub.git", nil},
		{"pinned host, other port", &session{c: c, pins: origin, submoduleHosts: origin}, "https://git.example.invalid:8443/sub.git", ErrSubmoduleHost},
		{"pinned host, port 80 of http", &session{c: c, allowHTTP: true, pins: origin, submoduleHosts: origin}, "http://git.example.invalid/sub.git", ErrSubmoduleHost},
		{"pinned, other host", &session{c: c, pins: origin, submoduleHosts: origin}, "https://other.example.invalid/sub.git", ErrSubmoduleHost},
		{"unpinned, a host the origin and the list lack", &session{c: c, submoduleHosts: listed}, "https://169.254.169.254/sub.git", ErrSubmoduleHost},
		{"unpinned, the metadata address over http", &session{c: c, allowHTTP: true, submoduleHosts: listed}, "http://169.254.169.254/", ErrSubmoduleHost},
		{"unpinned, a listed host and port", &session{c: c, submoduleHosts: listed}, "https://libs.example.invalid:8443/sub.git", nil},
		{"unpinned, a listed host on another port", &session{c: c, submoduleHosts: listed}, "https://libs.example.invalid/sub.git", ErrSubmoduleHost},
		{"plain http on the origin's host without the opt-in", &session{c: c, submoduleHosts: []pin{{host: "git.example.invalid", port: "80"}}}, "http://git.example.invalid/sub.git", ErrPlainHTTP},
		{"plain http with the opt-in", &session{c: c, allowHTTP: true, submoduleHosts: []pin{{host: "git.example.invalid", port: "80"}}}, "http://git.example.invalid/sub.git", nil},
		{"ssh", &session{c: c, submoduleHosts: origin}, "ssh://git.example.invalid/sub.git", ErrScheme},
	}
	for _, tc := range cases {
		if err := tc.s.checkSubmoduleURL(tc.url); !errors.Is(err, tc.want) {
			t.Fatalf("%s: %q is checked as %v, want %v", tc.name, tc.url, err, tc.want)
		}
	}
}

// TestAUrlCutByTheMessageCapIsRedacted: a URL with a credential that the message's size cap would cut is redacted in full first, so no
// part of its credential reaches the error. A URL that ends the captured standard error is dropped rather than shown part-hidden.
func TestAUrlCutByTheMessageCapIsRedacted(t *testing.T) {
	cases := map[string]string{
		"cut by the message cap": strings.Repeat("x", maxMessage-20) + " https://bot:s3cret-part@git.example.invalid/a.git\n",
		"cut by the capture cap": strings.Repeat("x", maxStderr-20) + " https://bot:s3cret-part@git.example.invalid/a.git\n",
	}
	for name, text := range cases {
		t.Run(name, func(t *testing.T) {
			r := &recorder{next: scripted(func(c Command) error {
				if subcommand(c) == "ls-remote" {
					_, err := c.Stdout.Write([]byte(listing))
					return err
				}
				if _, err := c.Stderr.Write([]byte(text)); err != nil {
					return err
				}
				return errors.New("exit status 128")
			})}
			c := newClient(t, r, nil)
			_, err := c.Clone(context.Background(), Source{URL: "https://git.example.invalid/a.git", Ref: "main"}, filepath.Join(t.TempDir(), "ws"), Checkout{})
			if err == nil {
				t.Fatal("the clone fails")
			}
			if out := commandOutput(t, err); strings.Contains(out, "bot:") || strings.Contains(out, "s3cret") {
				t.Fatalf("no part of the credential is shown: %q", out)
			}
		})
	}
}

func TestRefsAreResolved(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	gitIn(t, origin, "tag", "v1")
	gitIn(t, origin, "tag", "-a", "-m", "annotated", "v2")
	head := strings.TrimSpace(gitIn(t, origin, "rev-parse", "main"))
	c := newClient(t, execRunner{}, nil)
	for _, ref := range []string{"main", "v1", "v2", head, ""} {
		dir := filepath.Join(t.TempDir(), "ws")
		sha, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: ref}, dir, Checkout{})
		if err != nil {
			t.Fatalf("ref %q: %v", ref, err)
		}
		if sha != head {
			t.Fatalf("ref %q resolves to %s, want %s", ref, sha, head)
		}
		if got := strings.TrimSpace(gitIn(t, dir, "rev-parse", "HEAD")); got != head {
			t.Fatalf("ref %q is checked out: HEAD is %s", ref, got)
		}
	}
}

// v0Runner runs every command with protocol version 0. Protocol version 2 serves any commit a client asks for, so an origin that
// refuses a commit no ref names can only be shown refusing under version 0: the fallback test needs that refusal.
type v0Runner struct{ next Runner }

func (r v0Runner) Run(ctx context.Context, c Command) error {
	c.Args = append([]string{"-c", "protocol.version=0"}, c.Args...)
	return r.next.Run(ctx, c)
}

func TestAShallowCheckoutFetchesAnOlderCommit(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	first := strings.TrimSpace(gitIn(t, origin, "rev-parse", "main"))
	commitIn2(t, origin, "two")
	c := newClient(t, execRunner{}, nil)
	dir := filepath.Join(t.TempDir(), "ws")
	var note bytes.Buffer
	var made time.Time
	sha, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: first}, dir, Checkout{Note: &note, CommittedAt: &made})
	if err != nil || sha != first {
		t.Fatalf("an older commit is checked out shallow: %s, %v", sha, err)
	}
	if want := strings.TrimSpace(gitIn(t, origin, "show", "--no-patch", "--format=%ct", first)); strconv.FormatInt(made.Unix(), 10) != want {
		t.Fatalf("the commit was made at %s, want %s", made, want)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "shallow")); err != nil {
		t.Fatalf("the checkout is shallow: %v", err)
	}
	if got := strings.TrimSpace(gitIn(t, dir, "rev-list", "--count", "HEAD")); got != "1" {
		t.Fatalf("one commit was fetched, got %s", got)
	}
	if got := mustRead(t, filepath.Join(dir, "a.txt")); got != "one\n" {
		t.Fatalf("the tree of the older commit is checked out: %q", got)
	}
	if note.Len() != 0 {
		t.Fatalf("no fallback, so no note: %q", note.String())
	}
}

// TestAShallowCheckoutFallsBackWhenTheOriginRefusesTheCommit makes the origin refuse a commit no ref names, under protocol version 0.
// The checkout still succeeds, with the whole history, and the one note line says why.
func TestAShallowCheckoutFallsBackWhenTheOriginRefusesTheCommit(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	first := strings.TrimSpace(gitIn(t, origin, "rev-parse", "main"))
	commitIn2(t, origin, "two")
	gitIn(t, origin, "config", "uploadpack.allowAnySHA1InWant", "false")
	gitIn(t, origin, "config", "uploadpack.allowReachableSHA1InWant", "false")
	r := &recorder{next: v0Runner{next: execRunner{}}}
	c := newClient(t, r, nil)
	dir := filepath.Join(t.TempDir(), "ws")
	var note bytes.Buffer
	sha, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: first}, dir, Checkout{Note: &note})
	if err != nil || sha != first {
		t.Fatalf("a refused commit is checked out with its history: %s, %v", sha, err)
	}
	want := "git: the origin would not serve commit " + first + " alone, so its whole history was fetched\n"
	if note.String() != want {
		t.Fatalf("the note says the history was fetched: %q", note.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "shallow")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the fallback fetched the whole history, not a shallow one: %v", err)
	}
	if got := strings.TrimSpace(gitIn(t, dir, "rev-list", "--count", "HEAD")); got != "1" {
		t.Fatalf("the commit's own history is what was fetched, got %s commits", got)
	}
	if got := mustRead(t, filepath.Join(dir, "a.txt")); got != "one\n" {
		t.Fatalf("the tree of the refused commit is checked out: %q", got)
	}
	var shallow, whole int
	for _, cmd := range r.calls() {
		if subcommand(cmd) != "fetch" {
			continue
		}
		if hasArg(cmd, "--depth=1") {
			shallow++
		} else if hasArg(cmd, "--tags") {
			whole++
		}
	}
	if shallow != 1 || whole != 1 {
		t.Fatalf("the commit was asked for alone, then the whole history: %d shallow, %d whole", shallow, whole)
	}
}

// TestAnAbsentCommitIsRefusedUnderProtocolTwoAndTheHistoryIsTried: under protocol version 2 the origin serves any commit it holds, so
// its "not our ref" refusal means the commit is absent. The refusal is still recognized: the whole history is tried, and the commit
// is then named as missing.
func TestAnAbsentCommitIsRefusedUnderProtocolTwoAndTheHistoryIsTried(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	r := &recorder{next: execRunner{}}
	c := newClient(t, r, nil)
	_, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: strings.Repeat("1", 40)}, filepath.Join(t.TempDir(), "ws"), Checkout{})
	if !errors.Is(err, ErrNoCommit) {
		t.Fatalf("an absent commit is named: %v", err)
	}
	for _, cmd := range r.calls() {
		if subcommand(cmd) == "fetch" && hasArg(cmd, "--tags") {
			return
		}
	}
	t.Fatal("the refusal led to a fetch of the whole history")
}

// failFetches fails every fetch with the message, as git's standard error, and runs every other command for real.
type failFetches struct {
	msg  string
	next Runner
}

func (f failFetches) Run(ctx context.Context, c Command) error {
	if subcommand(c) == "fetch" {
		if _, err := c.Stderr.Write([]byte(f.msg)); err != nil {
			return err
		}
		return errors.New("exit status 128")
	}
	return f.next.Run(ctx, c)
}

// TestAFailedFetchIsNotAFallback: an origin that cannot be reached, or refuses the caller, fails the checkout with its own error. The
// whole history is not fetched in its place, since that would ask the same origin again for more.
func TestAFailedFetchIsNotAFallback(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	first := strings.TrimSpace(gitIn(t, origin, "rev-parse", "main"))
	cases := []struct{ name, msg, said string }{
		{"authentication", "fatal: Authentication failed for 'https://git.example.invalid/acme/app.git/'\n", "Authentication failed"},
		{"network", "fatal: unable to access 'https://git.example.invalid/acme/app.git/': Could not resolve host: git.example.invalid\n", "Could not resolve host"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &recorder{next: failFetches{msg: tc.msg, next: execRunner{}}}
			c := newClient(t, r, nil)
			_, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: first}, filepath.Join(t.TempDir(), "ws"), Checkout{})
			var ce *CommandError
			if !errors.As(err, &ce) || !strings.Contains(ce.Output, tc.said) {
				t.Fatalf("the failure is the fetch's own error: %v", err)
			}
			for _, cmd := range r.calls() {
				if subcommand(cmd) == "fetch" && hasArg(cmd, "--tags") {
					t.Fatal("the whole history is not fetched after a failure that is not a refusal")
				}
			}
		})
	}
}

func TestACommitTheOriginLacksIsNamed(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	missing := strings.Repeat("1", 40)
	c := newClient(t, execRunner{}, nil)
	for _, co := range []Checkout{{}, {History: HistoryFull}} {
		_, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: missing}, filepath.Join(t.TempDir(), "ws"), co)
		if !errors.Is(err, ErrNoCommit) {
			t.Fatalf("a commit the origin lacks is named, history %d: %v", co.History, err)
		}
	}
}

// commitIn2 commits a second change to a bare origin, through a clone of it.
func commitIn2(t *testing.T, origin, msg string) {
	t.Helper()
	work := t.TempDir()
	gitIn(t, work, "clone", "--quiet", origin, work)
	commitIn(t, work, map[string]string{"a.txt": msg + "\n"}, msg)
	gitIn(t, work, "push", "--quiet", origin, "HEAD:refs/heads/main")
}

// A repository that was imported from elsewhere may have a commit with a date Git writes in a way nothing else reads. It is checked out, and its time is not told.
func TestACommitWhoseDateCannotBeReadIsCheckedOut(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	tree := strings.TrimSpace(gitIn(t, origin, "rev-parse", "main^{tree}"))
	for name, date := range map[string]string{"a year of five digits": "253402300800 +0000", "a zone of no place": "1000000000 +5900"} {
		t.Run(name, func(t *testing.T) {
			raw := filepath.Join(t.TempDir(), "commit")
			if err := os.WriteFile(raw, []byte("tree "+tree+"\nauthor A <a@example.invalid> "+date+"\ncommitter A <a@example.invalid> "+date+"\n\nold\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			sha := strings.TrimSpace(gitIn(t, origin, "hash-object", "-t", "commit", "-w", "--literally", raw))
			gitIn(t, origin, "update-ref", "refs/heads/old", sha)
			dir := filepath.Join(t.TempDir(), "ws")
			var made time.Time
			got, err := newClient(t, execRunner{}, nil).Clone(context.Background(), Source{URL: fileURL(origin), Ref: "old"}, dir, Checkout{CommittedAt: &made})
			if err != nil || got != sha || mustRead(t, filepath.Join(dir, "a.txt")) != "one\n" {
				t.Fatalf("the checkout: %s, %v", got, err)
			}
			if !made.IsZero() {
				t.Errorf("the commit is said to be made at %s", made)
			}
		})
	}
}

func TestAMissingRefIsNamed(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	c := newClient(t, execRunner{}, nil)
	_, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: "no-such-branch"}, filepath.Join(t.TempDir(), "ws"), Checkout{})
	if !errors.Is(err, ErrNoRef) {
		t.Fatalf("a ref the origin lacks is named: %v", err)
	}
}

func TestBadCheckoutsAreRefusedBeforeAnyCommand(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	nonEmpty := t.TempDir()
	writeFiles(t, nonEmpty, map[string]string{"left.txt": "x"})
	cases := []struct {
		name string
		dir  string
		co   Checkout
		want error
	}{
		{"unknown history", filepath.Join(t.TempDir(), "ws"), Checkout{History: History(9)}, ErrCheckout},
		{"sparse path escapes", filepath.Join(t.TempDir(), "ws"), Checkout{Sparse: []string{"../x"}}, ErrPath},
		{"relative workspace", "ws", Checkout{}, nil},
		{"workspace not empty", nonEmpty, Checkout{}, ErrNotEmpty},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := &recorder{next: execRunner{}}
			c := newClient(t, r, nil)
			_, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: "main"}, tc.dir, tc.co)
			if err == nil || tc.want != nil && !errors.Is(err, tc.want) {
				t.Fatalf("refused with %v, want %v", err, tc.want)
			}
			if len(r.calls()) != 0 {
				t.Fatalf("no git command ran: %d did", len(r.calls()))
			}
		})
	}
}

// TestLargeFilesWithoutGitLFSIsANamedError always runs: the runner answers as if git-lfs were not installed. A clone of a repository
// that keeps large files in LFS fails with ErrNoLFS and runs no pull.
func TestLargeFilesWithoutGitLFSIsANamedError(t *testing.T) {
	origin := lfsOrigin(t, false)
	r := &recorder{next: scripted(func(c Command) error {
		if subcommand(c) == "lfs" {
			return errors.New("exit status 1")
		}
		return execRunner{}.Run(context.Background(), c)
	})}
	c := newClient(t, r, nil)
	_, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: "main"}, filepath.Join(t.TempDir(), "ws"), Checkout{LargeFiles: true})
	if !errors.Is(err, ErrNoLFS) {
		t.Fatalf("a missing git-lfs is named: %v", err)
	}
	for _, cmd := range r.calls() {
		if subcommand(cmd) == "lfs" && hasArg(cmd, "pull") {
			t.Fatal("no pull runs without git-lfs")
		}
	}
}

// TestLargeFilesAreLeftAsPointersWithoutTheOption: the old product's floor. A clone with LargeFiles off does not even look at them.
func TestLargeFilesAreLeftAsPointersWithoutTheOption(t *testing.T) {
	origin := lfsOrigin(t, false)
	r := &recorder{next: execRunner{}}
	c := newClient(t, r, nil)
	dir := filepath.Join(t.TempDir(), "ws")
	if _, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: "main"}, dir, Checkout{}); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range r.calls() {
		if subcommand(cmd) == "lfs" {
			t.Fatal("no git-lfs command runs without LargeFiles")
		}
	}
}

// lfsOrigin returns an origin whose only file is a Git LFS pointer, its attributes naming the LFS filter. When withObjects is set, the
// object is uploaded to the origin with git-lfs, and the test that uses it runs only where git-lfs is installed.
func lfsOrigin(t *testing.T, withObjects bool) string {
	t.Helper()
	origin := newOrigin(t, map[string]string{".gitattributes": "*.bin filter=lfs diff=lfs merge=lfs -text\n"})
	work := t.TempDir()
	gitIn(t, work, "clone", "--quiet", origin, work)
	if withObjects {
		gitIn(t, work, "lfs", "install", "--local")
		gitIn(t, work, "lfs", "track", "*.bin")
		commitIn(t, work, map[string]string{"big.bin": "lfs-object-content\n"}, "large file")
		gitIn(t, work, "push", "--quiet", "origin", "HEAD:refs/heads/main")
		gitIn(t, work, "lfs", "push", "--all", "origin")
	}
	return origin
}

func TestLargeFilesPullWhenGitLFSIsInstalled(t *testing.T) {
	// Whether git-lfs is installed is detected with the runner, not a PATH lookup: the subcommand answers only when the tool works. The
	// origin is made afterwards, so the upload itself uses git-lfs only where it is there.
	installed := execRunner{}.Run(context.Background(), Command{
		Program: testGit, Args: []string{"lfs", "version"}, Env: testEnv(t), Dir: t.TempDir(), Stdout: &bytes.Buffer{}, Stderr: &bytes.Buffer{},
		Timeout: localTimeout,
	}) == nil
	origin := lfsOrigin(t, installed)
	c := newClient(t, execRunner{}, nil)
	dir := filepath.Join(t.TempDir(), "ws")
	_, err := c.Clone(context.Background(), Source{URL: fileURL(origin), Ref: "main"}, dir, Checkout{LargeFiles: true})
	if !installed {
		if !errors.Is(err, ErrNoLFS) {
			t.Fatalf("git-lfs is not installed here, so the clone names it: %v", err)
		}
		return
	}
	if err != nil {
		t.Fatal(err)
	}
	if got := mustRead(t, filepath.Join(dir, "big.bin")); got != "lfs-object-content\n" {
		t.Fatalf("git lfs pull replaces the pointer with the object: %q", got)
	}
}
