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
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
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
	// maintaining are the repositories a run of maintenance is at work on, under mu.
	maintaining map[repoKey]bool
	root        string
	dirs        *os.Root
	git         *git

	version string

	// lock is the exclusive hold on the storage root; clk and retention date and keep what Delete moves aside; syncer, when set,
	// replaces the flushing of files and directories (a seam for tests that count the flushes).
	lock      *os.File
	closed    bool
	clk       clock.Clock
	retention time.Duration
	syncer    func(rel string) error
	statfs    func(fd int) (int64, error)
	free      func(dir string) (float64, error) // the room left on the disk of a directory (a seam for tests)
	trustDate string
	// the longest one bundle may take to make and check (WithBundleTimeout)
	bundleLimit time.Duration
	warnings    []string
	untrusted   error     // why the clock cannot be trusted since the storage opened (clockguard.go)
	openedAt    time.Time // the clock when it opened, and the mark it opened with
	openedMark  time.Time
	mark        time.Time // the latest time the clock was trusted (clockguard.go), and marked the latest written
	marked      time.Time

	mu     sync.Mutex
	leases map[repoKey]*leaseGroup
}

// storageDirectories are the housekeeping directories the service itself owns directly below its root.
func storageDirectories() []string {
	return []string{"repositories", ".tmp", ".removed", ".erasing", ".home", ".staging"}
}

