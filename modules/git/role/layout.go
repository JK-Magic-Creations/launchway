package role

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// objectFormat is the hash a repository names its objects with, by the name Git gives it. It decides how long an object id is.
type objectFormat string

// refFormat is how a repository stores its refs, by the name Git gives it.
type refFormat string

// The formats the server serves.
const (
	formatSHA1   objectFormat = "sha1"
	formatSHA256 objectFormat = "sha256"
	refsFiles    refFormat    = "files"
	refsReftable refFormat    = "reftable"
)

// hexLen is the length of an object id in hex digits.
func (f objectFormat) hexLen() int {
	if f == formatSHA256 {
		return 64
	}
	return 40
}

// repoFormat is what a repository's identity cannot change: its object format and the way it stores refs. Both are chosen when the
// repository is made, recorded in its configuration, and never taken from a default of the Git that made it.
type repoFormat struct {
	object objectFormat
	refs   refFormat
}

// Format names the hash and the ref storage of a repository to make. The zero Format is SHA-1 objects and files for refs, which
// is what every Git client supports.
type Format struct {
	// Hash is "sha1" or "sha256". Empty is "sha1".
	Hash string
	// Refs is "files" or "reftable". Empty is "files".
	Refs string
}

// ErrFormat is a Format the server does not make.
var ErrFormat = errors.New("role: the repository format is not one the server serves")

func (f Format) resolve() (repoFormat, error) {
	out := repoFormat{object: formatSHA1, refs: refsFiles}
	switch f.Hash {
	case "", "sha1":
	case "sha256":
		out.object = formatSHA256
	default:
		return out, fmt.Errorf("%w: hash %q", ErrFormat, f.Hash)
	}
	switch f.Refs {
	case "", "files":
	case "reftable":
		out.refs = refsReftable
	default:
		return out, fmt.Errorf("%w: refs %q", ErrFormat, f.Refs)
	}
	return out, nil
}

// config is the one configuration file the server serves a repository of this format with. The format version is 1 in every
// case, so a Git that does not know an extension a repository names refuses it, instead of ignoring it, and both formats are named
// in it so that nothing is left to a default.
func (f repoFormat) config() string {
	return "[core]\n\trepositoryformatversion = 1\n\tbare = true\n[extensions]\n\tobjectformat = " + string(f.object) + "\n\trefstorage = " + string(f.refs) + "\n"
}

// formats are the repository formats the server serves.
func formats() []repoFormat {
	var out []repoFormat
	for _, o := range []objectFormat{formatSHA1, formatSHA256} {
		for _, r := range []refFormat{refsFiles, refsReftable} {
			out = append(out, repoFormat{object: o, refs: r})
		}
	}
	return out
}

// maxConfigBytes is the most a repository's configuration may hold. The canonical files are far smaller, so anything larger is
// not canonical and is refused without being read in full.
const maxConfigBytes = 1 << 10

// redirections are names in a repository's directory with which Git would find its data somewhere else: a file named .git (which
// receive-pack looks for before it tries the directory itself, and which can name any directory the server can read), the
// directory of a linked working tree, and the file of per-working-tree configuration.
func redirections() []string {
	return []string{".git", "commondir", "gitdir", "config.worktree", "worktrees"}
}

// borrowings are files under a repository that make Git read objects or history from elsewhere.
func borrowings() []string {
	return []string{"objects/info/alternates", "objects/info/http-alternates", "info/grafts"}
}

// repoState is what is known of a repository after it was checked: its object format and the identity of its directory, so that a
// directory put in its place later is known for another one.
type repoState struct {
	format repoFormat
	dir    os.FileInfo
}

// inspect checks that a repository is exactly as the server made it, and refuses it otherwise. It is the one place that decides
// whether a directory is served, so whatever puts a repository on disk later (an import, a restore, a move from another server)
// has to produce a repository that passes it: the configuration file is the canonical one the server writes, and nothing in the
// directory redirects Git elsewhere.
//
// Every directory from the storage root down to the repository must be a real directory and not a link, and any failure to look
// that is not "there is nothing there" refuses the repository: the server does not guess.
func (s *Storage) inspect(dir string) (repoState, error) {
	var st repoState
	if err := s.checkAncestors(dir); err != nil {
		return st, err
	}
	rel, err := s.relative(dir)
	if err != nil {
		return st, err
	}
	info, err := s.dirs.Lstat(rel)
	if err != nil {
		return st, lookFailed(err, "the repository")
	}
	if err = privateDirectory(info, "the repository"); err != nil {
		return st, err
	}
	st.dir = info
	// receive-pack has no strict mode: if the exact directory cannot be used it also tries dir/.git, dir.git/.git and dir.git.
	// The first is a redirection below; refusing the suffixed path rules out both of the last two.
	if err = mustNotExist(dir+".git", "the suffixed fallback repository"); err != nil {
		return st, err
	}
	for _, name := range append(redirections(), borrowings()...) {
		if err = mustNotExist(filepath.Join(dir, filepath.FromSlash(name)), name); err != nil {
			return st, err
		}
	}
	if st.format, err = checkConfig(filepath.Join(dir, "config")); err != nil {
		return st, err
	}
	if err = checkRefStorage(dir, st.format.refs); err != nil {
		return st, err
	}
	if err = checkParts(dir); err != nil {
		return st, err
	}
	return st, s.checkNested(rel)
}

