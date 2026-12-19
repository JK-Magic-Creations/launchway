package role

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// removedEntries are the entries kept under .removed, as day/name, oldest day first.
func removedEntries(t *testing.T, s *Storage) []string {
	t.Helper()
	days, err := os.ReadDir(filepath.Join(s.root, ".removed"))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range days {
		entries, rerr := os.ReadDir(filepath.Join(s.root, ".removed", d.Name()))
		if rerr != nil {
			t.Fatal(rerr)
		}
		for _, e := range entries {
			names = append(names, filepath.Join(d.Name(), e.Name()))
		}
	}
	return names
}

// elapse lets time pass while the server runs: the clock moves in steps and the storage sees each, as it does with the work that
// makes it look at the clock (every removal and every sweep).
func elapse(t *testing.T, s *Storage, clk *clock.Fake, d time.Duration) {
	t.Helper()
	for d > 0 {
		step := min(d, ClockGap/2)
		clk.Advance(step)
		if _, err := s.stamp(); err != nil {
			t.Fatal(err)
		}
		d -= step
	}
}

// A removed repository is whole under .removed for the retention, through a restart, and is erased only after it. An operator can
// move it back.
func TestARemovedRepositoryIsKeptWholeForTheRetentionThroughARestartAndErasedAfterIt(t *testing.T) {
	clk := clock.NewFake(time.Now())
	root := storageRoot(t)
	s := openStorage(t, root, WithRetention(clk, DefaultRetention))
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	if err := s.Remove(t.Context(), org, repo); err != nil {
		t.Fatal(err)
	}
	kept := removedEntries(t, s)
	if len(kept) != 1 {
		t.Fatalf("%d entries under .removed, want 1", len(kept))
	}
	if _, err := os.Stat(filepath.Join(root, ".removed", kept[0], "HEAD")); err != nil {
		t.Fatalf("the removed repository is not whole under .removed: %v", err)
	}
	// A restart inside the period: the same root, a new process, a sweep.
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	clk.Advance(DefaultRetention - time.Hour)
	s = openStorage(t, root, WithRetention(clk, DefaultRetention), WithTrustedClock(today(clk)))
	if err := s.Sweep(); err != nil {
		t.Fatal(err)
	}
	if got := removedEntries(t, s); !slices.Equal(got, kept) {
		t.Fatalf("a sweep inside the retention left %v, want %v", got, kept)
	}
	moveBack(t, s, kept[0], org, repo)
	if err := s.Remove(t.Context(), org, repo); err != nil {
		t.Fatal(err)
	}
	// Removed again, it is kept again from now, and erased after the period.
	elapse(t, s, clk, DefaultRetention-time.Hour)
	if err := s.Sweep(); err != nil || len(removedEntries(t, s)) != 1 {
		t.Fatalf("a sweep inside the new period: %v, %v", err, removedEntries(t, s))
	}
	elapse(t, s, clk, ClockGap+3*24*time.Hour)
	if err := s.Sweep(); err != nil {
		t.Fatal(err)
	}
	if got := removedEntries(t, s); len(got) != 0 {
		t.Fatalf("a sweep after the retention left %v", got)
	}
}

// moveBack is the operator's way back: the removed directory is moved to its address and the repository is served again.
func moveBack(t *testing.T, s *Storage, name string, org, repo uuid.UUID) {
	t.Helper()
	path, err := s.path(org, repo)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err = os.Rename(filepath.Join(s.root, ".removed", name), path); err != nil {
		t.Fatal(err)
	}
	if ok, eerr := s.Exists(org, repo); eerr != nil || !ok {
		t.Fatalf("the repository moved back is not served: %v, %v", ok, eerr)
	}
}

