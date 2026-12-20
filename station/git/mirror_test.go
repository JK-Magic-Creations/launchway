package git

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// refsOf lists the refs of a bare repository, as "name id" lines.
func refsOf(t *testing.T, dir string) string {
	t.Helper()
	return strings.TrimSpace(gitIn(t, dir, "for-each-ref", "--format=%(refname) %(objectname)"))
}

func newTarget(t *testing.T) string {
	t.Helper()
	bare := filepath.Join(t.TempDir(), "target.git")
	gitIn(t, t.TempDir(), "init", "--quiet", "--bare", bare)
	return bare
}

// Mirror makes the target hold exactly the refs the source holds under the prefixes: a branch and a tag arrive, a branch made later
// arrives, a branch that was removed is pruned, and a ref outside the prefixes is neither copied nor pruned.
func TestMirrorCopiesAndPrunesTheRefsUnderThePrefixes(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	target := newTarget(t)
	gitIn(t, origin, "tag", "v1", "main")
	gitIn(t, origin, "update-ref", "refs/pull/1/head", "main")
	c := newClient(t, execRunner{}, nil)
	ctx := context.Background()
	prefixes := []string{"refs/heads/", "refs/tags/"}
	if err := c.Mirror(ctx, Source{URL: fileURL(origin)}, Source{URL: fileURL(target)}, MirrorOptions{Prefixes: prefixes, Prune: true}); err != nil {
		t.Fatal(err)
	}
	if got, want := refsOf(t, target), strings.TrimSpace(gitIn(t, origin, "for-each-ref", "--format=%(refname) %(objectname)", "refs/heads", "refs/tags")); got != want {
		t.Fatalf("the target after the first copy:\n%s\nwant\n%s", got, want)
	}
	gitIn(t, origin, "branch", "feature", "main")
	gitIn(t, target, "update-ref", "refs/heads/stale", "refs/heads/main")
	gitIn(t, target, "update-ref", "refs/pull/9/head", "refs/heads/main")
	if err := c.Mirror(ctx, Source{URL: fileURL(origin)}, Source{URL: fileURL(target)}, MirrorOptions{Prefixes: prefixes, Prune: true}); err != nil {
		t.Fatal(err)
	}
	got := refsOf(t, target)
	if !strings.Contains(got, "refs/heads/feature") || strings.Contains(got, "refs/heads/stale") {
		t.Errorf("the target after the second copy: %s", got)
	}
	if !strings.Contains(got, "refs/pull/9/head") || strings.Contains(got, "refs/pull/1/head") {
		t.Errorf("a ref outside the prefixes was copied or pruned: %s", got)
	}
}

// A force push of a branch the source rewrote lands, because a mirror is not a place for history to be defended.
func TestMirrorForcesARewrittenBranch(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	target := newTarget(t)
	c := newClient(t, execRunner{}, nil)
	ctx := context.Background()
	if err := c.Mirror(ctx, Source{URL: fileURL(origin)}, Source{URL: fileURL(target)}, MirrorOptions{Prefixes: []string{"refs/heads/"}}); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	gitIn(t, work, "init", "--quiet")
	commitIn(t, work, map[string]string{"b.txt": "other\n"}, "rewritten")
	gitIn(t, work, "push", "--quiet", "--force", origin, "HEAD:refs/heads/main")
	if err := c.Mirror(ctx, Source{URL: fileURL(origin)}, Source{URL: fileURL(target)}, MirrorOptions{Prefixes: []string{"refs/heads/"}}); err != nil {
		t.Fatal(err)
	}
	if got, want := refsOf(t, target), refsOf(t, origin); got != want {
		t.Errorf("the target after a rewrite:\n%s\nwant\n%s", got, want)
	}
}

