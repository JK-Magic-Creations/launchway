package gitops

import (
	"context"
	"strings"
)

// Parents returns the parents of a commit: none for a first commit, two or
// more for a merge.
func (r *Repo) Parents(ctx context.Context, commit string) ([]string, error) {
	if err := checkRevision(commit); err != nil {
		return nil, err
	}
	out, err := r.git(ctx, nil, "rev-list", "--parents", "-n", "1", commit)
	if err != nil {
		return nil, err
	}
	f := strings.Fields(out)
	if len(f) == 0 {
		return nil, nil
	}
	return f[1:], nil
}
