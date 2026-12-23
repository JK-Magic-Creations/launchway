package main

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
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

// forgetRestored takes the line of a repository out of the record of an unfinished restore: a run killed after it put the repository
// back and before it wrote that down leaves the disk so.
func forgetRestored(t *testing.T, root string, e role.BundleEntry) {
	t.Helper()
	dir := openRoot(t, root)
	text, err := dir.ReadFile(".restore-progress")
	if err != nil {
		t.Fatal(err)
	}
	var kept []string
	for _, line := range strings.Split(string(text), "\n") {
		if !strings.Contains(line, e.Repository.String()) {
			kept = append(kept, line)
		}
	}
	if err = dir.WriteFile(".restore-progress", []byte(strings.Join(kept, "\n")), 0o600); err != nil {
		t.Fatal(err)
	}
}

// openRoot is a directory the test writes in, closed when the test ends.
func openRoot(t *testing.T, path string) *os.Root {
	t.Helper()
	root, err := os.OpenRoot(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := root.Close(); err != nil {
			t.Error(err)
		}
	})
	return root
}

func damage(t *testing.T, dir string, e role.BundleEntry) {
	t.Helper()
	if err := openRoot(t, dir).WriteFile(filepath.Join(role.BundlesDir, e.File), []byte("not a bundle"), 0o600); err != nil {
		t.Fatal(err)
	}
}

