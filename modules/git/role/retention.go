package role

import (
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// This file is what keeps a removed repository recoverable and a power cut from losing a repository that was acknowledged.
//
// A repository is never erased when it is deleted: Delete renames its directory into .removed and stops. The directory is intact
// there, so an operator can move it back, until SweepRemoved erases it, which it does only once the retention has passed.

// Retention of what is under .removed: the default, and the least the storage accepts.
const (
	DefaultRetention = 7 * 24 * time.Hour
	MinRetention     = 24 * time.Hour
)

// ErrRetention is a retention shorter than MinRetention, or one given with no clock to measure it.
var ErrRetention = errors.New("role: the retention of removed repositories is at least one day and needs a clock")

// ErrRootLocked is a storage root that another process already holds. One process owns one storage root: two servers on one
// volume would sweep and erase under each other.
var ErrRootLocked = errors.New("role: another process holds this storage root")

// StorageOption changes how a Storage is opened.
type StorageOption func(*Storage)

// WithRetention gives the storage the clock that dates what Delete moves under .removed, and how long it is kept before
// SweepRemoved may erase it (at least MinRetention). Without it nothing under .removed is ever erased.
func WithRetention(clk clock.Clock, retention time.Duration) StorageOption {
	return func(s *Storage) { s.clk, s.retention = clk, retention }
}

// configure applies the options, checks them and the root, and takes the root's lock.
func (s *Storage) configure(opts []StorageOption) error {
	for _, o := range opts {
		o(s)
	}
	if err := s.checkRetention(); err != nil {
		return err
	}
	if err := s.checkRoot(); err != nil {
		return err
	}
	if err := s.lockRoot(); err != nil {
		return err
	}
	return s.loadMark()
}

func (s *Storage) checkRetention() error {
	if s.clk == nil && s.retention == 0 {
		return nil
	}
	if s.clk == nil || s.retention < MinRetention {
		return ErrRetention
	}
	return nil
}

// Close gives up the storage root: the lock is released and the root handle closed. Requests in flight must have ended.
func (s *Storage) Close() error {
	if s.closed {
		return nil
	}
	s.closed = true
	var errs []error
	if s.lock != nil {
		errs = append(errs, s.lock.Close())
		s.lock = nil
	}
	return errors.Join(append(errs, s.dirs.Close())...)
}

// removedDay is the layout of the name of a day's directory under .removed (the day in UTC).
const removedDay = "2006-01-02"

// removedName is the name under .removed of a repository moved aside to be kept: a directory for the day it was moved, and in it the
// label (the repository's id) and a random part so two moves never meet. Days keep the listing of the sweep short: it reads the few
// day directories, and only the ones whose whole day is past the retention.
func removedName(label string, at time.Time) string {
	return filepath.Join(".removed", at.UTC().Format(removedDay), label+"-"+uuid.NewString())
}

// erasingName is where a repository of an Organization that is being erased waits for its files to be erased at once: a directory
// of its own, so a crash that leaves one is erased by the next Sweep whatever the clock says, and .removed holds only day directories.
func erasingName(label string) string {
	return filepath.Join(".erasing", label+"-"+uuid.NewString())
}

// removedScan is the most names the sweep reads from a directory in one call, so a sweep of a large .removed is bounded in time and
// memory: the day directories (a few, one per day of the retention) and, in one day, only as many entries as the sweep may erase.
const removedScan = 1024

// SweepRemoved erases the entries of .removed that have been there for the retention, at most limit of them, and says whether
// expired entries may remain. Without a clock it erases nothing. An entry that is not yet old is never touched, so a repository
// deleted by mistake is whole under .removed for the whole period.
//
// A day's directory is erased only when the whole day, plus the retention, plus ClockGap is past by the clock, so an entry is kept
// at least the retention and at most a few days longer. The clock is checked first (see checkClock); a clock that cannot be trusted
// makes the sweep do nothing and return ErrClock.
func (s *Storage) SweepRemoved(limit int) (more bool, err error) {
	if limit < 1 {
		return false, fmt.Errorf("role: the limit of a sweep of .removed is at least 1, not %d", limit)
	}
	if s.clk == nil {
		return false, nil
	}
	if err = s.checkRoots(); err != nil {
		return false, err
	}
	names, err := s.readDir(".removed", removedScan)
	if err != nil {
		return false, err
	}
	days := slices.DeleteFunc(names, func(n string) bool { _, perr := time.Parse(removedDay, n); return perr != nil })
	slices.Sort(days)
	now := s.clk.Now()
	if err = s.checkClock(now, days); err != nil {
		return false, err
	}
	left := limit
	for _, day := range days {
		t, perr := time.Parse(removedDay, day)
		if perr != nil {
			continue
		}
		if now.Sub(t.AddDate(0, 0, 1)) < s.retention+ClockGap {
			break // the days are sorted: the rest are newer
		}
		done, derr := s.eraseDay(filepath.Join(".removed", day), &left)
		if derr != nil || !done {
			return !done && derr == nil, derr
		}
	}
	return false, nil
}

// eraseDay erases the entries of one day directory that has expired, as many as *left allows, and then the directory when it is
// empty. It says whether the day is done.
func (s *Storage) eraseDay(rel string, left *int) (done bool, err error) {
	n := min(*left, removedScan)
	entries, err := s.readDir(rel, n+1)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return true, nil
		}
		return false, err
	}
	for _, e := range entries[:min(len(entries), n)] {
		// Removal is relative to the verified root, so a path swap cannot turn it into deletion outside the storage tree.
		if err = s.dirs.RemoveAll(filepath.Join(rel, e)); err != nil {
			return false, fmt.Errorf("role: erase an expired removed repository: %w", err)
		}
		*left--
	}
	if len(entries) > n {
		return false, nil // the day holds more than this call may erase
	}
	// An empty directory goes; one that still holds something (made since) stays.
	if rerr := s.dirs.Remove(rel); rerr != nil && !errors.Is(rerr, fs.ErrNotExist) && !errors.Is(rerr, syscall.ENOTEMPTY) {
		return false, rerr
	}
	return true, nil
}