// maxLayoutEntries bounds the symlink walk of one repository. A repository beyond it is refused rather than served with an
// incomplete check; the server's import and restore contract re-creates the layout instead of copying arbitrary trees.
const maxLayoutEntries = 1 << 20

// checkNested refuses links among refs, packs, loose objects, reftables and every other nested entry. fs.WalkDir reports a link
// itself and never follows it, and the storage's os.Root keeps every lookup in the verified tree.
func (s *Storage) checkNested(rel string) error {
	entries := 0
	err := fs.WalkDir(s.dirs.FS(), filepath.ToSlash(rel), func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			// What a push or a run of maintenance took away while the walk ran is no link.
			if errors.Is(err, fs.ErrNotExist) && name != filepath.ToSlash(rel) {
				return nil
			}
			return err
		}
		entries++
		if entries > maxLayoutEntries {
			return fmt.Errorf("%w: it has more than %d directory entries", ErrUnsafe, maxLayoutEntries)
		}
		if entry.Type()&fs.ModeSymlink != 0 {
			return fmt.Errorf("%w: nested entry %s is a link", ErrUnsafe, name)
		}
		return nil
	})
	if err != nil && !errors.Is(err, ErrUnsafe) {
		return fmt.Errorf("role: inspect the repository's nested entries: %w", err)
	}
	return err
}

// checkParts checks that the parts of a repository that Git reads are what the server made: real directories and ordinary files,
// and no link.
func checkParts(dir string) error {
	var err error
	for _, d := range []string{"objects", "refs"} {
		if err = mustBeDirectory(filepath.Join(dir, d), d, true); err != nil {
			return err
		}
	}
	for _, d := range []string{"objects/pack", "objects/info", "info"} {
		if err = mustBeDirectory(filepath.Join(dir, filepath.FromSlash(d)), d, false); err != nil {
			return err
		}
	}
	for _, f := range []string{"packed-refs", "shallow"} {
		if err = mustBeRegular(filepath.Join(dir, f), f); err != nil {
			return err
		}
	}
	return nil
}

// checkAncestors checks that every directory between the storage root and the repository is private and real. The root itself is
// compared with the open os.Root on every use; below it, a link would let Git be pointed at another place by anyone who can write there.
func (s *Storage) checkAncestors(dir string) error {
	if err := s.checkRoots(); err != nil {
		return err
	}
	rel, err := s.relative(dir)
	if err != nil {
		return err
	}
	parts := strings.Split(rel, string(filepath.Separator))
	cur := ""
	for _, part := range parts[:len(parts)-1] {
		cur = filepath.Join(cur, part)
		info, lerr := s.dirs.Lstat(cur)
		if lerr != nil {
			return lookFailed(lerr, "a directory above the repository")
		}
		if err = privateDirectory(info, part+" above the repository"); err != nil {
			return err
		}
	}
	return nil
}

// lookFailed turns the error of a look at the file system into the server's: nothing there is a missing repository, a name that is
// a file where a directory belongs is an unsafe one, and any other failure is passed on as it is, so that it fails the request.
func lookFailed(err error, what string) error {
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return ErrNotFound
	case errors.Is(err, syscall.ENOTDIR):
		return fmt.Errorf("%w: %s is under something that is not a directory", ErrUnsafe, what)
	}
	return fmt.Errorf("role: look at %s: %w", what, err)
}

// mustNotExist refuses a path that exists in any form, a link included.
func mustNotExist(path, name string) error {
	_, err := os.Lstat(path)
	switch {
	case err == nil:
		return fmt.Errorf("%w: it holds %s, which would send Git elsewhere", ErrUnsafe, name)
	case errors.Is(err, fs.ErrNotExist):
		return nil
	case errors.Is(err, syscall.ENOTDIR):
		return fmt.Errorf("%w: it holds %s, which would send Git elsewhere", ErrUnsafe, filepath.Dir(name))
	}
	return fmt.Errorf("role: look for %s: %w", name, err)
}

