package role

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// This file is how a repository is copied out of the disk whole: a Git bundle of every ref, checked, with what it holds written down
// ref by ref. A bundle is read through the same lease, the same pinned Git settings and the same Runner as a fetch, so Git runs on a
// repository only after the server has checked it is the one it made. The repository is read, never locked: a push is not held up by
// a bundle. A bundle is consistent without a lock because Git reads the refs once, and a push moves a ref only after the objects it
// names are in the repository (a push is received into a quarantine and its refs move last), so every ref the bundle holds has all of
// its objects in it. What the manifest says of a repository is what `git bundle list-heads` says of the bundle that was kept, never
// what the refs were before or after.

// readTimeout is the longest a read of a repository's refs and counts may take.
const readTimeout = 5 * time.Minute

// The longest one bundle may take to make and check, unless the storage is given another (WithBundleTimeout), and the longest it can
// be given. One that takes longer keeps the entry of the earlier run, marked as failed.
const (
	DefaultBundleTimeout = 2 * time.Hour
	MaxBundleTimeout     = 24 * time.Hour
)

// restoreTimeout is the longest one repository may take to be checked or put back from its bundle. It is the longest a command may
// run at all and no setting: a restore holds up nothing but itself, and a repository it cannot put back is not restored at all. These
// two are the only limits on the commands that work through a whole repository (see bundleCommand).
const restoreTimeout = MaxBundleTimeout

// WithBundleTimeout sets the longest one bundle may take to make and check.
func WithBundleTimeout(d time.Duration) StorageOption { return func(s *Storage) { s.bundleLimit = d } }

// maxListBytes is the most the list of refs of one repository may come to, read into memory.
const maxListBytes = 64 << 20

// ErrBundle is a bundle that is not what the manifest says of it, or one Git refused.
var ErrBundle = errors.New("role: the bundle is not the repository the manifest names")

// BundleRef is one ref of a repository and the object it names.
type BundleRef struct {
	Name string
	Hash string
}

// BundleEntry is what is known of one repository: its formats, where HEAD points, every ref with its object, and the bundle that holds
// them (File is empty for a repository with no ref, which has nothing to bundle).
type BundleEntry struct {
	Organization uuid.UUID
	Repository   uuid.UUID
	// Object is the hash of the repository's objects ("sha1" or "sha256") and RefStorage how it stores refs.
	Object     string
	RefStorage string
	// Head is the ref HEAD names, or empty when it names none.
	Head string
	// Refs are every ref under refs/ in the order of their names.
	Refs []BundleRef
	// File is the name of the bundle file, the SHA-256 of its bytes and ".bundle".
	File   string
	Sha256 string
	Bytes  int64
	// Failed is set on an entry that was carried over from an earlier run because this run could not bundle the repository.
	Failed bool
}

// Same says two entries describe the same repository state: the same formats, HEAD and refs.
func (e BundleEntry) Same(o BundleEntry) bool {
	return e.Organization == o.Organization && e.Repository == o.Repository && e.Object == o.Object && e.RefStorage == o.RefStorage &&
		e.Head == o.Head && slices.Equal(e.Refs, o.Refs)
}

// strictBuffer holds what a process wrote and refuses more than max, so a list that is too large is an error and not a short list.
type strictBuffer struct {
	buf bytes.Buffer
	max int
}

var errListTooLarge = errors.New("role: Git printed more than the server reads")

func (b *strictBuffer) Write(p []byte) (int, error) {
	if b.buf.Len()+len(p) > b.max {
		return 0, errListTooLarge
	}
	return b.buf.Write(p)
}

// readCommand runs one short Git command on the repository of a lease, under readTimeout, and returns what it printed.
func (s *Storage) readCommand(ctx context.Context, l *lease, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, readTimeout)
	defer cancel()
	return s.leaseCommand(ctx, l, args...)
}

// bundleCommand runs one Git command that works through a whole bundle, whose time grows with the size of the repository: it has the
// time ctx has, which Bundle and RestoreBundle set, and no shorter one of its own.
func (s *Storage) bundleCommand(ctx context.Context, l *lease, args ...string) error {
	_, err := s.leaseCommand(ctx, l, append([]string{"bundle"}, args...)...)
	return err
}

