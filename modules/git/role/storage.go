package role

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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
	// ErrUnsafe is a repository whose directory is not what the server made: its configuration is not the one the server writes,
	// it borrows objects from another directory or holds a file that would send Git elsewhere, or it, or a directory above it, is
	// a link or not a plain directory.
	ErrUnsafe = errors.New("role: the repository is not as the server made it")
	// ErrBranch is a default branch name that Git does not accept.
	ErrBranch = errors.New("role: the default branch is not a valid branch name")
	// ErrGitVersion is a Git older than the server may run: it lacks a fix or a safety switch the server depends on.
	ErrGitVersion = errors.New("role: the Git program is older than the minimum the server runs")
)

// minGitVersion is the oldest Git the server runs. 2.55 is the first release with the switch that turns off every hook defined in
// configuration (hook.<event>.enabled), and 2.55.1 the first of that line with the security fixes of the release that followed
// it. A Git below it is refused when the storage is opened, and the message says what to install.
const minGitVersion = "2.55.1"

func minVersion() gitVersion { return gitVersion{2, 55, 1} }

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
// the empty directory Git is given as its home, and .staging, where a push is held while it is read to its end (see Server).
//
// What is served is checked by inspect, and only what passes it is served: a repository's configuration must be, byte for byte,
// the file the server writes when it makes the repository. A repository's own configuration is otherwise Git's to apply (hooks,
// programs, checks on pushed objects, other places to fetch from), and the command line can pin only what the server thinks of.
// Anything that puts a repository on disk later (an import, a restore) has to produce one that passes inspect.
type Storage struct {
	root string
	git  *git

	version string

	mu     sync.Mutex
	leases map[repoKey]*leaseGroup
}

