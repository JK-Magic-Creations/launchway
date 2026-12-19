package secrets

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// FileReader reads values from files in Dir: the key is a file name relative to Dir, and one trailing line break is removed. It takes
// no field. os.Root refuses any path that leads outside Dir, a symbolic link included, and the answer for such a name is the one for a
// missing file, so it does not say what exists. A file is read only as far as MaxValueBytes+1 bytes, so a larger one is refused by the
// resolver without the Station holding the rest.
type FileReader struct {
	Dir string
}

// Read returns the contents of the named file.
func (f FileReader) Read(ctx context.Context, key, field string) (value string, err error) {
	if field != "" || !filepath.IsLocal(key) {
		return "", ErrReaderNotFound
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	root, err := os.OpenRoot(f.Dir)
	if err != nil {
		return "", ErrReaderUnavailable
	}
	defer func() { err = errors.Join(err, root.Close()) }()
	file, err := root.Open(key)
	if err != nil {
		return "", ErrReaderNotFound
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	b, err := io.ReadAll(io.LimitReader(file, MaxValueBytes+1))
	if err != nil {
		return "", ErrReaderUnavailable
	}
	return strings.TrimSuffix(strings.TrimSuffix(string(b), "\n"), "\r"), nil
}

// InlineReader holds values the Station's own settings gave it. It takes no field.
type InlineReader struct {
	Values map[string]string
}

// Read returns the value held for the key.
func (r InlineReader) Read(_ context.Context, key, field string) (string, error) {
	v, ok := r.Values[key]
	if !ok || field != "" {
		return "", ErrReaderNotFound
	}
	return v, nil
}
