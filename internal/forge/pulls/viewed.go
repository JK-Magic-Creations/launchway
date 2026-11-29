package pulls

import (
	"context"
	"strings"
)

// Files marked viewed. A mark is a person's, on one file of one pull request,
// and remembers the file's content (its blob) at the head when it was made, so
// a file that changes after is no longer viewed: the person sees it again.

const maxViewedPaths = 1000

// blobsAt returns the blob of each path at a commit ("-" for a path that is not
// there: a deleted file is its own state to have viewed).
func (g gitRunner) blobsAt(ctx context.Context, commit string, paths []string) (map[string]string, error) {
	out := map[string]string{}
	for _, p := range paths {
		out[p] = "-"
	}
	if len(paths) == 0 {
		return out, nil
	}
	g.env = append(g.env, "GIT_LITERAL_PATHSPECS=1")
	args := append([]string{"ls-tree", "-z", commit, "--"}, paths...)
	res, err := g.raw(ctx, "", args...)
	if err != nil {
		return nil, err
	}
	for _, ent := range strings.Split(res, "\x00") {
		meta, name, ok := strings.Cut(ent, "\t")
		f := strings.Fields(meta)
		if ok && len(f) == 3 && f[1] == "blob" {
			out[name] = f[2]
		}
	}
	return out, nil
}

// Viewed lists the files of a pull request that a person has marked viewed and
// that have not changed since.
func (s *Service) Viewed(ctx context.Context, repoID string, p PullRequest, person string) ([]string, error) {
	rows, err := s.Store.pulls.PullViewed(s.Store.sc(ctx), p.ID, person)
	if err != nil {
		return nil, nf(err)
	}
	marks := map[string]string{}
	var paths []string
	for _, r := range rows {
		marks[r.Path] = r.Blob
		paths = append(paths, r.Path)
	}
	out := []string{}
	if len(paths) == 0 {
		return out, nil
	}
	var now map[string]string
	if err := s.read(ctx, repoID, func(g gitRunner) error {
		var err error
		now, err = g.blobsAt(ctx, p.HeadSHA, paths)
		return err
	}); err != nil {
		return nil, err
	}
	for _, path := range paths {
		if marks[path] == now[path] {
			out = append(out, path)
		}
	}
	return out, nil
}

// SetViewed marks files viewed (on) or not (off) for a person.
func (s *Service) SetViewed(ctx context.Context, repoID string, p PullRequest, person string, paths []string, on bool) error {
	if len(paths) == 0 || len(paths) > maxViewedPaths {
		return invalid("name 1 to %d files", maxViewedPaths)
	}
	for _, path := range paths {
		if err := validPath(path); err != nil {
			return err
		}
	}
	if !on {
		return nf(s.Store.pulls.ClearPullViewed(s.Store.sc(ctx), p.ID, person, paths))
	}
	var blobs map[string]string
	if err := s.read(ctx, repoID, func(g gitRunner) error {
		var err error
		blobs, err = g.blobsAt(ctx, p.HeadSHA, paths)
		return err
	}); err != nil {
		return err
	}
	return nf(s.Store.pulls.SetPullViewed(s.Store.sc(ctx), p.ID, person, blobs, paths, ms(s.now())))
}
