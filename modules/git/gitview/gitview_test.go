package gitview_test

import (
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

func TestAPathIsCleanedOrRefused(t *testing.T) {
	for in, want := range map[string]string{"": "", "/": "", "src/a.go": "src/a.go", "/src/a.go/": "src/a.go", "a/b/c": "a/b/c"} {
		if got, err := gitview.CleanPath(in); err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	for _, in := range []string{"../x", "a/../b", "./a", "a//b", ".git/config", "a/.GIT", "a\\b", "a\x00b", "a\nb", "a\x7fb", "\xff", strings.Repeat("a/", gitview.MaxPathBytes)} {
		if _, err := gitview.CleanPath(in); !errors.Is(err, gitview.ErrInvalid) {
			t.Errorf("%q: %v, want ErrInvalid", in, err)
		}
	}
}

func TestARevIsANameOrAnIDAndNothingGitCouldReadAsMore(t *testing.T) {
	for _, in := range []string{"main", "feature/x-1", "v1.2.3", strings.Repeat("a", 40), "release_2026", "fix@home", "{x}", "refs/heads/@", "refs/heads/" + strings.Repeat("a", 200), "refs/tags/" + strings.Repeat("a", 200)} {
		if err := gitview.CheckRev(in); err != nil {
			t.Errorf("%q: %v", in, err)
		}
	}
	for _, in := range []string{"", "-n1", "--upload-pack=x", "a..b", "main@{1}", "main^", "main~2", "a:b", "a*", "a?", "a[", "a b", "a\\b", "/a", "a//b", "a.", "a.lock", "a\tb", "a\x7f", "@", "@{-1}", "@{upstream}", "x@{y}", "refs/heads/main@{1}", "refs/heads/", strings.Repeat("a", 201), "refs/heads/" + strings.Repeat("a", 201)} {
		if err := gitview.CheckRev(in); !errors.Is(err, gitview.ErrInvalid) {
			t.Errorf("%q: %v, want ErrInvalid", in, err)
		}
	}
}

func TestACommitIDHasTheLengthOfAHashAndLowerCaseDigits(t *testing.T) {
	for _, in := range []string{strings.Repeat("a", 40), strings.Repeat("0", 64)} {
		if err := gitview.CheckCommitID(in); err != nil {
			t.Errorf("%q: %v", in, err)
		}
	}
	for _, in := range []string{"", "abc", strings.Repeat("A", 40), strings.Repeat("g", 40), strings.Repeat("a", 41)} {
		if err := gitview.CheckCommitID(in); !errors.Is(err, gitview.ErrInvalid) {
			t.Errorf("%q: %v, want ErrInvalid", in, err)
		}
	}
}

func TestARefusalSaysWhatToShowAndWhatItIs(t *testing.T) {
	err := gitview.Missing("there is no %q", "x")
	var r *gitview.Refusal
	if !errors.Is(err, gitview.ErrNotFound) || !errors.As(err, &r) || r.Detail != `there is no "x"` {
		t.Errorf("the refusal: %v", err)
	}
}