// NewStorage opens the storage under root, making its directories, to run Git at the absolute path binary through runner. The root
// and every directory the service makes directly below it must be ordinary 0700 directories owned by the server's user, never
// links; that is checked here and again before use. It asks the program its version and refuses one older than the minimum the
// server runs (ErrGitVersion): a server must not serve repositories with a Git that lacks a security fix or a switch it relies on.
func NewStorage(ctx context.Context, root, binary string, runner Runner, opts ...StorageOption) (_ *Storage, err error) {
	if !filepath.IsAbs(root) {
		return nil, fmt.Errorf("role: the storage root must be an absolute path, not %q", root)
	}
	root = filepath.Clean(root)
	if err = os.MkdirAll(root, 0o700); err != nil {
		return nil, fmt.Errorf("role: make the storage root: %w", err)
	}
	dirs, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("role: open the storage root: %w", err)
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, dirs.Close())
		}
	}()
	s := &Storage{root: root, dirs: dirs, leases: map[repoKey]*leaseGroup{}, bundleLimit: DefaultBundleTimeout}
	if err = s.configure(opts); err != nil {
		return nil, err
	}
	defer func() {
		if err != nil && s.lock != nil {
			err = errors.Join(err, s.lock.Close())
			s.lock = nil
		}
	}()
	if err = s.makeDirectories(); err != nil {
		return nil, err
	}
	if err = s.checkRoots(); err != nil {
		return nil, err
	}
	g, err := newGit(binary, runner, filepath.Join(root, ".home"), filepath.Join(root, ".tmp"))
	if err != nil {
		return nil, err
	}
	s.git = g
	if err = s.checkVersion(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

// makeDirectories makes the housekeeping directories under the root, each checked first when it is already there.
func (s *Storage) makeDirectories() error {
	for _, d := range storageDirectories() {
		if info, lookErr := s.dirs.Lstat(d); lookErr == nil {
			if err := privateDirectory(info, d); err != nil {
				return err
			}
		} else if !errors.Is(lookErr, fs.ErrNotExist) {
			return fmt.Errorf("%w: look at %s: %w", ErrUnsafe, d, lookErr)
		}
		if err := s.dirs.MkdirAll(d, 0o700); err != nil {
			return fmt.Errorf("role: make the storage directory %s: %w", d, err)
		}
	}
	return nil
}

// checkRoot anchors the path Git is given to the descriptor-relative tree the storage uses.
func (s *Storage) checkRoot() error {
	outside, err := os.Lstat(s.root)
	if err != nil {
		return fmt.Errorf("%w: look at the storage root: %w", ErrUnsafe, err)
	}
	if err = privateDirectory(outside, "the storage root"); err != nil {
		return err
	}
	inside, err := s.dirs.Lstat(".")
	if err != nil || !os.SameFile(outside, inside) {
		return fmt.Errorf("%w: the storage root was replaced while it was opened", ErrUnsafe)
	}
	return nil
}

// checkRoots revalidates the service-owned part of the layout before it is used.
func (s *Storage) checkRoots() error {
	if err := s.checkRoot(); err != nil {
		return err
	}
	for _, d := range storageDirectories() {
		info, err := s.dirs.Lstat(d)
		if err != nil {
			return fmt.Errorf("%w: look at %s: %w", ErrUnsafe, d, err)
		}
		if err = privateDirectory(info, d); err != nil {
			return err
		}
	}
	return nil
}

// privateDirectory requires one of the service's own directories, not a link, another user's directory or a shared one.
func privateDirectory(info os.FileInfo, name string) error {
	if !info.IsDir() || info.Mode()&fs.ModeSymlink != 0 {
		return fmt.Errorf("%w: %s is not a plain directory", ErrUnsafe, name)
	}
	if info.Mode().Perm() != 0o700 {
		return fmt.Errorf("%w: %s has mode %04o, want 0700", ErrUnsafe, name, info.Mode().Perm())
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	uid, err := strconv.ParseUint(strconv.Itoa(os.Geteuid()), 10, 32)
	if !ok || err != nil || uint64(stat.Uid) != uid {
		return fmt.Errorf("%w: %s is not owned by the server's user", ErrUnsafe, name)
	}
	return nil
}

// relative turns one of the storage's absolute paths into the name used through its verified root handle.
func (s *Storage) relative(path string) (string, error) {
	rel, err := filepath.Rel(s.root, path)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return "", fmt.Errorf("%w: %q is not under the storage root", ErrUnsafe, path)
	}
	return rel, nil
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

// releaseVersion is a final three-part release, with only the package revisions and the vendor suffix the server supports.
// In particular it has no release-candidate, describe or dirty-development form.
var releaseVersion = regexp.MustCompile(`^([0-9]+)\.([0-9]+)\.([0-9]+)(-[0-9]+(\.fc[0-9]+)?| \(Apple Git-[0-9]+\))?$`)

// parseGitVersion reads a final release such as "git version 2.56.1", "git version 2.56.1-1.fc45" or
// "git version 2.56.1 (Apple Git-155)". The whole output must match; a suffix is not a place to hide a prerelease.
func parseGitVersion(out string) (gitVersion, bool) {
	var v gitVersion
	rest, ok := strings.CutPrefix(strings.TrimSpace(out), "git version ")
	if !ok {
		return v, false
	}
	parts := releaseVersion.FindStringSubmatch(rest)
	if parts == nil {
		return v, false
	}
	for i := range v {
		n, err := strconv.Atoi(parts[i+1])
		if err != nil || strconv.Itoa(n) != parts[i+1] {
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
	if err = s.checkRoots(); err != nil {
		return err
	}
	key := repoKey{org, repo}
	s.mu.Lock()
	reserved := s.leases[key] != nil
	s.mu.Unlock()
	if reserved {
		return ErrExists
	}
	workRel := filepath.Join(".tmp", "new-"+uuid.NewString())
	if err = s.dirs.Mkdir(workRel, 0o700); err != nil {
		return fmt.Errorf("role: make a place to build the repository: %w", err)
	}
	work := filepath.Join(s.root, workRel)
	defer func() {
		if cleanErr := s.dirs.RemoveAll(workRel); cleanErr != nil {
			err = errors.Join(err, fmt.Errorf("role: remove the place the repository was built: %w", cleanErr))
		}
	}()
	built := filepath.Join(work, repo.String()+".git")
	if err = s.build(ctx, built, defaultBranch, f); err != nil {
		return err
	}
	finalRel, err := s.relative(final)
	if err != nil {
		return err
	}
	if err = s.dirs.MkdirAll(filepath.Dir(finalRel), 0o700); err != nil {
		return fmt.Errorf("role: make the directory of the repository: %w", err)
	}
	if err = s.checkAncestors(final); err != nil {
		return err
	}
	builtRel, err := s.relative(built)
	if err != nil {
		return err
	}
	return s.publish(key, builtRel, finalRel)
}

// publish serializes a new generation with acquire and Delete. A retired key stays reserved until every old start and process
// has returned its lease, even when Delete has stopped waiting and returned.
func (s *Storage) publish(key repoKey, built, final string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.leases[key] != nil {
		return ErrExists
	}
	if _, err := s.dirs.Lstat(final); err == nil {
		return ErrExists
	} else if !errors.Is(err, fs.ErrNotExist) {
		return lookFailed(err, "the repository")
	}
	if err := s.dirs.Rename(built, final); err != nil {
		if errors.Is(err, syscall.ENOTEMPTY) || errors.Is(err, fs.ErrExist) {
			return ErrExists
		}
		return fmt.Errorf("role: put the repository in place: %w", err)
	}
	return s.syncPlaced(built, final)
}

// syncPlaced flushes a repository that was just put in place, with every name made on the way to it, so that a repository whose
// creation was acknowledged is still there after a power cut: its files first (the tree is flushed in its place), then the
// directories from its own up to the top of the repositories, and the one it was built in.
func (s *Storage) syncPlaced(built, final string) error {
	return errors.Join(s.syncTree(final), s.syncParents(final, "repositories"), s.syncParents(built, ".tmp"))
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
	rel, err := s.relative(dir)
	if err != nil {
		return err
	}
	if err = s.dirs.Chmod(rel, 0o700); err != nil {
		return fmt.Errorf("role: make the repository private: %w", err)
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

// errDeleted is the cause of a request ended because its repository was deleted.
var errDeleted = errors.New("role: the repository was deleted")

// Delete removes a repository from its address. It is gone from every address the moment the rename is done: every request that
// holds the repository is ended (a push in the middle of its work is killed with the rest, and a request that waits for its turn
// will find the repository gone), and the directory is renamed to .removed/<id>-<time>-<random>, flushed to disk, and left there.
// Nothing is erased: the directory is intact for the retention (see WithRetention), so a repository deleted by mistake, by a record
// restored from an older backup or by an import that kept ids, is moved back by hand. SweepRemoved erases it afterward.
//
// The key of the repository stays reserved until the requests that held it have ended, so Create returns ErrExists until they
// have actually drained. A repository made again with the same ids is another generation: no request that began before the Delete
// can open it, including one already between its final verification and process start.
func (s *Storage) Delete(ctx context.Context, org, repo uuid.UUID) error {
	_, err := s.remove(ctx, org, repo, false)
	return err
}

// setAside is Delete for a caller that has to say where the repository went: the path of the directory it was moved to.
func (s *Storage) setAside(ctx context.Context, org, repo uuid.UUID) (string, error) {
	gone, err := s.remove(ctx, org, repo, false)
	if gone == "" {
		return "", err
	}
	return filepath.Join(s.root, gone), err
}

// eraseDrain is how long the erasure of an Organization waits for the requests that held one repository to end before it erases the
// files. It is short because an Organization's erasure shares a deadline with the other parts of its deletion, and the sweep calls
// again; the requests were ended when the repository was moved.
const eraseDrain = 2 * time.Second

// erase is Delete for an Organization that is being deleted: the repository is moved out of its address, and then its files are
// erased at once, not kept, since a deleted Organization holds nothing. It reports an erasure that could not finish as an error, so
// the sweep calls again.
func (s *Storage) erase(ctx context.Context, org, repo uuid.UUID) error {
	_, err := s.remove(ctx, org, repo, true)
	return err
}

func (s *Storage) remove(ctx context.Context, org, repo uuid.UUID, erase bool) (gone string, err error) {
	final, err := s.path(org, repo)
	if err != nil {
		return "", err
	}
	if err = s.checkAncestors(final); err != nil {
		return "", err
	}
	goneRel, err := s.goneName(repo.String(), erase)
	if err != nil {
		return "", err
	}
	group, err := s.move(repoKey{org, repo}, final, goneRel)
	if err != nil {
		return "", err
	}
	finalRel, err := s.relative(final)
	if err != nil {
		return goneRel, err
	}
	if err = errors.Join(s.syncPath(filepath.Dir(goneRel)), s.syncPath(".removed"), s.syncPath(filepath.Dir(finalRel))); err != nil || !erase {
		// Nothing is erased: the directory is intact under .removed, requests that still hold it keep their open files, and the key
		// stays reserved until they end. SweepRemoved erases it when the retention has passed.
		return goneRel, err
	}
	if group != nil {
		waitCtx, cancel := context.WithTimeout(ctx, eraseDrain)
		select {
		case <-group.drained:
		case <-waitCtx.Done():
		}
		cancel()
	}
	if err = s.dirs.RemoveAll(goneRel); err != nil {
		return goneRel, fmt.Errorf("role: erase the files of a repository of a deleted Organization: %w", err)
	}
	return goneRel, nil
}

// goneName is where a repository removed from its address is moved: under the directory of today's date, dated by the stamp (see
// clockguard.go), or under a name of its own when it is to be erased at once. The directory it goes to is made.
func (s *Storage) goneName(label string, erase bool) (string, error) {
	rel := erasingName(label)
	if !erase {
		var at time.Time
		if s.clk != nil {
			var err error
			if at, err = s.stamp(); err != nil {
				return "", err
			}
		}
		rel = removedName(label, at)
	}
	if err := s.dirs.MkdirAll(filepath.Dir(rel), 0o700); err != nil {
		return "", fmt.Errorf("role: make the directory for a removed repository: %w", err)
	}
	return rel, nil
}

// move renames a repository out of its address and retires the leases on it, in one step with respect to acquire and publish: a
// request either takes a lease before, and is ended, or after, and finds nothing. The dead group stays in the map until its last
// lease drains so no new generation can be published at the old process's path.
func (s *Storage) move(key repoKey, final, gone string) (*leaseGroup, error) {
	finalRel, err := s.relative(final)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, err = s.dirs.Lstat(finalRel); err != nil {
		return nil, lookFailed(err, "the repository")
	}
	if err = s.dirs.Rename(finalRel, gone); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, ErrNotFound
		}
		return nil, fmt.Errorf("role: move the repository out of its address: %w", err)
	}
	group := s.leases[key]
	if group != nil {
		group.dead = true
		close(group.gone)
		if group.refs == 0 {
			close(group.drained)
			delete(s.leases, key)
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
	// importing is set while an import holds the repository alone: no other lease is taken on it until the import is over.
	importing bool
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
	// exclusive says this lease is the only one on the repository, taken for an import (beginImport).
	exclusive bool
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
	if g != nil && g.dead {
		s.mu.Unlock()
		return nil, ErrNotFound
	}
	if g != nil && g.importing {
		s.mu.Unlock()
		return nil, ErrImportBusy
	}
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

// beginImport makes the lease the only one on the repository, for the length of an import: it fails, with nothing changed, when
// another lease is held (a push or a fetch in flight, another import), and until the lease is released every other acquire fails, so
// nothing writes to the repository while the import writes, proves and takes away.
func (l *lease) beginImport() error {
	s := l.s
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.group.dead {
		return ErrNotFound
	}
	if l.group.refs != 1 || l.group.importing {
		return ErrImportBusy
	}
	l.group.importing, l.exclusive = true, true
	return nil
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
		if l.exclusive {
			g.importing = false
		}
		g.refs--
		if g.refs > 0 {
			return
		}
		if g.dead {
			close(g.drained)
			if s.leases[l.key] == g {
				delete(s.leases, l.key)
			}
			return
		}
		delete(s.leases, l.key)
	})
}

// stage opens an empty file for a push to be held in while it is read to its end. It is under the storage's own staging
// directory, private to the server's user.
func (s *Storage) stage() (*os.File, error) {
	if err := s.checkRoots(); err != nil {
		return nil, err
	}
	f, err := s.dirs.OpenFile(filepath.Join(".staging", "push-"+uuid.NewString()), os.O_RDWR|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, fmt.Errorf("role: make a place to hold the push: %w", err)
	}
	return f, nil
}

// unstage closes and removes a staged file.
func unstage(f *os.File) error {
	return errors.Join(f.Close(), os.Remove(f.Name()))
}

// Sweep erases what a crash left behind: the unfinished repositories under .tmp and the pushes that were being held under .staging,
// and the entries of .removed that are past the retention (at most sweepStartLimit; SweepRemoved does the rest). Entries of
// .removed that are not old are never touched. It must not run while a Create or a request is in progress, so it runs once, after
// the storage is opened and before anything is served, and the storage root's lock is what keeps a second process from running it.
func (s *Storage) Sweep() error {
	if err := s.checkRoots(); err != nil {
		return err
	}
	var errs []error
	for _, d := range []string{".tmp", ".staging"} {
		dir, err := s.dirs.Open(d)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		entries, readErr := dir.ReadDir(-1)
		errs = append(errs, readErr, dir.Close())
		for _, e := range entries {
			// Removal is relative to the verified root, so a path swap cannot turn it into deletion outside the storage tree.
			errs = append(errs, s.dirs.RemoveAll(filepath.Join(d, e.Name())))
		}
	}
	errs = append(errs, s.sweepErasing())
	_, err := s.SweepRemoved(sweepStartLimit)
	return errors.Join(append(errs, err)...)
}

// sweepErasing erases what an erasure of an Organization left when it was cut short: everything under .erasing, whatever the clock
// says. It reads a bounded number of names at a time and goes on until none is left.
func (s *Storage) sweepErasing() error {
	for {
		names, err := s.readDir(".erasing", removedScan)
		if err != nil || len(names) == 0 {
			return err
		}
		for _, n := range names {
			if err = s.dirs.RemoveAll(filepath.Join(".erasing", n)); err != nil {
				return err
			}
		}
	}
}

// sweepStartLimit is how many expired entries of .removed Sweep erases when the server starts; the rest wait for SweepRemoved.
const sweepStartLimit = 256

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
