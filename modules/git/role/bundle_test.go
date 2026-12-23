package role

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// gitClient is a plain Git, for making commits and for reading a repository from outside the server, the way an operator's tools
// would.
func gitClient(t *testing.T) *client {
	t.Helper()
	return &client{t: t, git: testlib.NeedTool(t, "git"), home: t.TempDir()}
}

// push puts a commit on the branch of the repository on disk, through a working directory.
func push(t *testing.T, s *Storage, org, repo uuid.UUID, branch, file string) string {
	t.Helper()
	c := gitClient(t)
	dir := c.workdir(mustPath(t, s, org, repo))
	id := c.commit(dir, file, file+" of "+branch, "add "+file)
	c.must(dir, "push", "--quiet", "origin", "HEAD:refs/heads/"+branch)
	return id
}

func openBundleDir(t *testing.T) (*os.Root, string) {
	t.Helper()
	path := t.TempDir()
	if err := os.Mkdir(filepath.Join(path, BundlesDir), 0o700); err != nil {
		t.Fatal(err)
	}
	root, err := os.OpenRoot(filepath.Join(path, BundlesDir))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	return root, path
}

func TestABundleHoldsEveryRefAndTheEntryNamesEachOfThem(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "trunk"); err != nil {
		t.Fatal(err)
	}
	first := push(t, s, org, repo, "trunk", "a.txt")
	second := push(t, s, org, repo, "feature", "b.txt")
	p := mustPath(t, s, org, repo)
	c := gitClient(t)
	c.must(p, "--git-dir="+p, "tag", "v1", first)
	dir, _ := openBundleDir(t)
	e, err := s.Bundle(t.Context(), org, repo, dir)
	if err != nil {
		t.Fatal(err)
	}
	want := []BundleRef{{"refs/heads/feature", second}, {"refs/heads/trunk", first}, {"refs/tags/v1", first}}
	if !slices.Equal(e.Refs, want) {
		t.Errorf("refs %v, want %v", e.Refs, want)
	}
	if e.Head != "refs/heads/trunk" || e.Object != "sha1" || e.RefStorage != "files" {
		t.Errorf("head %q, object %q, refs %q", e.Head, e.Object, e.RefStorage)
	}
	if e.File != e.Sha256+".bundle" || e.Bytes == 0 {
		t.Errorf("the bundle is %q of %d bytes, sha %q", e.File, e.Bytes, e.Sha256)
	}
	sum, size, err := hashFile(dir, e.File)
	if err != nil || sum != e.Sha256 || size != e.Bytes {
		t.Errorf("the file is %s of %d bytes (%v); the entry says %s of %d", sum, size, err, e.Sha256, e.Bytes)
	}
	// Git itself reads the file as a whole bundle.
	c.must(p, "--git-dir="+p, "bundle", "verify", filepath.Join(dir.Name(), e.File))
	if _, serr := s.Snapshot(t.Context(), org, repo); serr != nil {
		t.Fatal(serr)
	}
}

func TestARepositoryWithNoRefHasNoBundle(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	dir, path := openBundleDir(t)
	e, err := s.Bundle(t.Context(), org, repo, dir)
	if err != nil || e.File != "" || len(e.Refs) != 0 || e.Head != "refs/heads/main" {
		t.Fatalf("entry %+v, %v", e, err)
	}
	if files, rerr := os.ReadDir(filepath.Join(path, BundlesDir)); rerr != nil || len(files) != 0 {
		t.Errorf("the bundle directory holds %d files (%v)", len(files), rerr)
	}
}