// leaseCommand runs one Git command on the repository of a lease, for as long as ctx says, and returns what it printed.
func (s *Storage) leaseCommand(ctx context.Context, l *lease, args ...string) (string, error) {
	if err := l.verify(); err != nil {
		return "", err
	}
	var out strictBuffer
	out.max = maxListBytes
	var stderr bytes.Buffer
	c := gitCommand{repo: l.path, gitDir: l.path, args: args}
	if err := s.git.runner.Run(ctx, s.git.process(c, nil, &out, &limitedBuffer{buf: &stderr, max: 64 << 10})); err != nil {
		return out.buf.String(), fmt.Errorf("role: git %s: %w: %s", args[0], err, strings.TrimSpace(stderr.String()))
	}
	return out.buf.String(), nil
}

// leaseContext is parent, ended when the repository of the lease is deleted. The function returned ends the watch for that.
func leaseContext(parent context.Context, l *lease) (context.Context, func() error) {
	ctx, cancel := context.WithCancel(parent)
	task := spawn.Go(ctx, "git bundle lease", func(ctx context.Context) error {
		select {
		case <-l.gone():
			cancel()
		case <-ctx.Done():
		}
		return nil
	})
	return ctx, func() error {
		cancel()
		// The watch ends at once on the cancel. A parent that has ended already is the caller's error to report, not the wait's.
		if err := task.Wait(parent); err != nil && parent.Err() == nil {
			return err
		}
		return nil
	}
}

// parseRefs reads the lines of "<hash> <ref>" Git prints, without HEAD, in the order of the names.
func parseRefs(text string, format objectFormat) ([]BundleRef, error) {
	var refs []BundleRef
	for _, line := range strings.Split(strings.TrimSuffix(text, "\n"), "\n") {
		if line == "" {
			continue
		}
		hash, name, ok := strings.Cut(line, " ")
		if !ok || len(hash) != format.hexLen() || !isHex(hash) || name == "" {
			return nil, fmt.Errorf("%w: a line of the list of refs is not a hash and a name", ErrBundle)
		}
		if name == "HEAD" {
			continue
		}
		if !strings.HasPrefix(name, "refs/") || strings.ContainsAny(name, "\t\n\r") {
			return nil, fmt.Errorf("%w: the ref %q is not under refs/", ErrBundle, name)
		}
		refs = append(refs, BundleRef{Name: name, Hash: hash})
	}
	slices.SortFunc(refs, func(a, b BundleRef) int { return strings.Compare(a.Name, b.Name) })
	return refs, nil
}

