package role

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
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

// A name is that of one ref: when it is gone, a branch whose own name is the full name of the other is not read in its place.
func TestAFullNameIsNeverReadAsABranchNamedLikeIt(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	for _, name := range []string{"refs/tags/v9", "refs/heads/v9"} {
		hs.bare("update-ref", headBranch+name, third)
		if page, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: name, Limit: 1}); !errors.Is(err, gitview.ErrNotFound) {
			t.Errorf("%s is read as %q, %v, want not found", name, page.Tip, err)
		}
		if page, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: headBranch + name, Limit: 1}); err != nil || page.Tip != third {
			t.Errorf("the branch named %s: %q, %v", name, page.Tip, err)
		}
	}
}

// Git refuses the space, the control characters and the newline of ASCII in a name, and no other space: a branch that has one is read whole.
func TestABranchWithASpaceThatIsNotASCIIIsRead(t *testing.T) {
	hs := newHistory(t)
	_, second, third := hs.standard()
	for _, name := range []string{"a\u00a0b", "a\u3000b", "\u2003a\u0085", "a\u2028b"} {
		hs.bare("update-ref", headBranch+name, second)
		hs.bare("tag", "-a", "-m", "one", name, second)
		for _, rev := range []string{name, headBranch + name, tagRefs + name} {
			if page, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: rev, Limit: 1}); err != nil || page.Tip != second {
				t.Errorf("the commits of %q: %q, %v", rev, page.Tip, err)
			}
		}
		if got, err := hs.h.srv.Compare(t.Context(), hs.caller, gitview.CompareQuery{Base: headBranch + name, Head: headBranch + "main"}); err != nil || got.Base != second || got.Head != third {
			t.Errorf("the comparison with %q: %+v, %v", name, got, err)
		}
	}
}

// spaced are names that begin like main and go on with a space Git allows.
var spaced = []string{"main\u00a0x", "main\u3000x", "main\u2028x", "main\u0085"}

// Such a branch is another than the one its name begins like: the lists and the counts give each by its own name and commit.
func TestABranchWithASpaceThatIsNotASCIIIsListedAndCountedByItsOwnName(t *testing.T) {
	hs := newHistory(t)
	_, second, third := hs.standard()
	for _, name := range spaced {
		hs.bare("update-ref", headBranch+name, second)
		hs.bare("tag", "-a", "-m", "one", name, second)
		for _, kind := range []string{"branch", "tag"} {
			page, err := hs.h.srv.Refs(t.Context(), hs.caller, gitview.RefQuery{Kind: kind, Limit: 50, Contains: "main"})
			at := map[string]string{}
			for _, ref := range page.Items {
				at[ref.Name] = ref.Tip.ID
			}
			if err != nil || at[name] != second || kind == "branch" && at["main"] != third {
				t.Errorf("%q in the list of each %s: %v, %v", name, kind, at, err)
			}
		}
		names, err := hs.h.srv.Names(t.Context(), hs.caller)
		if err != nil {
			t.Fatal(err)
		}
		got := gitview.Cover(names, func(ref string) bool { return ref == headBranch+name || ref == tagRefs+name }, 5)
		want := []gitview.RefAt{{Ref: headBranch + name, Commit: second}, {Ref: tagRefs + name, Commit: second}}
		if got.Branches != 1 || got.Tags != 1 || !slices.Equal(got.First, want) {
			t.Errorf("what the name %q covers: %+v, want %+v", name, got, want)
		}
	}
}

// It holds the commits of its history as any branch does.
func TestABranchWithASpaceThatIsNotASCIIHoldsItsHistory(t *testing.T) {
	hs := newHistory(t)
	first, second, third := hs.standard()
	for _, name := range spaced {
		hs.bare("update-ref", headBranch+name, second)
		for commit, want := range map[string]bool{first: true, second: true, third: false} {
			if held, err := hs.h.srv.Holds(t.Context(), hs.caller, name, commit); held != want || err != nil {
				t.Errorf("%q holds %.10s: %v %v, want %v", name, commit, held, err, want)
			}
		}
	}
}

