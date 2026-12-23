package role

import (
	"errors"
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
