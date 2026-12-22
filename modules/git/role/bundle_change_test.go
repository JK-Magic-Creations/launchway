package role

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// aroundRunner does something just before, and something just after, the Git command whose arguments hold a word, so a test puts
// a change to a repository at an exact moment of a bundle.
type aroundRunner struct {
	inner         Runner
	word          string
	before, after func()
}

func (r aroundRunner) Run(ctx context.Context, p Process) error {
	hit := slices.Contains(p.Args, r.word) && slices.Contains(p.Args, "bundle")
	if hit && r.before != nil {
		r.before()
	}
	err := r.inner.Run(ctx, p)
	if hit && r.after != nil {
		r.after()
	}
	return err
}

// around makes the storage run the two functions around "git bundle <word>", for the rest of the test.
func around(t *testing.T, s *Storage, word string, before, after func()) {
	t.Helper()
	inner := s.git.runner
	s.git.runner = aroundRunner{inner: inner, word: word, before: before, after: after}
	t.Cleanup(func() { s.git.runner = inner })
}

// A push that lands while a repository is being bundled, before Git reads the refs or after it has written the file, leaves a bundle
// that is whole, and an entry that says exactly what the bundle holds, never what the refs were before or after.
func TestARepositoryPushedToWhileItIsBundledRestoresAsTheBundleSays(t *testing.T) {
	src := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := src.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	push(t, src, org, repo, "main", "a.txt")
	var during, after string
	around(t, src, "create",
		func() { during = push(t, src, org, repo, "during", "b.txt") },
		func() { after = push(t, src, org, repo, "after", "c.txt") })
	dir, _ := openBundleDir(t)
	e, err := src.Bundle(t.Context(), org, repo, dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(e.Refs))
	for i, r := range e.Refs {
		names[i] = r.Name
	}
	if !slices.Equal(names, []string{"refs/heads/during", "refs/heads/main"}) || e.Refs[0].Hash != during {
		t.Fatalf("the entry names %v (during %s, after %s)", e.Refs, during, after)
	}
	dst := newStorage(t)
	if err = dst.RestoreBundle(t.Context(), e, filepath.Join(dir.Name(), e.File)); err != nil {
		t.Fatal(err)
	}
	got, err := dst.Snapshot(t.Context(), org, repo)
	if err != nil || !got.Same(e) {
		t.Errorf("restored %+v (%v), want %+v", got, err, e)
	}
	// The restored repository has every object its refs name.
	c := gitClient(t)
	p := mustPath(t, dst, org, repo)
	c.must(p, "--git-dir="+p, "fsck", "--full", "--strict")
}

// A repository that was never bundled and cannot be is written down as missed, so whoever reads the manifest knows the backup lacks
// it; one deleted while the run goes on is not a repository any more and is not counted against it.
func TestARunSaysWhatItMissedAndForgetsWhatWasDeletedMeanwhile(t *testing.T) {
	s := newStorage(t)
	org, bad, gone := newID(t), newID(t), newID(t)
	for _, r := range []uuid.UUID{bad, gone} {
		if err := s.Create(t.Context(), org, r, "main"); err != nil {
			t.Fatal(err)
		}
		push(t, s, org, r, "main", "a.txt")
	}
	if err := os.WriteFile(filepath.Join(mustPath(t, s, org, bad), "config"), []byte("[core]\n\thooksPath = /tmp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	around(t, s, "create", func() {
		if err := s.Delete(t.Context(), org, gone); err != nil {
			t.Error(err)
		}
	}, nil)
	b, dir := newBundler(t, s, machineClock{})
	st, err := b.RunOnce(t.Context())
	if err == nil || st.Failed != 1 || st.Repositories != 1 {
		t.Fatalf("run %+v, %v", st, err)
	}
	m := readManifestFile(t, dir)
	if len(m.Entries) != 0 || !slices.Equal(m.Missed, []RepositoryID{{org, bad}}) {
		t.Fatalf("manifest entries %+v, missed %v", m.Entries, m.Missed)
	}
	var buf bytes.Buffer
	if err = m.Encode(&buf); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	if !strings.Contains(text, "missed\t"+org.String()+"\t"+bad.String()+"\n") || !strings.HasSuffix(text, "end\t0\t0\t0\t1\n") {
		t.Errorf("the manifest is %q", text)
	}
	if _, err = ReadManifest(strings.NewReader(strings.Replace(text, "end\t0\t0\t0\t1", "end\t0\t0\t0\t0", 1))); !errors.Is(err, ErrManifest) {
		t.Errorf("an end line that hides a missed repository: %v", err)
	}
}

// The manifest is dated when its run began: a repository made before then was on the disk when the run listed it.
func TestAManifestIsDatedWhenItsRunBegan(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	push(t, s, org, repo, "main", "a.txt")
	clk := clock.NewFake(time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC))
	began := clk.Now()
	around(t, s, "create", func() { clk.Advance(time.Hour) }, nil)
	b, dir := newBundler(t, s, clk)
	if _, err := b.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if m := readManifestFile(t, dir); !m.Written.Equal(began) {
		t.Errorf("written %v, the run began %v", m.Written, began)
	}
}