// Two histories with nothing in common have no merge base, and Git says so. A Git that was killed did not: a pull request that took it for that
// would be kept as settled with none.
func TestAMergeBaseThatWasNotToldIsAnError(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	inner := hs.h.srv.storage.git.runner
	for failure, told := range map[error]bool{errors.New("fork: resource temporarily unavailable"): false, exited(-1): false, exited(1): true} {
		hs.h.srv.storage.git.runner = runnerFunc(func(ctx context.Context, p Process) error {
			if slices.Contains(p.Args, "merge-base") {
				return failure
			}
			return inner.Run(ctx, p)
		})
		got, err := hs.h.srv.Compare(t.Context(), hs.caller, gitview.CompareQuery{Base: "main", Head: "feature"})
		if (err == nil) != told || got.MergeBase != "" || !told && !errors.Is(err, gitview.ErrUnreachable) {
			t.Errorf("merge-base fails with %v: %q, %v, want an answer: %v", failure, got.MergeBase, err, told)
		}
	}
}

// logged is the line of a log that an error is written to.
func logged(err error) string {
	var line strings.Builder
	slog.New(slog.NewTextHandler(&line, nil)).Error("a read failed", "error", err)
	return line.String()
}

// A Git that could not be started or was killed did not say that a ref or a commit is missing: a reader that takes a missing one for deleted must
// be told of the failure.
func TestAGitThatDidNotEndByItselfIsNoMissingCommit(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	inner := hs.h.srv.storage.git.runner
	for _, c := range []struct{ rev, command string }{{"refs/tags/v1", "for-each-ref"}, {"refs/tags/v2", "rev-parse"}, {third, "rev-parse"}} {
		for _, f := range []struct {
			failure error
			absent  bool
			says    string // of a Git that did not end by itself, the log says why
		}{
			{errors.New("fork: resource temporarily unavailable"), false, "fork: resource temporarily unavailable"},
			{exited(-1), false, "the process ended with a status"}, {exited(128), true, ""},
		} {
			hs.h.srv.storage.git.runner = runnerFunc(func(ctx context.Context, p Process) error {
				if slices.Contains(p.Args, c.command) {
					return f.failure
				}
				return inner.Run(ctx, p)
			})
			if _, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: c.rev, Limit: 1}); err == nil || errors.Is(err, gitview.ErrNotFound) != f.absent || errors.Is(err, gitview.ErrUnreachable) == f.absent || errors.Is(err, gitview.ErrNotReady) == f.absent || !strings.Contains(logged(err), f.says) {
				t.Errorf("%s when %s fails with %v: %v, want not found: %v, and a log that says %q", c.rev, c.command, f.failure, err, f.absent, f.says)
			}
		}
	}
}

// The error of a Git command goes to a log. It holds what Git says of itself, and no credential, nor a line in which Git repeats what a file of the
// repository holds, as it does with a bad attribute.
func TestTheErrorOfAGitCommandHoldsNoCredentialAndNoTextOfAFile(t *testing.T) {
	const word = "a1B2c3D4e5F6g7H8i9J0k1L2m3N4o5P6q7R8s9T0"
	for stderr, want := range map[string]string{
		"error: unable to read ./objects/ab: Input/output error\nfatal: bad object\n": "git log failed: error: unable to read ./objects/ab: Input/output error; fatal: bad object (the process ended with a status)",
		"WORD!OF!A!FILE is not a valid attribute name: .gitattributes:1\n":            "git log failed: (the process ended with a status)",
		"fatal: unable to access 'https://ann:" + "hunter2@host/r.git/'":              "git log failed: fatal: unable to access 'https[redacted]host/r.git/' (the process ended with a status)",
		"fatal: unable to access 'https://hunter2@host/r.git/'":                       "git log failed: fatal: unable to access 'https://[redacted]@host/r.git/' (the process ended with a status)",
		"fatal: the token gh" + "p_" + word:                                           "git log failed: fatal: the token [redacted] (the process ended with a status)",
		"":                                                                            "git log failed: (the process ended with a status)",
	} {
		if line := logged(&gitFailure{Args: "log", Stderr: stderr, Cause: exited(-1)}); !strings.HasSuffix(line, " error="+strconv.Quote(want)+"\n") {
			t.Errorf("%q is logged as\n%s, want\n%q", stderr, line, want)
		}
	}
	long := logged(&gitFailure{Args: "log", Stderr: "fatal: " + strings.Repeat("x", 4096), Cause: exited(-1)})
	if n := strings.Count(long, "x"); n == 0 || n > maxText {
		t.Errorf("%d of the characters Git wrote are logged, want at most %d", n, maxText)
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
