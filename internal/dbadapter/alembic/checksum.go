package alembic

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/dbadapter"
)

// MaxRevisionFileBytes is the largest revision file the helper will hash.
const MaxRevisionFileBytes = 4 << 20

// Checksum returns the checksum of a revision file: the sha256 of its bytes
// with line endings normalised to "\n", as lower-case hex. Normalising means
// the same file checked out on a machine that converts line endings gives the
// same checksum.
func Checksum(content []byte) string {
	n := bytes.ReplaceAll(content, []byte("\r\n"), []byte("\n"))
	n = bytes.ReplaceAll(n, []byte("\r"), []byte("\n"))
	sum := sha256.Sum256(n)
	return hex.EncodeToString(sum[:])
}

// ResolveFile finds the revision file that Alembic printed as path. The path
// is absolute or relative to dir; it must name a regular file inside dir, also
// after symbolic links are followed. It returns the checksum and the path
// relative to dir with forward slashes, which is what goes into a result so
// that no machine path does.
func ResolveFile(dir, path string) (rel, checksum string, err error) {
	rel, b, err := ReadFile(dir, path)
	if err != nil {
		return "", "", err
	}
	return rel, Checksum(b), nil
}

// ReadFile is ResolveFile that returns the file's bytes instead of their
// checksum, under the same rules: inside dir, regular, size-capped.
func ReadFile(dir, path string) (rel string, content []byte, err error) {
	absDir, err := filepath.Abs(dir)
	if err != nil {
		return "", nil, errors.New("the project directory cannot be made absolute")
	}
	dir = absDir
	root, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return "", nil, fmt.Errorf("project directory: %w", reason(err))
	}
	p := path
	if !filepath.IsAbs(p) {
		p = filepath.Join(dir, p)
	}
	real, err := filepath.EvalSymlinks(p)
	if err != nil {
		return "", nil, fmt.Errorf("revision file %q: %w", filepath.Base(path), reason(err))
	}
	rel, err = filepath.Rel(root, real)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", nil, fmt.Errorf("revision file %q is outside the project directory", filepath.Base(path))
	}
	// Look before opening: opening a FIFO blocks until someone writes to it.
	if st, lerr := os.Lstat(real); lerr != nil || !st.Mode().IsRegular() {
		return "", nil, fmt.Errorf("revision file %q is not a regular file", filepath.Base(path))
	}
	f, err := os.Open(real)
	if err != nil {
		return "", nil, fmt.Errorf("revision file %q: %w", filepath.Base(path), reason(err))
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return "", nil, reason(err)
	}
	if !st.Mode().IsRegular() {
		return "", nil, fmt.Errorf("revision file %q is not a regular file", filepath.Base(path))
	}
	if st.Size() > MaxRevisionFileBytes {
		return "", nil, fmt.Errorf("revision file %q is %d bytes, at most %d", filepath.Base(path), st.Size(), MaxRevisionFileBytes)
	}
	b, err := io.ReadAll(io.LimitReader(f, MaxRevisionFileBytes+1))
	if err != nil {
		return "", nil, err
	}
	if len(b) > MaxRevisionFileBytes {
		return "", nil, errors.New("revision file grew while it was read")
	}
	return filepath.ToSlash(rel), b, nil
}

// Changes turns revisions into contract changes, in the order given. A
// change's parents are the revision's parents followed by its dependencies,
// because both must be applied before it. Each file is hashed; a revision
// without a path, or whose file cannot be read inside dir, is an error: a
// change with no checksum would hide a change that was never checked.
// DurationMS and Transactional are left for the caller.
func Changes(dir string, revs []Revision) ([]dbadapter.Change, error) {
	out := make([]dbadapter.Change, 0, len(revs))
	for _, r := range revs {
		if r.Path == "" {
			return nil, fmt.Errorf("revision %s has no path", r.ID)
		}
		rel, sum, err := ResolveFile(dir, r.Path)
		if err != nil {
			return nil, fmt.Errorf("revision %s: %w", r.ID, err)
		}
		parents := append(append([]string{}, r.Parents...), r.Dependencies...)
		out = append(out, dbadapter.Change{ID: r.ID, Parents: parents, Checksum: sum, File: rel})
	}
	return out, nil
}

// reason is the part of a file system error that names what went wrong
// ("no such file or directory") without the path, which is a machine path.
func reason(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return errors.New("cannot be read")
}
