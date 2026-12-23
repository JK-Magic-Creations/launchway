package git

import (
	"context"
	"errors"
	"strconv"
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// missingPrefix begins the refusal of a read for a branch, a tag or a commit that is not there; the quoted name follows it.
const missingPrefix = "there is no branch, tag or commit "

// namedBranches is how many branches such a refusal names.
const namedBranches = 5

// missingRef adds to the refusal of a ref that is not there what the reader needs next: the default branch, and the branches that
// exist. A default branch with no commit reads as if the code were lost, so it is said outright. Any other error is returned as it is,
// and so is the refusal when the branches cannot be read.
func missingRef(ctx context.Context, b Browser, c gitview.Caller, r Repository, err error) error {
	var refusal *gitview.Refusal
	if !errors.As(err, &refusal) || !errors.Is(err, gitview.ErrNotFound) || !strings.HasPrefix(refusal.Detail, missingPrefix) {
		return err
	}
	asked, unquoteErr := strconv.Unquote(strings.TrimPrefix(refusal.Detail, missingPrefix))
	if unquoteErr != nil {
		return err
	}
	all, listErr := b.Refs(ctx, c, gitview.RefQuery{Kind: "branch", Limit: namedBranches, Default: r.DefaultBranch})
	if listErr != nil {
		return err
	}
	if len(all.Items) == 0 {
		return gitview.Missing("%s; this repository has no branch yet", refusal.Detail)
	}
	named, listErr := b.Refs(ctx, c, gitview.RefQuery{Kind: "branch", Contains: r.DefaultBranch, Limit: 100, Default: r.DefaultBranch})
	if listErr != nil {
		return err
	}
	there := false
	for _, ref := range named.Items {
		there = there || ref.Name == r.DefaultBranch
	}
	names := make([]string, len(all.Items))
	for i, ref := range all.Items {
		names[i] = ref.Name
	}
	list := strings.Join(names, ", ")
	if all.More {
		list += " and more"
	}
	switch {
	case there:
		return gitview.Missing("%s; the default branch is %s; the branches are %s", refusal.Detail, r.DefaultBranch, list)
	case strings.TrimPrefix(asked, branchRefPrefix) == r.DefaultBranch:
		return gitview.Missing("%s, the default branch, has no commits yet; the branches are %s", r.DefaultBranch, list)
	}
	return gitview.Missing("%s; the default branch, %s, has no commits yet; the branches are %s", refusal.Detail, r.DefaultBranch, list)
}
