package judging

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/tools/judge/sandbox"
)

// What the judge keeps is pruned when a judge starts: a kept store unused for keepUnused is removed; past keepBytes in
// all, the least lately used go first, but never one used within keepRecent (a judge may be using it; no run lasts
// that long); a state directory that a killed judge left is removed after keepRecent.
const (
	keepUnused = 14 * 24 * time.Hour
	keepBytes  = 32 << 30
	keepRecent = 24 * time.Hour
)

// keptStore is one directory of the kept cache: repos/REPO/KIND/KEY.
type keptStore struct {
	dir  string
	used time.Time
	size int64
}

// prune prunes the cache (see keepUnused). A store is moved out of place before it is removed, so a judge finds it
// whole or not at all; one another judge removed first is no error.
func prune(cache string, now time.Time) error {
	stores, err := below(filepath.Join(cache, "repos"), 3)
	if err != nil {
		return err
	}
	kept, errs := readStores(stores)
	slices.SortFunc(kept, func(a, b keptStore) int { return a.used.Compare(b.used) })
	var total int64
	for _, s := range kept {
		total += s.size
	}
	for _, s := range kept {
		age := now.Sub(s.used)
		if age > keepUnused || total > keepBytes && age > keepRecent {
			errs = append(errs, removeWhole(s.dir))
			total -= s.size
		}
	}
	states, err := below(cache, 1)
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, dir := range states {
		if !strings.HasPrefix(filepath.Base(dir), "state.") {
			continue
		}
		if info, statErr := os.Stat(dir); statErr == nil && now.Sub(info.ModTime()) > keepRecent {
			errs = append(errs, sandbox.RemoveAll(dir))
		}
	}
	return errors.Join(errs...)
}

// below are the paths depth levels under dir; none where dir is not a directory.
func below(dir string, depth int) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []string
	for _, e := range entries {
		path := filepath.Join(dir, e.Name())
		if depth == 1 {
			out = append(out, path)
			continue
		}
		under, err := below(path, depth-1)
		if err != nil {
			return nil, err
		}
		out = append(out, under...)
	}
	return out, nil
}

// pruneNow prunes the cache as of now by the clock that dates the files in it: the time a file written now is dated
// (the file is removed again).
func pruneNow(cache string) error {
	mark, err := os.CreateTemp(cache, "now.") // each judge its own: judges share a cache
	if err != nil {
		return err
	}
	info, err := mark.Stat()
	if err = errors.Join(err, mark.Close(), os.Remove(mark.Name())); err != nil {
		return err
	}
	return prune(cache, info.ModTime())
}

// readStores reads when each kept store was last used, and its recorded size (0 when none is recorded).
func readStores(stores []string) ([]keptStore, []error) {
	var kept []keptStore
	var errs []error
	for _, dir := range stores {
		if strings.HasPrefix(filepath.Base(dir), ".") {
			continue
		}
		s := keptStore{dir: dir}
		info, err := os.Stat(filepath.Join(dir, "used"))
		if errors.Is(err, fs.ErrNotExist) {
			info, err = os.Stat(dir)
		}
		if errors.Is(err, fs.ErrNotExist) {
			continue // removed or moved by another judge or build since it was listed: already gone
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		s.used = info.ModTime()
		s.size, err = recordedSize(dir)
		if errors.Is(err, fs.ErrNotExist) {
			continue // removed between the two reads
		}
		if err != nil {
			errs = append(errs, err)
			continue
		}
		kept = append(kept, s)
	}
	return kept, errs
}

// recordedSize is the size recorded in a kept store, 0 when none is recorded (a store made before sizes were).
func recordedSize(dir string) (int64, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return 0, err
	}
	text, err := root.ReadFile("size")
	err = errors.Join(err, root.Close())
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return strconv.ParseInt(strings.TrimSpace(string(text)), 10, 64)
}

// removeWhole moves dir aside under a hidden name, then removes it.
func removeWhole(dir string) error {
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		return err
	}
	aside := filepath.Join(filepath.Dir(dir), ".prune-"+hex.EncodeToString(b))
	if err := os.Rename(dir, aside); errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return sandbox.RemoveAll(aside)
}

// markUsed records that a kept store is in use now (the time the file "used" is written: opening a file to truncate
// it marks it changed, even an empty one), and its size when that is not recorded yet.
func markUsed(dir, tree string) error {
	if err := os.WriteFile(filepath.Join(dir, "used"), nil, 0o600); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "size")); err == nil {
		return nil
	}
	var size int64
	walkErr := filepath.WalkDir(tree, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if info, infoErr := d.Info(); infoErr == nil && info.Mode().IsRegular() {
			size += info.Size()
		}
		return nil
	})
	if walkErr != nil {
		return walkErr
	}
	return os.WriteFile(filepath.Join(dir, "size"), []byte(strconv.FormatInt(size, 10)), 0o600)
}