// Prefixes that are not prefixes of refs are refused before anything is run, and an address that carries a user is refused as a read's is.
func TestMirrorRefusesWhatItCannotCopy(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	target := newTarget(t)
	rec := &recorder{}
	c := newClient(t, rec, nil)
	for _, p := range [][]string{nil, {"heads/"}, {"refs/"}, {"refs/pull/"}, {"refs/heads"}, {"refs/heads/*/"}, {"refs/heads/../"}, {"refs/heads/a b/"}} {
		if err := c.Mirror(context.Background(), Source{URL: fileURL(origin)}, Source{URL: fileURL(target)}, MirrorOptions{Prefixes: p}); !errors.Is(err, ErrMirrorRefs) {
			t.Errorf("prefixes %v: %v, want ErrMirrorRefs", p, err)
		}
	}
	if err := c.Mirror(context.Background(), Source{URL: fileURL(origin)}, Source{URL: "https://token@example.org/o/r.git"}, MirrorOptions{Prefixes: []string{"refs/heads/"}}); !errors.Is(err, ErrURL) {
		t.Errorf("a target with a user: %v, want ErrURL", err)
	}
	if n := len(rec.calls()); n != 0 {
		t.Errorf("%d commands ran for a copy that was refused", n)
	}
}

// A source with nothing under the prefixes pushes nothing: a new empty repository mirrored to a place that has branches and tags leaves
// every one of them there, with prune on and with it off.
func TestMirrorOfAnEmptySourceTouchesNothing(t *testing.T) {
	empty := filepath.Join(t.TempDir(), "empty.git")
	gitIn(t, t.TempDir(), "init", "--quiet", "--bare", empty)
	full := newOrigin(t, map[string]string{"a.txt": "one\n"})
	gitIn(t, full, "tag", "v1", "main")
	target := newTarget(t)
	c := newClient(t, execRunner{}, nil)
	opts := MirrorOptions{Prefixes: []string{"refs/heads/", "refs/tags/"}}
	if err := c.Mirror(context.Background(), Source{URL: fileURL(full)}, Source{URL: fileURL(target)}, opts); err != nil {
		t.Fatal(err)
	}
	before := refsOf(t, target)
	for _, o := range []MirrorOptions{opts, {Prefixes: opts.Prefixes, Prune: true}, {Prefixes: opts.Prefixes, Prune: true, AllowDeleteAll: true}} {
		if err := c.Mirror(context.Background(), Source{URL: fileURL(empty)}, Source{URL: fileURL(target)}, o); !errors.Is(err, ErrSourceEmpty) {
			t.Errorf("an empty source with %+v: %v, want ErrSourceEmpty", o, err)
		}
		if got := refsOf(t, target); got != before {
			t.Errorf("the target changed after an empty source with %+v:\n%s\nwas\n%s", o, got, before)
		}
	}
}

// Prune is off unless asked: a push adds and moves and takes away nothing. With it on, what the source lacks goes, except that a push that
// would take away every ref under a prefix is refused, unless the mirror allows that.
func TestMirrorPrunesOnlyWhenAskedAndNeverEverythingUnderAPrefixUnlessAllowed(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"}) // has main and no tags
	c := newClient(t, execRunner{}, nil)
	both := []string{"refs/heads/", "refs/tags/"}
	madeTarget := func() string {
		target := newTarget(t)
		if err := c.Mirror(context.Background(), Source{URL: fileURL(origin)}, Source{URL: fileURL(target)}, MirrorOptions{Prefixes: []string{"refs/heads/"}}); err != nil {
			t.Fatal(err)
		}
		gitIn(t, target, "update-ref", "refs/heads/extra", "refs/heads/main")
		gitIn(t, target, "update-ref", "refs/tags/old", "refs/heads/main")
		return target
	}
	copyTo := func(target string, o MirrorOptions) error {
		return c.Mirror(context.Background(), Source{URL: fileURL(origin)}, Source{URL: fileURL(target)}, o)
	}
	has := func(target, ref string) bool { return strings.Contains(refsOf(t, target), ref) }

	off := madeTarget()
	if err := copyTo(off, MirrorOptions{Prefixes: both}); err != nil || !has(off, "refs/heads/extra") || !has(off, "refs/tags/old") {
		t.Errorf("prune off took something away: %v\n%s", err, refsOf(t, off))
	}
	on := madeTarget()
	if err := copyTo(on, MirrorOptions{Prefixes: []string{"refs/heads/"}, Prune: true}); err != nil || has(on, "refs/heads/extra") || !has(on, "refs/tags/old") {
		t.Errorf("prune on under heads only: %v\n%s", err, refsOf(t, on))
	}
	all := madeTarget()
	before := refsOf(t, all)
	if err := copyTo(all, MirrorOptions{Prefixes: both, Prune: true}); !errors.Is(err, ErrWouldDeleteAll) || refsOf(t, all) != before {
		t.Errorf("a prune that takes every tag: %v\n%s", err, refsOf(t, all))
	}
	if err := copyTo(all, MirrorOptions{Prefixes: both, Prune: true, AllowDeleteAll: true}); err != nil || has(all, "refs/tags/old") || has(all, "refs/heads/extra") {
		t.Errorf("a prune that takes every tag, allowed: %v\n%s", err, refsOf(t, all))
	}
}