func isHex(s string) bool {
	for _, c := range s {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// Snapshot reads a repository's formats, HEAD and refs, with no bundle.
func (s *Storage) Snapshot(ctx context.Context, org, repo uuid.UUID) (_ BundleEntry, err error) {
	l, err := s.acquire(org, repo)
	if err != nil {
		return BundleEntry{}, err
	}
	defer l.release()
	ctx, end := leaseContext(ctx, l)
	defer func() { err = errors.Join(err, end()) }()
	return s.snapshot(ctx, l, org, repo)
}

func (s *Storage) snapshot(ctx context.Context, l *lease, org, repo uuid.UUID) (BundleEntry, error) {
	e := BundleEntry{Organization: org, Repository: repo, Object: string(l.state.format.object), RefStorage: string(l.state.format.refs)}
	out, err := s.readCommand(ctx, l, "for-each-ref", "--format=%(objectname) %(refname)")
	if err != nil {
		return e, err
	}
	if e.Refs, err = parseRefs(out, l.state.format.object); err != nil {
		return e, err
	}
	head, err := s.readCommand(ctx, l, "symbolic-ref", "--quiet", "HEAD")
	if err != nil {
		return e, err
	}
	e.Head = strings.TrimSpace(head)
	return e, nil
}

// Bundle makes the bundle of every ref of a repository in dir, checks it and says what it holds. The bundle is made under a name of
// its own in dir, verified by Git, listed by Git, and renamed to the SHA-256 of its bytes, so a file of dir that has that name is
// whole. A repository with no ref has no bundle: its entry has no File.
func (s *Storage) Bundle(ctx context.Context, org, repo uuid.UUID, dir *os.Root) (_ BundleEntry, err error) {
	l, err := s.acquire(org, repo)
	if err != nil {
		return BundleEntry{}, err
	}
	defer l.release()
	ctx, end := leaseContext(ctx, l)
	defer func() { err = errors.Join(err, end()) }()
	ctx, cancel := context.WithTimeout(ctx, s.bundleLimit)
	defer cancel()
	e, err := s.snapshot(ctx, l, org, repo)
	if err != nil || len(e.Refs) == 0 {
		return e, err
	}
	tmp := ".making-" + uuid.NewString()
	abs := filepath.Join(dir.Name(), tmp)
	defer func() { err = errors.Join(err, removeIfThere(dir, tmp)) }()
	if err = s.bundleCommand(ctx, l, "create", "--quiet", abs, "--all"); err != nil {
		return e, err
	}
	if err = s.bundleCommand(ctx, l, "verify", abs); err != nil {
		return e, fmt.Errorf("%w: %w", ErrBundle, err)
	}
	heads, err := s.readCommand(ctx, l, "bundle", "list-heads", abs)
	if err != nil {
		return e, err
	}
	listed := e.Refs
	if e.Refs, err = parseRefs(heads, l.state.format.object); err != nil {
		return e, err
	}
	if len(e.Refs) == 0 {
		return e, fmt.Errorf("%w: the bundle holds no ref", ErrBundle)
	}
	if err = s.leftOut(ctx, l, e, listed); err != nil {
		return e, err
	}
	sum, size, err := hashFile(dir, tmp)
	if err != nil {
		return e, err
	}
	e.Sha256, e.File, e.Bytes = sum, sum+".bundle", size
	if err = keepFile(dir, tmp, e.File); err != nil {
		return e, fmt.Errorf("role: keep the bundle: %w", err)
	}
	return e, nil
}

// refLeftOutError is a bundle without a ref the repository holds; it is an ErrBundle.
type refLeftOutError struct{ Ref string }

func (e *refLeftOutError) Error() string {
	return ErrBundle.Error() + ": it lacks the ref " + strconv.Quote(e.Ref) + ", which the repository holds"
}

func (*refLeftOutError) Unwrap() error { return ErrBundle }

// leftOut refuses a bundle that lacks a ref the repository had before Git made it and still has: Git can skip a ref without failing,
// and what the bundle lists would then agree with the manifest and the drill while the ref is gone from the backup. A ref deleted
// meanwhile is not one.
func (s *Storage) leftOut(ctx context.Context, l *lease, bundled BundleEntry, listed []BundleRef) error {
	held := make(map[string]bool, len(bundled.Refs))
	for _, r := range bundled.Refs {
		held[r.Name] = true
	}
	missing := map[string]bool{}
	for _, r := range listed {
		if !held[r.Name] {
			missing[r.Name] = true
		}
	}
	if len(missing) == 0 {
		return nil
	}
	now, err := s.snapshot(ctx, l, bundled.Organization, bundled.Repository)
	if err != nil {
		return err
	}
	for _, r := range now.Refs {
		if missing[r.Name] {
			return &refLeftOutError{Ref: r.Name}
		}
	}
	return nil
}

// The bundles and the manifest are read by the backup job, another user in the server's group, so they are given the group's read
// whatever the server's umask is.
const (
	bundleDirPerm  = 0o750
	bundleFilePerm = 0o640
)

// keepFile gives a finished file its mode, flushes it, and puts it at its name, over what was there: a file that has the name is
// not trusted to hold the bytes the name says, since the disk it is on can have damaged it. The directory is flushed too, so that
// the name is on disk before a manifest names it.
func keepFile(dir *os.Root, from, to string) error {
	if err := dir.Chmod(from, bundleFilePerm); err != nil {
		return err
	}
	if err := flush(dir, from); err != nil {
		return err
	}
	if err := dir.Rename(from, to); err != nil {
		return err
	}
	return flush(dir, ".")
}

// flush asks the disk to keep a file or a directory.
func flush(dir *os.Root, name string) error {
	f, err := dir.Open(name)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// removeIfThere removes a file of a directory; one that is not there, because it was given its name, is as wanted.
func removeIfThere(dir *os.Root, name string) error {
	if err := dir.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// hashFile is the SHA-256 and the size of a file of a directory.
func hashFile(dir *os.Root, name string) (sum string, size int64, err error) {
	f, err := dir.Open(name)
	if err != nil {
		return "", 0, err
	}
	h := sha256.New()
	size, err = io.Copy(h, f)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return "", 0, err
	}
	return hex.EncodeToString(h.Sum(nil)), size, nil
}

// Repositories names every repository on the disk, by Organization and repository id, in order. It reads the disk and nothing else.
func (s *Storage) Repositories() ([][2]uuid.UUID, error) {
	if err := s.checkRoots(); err != nil {
		return nil, err
	}
	names, err := s.readDir("repositories", -1)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var out [][2]uuid.UUID
	for _, n := range names {
		org, perr := uuid.Parse(n)
		if perr != nil || org.String() != n {
			continue
		}
		ids, lerr := s.List(org, 1<<30)
		if lerr != nil {
			return nil, lerr
		}
		for _, id := range ids {
			out = append(out, [2]uuid.UUID{org, id})
		}
	}
	return out, nil
}

// RestoreBundle makes the repository of an entry from its bundle, which is read from path: the repository is made as the server
// makes any (so it is served as any is), the bundle's objects are put in it, its refs and its HEAD are set to what the entry says,
// and what was made is read back and compared ref by ref. The repository must not exist. When a step after it is made fails, the
// half-made repository is erased at once and not kept under .removed: it holds only what the bundle does, and the disk may be full.
func (s *Storage) RestoreBundle(ctx context.Context, e BundleEntry, path string) (err error) {
	ctx, cancel := context.WithTimeout(ctx, restoreTimeout)
	defer cancel()
	if err = checkBundleBytes(e, path); err != nil {
		return err
	}
	defaultBranch, ok := strings.CutPrefix(e.Head, "refs/heads/")
	if !ok || defaultBranch == "" {
		defaultBranch = "main"
	}
	if err = s.CreateFormat(ctx, e.Organization, e.Repository, defaultBranch, Format{Hash: e.Object, Refs: e.RefStorage}); err != nil {
		return err
	}
	defer func() {
		if err != nil {
			err = errors.Join(err, s.erase(ctx, e.Organization, e.Repository))
		}
	}()
	return s.fill(ctx, e, path)
}

// checkBundleBytes says the file at path holds the bytes the entry recorded; an entry with no bundle has nothing to check.
func checkBundleBytes(e BundleEntry, path string) (err error) {
	if e.File == "" {
		return nil
	}
	dir, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, dir.Close()) }()
	sum, _, err := hashFile(dir, filepath.Base(path))
	if err != nil {
		return err
	}
	if sum != e.Sha256 {
		return fmt.Errorf("%w: the bundle's bytes are not the ones the manifest recorded", ErrBundle)
	}
	return nil
}

// fill puts the bundle's objects in the repository just made, sets its refs and HEAD, and compares what is there with the entry.
func (s *Storage) fill(ctx context.Context, e BundleEntry, path string) (err error) {
	l, err := s.acquire(e.Organization, e.Repository)
	if err != nil {
		return err
	}
	defer l.release()
	ctx, end := leaseContext(ctx, l)
	defer func() { err = errors.Join(err, end()) }()
	if e.File != "" {
		if err = s.bundleCommand(ctx, l, "unbundle", path); err != nil {
			return err
		}
		if err = s.setRefs(ctx, l, e.Refs); err != nil {
			return err
		}
	}
	if e.Head != "" {
		if _, err = s.readCommand(ctx, l, "symbolic-ref", "HEAD", e.Head); err != nil {
			return err
		}
	}
	got, err := s.snapshot(ctx, l, e.Organization, e.Repository)
	if err != nil {
		return err
	}
	if !got.Same(e) {
		return fmt.Errorf("%w: the restored repository's refs are not the manifest's", ErrBundle)
	}
	return nil
}

// setRefs gives the repository the refs, in one transaction of Git: all of them or none.
func (s *Storage) setRefs(ctx context.Context, l *lease, refs []BundleRef) error {
	var in strings.Builder
	in.WriteString("start\n")
	for _, r := range refs {
		in.WriteString("create " + r.Name + " " + r.Hash + "\n")
	}
	in.WriteString("prepare\ncommit\n")
	var stderr bytes.Buffer
	c := gitCommand{repo: l.path, gitDir: l.path, args: []string{"update-ref", "--stdin"}}
	if err := s.git.runner.Run(ctx, s.git.process(c, strings.NewReader(in.String()), nil, &limitedBuffer{buf: &stderr, max: 64 << 10})); err != nil {
		return fmt.Errorf("role: git update-ref: %w: %s", err, strings.TrimSpace(stderr.String()))
	}
	return nil
}