// NewStorage opens the storage under root, making its directories, to run Git at the absolute path binary through runner. The
// directories are private to the server's user. It asks the program its version and refuses one older than the minimum the server
// runs (ErrGitVersion): a server must not serve repositories with a Git that lacks a security fix or a switch it relies on.
func NewStorage(ctx context.Context, root, binary string, runner Runner) (*Storage, error) {
	if !filepath.IsAbs(root) {
		return nil, fmt.Errorf("role: the storage root must be an absolute path, not %q", root)
	}
	root = filepath.Clean(root)
	for _, d := range []string{"repositories", ".tmp", ".removed", ".home", ".staging"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o700); err != nil {
			return nil, fmt.Errorf("role: make the storage directory %s: %w", d, err)
		}
	}
	// The root is the one place a link is accepted, and it is resolved here, once: every directory below it is checked not to be
	// one each time a repository is opened.
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return nil, fmt.Errorf("role: resolve the storage root: %w", err)
	}
	g, err := newGit(binary, runner, filepath.Join(root, ".home"), filepath.Join(root, ".tmp"))
	if err != nil {
		return nil, err
	}
	s := &Storage{root: root, git: g, leases: map[repoKey]*leaseGroup{}}
	if err = s.checkVersion(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// GitVersion is the version of the Git program the storage runs, as the program names it ("2.56.1").
func (s *Storage) GitVersion() string { return s.version }

// checkVersion runs the Git program for its version and refuses one below the minimum.
func (s *Storage) checkVersion(ctx context.Context) error {
	var out, stderr bytes.Buffer
	if err := s.run(ctx, gitCommand{args: []string{"version"}}, &out, &stderr); err != nil {
		return fmt.Errorf("role: ask the Git program for its version: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	v, ok := parseGitVersion(out.String())
	if !ok {
		return fmt.Errorf("%w: it said %q, which is not a release version, and the minimum is %s", ErrGitVersion, strings.TrimSpace(out.String()), minGitVersion)
	}
	if v.before(minVersion()) {
		return fmt.Errorf("%w: it is %s and the minimum is %s; install a newer Git and give its path", ErrGitVersion, v, minGitVersion)
	}
	s.version = v.String()
	return nil
}

// gitVersion is a Git release as three numbers.
type gitVersion [3]int

func (v gitVersion) String() string { return fmt.Sprintf("%d.%d.%d", v[0], v[1], v[2]) }

// before says v is an older release than o.
func (v gitVersion) before(o gitVersion) bool {
	for i := range v {
		if v[i] != o[i] {
			return v[i] < o[i]
		}
	}
	return false
}

// parseGitVersion reads "git version 2.56.1" (a vendor may add more after the third number). A version whose numbers are not
// numbers, such as a release candidate's, is not one the server runs.
func parseGitVersion(out string) (gitVersion, bool) {
	var v gitVersion
	rest, ok := strings.CutPrefix(strings.TrimSpace(out), "git version ")
	if !ok {
		return v, false
	}
	fields := strings.SplitN(strings.Fields(rest + " ")[0], ".", 4)
	for i := range v {
		if i >= len(fields) {
			break
		}
		n, err := strconv.Atoi(fields[i])
		if err != nil || n < 0 {
			return v, false
		}
		v[i] = n
	}
	return v, true
}

// path is where a repository is kept. Both ids are UUIDs, so the path is made only of hex digits, dashes and the fixed names.
func (s *Storage) path(org, repo uuid.UUID) (string, error) {
	if org == uuid.Nil || repo == uuid.Nil {
		return "", fmt.Errorf("%w: an id is the zero id", ErrNotFound)
	}
	id := repo.String()
	return filepath.Join(s.root, "repositories", org.String(), id[len(id)-2:], id+".git"), nil
}

// Create makes an empty bare repository in the default format (see Format), as CreateFormat does.
func (s *Storage) Create(ctx context.Context, org, repo uuid.UUID, defaultBranch string) error {
	return s.CreateFormat(ctx, org, repo, defaultBranch, Format{})
}

// CreateFormat makes an empty bare repository in the format given, whose HEAD names the default branch, which must be a branch name
// Git accepts ("main", not "refs/heads/main"). Both formats are given to Git explicitly, never left to its defaults, and the
// repository cannot change them later. The repository appears whole or not at all: it is made in a directory of its own, given the configuration the
// server serves repositories with, checked as a request would check it, and moved into place. It is not given Git's sample hooks
// or any template.
func (s *Storage) CreateFormat(ctx context.Context, org, repo uuid.UUID, defaultBranch string, format Format) (err error) {
	f, err := format.resolve()
	if err != nil {
		return err
	}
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
	if err = s.build(ctx, built, defaultBranch, f); err != nil {
		return err
	}
	if err = os.MkdirAll(filepath.Dir(final), 0o700); err != nil {
		return fmt.Errorf("role: make the directory of the repository: %w", err)
	}
	if err = s.checkAncestors(final); err != nil {
		return err
	}
	if err = os.Rename(built, final); err != nil {
		if _, lerr := os.Lstat(final); lerr == nil || errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, fs.ErrExist) {
			return ErrExists
		}
		return fmt.Errorf("role: put the repository in place: %w", err)
	}
	return nil
}

// build makes the bare repository at dir and leaves it as inspect wants it.
func (s *Storage) build(ctx context.Context, dir, defaultBranch string, f repoFormat) error {
	if strings.HasPrefix(defaultBranch, "-") {
		return fmt.Errorf("%w: %q", ErrBranch, defaultBranch)
	}
	var stderr bytes.Buffer
	cmd := gitCommand{args: []string{"init", "--bare", "--quiet", "--template=", "--initial-branch=" + defaultBranch,
		"--object-format=" + string(f.object), "--ref-format=" + string(f.refs), dir}}
	if err := s.run(ctx, cmd, nil, &stderr); err != nil {
		if strings.Contains(stderr.String(), "invalid initial branch name") {
			return fmt.Errorf("%w: %q", ErrBranch, defaultBranch)
		}
		return fmt.Errorf("role: make the repository: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	if err := writeCanonicalConfig(dir, f); err != nil {
		return err
	}
	if _, err := s.inspect(dir); err != nil {
		if errors.Is(err, ErrUnsafe) {
			return fmt.Errorf("%w: %q (%w)", ErrBranch, defaultBranch, err)
		}
		return err
	}
	return nil
}

// ErrLeftover is returned by Delete when the repository is gone from its address but erasing its files failed. The files wait under
// .removed for Sweep, and the deletion is done as far as any request can tell.
var ErrLeftover = errors.New("role: the repository was deleted, but its files could not all be erased yet")

// errDeleted is the cause of a request ended because its repository was deleted.
var errDeleted = errors.New("role: the repository was deleted")

// drainTime is how long Delete waits for the requests that were using a repository to end, once it has ended them.
const drainTime = 30 * time.Second

// Delete removes a repository. It is gone from every address the moment the rename is done: every request that holds the
// repository is ended (a push that is in the middle of its work is killed with the rest, and a request that waits for its turn
// will find the repository gone), the directory is renamed out of the way, and what remains is erased once those requests have
// ended. An erasure that fails returns ErrLeftover and leaves the renamed directory under .removed for Sweep.
//
// A repository made again with the same ids is another repository: no request that began before the Delete is served from it.
func (s *Storage) Delete(ctx context.Context, org, repo uuid.UUID) error {
	final, err := s.path(org, repo)
	if err != nil {
		return err
	}
	if err = s.checkAncestors(final); err != nil {
		return err
	}
	gone := filepath.Join(s.root, ".removed", repo.String()+"-"+uuid.NewString())
	group, err := s.move(repoKey{org, repo}, final, gone)
	if err != nil {
		return err
	}
	if group != nil {
		waitCtx, cancel := context.WithTimeout(ctx, drainTime)
		select {
		case <-group.drained:
		case <-waitCtx.Done():
		}
		cancel()
	}
	if err = os.RemoveAll(gone); err != nil {
		return fmt.Errorf("%w: %w", ErrLeftover, err)
	}
	return nil
}

// move renames a repository out of its address and retires the leases on it, in one step with respect to acquire: a request that
// takes a lease either does so before, and is ended, or after, and finds nothing.
func (s *Storage) move(key repoKey, final, gone string) (*leaseGroup, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err := os.Lstat(final); err != nil {
		return nil, lookFailed(err, "the repository")
	}
	if err := os.Rename(final, gone); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("role: move the repository out of its address: %w", err)
	}
	group := s.leases[key]
	delete(s.leases, key)
	if group != nil {
		group.dead = true
		close(group.gone)
		if group.refs == 0 {
			close(group.drained)
		}
	}
	return group, nil
}

// Exists says whether a repository is on this server and fit to serve. A repository that is there and is not as the server made
// it is an error (ErrUnsafe), not an absence.
func (s *Storage) Exists(org, repo uuid.UUID) (bool, error) {
	p, err := s.path(org, repo)
	if err != nil {
		return false, err
	}
	_, err = s.inspect(p)
	switch {
	case err == nil:
		return true, nil
	case errors.Is(err, ErrNotFound):
		return false, nil
	}
	return false, err
}

// repoKey names a repository for the leases on it.
type repoKey struct{ org, repo uuid.UUID }

// leaseGroup is the leases held on one repository at one time. It ends when the repository is deleted, which ends every request
// that holds a lease.
type leaseGroup struct {
	// gone is closed when the repository is deleted.
	gone chan struct{}
	refs int
	dead bool
	// drained is closed once the group is dead and the last lease on it is given back.
	drained chan struct{}
}

// A lease is the right to serve one repository for the length of one request. It is taken before the request waits for its turn and
// is held until the request is over. It binds the request to the repository as it was when the lease was taken: a Delete ends
// it, and a directory put in the repository's place by anything else makes verify fail, so a request that waited never serves a
// repository that is not the one it was authorized for.
type lease struct {
	s      *Storage
	key    repoKey
	group  *leaseGroup
	path   string
	state  repoState
	closed sync.Once
}

// acquire checks a repository and takes a lease on it. The lease is registered before the check, so that a Delete after the check
// has registered ends it.
func (s *Storage) acquire(org, repo uuid.UUID) (*lease, error) {
	p, err := s.path(org, repo)
	if err != nil {
		return nil, err
	}
	key := repoKey{org, repo}
	s.mu.Lock()
	g := s.leases[key]
	if g == nil {
		g = &leaseGroup{gone: make(chan struct{}), drained: make(chan struct{})}
		s.leases[key] = g
	}
	g.refs++
	s.mu.Unlock()
	l := &lease{s: s, key: key, group: g, path: p}
	if l.state, err = s.inspect(p); err != nil {
		l.release()
		return nil, err
	}
	return l, nil
}

// gone is closed when the repository is deleted.
func (l *lease) gone() <-chan struct{} { return l.group.gone }

// verify checks, just before Git is started, that the repository is still the one the lease was taken on: not deleted, as the
// server made it, and the same directory.
func (l *lease) verify() error {
	select {
	case <-l.group.gone:
		return ErrNotFound
	default:
	}
	st, err := l.s.inspect(l.path)
	if err != nil {
		return err
	}
	if !os.SameFile(l.state.dir, st.dir) || st.format != l.state.format {
		return fmt.Errorf("%w: the directory was replaced while the request waited", ErrUnsafe)
	}
	return nil
}

// release gives the lease back. It is safe to call more than once.
func (l *lease) release() {
	l.closed.Do(func() {
		s, g := l.s, l.group
		s.mu.Lock()
		defer s.mu.Unlock()
		g.refs--
		if g.refs > 0 {
			return
		}
		if g.dead {
			close(g.drained)
			return
		}
		delete(s.leases, l.key)
	})
}

// stage opens an empty file for a push to be held in while it is read to its end. It is under the storage's own staging
// directory, private to the server's user.
func (s *Storage) stage() (*os.File, error) {
	f, err := os.CreateTemp(filepath.Join(s.root, ".staging"), "push-")
	if err != nil {
		return nil, fmt.Errorf("role: make a place to hold the push: %w", err)
	}
	return f, nil
}

// unstage closes and removes a staged file.
func unstage(f *os.File) error {
	return errors.Join(f.Close(), os.Remove(f.Name()))
}

// Sweep erases what Delete and Create left behind after a crash or a failed erasure: the repositories waiting under .removed, the
// unfinished ones under .tmp and the pushes that were being held under .staging. It must not run while a Create or a request is in
// progress.
func (s *Storage) Sweep() error {
	var errs []error
	for _, d := range []string{".removed", ".tmp", ".staging"} {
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

// run runs one of the server's own short commands.
func (s *Storage) run(ctx context.Context, c gitCommand, stdout, stderr *bytes.Buffer) error {
	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()
	var out io.Writer
	if stdout != nil {
		out = &limitedBuffer{buf: stdout, max: 64 << 10}
	}
	return s.git.runner.Run(ctx, s.git.process(c, nil, out, &limitedBuffer{buf: stderr, max: 64 << 10}))
}
