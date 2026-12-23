package main

import (
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/role"
)

// bundledThree makes the bundles of a disk of three repositories with refs, no two alike, and says what the manifest holds of them in
// its order.
func bundledThree(t *testing.T) (dir string, entries []role.BundleEntry) {
	t.Helper()
	clk := gitDoorClock{}
	root := privateRoot(t)
	src, err := role.NewStorage(t.Context(), root, testlib.NeedTool(t, "git"), gitRunner{clk: clk})
	if err != nil {
		t.Fatal(err)
	}
	org := uuid.New()
	for _, branch := range []string{"one", "two", "three"} {
		repo := uuid.New()
		if err = src.Create(t.Context(), org, repo, branch); err != nil {
			t.Fatal(err)
		}
		commitAndPush(t, repoPath(root, org, repo), branch)
	}
	dir = filepath.Join(t.TempDir(), "bundles")
	b, err := role.NewBundler(src, dir, time.Hour, clk, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	_, err = b.RunOnce(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = src.Close(); err != nil {
		t.Fatal(err)
	}
	m, err := readBundleManifest(dir)
	if err != nil || len(m.Entries) != 3 {
		t.Fatalf("the manifest names %d repositories: %v", len(m.Entries), err)
	}
	return dir, m.Entries
}

func restoredRefs(t *testing.T, root string, e role.BundleEntry) {
	t.Helper()
	for _, ref := range e.Refs {
		plainGit(t, t.TempDir(), "--git-dir="+repoPath(root, e.Organization, e.Repository), "show-ref", "--verify", "--quiet", ref.Name)
	}
}

func configFile(t *testing.T, root string, e role.BundleEntry) os.FileInfo {
	t.Helper()
	info, err := os.Stat(filepath.Join(repoPath(root, e.Organization, e.Repository), "config"))
	if err != nil {
		t.Fatal(err)
	}
	return info
}

// hide takes the bundle of an entry away, and gives back the way to put it back.
func hide(t *testing.T, dir string, e role.BundleEntry) (back func()) {
	t.Helper()
	at := filepath.Join(dir, role.BundlesDir, e.File)
	if err := os.Rename(at, at+".away"); err != nil {
		t.Fatal(err)
	}
	return func() {
		t.Helper()
		if err := os.Rename(at+".away", at); err != nil {
			t.Fatal(err)
		}
	}
}

// In a disaster one repository that cannot be restored does not keep the others off the disk: the restore goes on, names what failed,
// and run again it finishes what is left and leaves what it had made.
func TestGitRestoreGoesPastAFailureAndARunAgainFinishes(t *testing.T) {
	dir, e := bundledThree(t)
	root := privateRoot(t)
	back := hide(t, dir, e[1])
	code, _, complained := restoreInto(t, root, dir)
	if code == 0 || !strings.Contains(complained, e[1].Repository.String()) {
		t.Fatalf("exit %d: %q", code, complained)
	}
	if strings.Contains(complained, e[0].Repository.String()) || strings.Contains(complained, e[2].Repository.String()) {
		t.Errorf("repositories that were restored are reported: %q", complained)
	}
	restoredRefs(t, root, e[0])
	restoredRefs(t, root, e[2])
	first := configFile(t, root, e[0])
	back()
	code, out, complained := restoreInto(t, root, dir)
	if code != 0 {
		t.Fatalf("the second run: exit %d: %s", code, complained)
	}
	if !strings.HasPrefix(out, "restored 3 repositories") {
		t.Errorf("said %q", out)
	}
	for _, entry := range e {
		restoredRefs(t, root, entry)
	}
	if !os.SameFile(first, configFile(t, root, e[0])) {
		t.Error("a repository that was restored already was made again")
	}
	if code, _, complained = restoreInto(t, root, dir); code == 0 || !strings.Contains(complained, "holds repositories already") {
		t.Errorf("a finished restore takes another: exit %d, %q", code, complained)
	}
}

// A restore that was killed in the middle of a repository leaves it empty, and the next run makes it again. A repository that holds
// other refs than the manifest's is not one the restore left, and it is not touched.
func TestGitRestoreRedoesAHalfRestoredRepositoryAndNoOther(t *testing.T) {
	dir, e := bundledThree(t)
	root := privateRoot(t)
	backHalf, backOther := hide(t, dir, e[1]), hide(t, dir, e[2])
	if code, _, complained := restoreInto(t, root, dir); code == 0 {
		t.Fatalf("exit 0: %s", complained)
	}
	backHalf()
	backOther()
	s, err := role.NewStorage(t.Context(), root, testlib.NeedTool(t, "git"), gitRunner{clk: gitDoorClock{}})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range e[1:] {
		if err = s.Create(t.Context(), entry.Organization, entry.Repository, "main"); err != nil {
			t.Fatal(err)
		}
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	commitAndPush(t, repoPath(root, e[2].Organization, e[2].Repository), "somebody-else")
	code, _, complained := restoreInto(t, root, dir)
	if code == 0 || !strings.Contains(complained, e[2].Repository.String()) || strings.Contains(complained, e[1].Repository.String()) {
		t.Fatalf("exit %d: %q", code, complained)
	}
	restoredRefs(t, root, e[1])
	plainGit(t, t.TempDir(), "--git-dir="+repoPath(root, e[2].Organization, e[2].Repository), "show-ref", "--verify", "--quiet", "refs/heads/somebody-else")
}
