package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
)

// A repository gathers loose objects and a pack for every push. It is worth packing once it holds this many of either; below that the
// walk of every object would cost more than it gives back.
const (
	maintainLoose = 256
	maintainPacks = 8
	// unreachableKept is how long an object nothing points at is kept, in a cruft pack, before a later run drops it: long enough
	// for a push that was in flight, a reader that had the old refs, and a person who moved a branch by mistake.
	unreachableKept = "2.weeks.ago"
	// maintainTimeout bounds one run.
	maintainTimeout = 30 * time.Minute
)

// Maintain packs a repository that has gathered many loose objects or packs, and does nothing to one that has not, or that another
// run is at work on, or that is not there. Nothing that a ref reaches is ever removed, and it is safe while the repository is read and pushed to: Git
// removes only the packs and objects it has written again. It is safe to repeat and to stop at any point.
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
	if !s.startMaintaining(l.key) {
		return nil
	}
	defer s.stopMaintaining(l.key)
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
	// The cruft pack takes what nothing reaches, so that it leaves the loose objects and goes once it is older than the time kept.
	for _, args := range [][]string{{"repack", "-d", "-q", "--cruft", "--cruft-expiration=" + unreachableKept}, {"pack-refs", "--all"}, {"prune-packed", "-q"}} {
		if err = s.writeCommand(ctx, l, args...); err != nil {
			return err
		}
	}
	return nil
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
		return fmt.Errorf("role: git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return nil
}

func (s *Storage) startMaintaining(key repoKey) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.maintaining[key] {
		return false
	}
	if s.maintaining == nil {
		s.maintaining = map[repoKey]bool{}
	}
	s.maintaining[key] = true
	return true
}

func (s *Storage) stopMaintaining(key repoKey) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.maintaining, key)
}
