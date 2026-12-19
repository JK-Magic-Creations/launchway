package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

// source is a repository the import tests take a pack from, with the ids of what was made in it.
type source struct {
	s            *Storage
	path         string
	commit, next string
	blob, tag    string
}

// gitIn runs one Git command in a repository of the storage, as the server runs its own, and returns what it wrote.
func gitIn(t *testing.T, s *Storage, path, stdin string, args ...string) string {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := gitCommand{repo: path, gitDir: path, args: args}
	var in *strings.Reader
	if stdin != "" {
		in = strings.NewReader(stdin)
	}
	p := s.git.process(cmd, nil, &out, &errOut)
	if in != nil {
		p.Stdin = in
	}
	if err := s.git.runner.Run(t.Context(), p); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, errOut.String())
	}
	return strings.TrimSpace(out.String())
}

func newImportStorage(t *testing.T) *Storage {
	t.Helper()
	bin := testlib.NeedTool(t, "git")
	s, err := NewStorage(t.Context(), storageRoot(t), bin, execRunner{binary: bin})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := s.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	return s
}

// newSource makes a repository with two commits on main, an annotated tag, and a blob that no ref reaches.
func newSource(t *testing.T, s *Storage) source {
	t.Helper()
	org, repo := uuid.New(), uuid.New()
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	path, err := s.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	src := source{s: s, path: path}
	id := []string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}
	blob := gitIn(t, s, path, "hello\n", "hash-object", "-w", "--stdin")
	tree := gitIn(t, s, path, "100644 blob "+blob+"\tfile\n", "mktree")
	src.commit = gitIn(t, s, path, "", append(id, "commit-tree", tree, "-m", "one")...)
	src.next = gitIn(t, s, path, "", append(id, "commit-tree", tree, "-p", src.commit, "-m", "two")...)
	src.tag = gitIn(t, s, path, "object "+src.next+"\ntype commit\ntag v1\ntagger t <t@example.invalid> 1 +0000\n\nrelease\n", "mktag")
	src.blob = blob
	for ref, to := range map[string]string{"refs/heads/main": src.next, "refs/tags/v1": src.tag, "refs/pull/7/head": src.commit} {
		gitIn(t, s, path, "", "update-ref", ref, to)
	}
	return src
}

func (src source) pack(t *testing.T) []byte {
	t.Helper()
	var out, errOut bytes.Buffer
	cmd := gitCommand{repo: src.path, gitDir: src.path, args: []string{"pack-objects", "--revs", "--stdout"}}
	p := src.s.git.process(cmd, strings.NewReader("refs/heads/main\nrefs/tags/v1\nrefs/pull/7/head\n"), &out, &errOut)
	if err := src.s.git.runner.Run(t.Context(), p); err != nil {
		t.Fatalf("pack-objects: %v: %s", err, errOut.String())
	}
	return out.Bytes()
}

func (src source) refs() []ImportRef {
	return []ImportRef{{"refs/heads/main", src.next}, {"refs/tags/v1", src.tag}, {"refs/pull/7/head", src.commit}}
}

// target makes an empty repository in the storage and returns its ids and path.
func target(t *testing.T, s *Storage) (org, repo uuid.UUID, path string) {
	t.Helper()
	org, repo = uuid.New(), uuid.New()
	if err := s.Create(t.Context(), org, repo, "trunk"); err != nil {
		t.Fatal(err)
	}
	path, err := s.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	return org, repo, path
}

func refsOf(t *testing.T, s *Storage, path string) string {
	t.Helper()
	return gitIn(t, s, path, "", "for-each-ref", "--format=%(refname) %(objectname)")
}

// Every ref arrives, pull request refs and an annotated tag included, written by the server and not by a push; HEAD follows the head
// given; the refs on disk are compared with the refs given; and the repository passes Git's check.
func TestImportWritesEveryRefAndProvesThem(t *testing.T) {
	s := newImportStorage(t)
	src := newSource(t, s)
	org, repo, path := target(t, s)
	rep, err := s.Import(t.Context(), org, repo, ImportInput{Refs: src.refs(), Head: "refs/heads/main", Pack: bytes.NewReader(src.pack(t))})
	if err != nil || rep.Refs != 3 || rep.Compared != 3 || rep.Resumed || rep.PackBytes == 0 {
		t.Fatalf("the import: %+v, %v", rep, err)
	}
	if got := refsOf(t, s, path); got != refsOf(t, s, src.path) {
		t.Errorf("the refs after the import:\n%s\nwant\n%s", got, refsOf(t, s, src.path))
	}
	if head := gitIn(t, s, path, "", "symbolic-ref", "HEAD"); head != "refs/heads/main" {
		t.Errorf("HEAD is %s", head)
	}
	if ok, xerr := s.Exists(org, repo); xerr != nil || !ok {
		t.Errorf("the imported repository is not served as the server made it: %v %v", ok, xerr)
	}
}