// syncPath flushes one file or directory below the root to disk.
func (s *Storage) syncPath(rel string) error {
	if s.syncer != nil {
		return s.syncer(rel)
	}
	f, err := s.dirs.Open(rel)
	if err != nil {
		return fmt.Errorf("role: open %s to flush it: %w", rel, err)
	}
	return errors.Join(f.Sync(), f.Close())
}

// syncTree flushes a directory and everything in it, and then the directories above it up to the one named top.
func (s *Storage) syncTree(rel string) error {
	var errs []error
	errs = append(errs, fs.WalkDir(s.dirs.FS(), filepath.ToSlash(rel), func(path string, _ fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return s.syncPath(filepath.FromSlash(path))
	}))
	return errors.Join(errs...)
}

// syncParents flushes the directories from the parent of rel up to and including top, so each name made on the way is on disk.
func (s *Storage) syncParents(rel, top string) error {
	var errs []error
	for dir := filepath.Dir(rel); ; dir = filepath.Dir(dir) {
		errs = append(errs, s.syncPath(dir))
		if dir == top || dir == "." || dir == string(filepath.Separator) {
			break
		}
	}
	return errors.Join(errs...)
}

// List says which repositories of an Organization are on disk, at most limit of them, by the id in each directory name. It reads
// only repositories/<the Organization's id>.
func (s *Storage) List(org uuid.UUID, limit int) ([]uuid.UUID, error) {
	if org == uuid.Nil || limit < 1 {
		return nil, fmt.Errorf("%w: a listing needs an Organization and a limit of at least 1", ErrNotFound)
	}
	if err := s.checkRoots(); err != nil {
		return nil, err
	}
	orgDir := filepath.Join("repositories", org.String())
	shards, err := s.readDir(orgDir, -1)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	slices.Sort(shards)
	var out []uuid.UUID
	for _, shard := range shards {
		found, rerr := s.listShard(filepath.Join(orgDir, shard), shard, limit-len(out))
		if rerr != nil {
			return nil, rerr
		}
		if out = append(out, found...); len(out) == limit {
			return out, nil
		}
	}
	return out, nil
}

// listShard names at most limit repositories of one shard directory: the entries that are a repository's id and .git, in the shard
// the id ends in. A shard that is not a directory has none.
func (s *Storage) listShard(rel, shard string, limit int) ([]uuid.UUID, error) {
	names, err := s.readDir(rel, limit+1)
	if errors.Is(err, fs.ErrNotExist) || errors.Is(err, syscall.ENOTDIR) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var out []uuid.UUID
	for _, name := range names {
		id, ok := strings.CutSuffix(name, ".git")
		repo, perr := uuid.Parse(id)
		if !ok || perr != nil || repo.String() != id || id[len(id)-2:] != shard {
			continue
		}
		if out = append(out, repo); len(out) == limit {
			break
		}
	}
	return out, nil
}
