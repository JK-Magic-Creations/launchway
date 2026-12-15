package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/google/uuid"
)

// Errors of the storage of repositories.
var (
	// ErrExists is a repository made where one already is.
	ErrExists = errors.New("role: the repository already exists")
	// ErrNotFound is a repository that is not on this server.
	ErrNotFound = errors.New("role: the repository is not on this server")
	// ErrUnsafe is a repository whose directory is not what the server made: it borrows objects from another directory, or is
	// not a plain directory.
	ErrUnsafe = errors.New("role: the repository is not as the server made it")
	// ErrBranch is a default branch name that Git does not accept.
	ErrBranch = errors.New("role: the default branch is not a valid branch name")
)

// commandTimeout is the longest one of the server's own short Git commands (making a repository) may take.
const commandTimeout = time.Minute

// Storage keeps the repositories of the Organizations a Git server holds, under one directory:
//
//	<root>/repositories/<organization id>/<last two characters of the id>/<repository id>.git
//
// A repository is found by the id of its Organization and its own id and never by name, so renaming one moves nothing, and no
// part of a path is text a person wrote: both ids are parsed as UUIDs and written back in their one canonical form, so a path
// cannot name a parent, a hidden directory or another Organization's. The last two characters of a repository id (the random end of
// a version 7 identifier) spread one Organization's repositories over up to 256 directories. Beside the repositories are
// .tmp, where a repository is made before it is moved into place, .removed, where a deleted one waits to be erased, and .home,
// the empty directory Git is given as its home.
type Storage struct {
	root string
	git  *git
}

// NewStorage opens the storage under root, making its directories, to run Git at the absolute path binary through runner. The
// directories are private to the server's user.
func NewStorage(root, binary string, runner Runner) (*Storage, error) {
	if !filepath.IsAbs(root) {
		return nil, fmt.Errorf("role: the storage root must be an absolute path, not %q", root)
	}
	root = filepath.Clean(root)
	for _, d := range []string{"repositories", ".tmp", ".removed", ".home"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			return nil, fmt.Errorf("role: make the storage directory %s: %w", d, err)
		}
	}
	g, err := newGit(binary, runner, filepath.Join(root, ".home"), filepath.Join(root, ".tmp"))
	if err != nil {
		return nil, err
	}
	return &Storage{root: root, git: g}, nil
}

// path is where a repository is kept. Both ids are UUIDs, so the path is made only of hex digits, dashes and the fixed names.
func (s *Storage) path(org, repo uuid.UUID) (string, error) {
	if org == uuid.Nil || repo == uuid.Nil {
		return "", fmt.Errorf("%w: an id is the zero id", ErrNotFound)
	}
	id := repo.String()
	return filepath.Join(s.root, "repositories", org.String(), id[len(id)-2:], id+".git"), nil
}

// Create makes an empty bare repository whose HEAD names the default branch, which must be a branch name Git accepts ("main", not
// "refs/heads/main"). The repository appears whole or not at all: it is made in a directory of its own and moved into place. It
// is not given Git's sample hooks or any template.
func (s *Storage) Create(ctx context.Context, org, repo uuid.UUID, defaultBranch string) (err error) {
	final, err := s.path(org, repo)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(final); err == nil {
		return ErrExists
	}
	work, err := os.MkdirTemp(filepath.Join(s.root, ".tmp"), "new-")
	if err != nil {
		return fmt.Errorf("role: make a place to build the repository: %w", err)
	}
	defer func() {
		if cleanErr := os.RemoveAll(work); cleanErr != nil {
			err = errors.Join(err, fmt.Errorf("role: remove the place the repository was built: %w", cleanErr))
		}
	}()
	built := filepath.Join(work, repo.String()+".git")
	if strings.HasPrefix(defaultBranch, "-") {
		return fmt.Errorf("%w: %q", ErrBranch, defaultBranch)
	}
	var stderr bytes.Buffer
	cmd := gitCommand{args: []string{"init", "--bare", "--quiet", "--template=", "--initial-branch=" + defaultBranch, built}}
	if err = s.runShort(ctx, cmd, &stderr); err != nil {
		if strings.Contains(stderr.String(), "invalid initial branch name") {
			return fmt.Errorf("%w: %q", ErrBranch, defaultBranch)
		}
		return fmt.Errorf("role: make the repository: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if err = os.MkdirAll(filepath.Dir(final), 0o700); err != nil {
		return fmt.Errorf("role: make the directory of the repository: %w", err)
	}
	if err = os.Rename(built, final); err != nil {
		if _, lerr := os.Lstat(final); lerr == nil || errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, fs.ErrExist) {
			return ErrExists
		}
		return fmt.Errorf("role: put the repository in place: %w", err)
	}
	return nil
}