// The same import again is a retry after a crash: it writes nothing and proves again; another set of refs over refs already there is
// refused and changes nothing.
func TestImportIsRepeatableAndRefusesARepositoryThatHasOtherRefs(t *testing.T) {
	s := newImportStorage(t)
	src := newSource(t, s)
	org, repo, path := target(t, s)
	in := func() ImportInput {
		return ImportInput{Head: "refs/heads/main", Refs: src.refs(), Pack: bytes.NewReader(src.pack(t))}
	}
	if _, err := s.Import(t.Context(), org, repo, in()); err != nil {
		t.Fatal(err)
	}
	rep, err := s.Import(t.Context(), org, repo, in())
	if err != nil || !rep.Resumed || rep.Compared != 3 {
		t.Fatalf("the import again: %+v, %v", rep, err)
	}
	before := refsOf(t, s, path)
	other := in()
	other.Refs = other.Refs[:2]
	if _, err = s.Import(t.Context(), org, repo, other); !errors.Is(err, ErrImportNotEmpty) {
		t.Errorf("other refs over refs that are there: %v, want ErrImportNotEmpty", err)
	}
	if got := refsOf(t, s, path); got != before {
		t.Errorf("a refused import changed the refs:\n%s", got)
	}
}

// What the server will not write is refused before anything is touched.
func TestImportRefusesInputItWillNotWrite(t *testing.T) {
	s := newImportStorage(t)
	src := newSource(t, s)
	org, repo, path := target(t, s)
	good := src.refs()
	for name, in := range map[string]ImportInput{
		"a namespace outside the allowed": {Refs: []ImportRef{{"refs/changes/1", src.next}}},
		"a name that is not a ref":        {Refs: []ImportRef{{"refs/heads/a..b", src.next}}},
		"the same ref twice":              {Refs: []ImportRef{good[0], good[0]}},
		"an id that is not an object id":  {Refs: []ImportRef{{"refs/heads/main", "xyz"}}},
		"a head that is not imported":     {Refs: good, Head: "refs/heads/other"},
		"a head that is a tag":            {Refs: good, Head: "refs/tags/v1"},
	} {
		if _, err := s.Import(t.Context(), org, repo, in); !errors.Is(err, ErrImportInput) {
			t.Errorf("%s: %v, want ErrImportInput", name, err)
		}
	}
	if got := refsOf(t, s, path); got != "" {
		t.Errorf("a refused import wrote refs: %s", got)
	}
}

// A ref whose object is not there, or is not a commit where a commit is needed, and a pack that Git refuses or that is longer than the
// bound, leave the repository with no ref.
func TestImportRefusesWhatTheRepositoryCannotHold(t *testing.T) {
	s := newImportStorage(t)
	src := newSource(t, s)
	pack := src.pack(t)
	for name, c := range map[string]struct {
		in   ImportInput
		want error
	}{
		"an object that is not there":  {ImportInput{Head: "refs/heads/main", Refs: []ImportRef{{"refs/heads/main", strings.Repeat("a", 40)}}}, ErrImportMissing},
		"a branch that is a blob":      {ImportInput{Head: "refs/heads/main", Refs: []ImportRef{{"refs/heads/main", src.blob}}, Pack: bytes.NewReader(pack)}, ErrImportMissing},
		"a pack cut short":             {ImportInput{Head: "refs/heads/main", Refs: src.refs(), Pack: bytes.NewReader(pack[:len(pack)/2])}, ErrImportPack},
		"a pack that is not one":       {ImportInput{Head: "refs/heads/main", Refs: src.refs(), Pack: strings.NewReader("not a pack")}, ErrImportPack},
		"a pack longer than the bound": {ImportInput{Head: "refs/heads/main", Refs: src.refs(), Pack: bytes.NewReader(pack), MaxPack: 16}, ErrImportTooLarge},
	} {
		org, repo, path := target(t, s)
		if _, err := s.Import(t.Context(), org, repo, c.in); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", name, err, c.want)
		}
		if got := refsOf(t, s, path); got != "" {
			t.Errorf("%s: refs were written: %s", name, got)
		}
	}
}