func TestARestoredRepositoryHasTheSameRefsAndIsServedLikeAnyOther(t *testing.T) {
	src := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := src.Create(t.Context(), org, repo, "trunk"); err != nil {
		t.Fatal(err)
	}
	push(t, src, org, repo, "trunk", "a.txt")
	push(t, src, org, repo, "other", "b.txt")
	dir, _ := openBundleDir(t)
	e, err := src.Bundle(t.Context(), org, repo, dir)
	if err != nil {
		t.Fatal(err)
	}
	dst := newStorage(t)
	if err = dst.RestoreBundle(t.Context(), e, filepath.Join(dir.Name(), e.File)); err != nil {
		t.Fatal(err)
	}
	if ok, xerr := dst.Exists(org, repo); xerr != nil || !ok {
		t.Fatalf("the restored repository is not one the server serves: %v, %v", ok, xerr)
	}
	got, err := dst.Snapshot(t.Context(), org, repo)
	if err != nil || !got.Same(e) {
		t.Errorf("restored %+v (%v), bundled %+v", got, err, e)
	}
	// An empty repository is restored too, with its HEAD.
	empty := newID(t)
	if err = src.Create(t.Context(), org, empty, "dev"); err != nil {
		t.Fatal(err)
	}
	ee, err := src.Bundle(t.Context(), org, empty, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = dst.RestoreBundle(t.Context(), ee, ""); err != nil {
		t.Fatal(err)
	}
	if g, serr := dst.Snapshot(t.Context(), org, empty); serr != nil || g.Head != "refs/heads/dev" {
		t.Errorf("the restored empty repository has HEAD %q (%v)", g.Head, serr)
	}
}

func TestRestoreRefusesABundleThatIsNotTheOneTheManifestRecorded(t *testing.T) {
	src := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := src.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	push(t, src, org, repo, "main", "a.txt")
	dir, _ := openBundleDir(t)
	e, err := src.Bundle(t.Context(), org, repo, dir)
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir.Name(), e.File)
	body, err := dir.ReadFile(e.File)
	if err != nil {
		t.Fatal(err)
	}
	body[len(body)/2] ^= 0xff
	if err = dir.WriteFile(e.File, body, 0o600); err != nil {
		t.Fatal(err)
	}
	dst := newStorage(t)
	if err = dst.RestoreBundle(t.Context(), e, file); !errors.Is(err, ErrBundle) {
		t.Fatalf("a changed bundle: %v", err)
	}
	absent(t, dst, org, repo, "a refused restore")
	// A manifest that names a ref the bundle does not hold is refused too, and the repository is removed again.
	good, err := src.Bundle(t.Context(), org, repo, dir)
	if err != nil {
		t.Fatal(err)
	}
	lying := good
	lying.Refs = append(slices.Clone(good.Refs), BundleRef{Name: "refs/heads/ghost", Hash: good.Refs[0].Hash})
	if err = dst.RestoreBundle(t.Context(), lying, filepath.Join(dir.Name(), good.File)); err == nil {
		t.Fatal("a manifest with a ref the bundle lacks was accepted")
	}
	absent(t, dst, org, repo, "a restore that did not match")
}

func TestTheManifestIsReadBackAndATruncatedOneIsRefused(t *testing.T) {
	org, repo := newID(t), newID(t)
	m := Manifest{Written: time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC), Entries: []BundleEntry{
		{Organization: org, Repository: repo, Object: "sha1", RefStorage: "files", Head: "refs/heads/main",
			Refs: []BundleRef{{Name: "refs/heads/main", Hash: strings.Repeat("a", 40)}}, File: strings.Repeat("b", 64) + ".bundle",
			Sha256: strings.Repeat("b", 64), Bytes: 12},
		{Organization: org, Repository: newID(t), Object: "sha1", RefStorage: "files", Head: "refs/heads/main", Failed: true},
	}}
	var buf bytes.Buffer
	if err := m.Encode(&buf); err != nil {
		t.Fatal(err)
	}
	text := buf.String()
	got, err := ReadManifest(strings.NewReader(text))
	if err != nil || len(got.Entries) != 2 || !got.Written.Equal(m.Written) || got.Entries[0].Refs[0] != m.Entries[0].Refs[0] {
		t.Fatalf("read back %+v, %v", got, err)
	}
	if !strings.HasSuffix(text, "end\t2\t1\t1\t0\n") {
		t.Errorf("the end line is %q", text[strings.LastIndex(text, "end"):])
	}
	lines := strings.SplitAfter(text, "\n")
	for name, bad := range map[string]string{
		"no end line":                       strings.Join(lines[:len(lines)-2], ""),
		"a ref cut away":                    strings.Join(append(slices.Clone(lines[:3]), lines[4:]...), ""),
		"a changed count":                   strings.Replace(text, "end\t2\t1\t1\t0", "end\t2\t2\t1\t0", 1),
		"a bundle that is not its checksum": strings.Replace(text, strings.Repeat("b", 64)+".bundle", "x.bundle", 1),
		"something after the end":           text + "repo\n",
		"another version":                   strings.Replace(text, "launchway-git-bundles\t1", "launchway-git-bundles\t2", 1),
	} {
		if _, rerr := ReadManifest(strings.NewReader(bad)); !errors.Is(rerr, ErrManifest) {
			t.Errorf("%s: %v", name, rerr)
		}
	}
}

