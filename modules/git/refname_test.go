package git

import (
	"errors"
	"strings"
	"testing"
)

// TestABranchNameIsJudgedAsGitJudgesIt holds the check to Git's own: each verdict below is what `git check-ref-format
// refs/heads/<name>` answered (git 2.56), recorded here so the test starts no process.
func TestABranchNameIsJudgedAsGitJudgesIt(t *testing.T) {
	ok := []string{"main", "feature/x", "a/b/c", "v1.2.3", "release-1.0", "a@b", "@", "ünï/cödé", "emoji-😀", "lock", "dash-inside",
		"x/-y", "{curly}", "a/@"}
	bad := []string{"with space", "tab\there", "a..b", "a.lock", "a/b.lock/c", ".hidden", "a/.hidden", "end.", "end/", "/start", "a//b",
		"a@{b", "x~1", "x^", "x:y", "x?", "x*", "x[", `x\y`, "ctrl\x01", "del\x7f", "a/b/", "..", ".", "a.", ".lock", "a/.lock", "a b/c",
		"a@{0}"}
	for _, n := range ok {
		if err := ValidBranch(n); err != nil {
			t.Errorf("%q refused, Git takes it: %v", n, err)
		}
	}
	for _, n := range bad {
		if err := ValidBranch(n); !errors.Is(err, ErrBadBranch) {
			t.Errorf("%q accepted, Git refuses it (%v)", n, err)
		}
	}
}

// Beyond Git's rules: a name an option parser would read as an option, a full ref name, the name Git keeps for the current
// branch, and a name past the stored bound are refused.
func TestABranchNameIsNeitherAnOptionNorAFullRefNorTooLong(t *testing.T) {
	for _, n := range []string{"", "-x", "--force", "refs/heads/main", "HEAD", strings.Repeat("a", MaxBranchLength+1)} {
		if err := ValidBranch(n); !errors.Is(err, ErrBadBranch) {
			t.Errorf("%q accepted (%v)", n, err)
		}
	}
	if err := ValidBranch(strings.Repeat("a", MaxBranchLength)); err != nil {
		t.Errorf("a name of the longest length: %v", err)
	}
}
