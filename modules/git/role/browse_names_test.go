package role

import (
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// A branch may be named "@", or as the id of a commit is. As the default branch it is read, and counted against, by its full name.
func TestADefaultBranchNamedLikeAnExpressionOrACommitIsReadAsABranch(t *testing.T) {
	for _, name := range []string{"@", strings.Repeat("0a", 20), "fix{1}"} {
		hs := newHistory(t)
		_, _, third := hs.standard()
		hs.bare("update-ref", "refs/heads/"+name, third)
		page, err := hs.h.srv.Refs(t.Context(), hs.caller, gitview.RefQuery{Kind: "branch", Limit: 10, Default: name})
		if err != nil {
			t.Fatal(err)
		}
		for _, ref := range page.Items {
			if ref.Name == "main" && (ref.Ahead != 0 || ref.Behind != 0) || ref.IsDefault != (ref.Name == name) {
				t.Errorf("default %s: %+v", name, ref)
			}
		}
		tree, err := hs.h.srv.Tree(t.Context(), hs.caller, gitview.TreeQuery{Rev: headBranch + name})
		if err != nil || tree.Commit != third {
			t.Errorf("the tree of %s: %v %v", name, tree.Commit, err)
		}
	}
}

// bare runs Git on the server's repository and gives what it wrote.
func (hs *history) bare(args ...string) string {
	hs.t.Helper()
	return hs.git(append([]string{"--git-dir=" + hs.barePath()}, args...)...)
}

// barePath is where the server keeps the repository.
func (hs *history) barePath() string {
	hs.t.Helper()
	path, err := hs.h.storage.path(hs.org, hs.repo)
	if err != nil {
		hs.t.Fatal(err)
	}
	return path
}
