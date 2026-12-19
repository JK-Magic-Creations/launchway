package role

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// The lock is on the root directory, so there is no file for anyone to delete and recreate under a running process, and a second
// process is refused whatever is done to the directory's files.
func TestTheRootIsLockedThroughItsDirectoryAndNoLockFileIsMade(t *testing.T) {
	root := storageRoot(t)
	first := openStorage(t, root)
	if _, err := os.Lstat(filepath.Join(root, ".lock")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("a lock file was made in the root: %v", err)
	}
	// Whatever is done to the files of the root, the lock stays on the directory.
	for _, name := range []string{".lock", ".highwater"} {
		if err := os.Remove(filepath.Join(root, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			t.Fatal(err)
		}
	}
	gitPath := testlib.NeedTool(t, "git")
	if _, err := NewStorage(t.Context(), root, gitPath, execRunner{binary: gitPath}); !errors.Is(err, ErrRootLocked) {
		t.Fatalf("a second storage after the files of the root were removed: %v, want ErrRootLocked", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
}

// A root on a file system whose locks cannot be trusted is refused when the storage is opened, and one on an ordinary file system is not.
func TestARootOnAFileSystemThatCannotHoldItsLockIsRefused(t *testing.T) {
	gitPath := testlib.NeedTool(t, "git")
	for _, typ := range []int64{0x6969, 0xFF534D42, 0xFE534D42, 0x517B, 0x65735546, 0x01021997, 0x00C36400, 0x5346414F, 0x0BD00BD0, 0x47504653} {
		name := unreliableFilesystem(typ)
		root := storageRoot(t)
		_, err := NewStorage(t.Context(), root, gitPath, execRunner{binary: gitPath}, func(s *Storage) {
			s.statfs = func(int) (int64, error) { return typ, nil }
		})
		if !errors.Is(err, ErrRootVolume) {
			t.Errorf("a root on %s (%#x): %v, want ErrRootVolume", name, typ, err)
		}
		// The refused root is not left locked.
		s, oerr := NewStorage(t.Context(), root, gitPath, execRunner{binary: gitPath})
		if oerr != nil {
			t.Errorf("the root left locked by a refused open on %s: %v", name, oerr)
			continue
		}
		if err = s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	for _, typ := range []int64{0xEF53, 0x58465342, 0x01021994, 0x9123683E} { // ext4, xfs, tmpfs, btrfs
		s, err := NewStorage(t.Context(), storageRoot(t), gitPath, execRunner{binary: gitPath}, func(s *Storage) {
			s.statfs = func(int) (int64, error) { return typ, nil }
		})
		if err != nil {
			t.Errorf("a root on the file system %#x: %v", typ, err)
			continue
		}
		if err = s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	// A volume that cannot be looked at is not trusted either.
	if _, err := NewStorage(t.Context(), storageRoot(t), gitPath, execRunner{binary: gitPath}, func(s *Storage) {
		s.statfs = func(int) (int64, error) { return 0, errors.New("no") }
	}); err == nil {
		t.Error("a root whose file system could not be looked at was accepted")
	}
}

// A sweep of .removed reads and erases no more than the scan bound in one call, however many it is allowed to erase, and says that
// more are left.
func TestASweepReadsAndErasesNoMoreThanTheScanBoundAtATime(t *testing.T) {
	clk := clock.NewFake(time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC))
	s := newStorageWith(t, WithRetention(clk, DefaultRetention))
	day := filepath.Join(s.root, ".removed", "2026-01-01")
	if err := os.MkdirAll(day, 0o700); err != nil {
		t.Fatal(err)
	}
	const total = removedScan + 50
	for i := range total {
		if err := os.Mkdir(filepath.Join(day, "e"+strconv.Itoa(i)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	more, err := s.SweepRemoved(total * 2)
	if err != nil || !more {
		t.Fatalf("the first sweep: more %v, %v, want more", more, err)
	}
	if left, rerr := os.ReadDir(day); rerr != nil || len(left) != total-removedScan {
		t.Fatalf("the first sweep left %d entries (%v), want %d: it erased more than the scan bound", len(left), rerr, total-removedScan)
	}
	if more, err = s.SweepRemoved(total * 2); err != nil || more {
		t.Fatalf("the second sweep: more %v, %v", more, err)
	}
	if _, err = os.Lstat(day); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("the emptied day is still there: %v", err)
	}
}
