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

// objectFormat is the hash a repository names its objects with. It decides how long an object id is, and it is part of what the
// server writes into a repository's configuration.
type objectFormat struct {
	name string
	// hexLen is the length of an object id in hex digits.
	hexLen int
	// config is the one configuration file the server serves a repository with in this format.
	config string
}

var (
	formatSHA1   = objectFormat{name: "sha1", hexLen: 40, config: "[core]\n\trepositoryformatversion = 0\n\tbare = true\n"}
	formatSHA256 = objectFormat{name: "sha256", hexLen: 64,
		config: "[core]\n\trepositoryformatversion = 1\n\tbare = true\n[extensions]\n\tobjectformat = sha256\n"}
)

// formats are the object formats the server serves.
var formats = []objectFormat{formatSHA1, formatSHA256}

// maxConfigBytes is the most a repository's configuration may hold. The canonical files are far smaller, so anything larger is
// not canonical and is refused without being read in full.
const maxConfigBytes = 1 << 10

// redirections are names in a repository's directory with which Git would find its data somewhere else: a file named .git (which
// receive-pack looks for before it tries the directory itself, and which can name any directory the server can read), the
// directory of a linked working tree, and the file of per-working-tree configuration.
var redirections = []string{".git", "commondir", "gitdir", "config.worktree", "worktrees", "reftable"}

// borrowings are files under a repository that make Git read objects or history from elsewhere.
var borrowings = []string{"objects/info/alternates", "objects/info/http-alternates", "info/grafts"}

// repoState is what is known of a repository after it was checked: its object format and the identity of its directory, so that a
// directory put in its place later is known for another one.
type repoState struct {
	format objectFormat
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
	info, err := os.Lstat(dir)
	if err != nil {
		return st, lookFailed(err, "the repository")
	}
	if !info.IsDir() {
		return st, fmt.Errorf("%w: it is not a directory", ErrUnsafe)
	}
	st.dir = info
	for _, name := range redirections {
		if err = mustNotExist(filepath.Join(dir, name), name); err != nil {
			return st, err
		}
	}
	for _, name := range borrowings {
		if err = mustNotExist(filepath.Join(dir, filepath.FromSlash(name)), name); err != nil {
			return st, err
		}
	}
	if st.format, err = checkConfig(filepath.Join(dir, "config")); err != nil {
		return st, err
	}
	if err = checkHead(filepath.Join(dir, "HEAD")); err != nil {
		return st, err
	}
	for _, d := range []string{"objects", "refs"} {
		if err = mustBeDirectory(filepath.Join(dir, d), d, true); err != nil {
			return st, err
		}
	}
	for _, d := range []string{"objects/pack", "objects/info", "info"} {
		if err = mustBeDirectory(filepath.Join(dir, filepath.FromSlash(d)), d, false); err != nil {
			return st, err
		}
	}
	for _, f := range []string{"packed-refs", "shallow"} {
		if err = mustBeRegular(filepath.Join(dir, f), f); err != nil {
			return st, err
		}
	}
	return st, nil
}

// checkAncestors checks that every directory between the storage root and the repository is a real directory. The root itself was
// resolved when the storage was opened; below it, a link would let Git be pointed at another place by anyone who can write there.
func (s *Storage) checkAncestors(dir string) error {
	rel, err := filepath.Rel(s.root, dir)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		return fmt.Errorf("%w: %q is not under the storage root", ErrUnsafe, dir)
	}
	parts := strings.Split(rel, string(filepath.Separator))
	cur := s.root
	for _, part := range parts[:len(parts)-1] {
		cur = filepath.Join(cur, part)
		info, lerr := os.Lstat(cur)
		switch {
		case lerr != nil:
			return lookFailed(lerr, "a directory above the repository")
		case !info.IsDir():
			return fmt.Errorf("%w: %s above the repository is not a plain directory", ErrUnsafe, part)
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
func checkConfig(path string) (objectFormat, error) {
	data, err := readSmall(path, "config", maxConfigBytes)
	if err != nil {
		return objectFormat{}, err
	}
	for _, f := range formats {
		if bytes.Equal(data, []byte(f.config)) {
			return f, nil
		}
	}
	return objectFormat{}, fmt.Errorf("%w: its configuration is not the one the server writes", ErrUnsafe)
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
func writeCanonicalConfig(dir string, f objectFormat) error {
	if err := os.WriteFile(filepath.Join(dir, "config"), []byte(f.config), 0o600); err != nil {
		return fmt.Errorf("role: write the repository's configuration: %w", err)
	}
	return nil
}
