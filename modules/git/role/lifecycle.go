package role

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/google/uuid"
)

// This file is how the repositories on disk follow the records: the module's job makes and removes them, and the erasure of an
// Organization removes what is left of it. Each step is safe to repeat and to stop at any point, because the record, not the disk,
// says what should be there.

// Ensure makes the repository on disk if it is not there, whose HEAD names defaultBranch, and does nothing if it is: a repository
// that is already there and fit to serve is the answer too. One that is there and not as the server made it is an error
// (ErrUnsafe), never overwritten.
func (s *Storage) Ensure(ctx context.Context, org, repo uuid.UUID, defaultBranch string) error {
	err := s.Create(ctx, org, repo, defaultBranch)
	if !errors.Is(err, ErrExists) {
		return err
	}
	// ErrExists is also what a repository still draining after a delete answers, and then nothing is there: only a repository the
	// server can serve counts.
	ok, ierr := s.Exists(org, repo)
	switch {
	case ierr != nil:
		return ierr
	case !ok:
		return err
	}
	// It is there, but a crash between its move into place and the flush after it may have left it unflushed: flush again.
	final, perr := s.path(org, repo)
	if perr != nil {
		return perr
	}
	rel, perr := s.relative(final)
	if perr != nil {
		return perr
	}
	return errors.Join(s.syncTree(rel), s.syncParents(rel, "repositories"))
}

// Head is the branch HEAD of the repository names, without refs/heads/, and empty when it names none.
func (s *Storage) Head(org, repo uuid.UUID) (string, error) {
	path, err := s.path(org, repo)
	if err != nil {
		return "", err
	}
	ref, err := s.defaultRef(path)
	return strings.TrimPrefix(ref, headBranch), err
}

// SetHead makes HEAD of the repository name the branch, which need not be there yet, as in a new repository. Git writes it as one move of a
// file, so a clone beside it sees the one or the other.
func (s *Storage) SetHead(ctx context.Context, org, repo uuid.UUID, branch string) error {
	ref := headBranch + branch
	if !validRefName(ref) {
		return fmt.Errorf("role: %q is not the name of a branch", branch)
	}
	l, err := s.acquire(org, repo)
	if err != nil {
		return err
	}
	defer l.release()
	_, err = s.readCommand(ctx, l, "symbolic-ref", "HEAD", ref)
	return err
}

// Remove deletes the repository from its address, and does nothing if it is not there. Its directory is kept under .removed for the
// retention (see Delete).
func (s *Storage) Remove(ctx context.Context, org, repo uuid.UUID) error {
	err := s.Delete(ctx, org, repo)
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// RemoveOrganization removes the repositories of one Organization from disk, at most limit of them in one call, and the
// directories that held them. It says whether nothing of the Organization is left. It looks at no other Organization's directory:
// every path it takes is under repositories/<the Organization's id>. It is driven by what is on disk, not by the records, so it
// works after the records are gone, and it can be repeated until it says done.
func (s *Storage) RemoveOrganization(ctx context.Context, org uuid.UUID, limit int) (done bool, err error) {
	if org == uuid.Nil {
		return false, fmt.Errorf("%w: the Organization id is the zero id", ErrNotFound)
	}
	if limit < 1 {
		return false, fmt.Errorf("role: the limit of an Organization's erasure is at least 1, not %d", limit)
	}
	if err = s.checkRoots(); err != nil {
		return false, err
	}
	orgDir := filepath.Join("repositories", org.String())
	shards, err := s.readDir(orgDir, -1)
	if errors.Is(err, fs.ErrNotExist) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	budget := limit
	for _, shard := range shards {
		// A call is bounded by its limit and by its context: the sweep that asks gives the call a deadline, and a call that runs out
		// of it says not done and is made again, never an error.
		if budget == 0 || ended(ctx) {
			return false, nil
		}
		if moved, merr := s.eraseNonShard(filepath.Join(orgDir, shard), shard); merr != nil {
			return false, merr
		} else if moved {
			budget--
			continue
		}
		removed, more, serr := s.removeShard(ctx, org, filepath.Join(orgDir, shard), budget)
		if serr != nil {
			return false, serr
		}
		if more {
			return false, nil
		}
		budget -= removed
	}
	return s.finishOrganization(orgDir)
}

// eraseNonShard erases what stands where a shard directory should be but is not one (a plain file, a link: the link itself, never
// what it leads to), and says whether it did. A shard directory is the two characters the repositories below it end in, so a
// directory of any other name is not one either.
func (s *Storage) eraseNonShard(rel, name string) (bool, error) {
	info, err := s.dirs.Lstat(rel)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return true, nil
	case err != nil:
		return false, err
	case info.IsDir() && info.Mode()&fs.ModeSymlink == 0 && len(name) == 2:
		return false, nil
	}
	return true, s.dirs.RemoveAll(rel)
}

