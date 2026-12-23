package role

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// Maintenance packs what pushes left, keeps every object a ref reaches and, for a time, what none reaches any more.
func TestMaintenancePacksARepositoryAndLosesNothing(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	for _, name := range []string{"a", "b", "c"} {
		alice.commit(work, name, name, name)
		alice.must(work, "push", "--quiet", "origin", "main")
	}
	alice.must(work, "push", "--quiet", "origin", "main:side")
	gone := strings.TrimSpace(alice.commit(work, "d", "d", "d"))
	alice.must(work, "push", "--quiet", "origin", "main:side")
	alice.must(work, "push", "--quiet", "origin", ":side")
	before := alice.must(work, "ls-remote", "origin")
	path, err := h.storage.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	counts := func() (loose, packs int64) {
		out := h.client("alice").must(path, "count-objects", "-v")
		return counted(out, "count"), counted(out, "packs")
	}
	if loose, packs := counts(); loose == 0 && packs < 2 {
		t.Fatalf("nothing to pack: %d loose objects in %d packs", loose, packs)
	}
	if err = h.storage.maintain(t.Context(), org, repo, 1, 1); err != nil {
		t.Fatal(err)
	}
	// The reachable objects are in one pack and what nothing reaches in another.
	if loose, packs := counts(); loose != 0 || packs > 2 {
		t.Errorf("after the run: %d loose objects in %d packs", loose, packs)
	}
	// What no ref reaches any more is kept, however old it is: pull request revisions and runs name it.
	h.client("alice").must(path, "cat-file", "-e", gone)
	// Old enough that the default of Git would drop it: every file of the objects is three weeks old, and another run keeps it.
	ageObjects(t, path)
	if err = h.storage.maintain(t.Context(), org, repo, 0, 0); err != nil {
		t.Fatal(err)
	}
	h.client("alice").must(path, "cat-file", "-e", gone)
	h.client("alice").must(path, "fsck", "--full", "--strict", "--no-progress")
	if after := alice.must(work, "ls-remote", "origin"); after != before {
		t.Errorf("the refs changed: %q, were %q", after, before)
	}
	again := alice.workdir(h.url(org, repo))
	alice.must(again, "fetch", "--quiet", "origin")
	if log := alice.must(again, "log", "--format=%s", "origin/main"); log != "c\nb\na\n" {
		t.Errorf("a clone after the run holds %q", log)
	}
	// A repository with little to pack is left alone, and one that is not there is no error.
	if err = h.storage.Maintain(t.Context(), org, repo); err != nil {
		t.Errorf("a second run: %v", err)
	}
	if err = h.storage.Maintain(t.Context(), org, newID(t)); err != nil {
		t.Errorf("a repository that is not there: %v", err)
	}
}

// ageObjects makes every file of the objects of a repository three weeks old.
func ageObjects(t *testing.T, repo string) {
	t.Helper()
	root, err := os.OpenRoot(filepath.Join(repo, "objects"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if cerr := root.Close(); cerr != nil {
			t.Error(cerr)
		}
	})
	old := time.Now().Add(-21 * 24 * time.Hour)
	if err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, werr error) error {
		if werr != nil || d.IsDir() {
			return werr
		}
		return root.Chtimes(name, old, old)
	}); err != nil {
		t.Fatal(err)
	}
}

// Temporary pack files a stopped run left are removed once they are a day old, and another repository waits while one is packed.
func TestMaintenanceClearsLeftOversAndPacksOneRepositoryAtATime(t *testing.T) {
	h := newHarness(t)
	org, repo, other := newID(t), newID(t), newID(t)
	for _, r := range []uuid.UUID{repo, other} {
		h.repository(org, r, "main", policy{writers: people("alice")})
	}
	path, err := h.storage.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	pack := filepath.Join(path, "objects", "pack")
	old, fresh := filepath.Join(pack, "tmp_pack_old"), filepath.Join(pack, ".tmp-123-pack-fresh")
	for _, name := range []string{old, fresh} {
		if err = os.WriteFile(name, []byte("left"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	before := time.Now().Add(-leftOverAge - time.Hour)
	if err = os.Chtimes(old, before, before); err != nil {
		t.Fatal(err)
	}
	mine, _ := h.storage.startMaintaining(repoKey{org: org, repo: other})
	if err = h.storage.maintain(t.Context(), org, repo, 0, 0); !mine || !errors.Is(err, gitview.ErrMaintainLater) {
		t.Errorf("while another repository is packed: %v", err)
	}
	h.storage.stopMaintaining(repoKey{org: org, repo: other})
	if err = h.storage.maintain(t.Context(), org, repo, 0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err = os.Stat(old); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("an old temporary file: %v", err)
	}
	if _, err = os.Stat(fresh); err != nil {
		t.Errorf("a fresh temporary file: %v", err)
	}
}

// A repository that does not fit twice on what is left of the disk is not packed, and nothing of it is touched.
func TestARepositoryWithoutRoomForItselfTwiceIsNotPacked(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "a", "a")
	alice.must(work, "push", "--quiet", "origin", "main")
	path, err := h.storage.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	loose := func() int64 { return counted(alice.must(path, "count-objects", "-v"), "count") }
	before := loose()
	h.storage.free = func(string) (float64, error) { return 1, nil }
	if err = h.storage.maintain(t.Context(), org, repo, 0, 0); !errors.Is(err, gitview.ErrMaintainNoRoom) {
		t.Errorf("with a byte left: %v", err)
	}
	if got := loose(); got != before || before == 0 {
		t.Errorf("%d loose objects, %d before", got, before)
	}
}
