package role

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

func TestASymlinkedHousekeepingDirectoryIsRefusedWhenStorageOpens(t *testing.T) {
	gitPath := testlib.NeedTool(t, "git")
	root := storageRoot(t)
	if err := os.Symlink(t.TempDir(), filepath.Join(root, ".staging")); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStorage(t.Context(), root, gitPath, execRunner{binary: gitPath}); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("a staging directory that is a link opened storage: %v, want ErrUnsafe", err)
	}
}

func TestAStorageRootThatIsNotPrivateIsRefused(t *testing.T) {
	gitPath := testlib.NeedTool(t, "git")
	root := t.TempDir()
	sharedMode := os.FileMode(0o755)
	if err := os.Chmod(root, sharedMode); err != nil {
		t.Fatal(err)
	}
	if _, err := NewStorage(t.Context(), root, gitPath, execRunner{binary: gitPath}); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("a storage root with mode 0755 opened storage: %v, want ErrUnsafe", err)
	}
}

func TestSweepRefusesALinkedHousekeepingDirectoryWithoutTouchingItsTarget(t *testing.T) {
	s := newStorage(t)
	target := t.TempDir()
	keep := filepath.Join(target, "keep")
	writeFile(t, keep, "do not remove")
	removed := filepath.Join(s.root, ".removed")
	if err := os.Rename(removed, removed+"-old"); err != nil {
		t.Fatal(err)
	}
	symlink(t, target, removed)
	if err := s.Sweep(); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("Sweep followed a linked .removed directory: %v, want ErrUnsafe", err)
	}
	if data, err := os.ReadFile(filepath.Clean(keep)); err != nil || string(data) != "do not remove" {
		t.Fatalf("Sweep touched the link target: %q, %v", data, err)
	}
}

func TestStageChecksTheHousekeepingLayoutAgainBeforeUse(t *testing.T) {
	s := newStorage(t)
	staging := filepath.Join(s.root, ".staging")
	if err := os.Rename(staging, staging+"-old"); err != nil {
		t.Fatal(err)
	}
	symlink(t, t.TempDir(), staging)
	f, err := s.stage()
	if err == nil {
		if cleanErr := unstage(f); cleanErr != nil {
			t.Error(cleanErr)
		}
	}
	if !errors.Is(err, ErrUnsafe) {
		t.Fatalf("staging through a directory replaced by a link gave %v, want ErrUnsafe", err)
	}
}

func TestANestedSymlinkInGitMetadataIsRefused(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	p := mustPath(t, s, org, repo)
	symlink(t, filepath.Join(t.TempDir(), "outside.pack"), filepath.Join(p, "objects", "pack", "redirect.pack"))
	if _, err := s.Exists(org, repo); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("a link among the repository's packs gave %v, want ErrUnsafe", err)
	}
}