// The backup job is another user in the server's group: everything the schedule writes is readable by the group and by no one else.
// A file already at a bundle's name is replaced, never trusted.
func TestWhatTheScheduleWritesTheGroupReadsAndADamagedBundleIsWrittenAgain(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	push(t, s, org, repo, "main", "a.txt")
	b, dir := newBundler(t, s, machineClock{})
	if _, err := b.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	file := readManifestFile(t, dir).Entries[0].File
	for name, want := range map[string]fs.FileMode{
		".": 0o750, BundlesDir: 0o750, ManifestName: 0o640, filepath.Join(BundlesDir, file): 0o640,
	} {
		info, err := os.Stat(filepath.Join(dir, name))
		if err != nil || info.Mode().Perm() != want {
			t.Errorf("%s: %v %v, want %v", name, info.Mode().Perm(), err, want)
		}
	}
	// Cut short on disk: its size no longer fits, so the next run makes it again and puts it over what was there.
	if err := os.Truncate(filepath.Join(dir, BundlesDir, file), 3); err != nil {
		t.Fatal(err)
	}
	if st, err := b.RunOnce(t.Context()); err != nil || st.Bundled != 1 {
		t.Fatalf("run %+v, %v", st, err)
	}
	e := readManifestFile(t, dir).Entries[0]
	root, err := os.OpenRoot(filepath.Join(dir, BundlesDir))
	if err != nil {
		t.Fatal(err)
	}
	sum, size, err := hashFile(root, e.File)
	if err = errors.Join(err, root.Close()); err != nil || sum != e.Sha256 || size != e.Bytes {
		t.Errorf("the file is %s of %d (%v); the entry says %s of %d", sum, size, err, e.Sha256, e.Bytes)
	}
}

// A branch named like a full ref name answers to the same lookup as the branch of that name, and a tag to the same short name as a
// branch: none of them may leave another out of a bundle.
func TestRefsThatShareANameAreAllInTheBundle(t *testing.T) {
	src := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := src.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	main := push(t, src, org, repo, "main", "a.txt")
	odd := push(t, src, org, repo, "refs/heads/main", "b.txt")
	branch := push(t, src, org, repo, "rel", "c.txt")
	p := mustPath(t, src, org, repo)
	gitClient(t).must(p, "--git-dir="+p, "update-ref", "refs/tags/rel", odd)
	dir, _ := openBundleDir(t)
	e, err := src.Bundle(t.Context(), org, repo, dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []BundleRef{{"refs/heads/main", main}, {"refs/heads/refs/heads/main", odd}, {"refs/heads/rel", branch}, {"refs/tags/rel", odd}}
	if !slices.Equal(e.Refs, want) {
		t.Fatalf("the bundle holds %v, want %v", e.Refs, want)
	}
	dst := newStorage(t)
	if err = dst.RestoreBundle(t.Context(), e, filepath.Join(dir.Name(), e.File)); err != nil {
		t.Fatal(err)
	}
	got, err := dst.Snapshot(t.Context(), org, repo)
	if err != nil || !got.Same(e) {
		t.Errorf("restored %+v (%v), want %+v", got, err, e)
	}
}

// onlyRunner makes "git bundle create" take one ref in place of all of them, as a Git that skips refs without failing would.
type onlyRunner struct {
	inner  Runner
	ref    string
	before func()
}

func (r onlyRunner) Run(ctx context.Context, p Process) error {
	if i := slices.Index(p.Args, "--all"); i >= 0 && slices.Contains(p.Args, "create") {
		p.Args = slices.Clone(p.Args)
		p.Args[i] = r.ref
		if r.before != nil {
			r.before()
		}
	}
	return r.inner.Run(ctx, p)
}

// Whatever Git leaves out of a bundle, a ref the repository still has fails it; one deleted meanwhile does not.
func TestABundleThatLacksARefTheRepositoryHoldsIsRefused(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	push(t, s, org, repo, "main", "a.txt")
	push(t, s, org, repo, "other", "b.txt")
	inner := s.git.runner
	t.Cleanup(func() { s.git.runner = inner })
	dir, path := openBundleDir(t)
	s.git.runner = onlyRunner{inner: inner, ref: "refs/heads/main"}
	var lacks *refLeftOutError
	if _, err := s.Bundle(t.Context(), org, repo, dir); !errors.Is(err, ErrBundle) || !errors.As(err, &lacks) || lacks.Ref != "refs/heads/other" {
		t.Fatalf("a bundle without a ref the repository holds: %v", err)
	}
	if files, err := os.ReadDir(filepath.Join(path, BundlesDir)); err != nil || len(files) != 0 {
		t.Errorf("the refused bundle was kept: %d files (%v)", len(files), err)
	}
	p := mustPath(t, s, org, repo)
	s.git.runner = onlyRunner{inner: inner, ref: "refs/heads/main", before: func() {
		gitClient(t).must(p, "--git-dir="+p, "update-ref", "-d", "refs/heads/other")
	}}
	e, err := s.Bundle(t.Context(), org, repo, dir)
	if err != nil || len(e.Refs) != 1 {
		t.Fatalf("a ref deleted while the bundle was made: %+v, %v", e.Refs, err)
	}
}
