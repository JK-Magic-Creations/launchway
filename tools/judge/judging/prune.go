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
	stores, err := filepath.Glob(filepath.Join(cache, "repos", "*", "*", "*"))
	if err != nil {
		return err
	}
	var kept []keptStore
	var errs []error
	for _, dir := range stores {
		if strings.HasPrefix(filepath.Base(dir), ".") {
			continue
		}
		s := keptStore{dir: dir}
		info, statErr := os.Stat(filepath.Join(dir, "used"))
		if errors.Is(statErr, fs.ErrNotExist) {
			info, statErr = os.Stat(dir)
		}
		if statErr != nil {
			errs = append(errs, statErr)
			continue
		}
		s.used = info.ModTime()
		if text, readErr := os.ReadFile(filepath.Join(dir, "size")); readErr == nil {
			s.size, _ = strconv.ParseInt(strings.TrimSpace(string(text)), 10, 64) // a size that cannot be read counts as 0
		}
		kept = append(kept, s)
	}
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
	states, err := filepath.Glob(filepath.Join(cache, "state.*"))
	if err != nil {
		return errors.Join(append(errs, err)...)
	}
	for _, dir := range states {
		if info, statErr := os.Stat(dir); statErr == nil && now.Sub(info.ModTime()) > keepRecent {
			errs = append(errs, sandbox.RemoveAll(dir))
		}
	}
	return errors.Join(errs...)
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

// markUsed records that a kept store is in use now, and its size when that is not recorded yet.
func markUsed(dir, tree string) error {
	now := time.Now()
	used := filepath.Join(dir, "used")
	if err := os.WriteFile(used, nil, 0o600); err != nil {
		return err
	}
	if err := os.Chtimes(used, now, now); err != nil {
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