// What a Station stopped in the middle of a copy left behind is removed at start, and nothing else of the scratch directory is.
func TestTheSweepRemovesOnlyTheDirectoriesOfCutShortCopies(t *testing.T) {
	c := newClient(t, execRunner{}, nil)
	for _, name := range []string{"mirror-abc", "mirror-def", "fetch-keep"} {
		if err := os.MkdirAll(filepath.Join(c.cfg.Scratch, name, "objects"), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := c.SweepMirrorScratch(); err != nil {
		t.Fatal(err)
	}
	left, err := os.ReadDir(c.cfg.Scratch)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range left {
		names = append(names, e.Name())
	}
	if !slicesContains(names, "fetch-keep") || slicesContains(names, "mirror-abc") || slicesContains(names, "mirror-def") {
		t.Errorf("after the sweep: %v", names)
	}
}

// beforePush runs a function just before the first push command of the runner it wraps: a moment at which the target can move.
type beforePush struct {
	next Runner
	do   func()
	done bool
}

func (b *beforePush) Run(ctx context.Context, c Command) error {
	if !b.done && slices.Contains(c.Args, "push") {
		b.done = true
		b.do()
	}
	return b.next.Run(ctx, c)
}

// A push is forced only against the refs the target had when it was asked: a target that moved in between, as when another copy by a
// Station that held the item after this one got there first, is not overwritten, and the push fails.
func TestMirrorDoesNotOverwriteATargetThatMovedSinceItWasListed(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	target := newTarget(t)
	ctx := context.Background()
	first := newClient(t, execRunner{}, nil)
	if err := first.Mirror(ctx, Source{URL: fileURL(origin)}, Source{URL: fileURL(target)}, MirrorOptions{Prefixes: []string{"refs/heads/"}}); err != nil {
		t.Fatal(err)
	}
	// The source moves on, and the target is moved by someone else after the Station listed it and before it pushes.
	work := t.TempDir()
	gitIn(t, work, "init", "--quiet")
	commitIn(t, work, map[string]string{"b.txt": "newer\n"}, "newer")
	gitIn(t, work, "push", "--quiet", "--force", origin, "HEAD:refs/heads/main")
	other := t.TempDir()
	gitIn(t, other, "init", "--quiet")
	commitIn(t, other, map[string]string{"c.txt": "someone else\n"}, "someone else")
	mover := filepath.Join(t.TempDir(), "mover.git")
	gitIn(t, t.TempDir(), "init", "--quiet", "--bare", mover)
	gitIn(t, other, "push", "--quiet", "--force", mover, "HEAD:refs/heads/mover") // the object the target is moved to
	moved := false
	racing := newClient(t, &beforePush{next: execRunner{}, do: func() {
		gitIn(t, target, "fetch", "--quiet", mover, "refs/heads/mover")
		gitIn(t, target, "update-ref", "refs/heads/main", "FETCH_HEAD")
		moved = true
	}}, nil)
	err := racing.Mirror(ctx, Source{URL: fileURL(origin)}, Source{URL: fileURL(target)}, MirrorOptions{Prefixes: []string{"refs/heads/"}})
	if !moved {
		t.Fatal("the target was not moved before the push")
	}
	var ce *CommandError
	if !errors.As(err, &ce) || !errors.Is(err, ErrTargetMoved) {
		t.Fatalf("a push over a target that moved: %v, want the push to fail with ErrTargetMoved", err)
	}
	if got := refsOf(t, target); strings.Contains(got, strings.TrimSpace(gitIn(t, origin, "rev-parse", "refs/heads/main"))) {
		t.Errorf("the target was overwritten: %s", got)
	}
}

// A copy is one push for all its refs: git applies all of them or none (--atomic).
func TestMirrorPushesAllItsRefsOrNone(t *testing.T) {
	origin := newOrigin(t, map[string]string{"a.txt": "one\n"})
	target := newTarget(t)
	rec := &recorder{next: execRunner{}}
	c := newClient(t, rec, nil)
	if err := c.Mirror(context.Background(), Source{URL: fileURL(origin)}, Source{URL: fileURL(target)}, MirrorOptions{Prefixes: []string{"refs/heads/"}}); err != nil {
		t.Fatal(err)
	}
	pushes := 0
	rec.mu.Lock()
	for _, cmd := range rec.cmds {
		if slices.Contains(cmd.Args, "push") {
			pushes++
			if !slices.Contains(cmd.Args, "--atomic") {
				t.Errorf("a push that is not atomic: %v", cmd.Args)
			}
		}
	}
	rec.mu.Unlock()
	if pushes != 1 {
		t.Errorf("%d pushes, want one", pushes)
	}
}

// A token the caller holds is sent, as a bearer header, to the address it was given for and its path and no other, and is hidden from what
// git writes; it is refused for an address that is not https or has no path, and when it is given with a stored credential.
func TestATokenIsScopedToTheAddressAndMasked(t *testing.T) {
	c := newClient(t, execRunner{}, nil)
	u := mustParseURL(t, "https://git.example.com/acme/payments.git")
	allow, prefix, cfg, masked, err := c.tokenSettings(Auth{Token: fixtureToken()}, u)
	if err != nil || allow != "https" || prefix != "/acme/payments.git" || len(cfg) != 2 || cfg[0] != "http.https://git.example.com/acme/payments.git/.extraHeader" ||
		cfg[1] != "Authorization: Bearer "+fixtureToken() || len(masked) != 1 || masked[0] != fixtureToken() {
		t.Fatalf("the settings of a token: %q %q %q %q %v", allow, prefix, cfg, masked, err)
	}
	for name, c2 := range map[string]struct {
		auth Auth
		url  string
		want error
	}{
		"a host with no path": {Auth{Token: fixtureToken()}, "https://git.example.com", ErrCredentialPath},
		"http":                {Auth{Token: fixtureToken()}, "http://git.example.com/a/b.git", ErrURL},
		"a short token":       {Auth{Token: "abc"}, "https://git.example.com/a/b.git", ErrShortCredential},
		"two lines":           {Auth{Token: fixtureToken() + "\n" + fixtureToken()}, "https://git.example.com/a/b.git", ErrNoCredential},
		"with a reference":    {Auth{Token: fixtureToken(), Credential: "vault:k"}, "https://git.example.com/a/b.git", ErrURL},
	} {
		if _, _, _, _, err := c.tokenSettings(c2.auth, mustParseURL(t, c2.url)); !errors.Is(err, c2.want) {
			t.Errorf("%s: %v, want %v", name, err, c2.want)
		}
	}
}

func mustParseURL(t *testing.T, raw string) *url.URL {
	t.Helper()
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	return u
}

// fixtureToken is a made-up read credential, put together when it is asked for, so that no text of the shape of a credential is in the source.
func fixtureToken() string { return strings.Join([]string{"lwj", "fixture", "of", "a", "token"}, "-") }