// SweepRemoved erases at most a limit of expired entries a call, and says when more are left.
func TestSweepRemovedErasesABoundedNumberOfExpiredEntries(t *testing.T) {
	clk := clock.NewFake(time.Now())
	s := newStorageWith(t, WithRetention(clk, DefaultRetention))
	org := newID(t)
	for range 5 {
		repo := newID(t)
		if err := s.Create(t.Context(), org, repo, "main"); err != nil {
			t.Fatal(err)
		}
		if err := s.Remove(t.Context(), org, repo); err != nil {
			t.Fatal(err)
		}
	}
	elapse(t, s, clk, DefaultRetention+ClockGap+48*time.Hour)
	for step, want := range []struct {
		more bool
		left int
	}{{true, 3}, {true, 1}, {false, 0}} {
		more, err := s.SweepRemoved(2)
		if err != nil {
			t.Fatal(err)
		}
		if got := len(removedEntries(t, s)); more != want.more || got != want.left {
			t.Fatalf("step %d: more %v, %d left; want %v and %d", step, more, got, want.more, want.left)
		}
	}
	if _, err := s.SweepRemoved(0); err == nil {
		t.Error("a limit of 0 was taken")
	}
}

// A retention below the least, or with no clock, is refused when the storage is opened; without one nothing is ever erased.
func TestARetentionBelowTheLeastOrWithoutAClockIsRefused(t *testing.T) {
	gitPath := testlib.NeedTool(t, "git")
	for name, opt := range map[string]StorageOption{
		"an hour":      WithRetention(clock.NewFake(time.Now()), time.Hour),
		"no clock":     WithRetention(nil, DefaultRetention),
		"a zero value": WithRetention(clock.NewFake(time.Now()), 0),
	} {
		if _, err := NewStorage(t.Context(), storageRoot(t), gitPath, execRunner{binary: gitPath}, opt); !errors.Is(err, ErrRetention) {
			t.Errorf("%s: %v, want ErrRetention", name, err)
		}
	}
	s := newStorage(t) // no retention: Delete keeps, nothing erases
	org, repo := newID(t), newID(t)
	if err := errors.Join(s.Create(t.Context(), org, repo, "main"), s.Remove(t.Context(), org, repo), s.Sweep()); err != nil {
		t.Fatal(err)
	}
	if got := removedEntries(t, s); len(got) != 1 {
		t.Errorf("with no retention set a sweep left %v, want the repository kept", got)
	}
}

// One process holds a storage root: a second is refused with a clear error until the first lets go.
func TestOneProcessHoldsAStorageRoot(t *testing.T) {
	root := storageRoot(t)
	first := openStorage(t, root)
	gitPath := testlib.NeedTool(t, "git")
	if _, err := NewStorage(t.Context(), root, gitPath, execRunner{binary: gitPath}); !errors.Is(err, ErrRootLocked) {
		t.Fatalf("a second storage on the root: %v, want ErrRootLocked", err)
	}
	if err := first.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := NewStorage(t.Context(), root, gitPath, execRunner{binary: gitPath})
	if err != nil {
		t.Fatalf("the root after the first let go: %v", err)
	}
	if err = second.Close(); err != nil {
		t.Fatal(err)
	}
}

// flushes records every flush the storage makes.
type flushes struct {
	mu    sync.Mutex
	paths []string
}

func (f *flushes) sync(rel string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.paths = append(f.paths, rel)
	return nil
}

func (f *flushes) reset() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := f.paths
	f.paths = nil
	return out
}

