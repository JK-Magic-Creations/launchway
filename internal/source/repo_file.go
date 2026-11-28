package source

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jk-magic-creations/launchway/internal/engine"
)

// maxRepoFile is the most ReadRepoFile returns: the files it is for (a service declaration) are a few lines long.
const maxRepoFile = 64 << 10

// ReadRepoFile returns one small file of a repository at the tip of a branch (the default branch if ref is empty).
// A file that is not there is (nil, nil), so a caller can tell an absent declaration from a failure.
func (m *Manager) ReadRepoFile(ctx context.Context, name, ref, path string) ([]byte, error) {
	p := m.c().projects[name]
	if p == nil {
		return nil, fmt.Errorf("%w: project %s", engine.ErrNotFound, name)
	}
	if path == "" || strings.HasPrefix(path, "/") || strings.Contains(path, "..") || strings.ContainsAny(path, "\x00\n") {
		return nil, errors.New("the file path must be a relative path inside the repository")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	r, err := p.resolve(ctx, ref, false)
	if err != nil {
		return nil, err
	}
	kind, err := gitOut(ctx, p.dir, "cat-file", "-t", r.SHA+":"+path)
	if err != nil || strings.TrimSpace(kind) != "blob" {
		return nil, nil
	}
	text, err := gitOut(ctx, p.dir, "cat-file", "blob", r.SHA+":"+path)
	if err != nil {
		return nil, err
	}
	if len(text) > maxRepoFile {
		return nil, fmt.Errorf("%s is larger than %d KiB", path, maxRepoFile>>10)
	}
	return []byte(text), nil
}
