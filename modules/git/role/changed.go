package role

import (
	"bytes"
	"context"
	"io"
	"strings"
)

// ChangedPaths is what the server read of the paths one ref's move changed. Known is set when Paths is the whole list; when it is not
// (the ref is new or deleted, the move touched more files or more bytes of names than the server reads, or reading them took too long)
// the paths are unknown and Paths is empty. An unknown list is not an empty one: a reader that filters on paths must treat it as
// matching every path.
type ChangedPaths struct {
	Paths []string
	Known bool
}

// changedPaths reads, for each ref of a push that moved from one commit to another, the paths the move changed, within the limits of
// ChangedPathsTimeout (all the refs together), MaxChangedPaths (files of one ref) and MaxChangedBytes (the names of one ref). A ref
// that was made or deleted, or whose list went past a limit, is left out of the answer: its paths are unknown. repo is the repository's
// path.
func (s *Server) changedPaths(ctx context.Context, repo string, updates []RefUpdate) map[string]ChangedPaths {
	ctx, cancel := context.WithTimeout(ctx, s.limits.ChangedPathsTimeout)
	defer cancel()
	out := map[string]ChangedPaths{}
	for _, u := range updates {
		if u.Created() || u.Deleted() || u.Old == "" || u.New == "" || ctx.Err() != nil {
			continue
		}
		if paths, ok := s.diffPaths(ctx, repo, u.Old, u.New); ok {
			out[u.Ref] = ChangedPaths{Paths: paths, Known: true}
		}
	}
	return out
}

// diffPaths lists the paths that differ between two commits, in Git's order, or false when Git could not or the list is past a limit.
func (s *Server) diffPaths(ctx context.Context, repo, from, to string) ([]string, bool) {
	var stdout bytes.Buffer
	var stderr bytes.Buffer
	cmd := gitCommand{repo: repo, gitDir: repo, args: []string{"diff-tree", "-r", "--name-only", "-z", "--no-renames", "--no-ext-diff", "--no-textconv", from, to, "--"}}
	capped := &overflowWriter{buf: &stdout, max: int(s.limits.MaxChangedBytes)}
	if err := s.storage.git.runner.Run(ctx, s.storage.git.process(cmd, nil, capped, &limitedBuffer{buf: &stderr, max: 4 << 10})); err != nil || capped.over {
		return nil, false
	}
	names := strings.Split(strings.TrimSuffix(stdout.String(), "\x00"), "\x00")
	if len(names) == 1 && names[0] == "" {
		return []string{}, true
	}
	if len(names) > s.limits.MaxChangedPaths {
		return nil, false
	}
	return names, true
}

// overflowWriter keeps what it is given up to max bytes and notes that more came; it never fails a write, so Git is not blocked.
type overflowWriter struct {
	buf  *bytes.Buffer
	max  int
	over bool
}

func (w *overflowWriter) Write(p []byte) (int, error) {
	if room := w.max - w.buf.Len(); len(p) > room {
		w.over = true
		if room > 0 {
			w.buf.Write(p[:room])
		}
		return len(p), nil
	}
	return w.buf.Write(p)
}

var _ io.Writer = (*overflowWriter)(nil)
