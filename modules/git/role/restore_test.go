package role

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// The disk a restore fills can be nearly full, and the restore sweeps nothing: a failed attempt erases the copy it half made. What was
// on the disk before the attempt is kept, dated today, and the failure says where.
func TestAFailedRestoreOfARepositoryKeepsTheOldCopyAndNoHalfMadeOne(t *testing.T) {
	clk := clock.NewFake(time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC))
	root := storageRoot(t)
	s := openStorage(t, root, WithRetention(clk, DefaultRetention))
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "trunk"); err != nil {
		t.Fatal(err)
	}
	push(t, s, org, repo, "trunk", "a.txt")
	dir, _ := openBundleDir(t)
	e, err := s.Bundle(t.Context(), org, repo, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Delete(t.Context(), org, repo); err != nil {
		t.Fatal(err)
	}
	before := under(t, root, ".removed")
	restore, err := s.BeginRestore()
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Create(t.Context(), org, repo, "trunk"); err != nil {
		t.Fatal(err)
	}
	// The bundle is the one recorded, and what is made from it is not what the entry says.
	e.Refs = append(slices.Clone(e.Refs), BundleRef{Name: "refs/heads/zzz", Hash: strings.Repeat("a", 40)})
	err = restore.Repository(t.Context(), e, filepath.Join(dir.Name(), e.File))
	if err == nil {
		t.Fatal("a restore of a ref with no object succeeded")
	}
	kept := under(t, root, ".removed")
	if len(kept) != len(before)+1 {
		t.Errorf("under .removed: %v, before the restore %v: want one more, the copy that was there", kept, before)
	}
	var moved *movedAsideError
	if !errors.As(err, &moved) || !slices.Contains(kept, moved.At) || filepath.Dir(moved.At) != filepath.Join(root, ".removed", "2026-12-23") {
		t.Errorf("the failure does not name where the old copy is, under today: %v", err)
	}
	if left := under(t, root, ".erasing"); len(left) != 0 {
		t.Errorf("left under .erasing: %v", left)
	}
}

// under is what the directories of one of the storage's own directories hold, or the names in it that are not directories of entries.
func under(t *testing.T, root, name string) []string {
	t.Helper()
	pattern := filepath.Join(root, name, "*")
	if name == ".removed" {
		pattern = filepath.Join(root, name, "*", "*")
	}
	found, err := filepath.Glob(pattern)
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// bundledAndRestored is a repository with two commits, bundled, taken off the disk and put back by a restore that goes on.
func bundledAndRestored(t *testing.T) (s *Storage, root string, restore *Restore, e BundleEntry, path string) {
	t.Helper()
	clk := clock.NewFake(time.Date(2026, 12, 23, 9, 0, 0, 0, time.UTC))
	root = storageRoot(t)
	s = openStorage(t, root, WithRetention(clk, DefaultRetention))
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "trunk"); err != nil {
		t.Fatal(err)
	}
	push(t, s, org, repo, "trunk", "a.txt")
	push(t, s, org, repo, "more", "b.txt")
	dir, _ := openBundleDir(t)
	e, err := s.Bundle(t.Context(), org, repo, dir)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Delete(t.Context(), org, repo); err != nil {
		t.Fatal(err)
	}
	if restore, err = s.BeginRestore(); err != nil {
		t.Fatal(err)
	}
	return s, root, restore, e, filepath.Join(dir.Name(), e.File)
}

// A shallow repository lacks history and Git's check of it says nothing, so it is not one to keep: it is made again from its bundle.
func TestARestoreDoesNotKeepAShallowRepository(t *testing.T) {
	s, root, restore, e, path := bundledAndRestored(t)
	if err := s.RestoreBundle(t.Context(), e, path); err != nil {
		t.Fatal(err)
	}
	shallow := filepath.Join(mustPath(t, s, e.Organization, e.Repository), "shallow")
	if err := os.WriteFile(shallow, []byte(e.Refs[0].Hash+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	before := len(under(t, root, ".removed"))
	if err := restore.Repository(t.Context(), e, path); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(shallow); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the repository is shallow still: %v", err)
	}
	if got := len(under(t, root, ".removed")); got != before+1 {
		t.Errorf("%d under .removed, want %d: the shallow copy is kept", got, before+1)
	}
}

// A copy that was moved aside and then not flushed is still moved: the failure says where it is.
func TestAMoveAsideThatFailsOnTheFlushSaysWhereTheCopyWent(t *testing.T) {
	s, root, restore, e, path := bundledAndRestored(t)
	if err := s.Create(t.Context(), e.Organization, e.Repository, "trunk"); err != nil {
		t.Fatal(err)
	}
	full := errors.New("no room to flush")
	s.syncer = func(rel string) error {
		if rel == ".removed" {
			return full
		}
		return nil
	}
	before := under(t, root, ".removed")
	err := restore.Repository(t.Context(), e, path)
	if !errors.Is(err, full) {
		t.Fatalf("a flush that failed: %v", err)
	}
	var moved *movedAsideError
	if !errors.As(err, &moved) || slices.Contains(before, moved.At) || !slices.Contains(under(t, root, ".removed"), moved.At) {
		t.Errorf("the failure does not say where the copy went: %v", err)
	}
}