// ErrLeftover is returned by Delete when the repository is gone from its address but erasing its files failed. The files wait under
// .removed for Sweep, and the deletion is done as far as any request can tell.
var ErrLeftover = errors.New("role: the repository was deleted, but its files could not all be erased yet")

// Delete removes a repository. It is gone from every address the moment the call returns: the directory is renamed out of the way
// at once, and what remains is erased after. An erasure that fails returns ErrLeftover and leaves the renamed directory under
// .removed for Sweep.
func (s *Storage) Delete(org, repo uuid.UUID) error {
	final, err := s.path(org, repo)
	if err != nil {
		return err
	}
	if _, err = os.Lstat(final); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("role: look for the repository: %w", err)
	}
	gone := filepath.Join(s.root, ".removed", repo.String()+"-"+uuid.NewString())
	if err = os.Rename(final, gone); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return ErrNotFound
		}
		return fmt.Errorf("role: move the repository out of its address: %w", err)
	}
	if err = os.RemoveAll(gone); err != nil {
		return fmt.Errorf("%w: %w", ErrLeftover, err)
	}
	return nil
}

// Exists says whether a repository is on this server: a real directory (not a link) that holds a HEAD file and an objects directory.
func (s *Storage) Exists(org, repo uuid.UUID) (bool, error) {
	_, err := s.open(org, repo)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, ErrNotFound):
		return false, nil
	}
	return false, err
}

// open returns the path of a repository after checking it is as the server made it.
func (s *Storage) open(org, repo uuid.UUID) (string, error) {
	p, err := s.path(org, repo)
	if err != nil {
		return "", err
	}
	st, err := os.Lstat(p)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return "", ErrNotFound
	case err != nil:
		return "", fmt.Errorf("role: look for the repository: %w", err)
	case !st.IsDir():
		return "", fmt.Errorf("%w: it is not a directory", ErrUnsafe)
	}
	if head, herr := os.Lstat(filepath.Join(p, "HEAD")); herr != nil || !head.Mode().IsRegular() {
		return "", fmt.Errorf("%w: it has no HEAD", ErrUnsafe)
	}
	if objects, oerr := os.Lstat(filepath.Join(p, "objects")); oerr != nil || !objects.IsDir() {
		return "", fmt.Errorf("%w: it has no objects directory", ErrUnsafe)
	}
	// An alternates file points Git at any directory the server can read: another Organization's repository included.
	for _, f := range []string{"objects/info/alternates", "objects/info/http-alternates"} {
		if _, aerr := os.Lstat(filepath.Join(p, f)); aerr == nil {
			return "", fmt.Errorf("%w: it borrows objects from another directory (%s)", ErrUnsafe, f)
		}
	}
	return p, nil
}

// Sweep erases what Delete and Create left behind after a crash or a failed erasure: the repositories waiting under .removed and
// the unfinished ones under .tmp. It must not run while a Create is in progress.
func (s *Storage) Sweep() error {
	var errs []error
	for _, d := range []string{".removed", ".tmp"} {
		entries, err := os.ReadDir(filepath.Join(s.root, d))
		if err != nil {
			errs = append(errs, err)
			continue
		}
		for _, e := range entries {
			errs = append(errs, os.RemoveAll(filepath.Join(s.root, d, e.Name())))
		}
	}
	return errors.Join(errs...)
}

// runShort runs one of the server's own short commands.
func (s *Storage) runShort(ctx context.Context, c gitCommand, stderr *bytes.Buffer) error {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	return s.git.runner.Run(ctx, s.git.process(c, nil, nil, &limitedBuffer{buf: stderr, max: 64 << 10}))
}
