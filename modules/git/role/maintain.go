package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// A repository gathers loose objects and a pack for every push. It is worth packing once it holds this many of either; below that the
// walk of every object would cost more than it gives back.
const (
	maintainLoose = 256
	maintainPacks = 8
	// maintainTimeout bounds one run.
	maintainTimeout = 30 * time.Minute
	// leftOverAge is how old a temporary file of a pack must be to be taken for one a stopped run left behind.
	leftOverAge = 24 * time.Hour
)

// repackSettings bound what a run uses on a server whose processors and memory are a pod's and not the machine's: one thread, a
// small window and cache for deltas, and no delta at all for a large file.
func repackSettings() []string {
	return []string{"-c", "pack.threads=1", "-c", "pack.windowMemory=64m", "-c", "pack.deltaCacheSize=64m", "-c", "core.bigFileThreshold=32m"}
}

// Maintain packs a repository that has gathered many loose objects or packs, and does nothing to one that has not, or that another
// run is at work on, or that is not there. One repository is packed at a time on a server, and none without twice its size free
// (gitview.ErrMaintainLater, gitview.ErrMaintainNoRoom). No object is removed, reached by a ref or not: pull request revisions and
// the commits runs were made of are named only in the database. It is safe while the repository is read and pushed to, and to repeat
// and to stop at any point.
func (s *Storage) Maintain(ctx context.Context, org, repo uuid.UUID) error {
	return s.maintain(ctx, org, repo, maintainLoose, maintainPacks)
}

func (s *Storage) maintain(ctx context.Context, org, repo uuid.UUID, loose, packs int64) (err error) {
	l, err := s.acquire(org, repo)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	if err != nil {
		return err
	}
	defer l.release()
	ctx, end := leaseContext(ctx, l)
	defer func() { err = errors.Join(err, end()) }()
	ctx, cancel := context.WithTimeout(ctx, maintainTimeout)
	defer cancel()
	out, err := s.readCommand(ctx, l, "count-objects", "-v")
	if err != nil {
		return err
	}
	if counted(out, "count") < loose && counted(out, "packs") < packs {
		return nil
	}
	mine, others := s.startMaintaining(l.key)
	if !mine {
		if others {
			return gitview.ErrMaintainLater
		}
		return nil
	}
	defer s.stopMaintaining(l.key)
	if err = s.removeLeftOvers(l.path); err != nil {
		return err
	}
	if err = s.roomToRepack(l.path, (counted(out, "size")+counted(out, "size-pack"))*1024); err != nil {
		return err
	}
	// The cruft pack takes what nothing reaches, so that it leaves the loose objects; it never expires.
	repack := append(repackSettings(), "repack", "-d", "-q", "--cruft", "--cruft-expiration=never")
	for _, args := range [][]string{repack, {"pack-refs", "--all"}, {"prune-packed", "-q"}} {
		if err = s.writeCommand(ctx, l, args...); err != nil {
			return err
		}
	}
	return nil
}

// removeLeftOvers removes the temporary files of a pack that a run or a push that was stopped left, once they are old enough that
// nothing is still writing them. Their age is read by the storage's clock, and nothing is removed without a clock or while it cannot
// be trusted (see checkClock): a clock far ahead would take a file that is being written for an old one.
func (s *Storage) removeLeftOvers(repo string) error {
	if s.clk == nil {
		return nil
	}
	now := s.clk.Now()
	if err := s.checkClock(now, nil); errors.Is(err, ErrClock) {
		return nil
	} else if err != nil {
		return err
	}
	dir := filepath.Join(repo, "objects", "pack")
	entries, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), "tmp_") && !strings.HasPrefix(e.Name(), ".tmp-") {
			continue
		}
		info, ierr := e.Info()
		if errors.Is(ierr, fs.ErrNotExist) {
			continue
		}
		if ierr != nil {
			return ierr
		}
		if now.Sub(info.ModTime()) > leftOverAge {
			if err = os.Remove(filepath.Join(dir, e.Name())); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return err
			}
		}
	}
	return nil
}

// roomToRepack refuses a run that may fill the disk: a repack writes the objects again before it removes what held them.
func (s *Storage) roomToRepack(repo string, held int64) error {
	free := s.free
	if free == nil {
		free = freeBytes
	}
	left, err := free(repo)
	if err != nil {
		return err
	}
	if left < 2*float64(held) {
		return gitview.ErrMaintainNoRoom
	}
	return nil
}

// freeBytes is the room the disk of a directory has left, in floating point, which no size of a disk overflows.
func freeBytes(dir string) (float64, error) {
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return float64(st.Bavail) * float64(st.Bsize), nil
}

// counted is one number of what count-objects -v printed, 0 when it is not there.
func counted(out, name string) int64 {
	for _, line := range strings.Split(out, "\n") {
		if v, ok := strings.CutPrefix(line, name+": "); ok {
			n, err := strconv.ParseInt(v, 10, 64)
			if err == nil {
				return n
			}
		}
	}
	return 0
}

// writeCommand runs one Git command that changes the repository of a lease, with every file it writes flushed.
func (s *Storage) writeCommand(ctx context.Context, l *lease, args ...string) error {
	if err := l.verify(); err != nil {
		return err
	}
	var stdout, stderr bytes.Buffer
	c := gitCommand{repo: l.path, gitDir: l.path, args: args, fsyncAll: true}
	if err := s.git.runner.Run(ctx, s.git.process(c, nil, &limitedBuffer{buf: &stdout, max: 64 << 10}, &limitedBuffer{buf: &stderr, max: 64 << 10})); err != nil {
		return fmt.Errorf("role: git %s: %w: %s", subcommand(args), err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// subcommand is the Git command among the arguments, after the settings given with -c.
func subcommand(args []string) string {
	for len(args) > 2 && args[0] == "-c" {
		args = args[2:]
	}
	return args[0]
}

// startMaintaining takes the server's one place for a run. others says the place is held by another repository.
func (s *Storage) startMaintaining(key repoKey) (mine, others bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.maintaining) > 0 {
		return false, !s.maintaining[key]
	}
	if s.maintaining == nil {
		s.maintaining = map[repoKey]bool{}
	}
	s.maintaining[key] = true
	return true, false
}

func (s *Storage) stopMaintaining(key repoKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.maintaining, key)
}
