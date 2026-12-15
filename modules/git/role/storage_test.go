package role

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
)

func newStorage(t *testing.T) *Storage {
	t.Helper()
	gitPath := testlib.NeedTool(t, "git")
	s, err := NewStorage(t.TempDir(), gitPath, execRunner{binary: gitPath})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestARepositoryIsKeptUnderTheIdsOfItsOrganizationAndItselfAndNeverItsName(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "trunk"); err != nil {
		t.Fatal(err)
	}
	p, err := s.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	rel, err := filepath.Rel(s.root, p)
	if err != nil {
		t.Fatal(err)
	}
	id := repo.String()
	if want := filepath.Join("repositories", org.String(), id[len(id)-2:], id+".git"); rel != want {
		t.Fatalf("a repository is kept at %s, want %s", rel, want)
	}
	head, err := os.ReadFile(filepath.Clean(filepath.Join(p, "HEAD")))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(string(head)); got != "ref: refs/heads/trunk" {
		t.Fatalf("HEAD is %q, but the default branch given was trunk (the old product fixed it to main)", got)
	}
	if entries, err := os.ReadDir(filepath.Join(p, "hooks")); err == nil && len(entries) > 0 {
		t.Fatalf("a new repository holds %d sample hooks; it must hold none", len(entries))
	}
}

func TestCreateExistsAndDeleteAnswerForEachRepositoryAlone(t *testing.T) {
	s := newStorage(t)
	org, a, b := newID(t), newID(t), newID(t)
	if ok, err := s.Exists(org, a); err != nil || ok {
		t.Fatalf("a repository nobody made exists: %v, %v", ok, err)
	}
	if err := s.Create(t.Context(), org, a, "main"); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(t.Context(), org, a, "main"); !errors.Is(err, ErrExists) {
		t.Fatalf("a second Create of one repository gave %v, want ErrExists", err)
	}
	if err := s.Create(t.Context(), org, b, "main"); err != nil {
		t.Fatal(err)
	}
	if err := s.Delete(org, a); err != nil {
		t.Fatal(err)
	}
	if ok, err := s.Exists(org, a); err != nil || ok {
		t.Fatalf("a deleted repository exists: %v, %v", ok, err)
	}
	if ok, err := s.Exists(org, b); err != nil || !ok {
		t.Fatalf("the other repository was lost by a delete: %v, %v", ok, err)
	}
	if err := s.Delete(org, a); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a second Delete gave %v, want ErrNotFound", err)
	}
	if entries, err := os.ReadDir(filepath.Join(s.root, ".removed")); err != nil || len(entries) != 0 {
		t.Fatalf("a delete left %d entries waiting under .removed (%v)", len(entries), err)
	}
	if err := s.Create(t.Context(), org, a, "main"); err != nil {
		t.Fatalf("a deleted repository's id cannot be used again: %v", err)
	}
}

func TestAnIdThatIsNotAUUIDOrIsZeroReachesNoDirectory(t *testing.T) {
	s := newStorage(t)
	if _, err := s.path(uuid.Nil, newID(t)); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the zero Organization id gave %v", err)
	}
	if err := s.Create(t.Context(), newID(t), uuid.Nil, "main"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("the zero repository id gave %v", err)
	}
}

func TestADefaultBranchGitRefusesIsRefusedAndLeavesNothingBehind(t *testing.T) {
	s := newStorage(t)
	org := newID(t)
	for _, branch := range []string{"a..b", "-x", "has space", "", "ends.lock", "refs/heads/main/"} {
		repo := newID(t)
		err := s.Create(t.Context(), org, repo, branch)
		if err == nil {
			// Git accepts some of these ("refs/heads/main/" is not a branch name, and "" means its own default): the test is that nothing
			// unreadable is made.
			if ok, eerr := s.Exists(org, repo); eerr != nil || !ok {
				t.Fatalf("branch %q was accepted and left no repository: %v", branch, eerr)
			}
			continue
		}
		if !errors.Is(err, ErrBranch) {
			t.Fatalf("branch %q gave %v, want ErrBranch", branch, err)
		}
		if ok, eerr := s.Exists(org, repo); ok || eerr != nil {
			t.Fatalf("a refused branch %q left a repository (%v)", branch, eerr)
		}
	}
	entries, err := os.ReadDir(filepath.Join(s.root, ".tmp"))
	if err != nil || len(entries) != 0 {
		t.Fatalf("a refused Create left %d entries under .tmp (%v)", len(entries), err)
	}
}

func TestARepositoryThatBorrowsObjectsIsNotServed(t *testing.T) {
	s := newStorage(t)
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	p := mustPath(t, s, org, repo)
	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(p, "objects", "info", "alternates"), []byte(other+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.open(org, repo); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("a repository with alternates gave %v, want ErrUnsafe", err)
	}
}

func TestARepositoryThatIsALinkIsNotServed(t *testing.T) {
	s := newStorage(t)
	org, repo, other := newID(t), newID(t), newID(t)
	if err := s.Create(t.Context(), org, other, "main"); err != nil {
		t.Fatal(err)
	}
	target, p := mustPath(t, s, org, other), mustPath(t, s, org, repo)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		t.Fatal(err)
	}
	if _, err := s.open(org, repo); !errors.Is(err, ErrUnsafe) {
		t.Fatalf("a link in the place of a repository gave %v, want ErrUnsafe", err)
	}
}

func TestSweepErasesWhatACrashLeftBehind(t *testing.T) {
	s := newStorage(t)
	for _, d := range []string{".removed/x", ".tmp/new-1"} {
		if err := os.MkdirAll(filepath.Join(s.root, d, "sub"), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Sweep(); err != nil {
		t.Fatal(err)
	}
	for _, d := range []string{".removed", ".tmp"} {
		if entries, err := os.ReadDir(filepath.Join(s.root, d)); err != nil || len(entries) != 0 {
			t.Fatalf("%s still holds %d entries (%v)", d, len(entries), err)
		}
	}
}

func TestStorageNeedsAbsolutePathsAndARunner(t *testing.T) {
	gitPath := testlib.NeedTool(t, "git")
	if _, err := NewStorage("relative/root", gitPath, execRunner{binary: gitPath}); err == nil {
		t.Fatal("a relative root was accepted")
	}
	if _, err := NewStorage(t.TempDir(), "git", execRunner{binary: gitPath}); !errors.Is(err, errBinary) {
		t.Fatalf("a binary found on the search path gave %v, want errBinary", err)
	}
	if _, err := NewStorage(t.TempDir(), gitPath, nil); err == nil {
		t.Fatal("no runner was accepted")
	}
}

func mustPath(t *testing.T, s *Storage, org, repo uuid.UUID) string {
	t.Helper()
	p, err := s.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	return p
}