// When the repository does not pass Git's check after the refs were written, the refs are taken away again: the repository is as it was
// and the import can be tried again. Here a loose object that is not an object stands in the repository's way.
func TestImportTakesItsRefsAwayWhenTheRepositoryFailsGitsCheck(t *testing.T) {
	s := newImportStorage(t)
	src := newSource(t, s)
	org, repo, path := target(t, s)
	dir := filepath.Join(path, "objects", "ab")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, strings.Repeat("c", 38)), []byte("this is not an object"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Import(t.Context(), org, repo, ImportInput{Head: "refs/heads/main", Refs: src.refs(), Pack: bytes.NewReader(src.pack(t))}); !errors.Is(err, ErrImportFsck) {
		t.Fatalf("a repository that fails Git's check: %v, want ErrImportFsck", err)
	}
	if got := refsOf(t, s, path); got != "" {
		t.Errorf("the refs stayed after the failed check: %s", got)
	}
}

// What the import writes is flushed: every command it runs is told to.
func TestImportAsksGitToFlushEverythingItWrites(t *testing.T) {
	bin := testlib.NeedTool(t, "git")
	rr := &recordingRunner{inner: execRunner{binary: bin}}
	s, err := NewStorage(t.Context(), storageRoot(t), bin, rr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := s.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	src := newSource(t, s)
	org, repo, _ := target(t, s)
	if _, err = s.Import(t.Context(), org, repo, ImportInput{Refs: src.refs(), Head: "refs/heads/main", Pack: bytes.NewReader(src.pack(t))}); err != nil {
		t.Fatal(err)
	}
	flushed := map[string]bool{}
	for _, p := range rr.processes() {
		line := strings.Join(p.Args, " ")
		for _, w := range []string{"index-pack", "update-ref", "symbolic-ref"} {
			if strings.Contains(line, " "+w+" ") && strings.Contains(line, "core.fsync=all") {
				flushed[w] = true
			}
		}
	}
	for _, w := range []string{"index-pack", "update-ref", "symbolic-ref"} {
		if !flushed[w] {
			t.Errorf("git %s was not told to flush what it writes", w)
		}
	}
}

// dropRunner runs every command, and after the transaction that writes the refs takes one of them away, as a disk that lost a write
// would: what is on disk is then not what was given.
type dropRunner struct {
	inner Runner
	ref   string
}

func (d dropRunner) Run(ctx context.Context, p Process) error {
	if err := d.inner.Run(ctx, p); err != nil {
		return err
	}
	if strings.Contains(strings.Join(p.Args, " "), "update-ref --stdin") && p.Stdin != nil {
		q := p
		q.Args = append(append([]string{}, p.Args[:len(p.Args)-2]...), "update-ref", "-d", d.ref)
		q.Stdin, q.Stdout = nil, nil
		return d.inner.Run(ctx, q)
	}
	return nil
}

// Refs on disk that are not the refs given are an import that failed, and the refs it wrote are taken away.
func TestImportFailsWhenTheRefsOnDiskAreNotTheRefsGiven(t *testing.T) {
	bin := testlib.NeedTool(t, "git")
	s, err := NewStorage(t.Context(), storageRoot(t), bin, dropRunner{inner: execRunner{binary: bin}, ref: "refs/tags/v1"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := s.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	src := newSource(t, s)
	org, repo, path := target(t, s)
	if _, err = s.Import(t.Context(), org, repo, ImportInput{Head: "refs/heads/main", Refs: src.refs(), Pack: bytes.NewReader(src.pack(t))}); !errors.Is(err, ErrImportMismatch) {
		t.Fatalf("refs that differ from the refs given: %v, want ErrImportMismatch", err)
	}
	if got := refsOf(t, s, path); got != "" {
		t.Errorf("the refs stayed after the mismatch: %s", got)
	}
}

// hookRunner runs every command and calls after with the Git command line once it has run, so a test can act at an exact step of an
// import, as a request arriving at that moment would.
type hookRunner struct {
	inner Runner
	after func(args string) error
}

func (h hookRunner) Run(ctx context.Context, p Process) error {
	if err := h.inner.Run(ctx, p); err != nil {
		return err
	}
	return h.after(strings.Join(p.Args, " "))
}

func newHookStorage(t *testing.T, after func(args string) error) *Storage {
	t.Helper()
	bin := testlib.NeedTool(t, "git")
	s, err := NewStorage(t.Context(), storageRoot(t), bin, hookRunner{inner: execRunner{binary: bin}, after: after})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := s.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	return s
}

// A branch someone else wrote while the import ran is not the import's to take away: the import fails, takes away the refs it wrote,
// and the other ref stays.
func TestImportTakesAwayOnlyTheRefsItWrote(t *testing.T) {
	var s *Storage
	var path string
	var other string
	s = newHookStorage(t, func(args string) error {
		if strings.Contains(args, "update-ref --stdin") && path != "" && other == "" {
			other = "x"
			var errOut bytes.Buffer
			cmd := gitCommand{repo: path, gitDir: path, args: []string{"update-ref", "refs/heads/pushed", "refs/heads/main"}}
			p := s.git.process(cmd, nil, nil, &errOut)
			if err := (execRunner{binary: p.Path}).Run(context.Background(), p); err != nil {
				return fmt.Errorf("%w: %s", err, errOut.String())
			}
		}
		return nil
	})
	src := newSource(t, s)
	org, repo, p := target(t, s)
	path = p
	if _, err := s.Import(t.Context(), org, repo, ImportInput{Head: "refs/heads/main", Refs: src.refs(), Pack: bytes.NewReader(src.pack(t))}); !errors.Is(err, ErrImportMismatch) {
		t.Fatalf("a ref added during the import: %v, want ErrImportMismatch", err)
	}
	got := refsOf(t, s, path)
	if !strings.Contains(got, "refs/heads/pushed") {
		t.Errorf("the ref someone else wrote was taken away: %q", got)
	}
	if strings.Contains(got, "refs/tags/v1") || strings.Contains(got, "refs/pull/7/head") {
		t.Errorf("a ref the import wrote stayed: %q", got)
	}
}

// The repository is the import's alone while it runs: a request that arrives then waits (is told to try again), and an import does
// not start while a request holds the repository.
func TestImportHoldsTheRepositoryAlone(t *testing.T) {
	var s *Storage
	var org, repo uuid.UUID
	var during error
	s = newHookStorage(t, func(args string) error {
		if strings.Contains(args, "update-ref --stdin") && during == nil {
			l, err := s.acquire(org, repo)
			if err == nil {
				l.release()
			}
			during = err
			if err == nil {
				during = errors.New("acquired")
			}
		}
		return nil
	})
	src := newSource(t, s)
	org, repo, _ = target(t, s)
	if _, err := s.Import(t.Context(), org, repo, ImportInput{Head: "refs/heads/main", Refs: src.refs(), Pack: bytes.NewReader(src.pack(t))}); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(during, ErrImportBusy) {
		t.Errorf("a request during the import: %v, want ErrImportBusy", during)
	}
	// After it, the repository serves again.
	l, err := s.acquire(org, repo)
	if err != nil {
		t.Fatalf("after the import: %v", err)
	}
	// And a request in flight keeps an import from starting.
	if _, err = s.Import(t.Context(), org, repo, ImportInput{Head: "refs/heads/main", Refs: src.refs()}); !errors.Is(err, ErrImportBusy) {
		t.Errorf("an import while a request holds the repository: %v, want ErrImportBusy", err)
	}
	l.release()
	if _, err = s.Import(t.Context(), org, repo, ImportInput{Head: "refs/heads/main", Refs: src.refs()}); err != nil {
		t.Errorf("the same import once the request is over: %v", err)
	}
}

// A repository that already has a ref of its own is refused and keeps it, and what the import wrote before is not left behind.
func TestImportIntoARepositoryWithARefKeepsIt(t *testing.T) {
	s := newImportStorage(t)
	src := newSource(t, s)
	org, repo, path := target(t, s)
	id := []string{"-c", "user.name=t", "-c", "user.email=t@example.invalid"}
	tree := gitIn(t, s, path, "", "mktree")
	own := gitIn(t, s, path, "", append(id, "commit-tree", tree, "-m", "own")...)
	gitIn(t, s, path, "", "update-ref", "refs/heads/own", own)
	if _, err := s.Import(t.Context(), org, repo, ImportInput{Refs: src.refs(), Head: "refs/heads/main", Pack: bytes.NewReader(src.pack(t))}); !errors.Is(err, ErrImportNotEmpty) {
		t.Fatalf("a repository with a ref of its own: %v, want ErrImportNotEmpty", err)
	}
	if got := refsOf(t, s, path); got != "refs/heads/own "+own {
		t.Errorf("refs after the refused import: %q", got)
	}
}

// A HEAD that is not given must be a branch that is imported; a given one is read back.
func TestImportChecksHead(t *testing.T) {
	s := newImportStorage(t)
	src := newSource(t, s)
	org, repo, path := target(t, s) // HEAD is refs/heads/trunk, which the source does not have
	if _, err := s.Import(t.Context(), org, repo, ImportInput{Refs: src.refs(), Pack: bytes.NewReader(src.pack(t))}); !errors.Is(err, ErrImportInput) {
		t.Fatalf("no head, and HEAD names a branch that is not imported: %v, want ErrImportInput", err)
	}
	if got := refsOf(t, s, path); got != "" {
		t.Errorf("refs written by a refused import: %s", got)
	}
	if _, err := s.Import(t.Context(), org, repo, ImportInput{Refs: src.refs(), Head: "refs/heads/main", Pack: bytes.NewReader(src.pack(t))}); err != nil {
		t.Fatal(err)
	}
}

// A pack bound at the largest number does not wrap around.
func TestImportTakesAPackBoundAtTheLargestNumber(t *testing.T) {
	s := newImportStorage(t)
	src := newSource(t, s)
	org, repo, _ := target(t, s)
	if _, err := s.Import(t.Context(), org, repo, ImportInput{Refs: src.refs(), Head: "refs/heads/main", Pack: bytes.NewReader(src.pack(t)), MaxPack: math.MaxInt64}); err != nil {
		t.Fatalf("a pack with the bound at the largest number: %v", err)
	}
}

// A pack that fails leaves no pack file and no temporary one behind.
func TestImportLeavesNoPackWhenItFails(t *testing.T) {
	s := newImportStorage(t)
	src := newSource(t, s)
	org, repo, path := target(t, s)
	pack := src.pack(t)
	pack = pack[:len(pack)-30] // cut short
	if _, err := s.Import(t.Context(), org, repo, ImportInput{Refs: src.refs(), Head: "refs/heads/main", Pack: bytes.NewReader(pack)}); !errors.Is(err, ErrImportPack) {
		t.Fatalf("a cut pack: %v, want ErrImportPack", err)
	}
	left, err := filepath.Glob(filepath.Join(path, "objects", "pack", "*"))
	if err != nil || len(left) != 0 {
		t.Errorf("files left in objects/pack: %v", left)
	}
	// Too large: the same.
	if _, err = s.Import(t.Context(), org, repo, ImportInput{Refs: src.refs(), Head: "refs/heads/main", Pack: bytes.NewReader(src.pack(t)), MaxPack: 50}); !errors.Is(err, ErrImportTooLarge) {
		t.Fatalf("a pack over the bound: %v, want ErrImportTooLarge", err)
	}
	if left, err = filepath.Glob(filepath.Join(path, "objects", "pack", "*")); err != nil || len(left) != 0 {
		t.Errorf("files left in objects/pack after the too large pack: %v", left)
	}
}

// A lightweight tag may point at a blob or a tree.
func TestImportTakesALightweightTagAtABlobOrATree(t *testing.T) {
	s := newImportStorage(t)
	src := newSource(t, s)
	tree := gitIn(t, s, src.path, "", "rev-parse", src.next+"^{tree}")
	org, repo, path := target(t, s)
	var out, errOut bytes.Buffer
	cmd := gitCommand{repo: src.path, gitDir: src.path, args: []string{"pack-objects", "--revs", "--stdout"}}
	p := s.git.process(cmd, strings.NewReader("refs/heads/main\n"+src.blob+"\n"+tree+"\n"), &out, &errOut)
	if err := s.git.runner.Run(t.Context(), p); err != nil {
		t.Fatalf("pack-objects: %v: %s", err, errOut.String())
	}
	refs := append(src.refs()[:1:1], ImportRef{"refs/tags/blob", src.blob}, ImportRef{"refs/tags/tree", tree})
	if _, err := s.Import(t.Context(), org, repo, ImportInput{Refs: refs, Head: "refs/heads/main", Pack: bytes.NewReader(out.Bytes())}); err != nil {
		t.Fatalf("lightweight tags at a blob and a tree: %v", err)
	}
	if got := refsOf(t, s, path); !strings.Contains(got, "refs/tags/blob "+src.blob) || !strings.Contains(got, "refs/tags/tree "+tree) {
		t.Errorf("refs: %s", got)
	}
}