func newBundler(t *testing.T, s *Storage, clk clock.Clock) (*Bundler, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "git-bundles")
	b, err := NewBundler(s, path, time.Hour, clk, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	return b, path
}

func absent(t *testing.T, s *Storage, org, repo uuid.UUID, after string) {
	t.Helper()
	if there, err := s.Exists(org, repo); err != nil || there {
		t.Errorf("a repository was left behind by %s (%v)", after, err)
	}
}

func readManifestFile(t *testing.T, dir string) Manifest {
	t.Helper()
	root, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	f, err := root.Open(ManifestName)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	defer func() {
		if cerr := f.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	m, err := ReadManifest(f)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

// threeRepositories is a storage with two repositories that hold a commit and one that is empty.
func threeRepositories(t *testing.T) (s *Storage, org uuid.UUID, repos []uuid.UUID) {
	t.Helper()
	s = newStorage(t)
	org = newID(t)
	repos = []uuid.UUID{newID(t), newID(t), newID(t)}
	for _, r := range repos {
		if err := s.Create(t.Context(), org, r, "main"); err != nil {
			t.Fatal(err)
		}
	}
	push(t, s, org, repos[0], "main", "a.txt")
	push(t, s, org, repos[1], "main", "b.txt")
	return s, org, repos
}

// ran is one run that left nothing out, and what it counted.
func ran(t *testing.T, b *Bundler, repositories, bundled, reused int) {
	t.Helper()
	st, err := b.RunOnce(t.Context())
	got := [4]int{st.Repositories, st.Bundled, st.Reused, st.Failed}
	if err != nil || got != [4]int{repositories, bundled, reused, 0} || st.LastSuccess.IsZero() {
		t.Fatalf("run %+v, %v", st, err)
	}
}

func TestARunBundlesEveryRepositoryAndLaterRunsOnlyWhatChanged(t *testing.T) {
	s, org, repos := threeRepositories(t)
	clk := clock.NewFake(time.Date(2026, 12, 19, 3, 0, 0, 0, time.UTC))
	b, dir := newBundler(t, s, clk)
	ran(t, b, 3, 3, 0)
	if m := readManifestFile(t, dir); len(m.Entries) != 3 || !m.Written.Equal(clk.Now()) || m.Carried() != 0 {
		t.Fatalf("manifest %+v", m)
	}
	// The empty repository has no bundle.
	if files, err := os.ReadDir(filepath.Join(dir, BundlesDir)); err != nil || len(files) != 2 {
		t.Fatalf("%d bundle files (%v), want 2", len(files), err)
	}
	// Nothing changed: nothing is bundled again, and the manifest is written again.
	clk.Advance(time.Hour)
	ran(t, b, 3, 0, 3)
	if m := readManifestFile(t, dir); !m.Written.Equal(clk.Now()) {
		t.Errorf("the manifest was not written again: %v", m.Written)
	}
	// A push makes that repository's bundle again, and only that one.
	push(t, s, org, repos[0], "later", "c.txt")
	ran(t, b, 3, 1, 2)
	for _, e := range readManifestFile(t, dir).Entries {
		if e.Repository == repos[0] && len(e.Refs) != 2 {
			t.Errorf("the pushed repository has %d refs in the manifest, want 2", len(e.Refs))
		}
	}
}

func TestARepositoryThatCannotBeBundledKeepsItsOldEntryAndTheRunSaysSo(t *testing.T) {
	s := newStorage(t)
	org, good, bad := newID(t), newID(t), newID(t)
	for _, r := range []uuid.UUID{good, bad} {
		if err := s.Create(t.Context(), org, r, "main"); err != nil {
			t.Fatal(err)
		}
		push(t, s, org, r, "main", "a.txt")
	}
	b, dir := newBundler(t, s, machineClock{})
	if _, err := b.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	// The repository is no longer as the server made it: the server will not run Git on it.
	p := mustPath(t, s, org, bad)
	if err := os.WriteFile(filepath.Join(p, "config"), []byte("[core]\n\thooksPath = /tmp\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	push(t, s, org, good, "more", "b.txt")
	st, err := b.RunOnce(t.Context())
	if err == nil || st.Failed != 1 || st.Bundled != 1 || !st.LastSuccess.IsZero() && st.Err == nil {
		t.Fatalf("run %+v, %v", st, err)
	}
	m := readManifestFile(t, dir)
	if len(m.Entries) != 2 || m.Carried() != 1 {
		t.Fatalf("manifest holds %d entries, %d carried over", len(m.Entries), m.Carried())
	}
	for _, e := range m.Entries {
		if (e.Repository == bad) != e.Failed {
			t.Errorf("entry %s: failed %v", e.Repository, e.Failed)
		}
	}
	if b.Status().Err == nil {
		t.Error("the status does not say what failed")
	}
}

// A bundle that takes longer than it may is a repository that could not be bundled: the earlier entry and its file are what the backup
// keeps, marked, and the status the probe shows counts it.
func TestABundleThatTimesOutKeepsTheOldEntryAndTheStatusCountsIt(t *testing.T) {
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
	old := readManifestFile(t, dir).Entries[0]
	push(t, s, org, repo, "main2", "b.txt")
	WithBundleTimeout(time.Nanosecond)(s)
	if _, err := b.RunOnce(t.Context()); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a bundle given no time: %v", err)
	}
	m := readManifestFile(t, dir)
	if len(m.Entries) != 1 || !m.Entries[0].Failed || m.Entries[0].File != old.File || len(m.Entries[0].Refs) != len(old.Refs) {
		t.Fatalf("the manifest holds %+v, want the earlier entry marked as carried over", m.Entries)
	}
	if _, err := os.Stat(filepath.Join(dir, BundlesDir, old.File)); err != nil {
		t.Errorf("the earlier bundle: %v", err)
	}
	if st := b.Status(); st.Failed != 1 || st.Err == nil {
		t.Errorf("the status: %+v", st)
	}
}

func TestABundleNoManifestNamesIsKeptForAWhileAndThenRemoved(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	push(t, s, org, repo, "main", "a.txt")
	clk := clock.NewFake(time.Now())
	b, dir := newBundler(t, s, clk)
	if _, err := b.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	old := readManifestFile(t, dir).Entries[0].File
	push(t, s, org, repo, "main2", "b.txt")
	if _, err := b.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, BundlesDir, old)); err != nil {
		t.Fatalf("the earlier bundle is gone at once: %v", err)
	}
	clk.Advance(bundleKeep + time.Hour)
	// The files are older than the keep time as the clock sees them.
	if _, err := b.RunOnce(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, BundlesDir, old)); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the earlier bundle is still there after the keep time: %v", err)
	}
	now := readManifestFile(t, dir).Entries[0].File
	if _, err := os.Stat(filepath.Join(dir, BundlesDir, now)); err != nil {
		t.Errorf("the bundle the manifest names was removed: %v", err)
	}
}

func TestABundlerRefusesARelativeDirectoryAndAShortInterval(t *testing.T) {
	s := newStorage(t)
	if _, err := NewBundler(s, "relative", time.Hour, machineClock{}, slog.New(slog.DiscardHandler)); !errors.Is(err, ErrBundleDir) {
		t.Errorf("a relative directory: %v", err)
	}
	if _, err := NewBundler(s, t.TempDir(), time.Second, machineClock{}, slog.New(slog.DiscardHandler)); !errors.Is(err, ErrBundleDir) {
		t.Errorf("a short interval: %v", err)
	}
}

func TestOnlyOneRunGoesOnAtATime(t *testing.T) {
	s := newStorage(t)
	b, _ := newBundler(t, s, machineClock{})
	b.mu.Lock()
	b.status.Running = true
	b.mu.Unlock()
	if _, err := b.RunOnce(t.Context()); err == nil {
		t.Error("a second run was started while one was going on")
	}
}