// finishOrganization removes the Organization's directory when it holds nothing; a repository made meanwhile leaves it, and the
// answer is not done.
func (s *Storage) finishOrganization(orgDir string) (bool, error) {
	left, err := s.readDir(orgDir, -1)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return false, err
	}
	if len(left) > 0 {
		return false, nil
	}
	err = s.dirs.Remove(orgDir)
	switch {
	case err == nil || errors.Is(err, fs.ErrNotExist):
		return true, nil
	case errors.Is(err, syscall.ENOTEMPTY):
		return false, nil
	}
	return false, fmt.Errorf("role: remove the directory of the Organization: %w", err)
}

// removeShard removes up to budget entries of one shard directory (the two-character directory that spreads an Organization's
// repositories) and the directory itself once it is empty. It says how many entries it removed and whether more are left.
func (s *Storage) removeShard(ctx context.Context, org uuid.UUID, shard string, budget int) (removed int, more bool, err error) {
	names, err := s.readDir(shard, budget+1)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, false, nil
	}
	if err != nil {
		return 0, false, err
	}
	slices.Sort(names)
	if more = len(names) > budget; more {
		names = names[:budget]
	}
	for _, name := range names {
		if err = s.removeEntry(ctx, org, shard, name); err != nil {
			return removed, false, err
		}
		removed++
	}
	if more {
		return removed, true, nil
	}
	err = s.dirs.Remove(shard)
	switch {
	case err == nil || errors.Is(err, fs.ErrNotExist):
		return removed, false, nil
	case errors.Is(err, syscall.ENOTEMPTY):
		// A repository was made here meanwhile: the next call finds it.
		return removed, true, nil
	}
	return removed, false, fmt.Errorf("role: remove a directory of the Organization: %w", err)
}

// removeEntry erases one entry of a shard: a repository through erase, which ends the requests that hold it, and anything else (a
// file or directory the server did not make) by removal below the storage root, where no link can lead out of it. Only an entry in
// the shard its id names is a repository of this layout: one anywhere else would be answered as absent and never leave, so it is
// erased like anything else the server did not make.
func (s *Storage) removeEntry(ctx context.Context, org uuid.UUID, shard, name string) error {
	if id, ok := strings.CutSuffix(name, ".git"); ok {
		if repo, perr := uuid.Parse(id); perr == nil && repo.String() == id && filepath.Base(shard) == id[len(id)-2:] {
			if err := s.erase(ctx, org, repo); err != nil && !errors.Is(err, ErrNotFound) {
				return err
			}
			return nil
		}
	}
	if err := s.dirs.RemoveAll(filepath.Join(shard, name)); err != nil {
		return fmt.Errorf("role: remove what the server did not make: %w", err)
	}
	return nil
}

// readDir lists the names in a directory below the storage root, at most n of them (all for n below 1).
func (s *Storage) readDir(rel string, n int) ([]string, error) {
	d, err := s.dirs.Open(rel)
	if err != nil {
		return nil, err
	}
	entries, rerr := d.ReadDir(n)
	cerr := d.Close()
	if rerr != nil && !errors.Is(rerr, io.EOF) {
		return nil, rerr
	}
	if cerr != nil {
		return nil, cerr
	}
	names := make([]string, len(entries))
	for i, e := range entries {
		names[i] = e.Name()
	}
	return names, nil
}

// ended says a context is over, without taking its error: an erasure that runs out of time says "not done", not an error.
func ended(ctx context.Context) bool {
	select {
	case <-ctx.Done():
		return true
	default:
		return false
	}
}