// removedRepositories are the directories the storage moved out of their addresses, as paths under .removed.
func removedRepositories(t *testing.T, root string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(root, ".removed", "*", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

// stoppedRestore restores a disk on which the last of three repositories fails, so the restore is left unfinished.
func stoppedRestore(t *testing.T) (dir, root string, e []role.BundleEntry) {
	t.Helper()
	dir, e = bundledThree(t)
	root = privateRoot(t)
	back := hide(t, dir, e[2])
	if code, _, complained := restoreInto(t, root, dir); code == 0 {
		t.Fatalf("exit 0: %s", complained)
	}
	back()
	return dir, root, e
}

// A repository that was restored whole and not written down is the good copy: a run made again keeps it where it is, whatever has
// happened to its bundle since.
func TestGitRestoreKeepsAWholeRepositoryItDidNotWriteDown(t *testing.T) {
	dir, root, e := stoppedRestore(t)
	forgetRestored(t, root, e[0])
	damage(t, dir, e[0])
	first := configFile(t, root, e[0])
	code, _, complained := restoreInto(t, root, dir)
	if code != 0 {
		t.Errorf("exit %d: %s", code, complained)
	}
	restoredRefs(t, root, e[0])
	if !os.SameFile(first, configFile(t, root, e[0])) {
		t.Error("the whole repository was made again")
	}
	if got := removedRepositories(t, root); len(got) != 0 {
		t.Errorf("moved aside: %v", got)
	}
}

// loseObjects takes every object out of a repository and leaves its refs, as a disk that lost writes does.
func loseObjects(t *testing.T, root string, e role.BundleEntry) {
	t.Helper()
	objects := filepath.Join(repoPath(root, e.Organization, e.Repository), "objects")
	entries, err := os.ReadDir(objects)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range entries {
		if err = os.RemoveAll(filepath.Join(objects, d.Name())); err != nil {
			t.Fatal(err)
		}
		if err = os.Mkdir(filepath.Join(objects, d.Name()), 0o700); err != nil {
			t.Fatal(err)
		}
	}
}

// A repository that has to be made again is not moved out of its address unless its bundle is there to make it from.
func TestGitRestoreMovesNothingItCannotReplace(t *testing.T) {
	dir, root, e := stoppedRestore(t)
	forgetRestored(t, root, e[0])
	loseObjects(t, root, e[0])
	damage(t, dir, e[0])
	first := configFile(t, root, e[0])
	code, _, complained := restoreInto(t, root, dir)
	if code == 0 || !strings.Contains(complained, e[0].Repository.String()) {
		t.Fatalf("exit %d: %q", code, complained)
	}
	if !os.SameFile(first, configFile(t, root, e[0])) {
		t.Error("the repository was moved although its bundle cannot replace it")
	}
	if got := removedRepositories(t, root); len(got) != 0 {
		t.Errorf("moved aside: %v", got)
	}
}

// A disk with a restore that is not finished may hold a repository that is there and empty. Neither storage-adopt nor the server takes
// it for the disk, until the restore is finished or the operator gives it up by name.
func TestAnUnfinishedRestoreIsNeitherAdoptedNorServed(t *testing.T) {
	appURL := testlib.DatabaseURL(t)
	pool, err := data.Open(t.Context(), data.Config{URL: appURL, Name: "launchway-restore-test"})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err = startRoot(t, pool, privateRoot(t), ""); err != nil {
		t.Fatal(err)
	}
	_, root, e := stoppedRestore(t)
	adoption := []string{"-trust-database", "-i-have-verified", "restored from the bundles"}
	const unfinished = "a restore that is not finished"
	if code, text := adopt(t, appURL, root, adoption...); code == 0 || !strings.Contains(text, unfinished) {
		t.Errorf("an adopt: exit %d, %q", code, text)
	}
	if err = startRoot(t, pool, root, ""); !errors.Is(err, role.ErrRestoreUnfinished) {
		t.Errorf("a start: %v", err)
	}
	var out, errOut bytes.Buffer
	if code := gitRestore(t.Context(), []string{"-git-root", root, "-give-up", "-git-binary", testlib.NeedTool(t, "git")}, &out, &errOut); code != 0 {
		t.Fatalf("give up: exit %d: %s", code, errOut.String())
	}
	// The two that were restored are written down, so neither is named.
	if strings.Contains(out.String(), e[0].Repository.String()) {
		t.Errorf("said %q", out.String())
	}
	if code, text := adopt(t, appURL, root, adoption...); code != 0 {
		t.Fatalf("an adopt after giving up: exit %d, %q", code, text)
	}
	if err = startRoot(t, pool, root, ""); err != nil {
		t.Errorf("a start after giving up: %v", err)
	}
}

// Giving up names the repositories that are there and were not written down as restored, since they are served as they are; and there is
// nothing to give up on a disk with no unfinished restore.
func TestGivingUpARestoreNamesWhatWasNotRestored(t *testing.T) {
	_, root, e := stoppedRestore(t)
	forgetRestored(t, root, e[0])
	giveUp := func() (int, string, string) {
		var out, errOut bytes.Buffer
		code := gitRestore(t.Context(), []string{"-git-root", root, "-give-up", "-git-binary", testlib.NeedTool(t, "git")}, &out, &errOut)
		return code, out.String(), errOut.String()
	}
	code, out, complained := giveUp()
	if code != 0 || !strings.Contains(out, e[0].Repository.String()) || strings.Contains(out, e[1].Repository.String()) {
		t.Fatalf("exit %d: %q %q", code, out, complained)
	}
	if code, _, complained = giveUp(); code == 0 || !strings.Contains(complained, "no unfinished restore") {
		t.Errorf("a second time: exit %d, %q", code, complained)
	}
}

// A repository that was written down, lost, taken away by the operator and then only half made again is not one that is restored: the
// line outlives the repository it was written for.
func TestGitRestoreMakesAgainARecordedRepositoryThatIsEmpty(t *testing.T) {
	dir, root, e := stoppedRestore(t)
	at := repoPath(root, e[0].Organization, e[0].Repository)
	// A power cut leaves it unreadable, and the run refuses it.
	if err := openRoot(t, at).WriteFile("config", []byte("torn"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, _, complained := restoreInto(t, root, dir); code == 0 || !strings.Contains(complained, e[0].Repository.String()) {
		t.Fatalf("an unreadable repository: exit %d, %q", code, complained)
	}
	halfMadeAgain := func() {
		t.Helper()
		// The operator moves it away, and the next run is killed after it made the repository and before it set the refs.
		if err := os.Rename(at, filepath.Join(t.TempDir(), "moved.git")); err != nil {
			t.Fatal(err)
		}
		s, err := role.NewStorage(t.Context(), root, testlib.NeedTool(t, "git"), gitRunner{clk: gitDoorClock{}})
		if err != nil {
			t.Fatal(err)
		}
		if err = s.Create(t.Context(), e[0].Organization, e[0].Repository, "main"); err != nil {
			t.Fatal(err)
		}
		if err = s.Close(); err != nil {
			t.Fatal(err)
		}
	}
	halfMadeAgain()
	code, _, complained := restoreInto(t, root, dir)
	if code != 0 {
		t.Fatalf("the run after: exit %d: %s", code, complained)
	}
	restoredRefs(t, root, e[0])
}

// brokenOutput is an output that cannot be written to.
type brokenOutput struct{}

func (brokenOutput) Write([]byte) (int, error) { return 0, io.ErrClosedPipe }

// The list of what was not restored cannot be had again once the restore is given up, so a run that cannot say it does not give up.
func TestGivingUpARestoreSaysWhatWasNotRestoredBeforeItEndsIt(t *testing.T) {
	_, root, e := stoppedRestore(t)
	forgetRestored(t, root, e[0])
	args := []string{"-git-root", root, "-give-up", "-git-binary", testlib.NeedTool(t, "git")}
	var errOut bytes.Buffer
	if code := gitRestore(t.Context(), args, brokenOutput{}, &errOut); code == 0 {
		t.Fatal("exit 0 with nothing said")
	}
	var out bytes.Buffer
	if code := gitRestore(t.Context(), args, &out, &errOut); code != 0 || !strings.Contains(out.String(), e[0].Repository.String()) {
		t.Errorf("a run again: exit %d, %q %q", code, out.String(), errOut.String())
	}
}

// Git sets the refs of a restore one file at a time, so a run that was killed can leave a recorded repository that was remade with some
// of its refs and not the others. That is not a restored one either: it is refused by name, and made again once it is moved away.
func TestGitRestoreRefusesARecordedRepositoryWithPartOfItsRefs(t *testing.T) {
	dir, root, e := stoppedRestore(t)
	at := repoPath(root, e[0].Organization, e[0].Repository)
	away := func() {
		t.Helper()
		if err := os.Rename(at, filepath.Join(t.TempDir(), "moved.git")); err != nil {
			t.Fatal(err)
		}
	}
	away()
	s, err := role.NewStorage(t.Context(), root, testlib.NeedTool(t, "git"), gitRunner{clk: gitDoorClock{}})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Create(t.Context(), e[0].Organization, e[0].Repository, "one"); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(); err != nil {
		t.Fatal(err)
	}
	// The objects are all there and one of the refs is, as a kill between two refs leaves it.
	plainGit(t, t.TempDir(), "--git-dir="+at, "bundle", "unbundle", filepath.Join(dir, role.BundlesDir, e[0].File))
	plainGit(t, t.TempDir(), "--git-dir="+at, "update-ref", e[0].Refs[0].Name, e[0].Refs[0].Hash)
	code, _, complained := restoreInto(t, root, dir)
	if code == 0 || !strings.Contains(complained, e[0].Repository.String()) {
		t.Fatalf("part of the refs: exit %d, %q", code, complained)
	}
	away()
	if code, _, complained = restoreInto(t, root, dir); code != 0 {
		t.Fatalf("moved away and run again: exit %d: %s", code, complained)
	}
	restoredRefs(t, root, e[0])
}

// A recorded repository that is no longer what was restored is served as it is too, so giving up names it.
func TestGivingUpARestoreNamesARecordedRepositoryThatIsNotWhatWasRestored(t *testing.T) {
	_, root, e := stoppedRestore(t)
	dropRefs := func(entry role.BundleEntry, refs []role.BundleRef) {
		t.Helper()
		for _, ref := range refs {
			plainGit(t, t.TempDir(), "--git-dir="+repoPath(root, entry.Organization, entry.Repository), "update-ref", "-d", ref.Name)
		}
	}
	dropRefs(e[0], e[0].Refs[:1]) // part of its refs
	dropRefs(e[1], e[1].Refs)     // none
	var out, errOut bytes.Buffer
	code := gitRestore(t.Context(), []string{"-git-root", root, "-give-up", "-git-binary", testlib.NeedTool(t, "git")}, &out, &errOut)
	if code != 0 || !strings.Contains(out.String(), e[0].Repository.String()) || !strings.Contains(out.String(), e[1].Repository.String()) {
		t.Errorf("exit %d: %q %q", code, out.String(), errOut.String())
	}
}