// mustBeDirectory refuses a path that is a link or a file. An absent one is refused when it is required.
func mustBeDirectory(path, name string, required bool) error {
	info, err := os.Lstat(path)
	switch {
	case err == nil && info.IsDir():
		return nil
	case err == nil:
		return fmt.Errorf("%w: %s is not a plain directory", ErrUnsafe, name)
	case errors.Is(err, fs.ErrNotExist) && !required:
		return nil
	case errors.Is(err, fs.ErrNotExist):
		return fmt.Errorf("%w: it has no %s directory", ErrUnsafe, name)
	}
	return fmt.Errorf("role: look at %s: %w", name, err)
}

// mustBeRegular refuses a path that is not an ordinary file. An absent one is fine.
func mustBeRegular(path, name string) error {
	info, err := os.Lstat(path)
	switch {
	case err == nil && info.Mode().IsRegular():
		return nil
	case err == nil:
		return fmt.Errorf("%w: %s is not an ordinary file", ErrUnsafe, name)
	case errors.Is(err, fs.ErrNotExist):
		return nil
	}
	return fmt.Errorf("role: look at %s: %w", name, err)
}

// readSmall reads a regular file of at most max bytes, and fails on a larger one or on a link.
func readSmall(path, name string, limit int64) ([]byte, error) {
	info, err := os.Lstat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return nil, fmt.Errorf("%w: it has no %s", ErrUnsafe, name)
	case err != nil:
		return nil, fmt.Errorf("role: look at %s: %w", name, err)
	case !info.Mode().IsRegular():
		return nil, fmt.Errorf("%w: %s is not an ordinary file", ErrUnsafe, name)
	case info.Size() > limit:
		return nil, fmt.Errorf("%w: %s is larger than the server writes it", ErrUnsafe, name)
	}
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil, fmt.Errorf("role: open %s: %w", name, err)
	}
	data, readErr := io.ReadAll(io.LimitReader(f, limit+1))
	if err = errors.Join(readErr, f.Close()); err != nil {
		return nil, fmt.Errorf("role: read %s: %w", name, err)
	}
	return data, nil
}

// checkConfig reads a repository's configuration and returns the object format it names. The file must be, byte for byte, one the
// server writes: anything else could name a program to run (a hook, a monitor), relax the checks on pushed objects, route
// updates through a hook, include another file, fetch from another place or send a client to another address, and Git applies
// every such setting that the command line does not already pin.
func checkConfig(path string) (repoFormat, error) {
	data, err := readSmall(path, "config", maxConfigBytes)
	if err != nil {
		return repoFormat{}, err
	}
	for _, f := range formats() {
		if bytes.Equal(data, []byte(f.config())) {
			return f, nil
		}
	}
	return repoFormat{}, fmt.Errorf("%w: its configuration is not the one the server writes", ErrUnsafe)
}

// reftableHead is what HEAD holds in a repository whose refs are in reftable: a stub, since HEAD is kept in the tables.
const reftableHead = "ref: refs/heads/.invalid\n"

// checkRefStorage checks the parts of a repository that belong to the way it stores its refs: HEAD, and the reftable directory.
func checkRefStorage(dir string, refs refFormat) error {
	if refs == refsReftable {
		if err := mustBeDirectory(filepath.Join(dir, "reftable"), "reftable", true); err != nil {
			return err
		}
		data, err := readSmall(filepath.Join(dir, "HEAD"), "HEAD", 1<<10)
		if err != nil {
			return err
		}
		if string(data) != reftableHead {
			return fmt.Errorf("%w: its HEAD is not the one a repository with reftable holds", ErrUnsafe)
		}
		return nil
	}
	if err := mustNotExist(filepath.Join(dir, "reftable"), "reftable"); err != nil {
		return err
	}
	return checkHead(filepath.Join(dir, "HEAD"))
}

// checkHead checks that HEAD is an ordinary file that names a branch.
func checkHead(path string) error {
	data, err := readSmall(path, "HEAD", 1<<10)
	if err != nil {
		return err
	}
	target, ok := strings.CutPrefix(strings.TrimSuffix(string(data), "\n"), "ref: ")
	if !ok || !strings.HasPrefix(target, "refs/") || !validRefName(target) {
		return fmt.Errorf("%w: its HEAD does not name a branch", ErrUnsafe)
	}
	return nil
}

// writeCanonicalConfig puts the configuration the server serves a repository with in the directory, in place of what Git wrote.
func writeCanonicalConfig(dir string, f repoFormat) error {
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(f.config()), 0o600); err != nil {
		return fmt.Errorf("role: write the repository's configuration: %w", err)
	}
	return nil
}
