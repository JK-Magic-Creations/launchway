package judging

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

// A kept store unused for keepUnused goes; past keepBytes in all, the least lately used go first, never one used
// within keepRecent; a state directory a killed judge left goes after keepRecent.
func TestPruneRemovesWhatIsOldAndWhatIsPastTheSize(t *testing.T) {
	cache := t.TempDir()
	now := time.Now()
	store := func(name string, usedAgo time.Duration, size int64) string {
		dir := filepath.Join(cache, "repos", "r", "tools", name)
		if err := os.MkdirAll(filepath.Join(dir, "tree"), 0o700); err != nil {
			t.Fatal(err)
		}
		for file, body := range map[string]string{complete: "", "size": strconv.FormatInt(size, 10), "used": ""} {
			if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		at := now.Add(-usedAgo)
		if err := os.Chtimes(filepath.Join(dir, "used"), at, at); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	old := store("old", keepUnused+time.Hour, 1)
	lru := store("lru", 3*24*time.Hour, keepBytes/2)
	mid := store("mid", 2*24*time.Hour, keepBytes/2)
	fresh := store("fresh", time.Hour, keepBytes)
	state := filepath.Join(cache, "state.x")
	if err := os.Mkdir(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(state, now.Add(-2*keepRecent), now.Add(-2*keepRecent)); err != nil {
		t.Fatal(err)
	}
	if err := prune(cache, now); err != nil {
		t.Fatal(err)
	}
	for dir, kept := range map[string]bool{old: false, lru: false, mid: false, fresh: true, state: false} {
		if _, err := os.Stat(dir); (err == nil) != kept {
			t.Errorf("%s: kept %v, want %v", filepath.Base(dir), err == nil, kept)
		}
	}
	if err := prune(filepath.Join(cache, "none"), now); err != nil {
		t.Errorf("a cache that is not there yet: %v", err)
	}
}

// The judge prunes as of the time its file system dates a file written now.
func TestPruneNowTakesTheTimeFromTheFileSystem(t *testing.T) {
	cache := t.TempDir()
	state := filepath.Join(cache, "state.x")
	if err := os.Mkdir(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := pruneNow(cache); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(state); err != nil {
		t.Fatalf("a state directory made now was pruned: %v", err)
	}
	old := time.Unix(0, 0)
	if err := os.Chtimes(state, old, old); err != nil {
		t.Fatal(err)
	}
	if err := pruneNow(cache); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(state); err == nil {
		t.Fatal("an old state directory was kept")
	}
	if err := pruneNow(filepath.Join(cache, "none")); err == nil {
		t.Fatal("a cache that is not there was pruned")
	}
}

// Judges that share a cache prune it side by side.
func TestPruneNowSideBySide(t *testing.T) {
	cache := t.TempDir()
	errs := make(chan error, 8)
	for range 8 {
		go func() { errs <- pruneNow(cache) }()
	}
	for range 8 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if left, err := os.ReadDir(cache); err != nil || len(left) != 0 {
		t.Fatalf("left in the cache: %v %v", left, err)
	}
}

// A store another judge or build removed after it was listed is already gone: no error. Any other failure to read one still is.
func TestReadStoresTreatsAStoreThatVanishedAsGone(t *testing.T) {
	cache := t.TempDir()
	gone := filepath.Join(cache, "repos", "r", "tools", "key.build.123")
	kept, errs := readStores([]string{gone})
	if len(kept) != 0 || len(errs) != 0 {
		t.Fatalf("a store that no longer exists: kept %v, errors %v", kept, errs)
	}
	file := filepath.Join(cache, "plain")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, errs = readStores([]string{filepath.Join(file, "under")}); len(errs) != 1 {
		t.Fatalf("a store that cannot be read for another reason is an error: %v", errs)
	}
}
