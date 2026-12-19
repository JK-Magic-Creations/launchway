package role

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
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
	return s.lockRoot()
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

// lockRoot takes the exclusive lock on the storage root, which lasts until Close or the end of the process.
func (s *Storage) lockRoot() error {
	f, err := s.dirs.OpenFile(".lock", os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return fmt.Errorf("role: open the storage lock: %w", err)
	}
	if err = syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return errors.Join(fmt.Errorf("%w: %s", ErrRootLocked, s.root), f.Close())
	}
	s.lock = f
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

// now is the storage's time for naming what it moves aside; the zero time without a clock.
func (s *Storage) now() time.Time {
	if s.clk == nil {
		return time.Time{}
	}
	return s.clk.Now()
}

// removedName is the name under .removed of something moved aside: the label (the repository's id, or "junk-" and what was found),
// the time in Unix seconds, and a random part so two moves never meet.
func (s *Storage) removedName(label string) string {
	return filepath.Join(".removed", label+"-"+strconv.FormatInt(s.now().Unix(), 10)+"-"+uuid.NewString())
}

var removedPattern = regexp.MustCompile(`^.+-([0-9]+)-[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// removedAt is when an entry of .removed was moved there: from its name, or from its modification time when the name is not one the
// storage made.
func removedAt(name string, info fs.FileInfo) time.Time {
	if m := removedPattern.FindStringSubmatch(name); m != nil {
		if secs, err := strconv.ParseInt(m[1], 10, 64); err == nil && secs > 0 {
			return time.Unix(secs, 0)
		}
	}
	return info.ModTime()
}

// SweepRemoved erases the entries of .removed that have been there for the retention, at most limit of them, and says whether
// expired entries may remain. Without a clock it erases nothing. An entry that is not yet old is never touched, so a repository
// deleted by mistake is whole under .removed for the whole period.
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
	names, err := s.readDir(".removed", -1)
	if err != nil {
		return false, err
	}
	slices.Sort(names)
	now := s.clk.Now()
	erased := 0
	for _, name := range names {
		info, lerr := s.dirs.Lstat(filepath.Join(".removed", name))
		if lerr != nil {
			if errors.Is(lerr, fs.ErrNotExist) {
				continue
			}
			return false, lerr
		}
		if now.Sub(removedAt(name, info)) < s.retention {
			continue
		}
		if erased == limit {
			return true, nil
		}
		// Removal is relative to the verified root, so a path swap cannot turn it into deletion outside the storage tree.
		if err = s.dirs.RemoveAll(filepath.Join(".removed", name)); err != nil {
			return false, fmt.Errorf("role: erase an expired removed repository: %w", err)
		}
		erased++
	}
	return false, nil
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