// A repository acknowledged as made has its files, its directory, every directory above it down from the repositories, and the
// place it was built flushed; a removal flushes where it left and where it went. A repeated Ensure flushes again.
func TestMakingAndRemovingARepositoryFlushesEveryNameItMakes(t *testing.T) {
	var rec flushes
	s := newStorageWith(t, func(s *Storage) { s.syncer = rec.sync })
	org, repo := newID(t), newID(t)
	if err := s.Create(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	id := repo.String()
	dir := filepath.Join("repositories", org.String(), id[len(id)-2:])
	got := rec.reset()
	for _, want := range []string{filepath.Join(dir, id+".git"), filepath.Join(dir, id+".git", "HEAD"), dir, filepath.Join("repositories", org.String()), "repositories", ".tmp"} {
		if !slices.Contains(got, want) {
			t.Errorf("Create did not flush %s; it flushed %v", want, got)
		}
	}
	if err := s.Ensure(t.Context(), org, repo, "main"); err != nil {
		t.Fatal(err)
	}
	if got = rec.reset(); !slices.Contains(got, dir) || !slices.Contains(got, filepath.Join(dir, id+".git", "HEAD")) {
		t.Errorf("Ensure of a repository that is there flushed %v, want it flushed again", got)
	}
	if err := s.Remove(t.Context(), org, repo); err != nil {
		t.Fatal(err)
	}
	got = rec.reset()
	for _, want := range []string{".removed", dir} {
		if !slices.Contains(got, want) {
			t.Errorf("Remove did not flush %s; it flushed %v", want, got)
		}
	}
}

// Junk where a repository or a shard should be does not stall the erasure of an Organization: a repository in the wrong shard, a plain
// file where a shard directory should be and a link are erased (the link, not what it leads to), bounded by the call's limit. An
// Organization that is being deleted keeps nothing, so nothing of it waits under .removed.
func TestJunkInAnOrganizationDoesNotStallItsErasureAndNothingOfItIsKept(t *testing.T) {
	clk := clock.NewFake(time.Now())
	s := newStorageWith(t, WithRetention(clk, DefaultRetention))
	org := newID(t)
	good := newID(t)
	if err := s.Create(t.Context(), org, good, "main"); err != nil {
		t.Fatal(err)
	}
	base := filepath.Join(s.root, "repositories", org.String())
	stray := uuid.New()
	wrong := "00"
	if strings.HasSuffix(stray.String(), "00") {
		wrong = "01"
	}
	if err := os.MkdirAll(filepath.Join(base, wrong, stray.String()+".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(base, "zz"), []byte("not a shard"), 0o600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.Mkdir(outside, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(outside, "kept"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(base, "yy")); err != nil {
		t.Fatal(err)
	}
	done := false
	for range 10 {
		var err error
		if done, err = s.RemoveOrganization(t.Context(), org, 2); err != nil {
			t.Fatal(err)
		}
		if done {
			break
		}
	}
	if !done {
		t.Fatal("the erasure of an Organization with junk in it did not finish")
	}
	if _, err := os.Stat(base); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the Organization's directory is still there: %v", err)
	}
	if got := removedEntries(t, s); len(got) != 0 {
		t.Errorf("the erasure of an Organization left %v under .removed", got)
	}
	if _, err := os.Stat(filepath.Join(outside, "kept")); err != nil {
		t.Errorf("the link led the erasure out of the Organization: %v", err)
	}
}

// An erasure whose context has ended says not done and no error, and does no more: the sweep calls again.
func TestAnErasureWhoseContextEndedDoesNoMoreAndSaysNotDone(t *testing.T) {
	s := newStorage(t)
	org := newID(t)
	for range 3 {
		if err := s.Create(t.Context(), org, newID(t), "main"); err != nil {
			t.Fatal(err)
		}
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for range 3 {
		if done, err := s.RemoveOrganization(ctx, org, 100); done || err != nil {
			t.Fatalf("with an ended context: done %v, %v", done, err)
		}
	}
	if n := repositoriesOf(t, s, org); n != 3 {
		t.Errorf("%d repositories left, want 3: an ended context erases nothing", n)
	}
	if done, err := s.RemoveOrganization(t.Context(), org, 100); !done || err != nil {
		t.Fatalf("the next call: done %v, %v", done, err)
	}
}

// List reads only the Organization's own directory, and only what is a repository in its own shard.
func TestListNamesTheRepositoriesOfOneOrganizationAndNothingElse(t *testing.T) {
	s := newStorage(t)
	org, other := newID(t), newID(t)
	var want []uuid.UUID
	for range 4 {
		repo := newID(t)
		want = append(want, repo)
		if err := s.Create(t.Context(), org, repo, "main"); err != nil {
			t.Fatal(err)
		}
	}
	if err := s.Create(t.Context(), other, newID(t), "main"); err != nil {
		t.Fatal(err)
	}
	got, err := s.List(org, 100)
	if err != nil || len(got) != 4 {
		t.Fatalf("List: %v, %v", got, err)
	}
	for _, id := range want {
		if !slices.Contains(got, id) {
			t.Errorf("%s is missing from %v", id, got)
		}
	}
	if two, lerr := s.List(org, 2); lerr != nil || len(two) != 2 {
		t.Errorf("a limit of 2: %v, %v", two, lerr)
	}
	if none, lerr := s.List(newID(t), 5); lerr != nil || len(none) != 0 {
		t.Errorf("an Organization with nothing: %v, %v", none, lerr)
	}
	if _, err = s.List(uuid.Nil, 5); err == nil {
		t.Error("the zero id was listed")
	}
}
