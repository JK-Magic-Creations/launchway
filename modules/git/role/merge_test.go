package role

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// merging is a merge of feature into main as one person at one time.
func merging(head string, method gitview.Method) gitview.Merge {
	return gitview.Merge{Source: "feature", Target: "main", Head: head, Method: method, Message: "Land it\n\nWhy.\n",
		By: gitview.Person{Name: "Member 0a1b", Address: "0a1b@users.noreply.example.test"}, When: time.Unix(1_790_000_000, 0)}
}

func (hs *history) merge(m gitview.Merge) gitview.Prepared {
	hs.t.Helper()
	p, err := hs.h.srv.PrepareMerge(hs.t.Context(), hs.caller, m)
	if err != nil {
		hs.t.Fatalf("prepare the merge: %v", err)
	}
	if _, err = hs.h.srv.PublishWrite(hs.t.Context(), hs.caller, p); err != nil {
		hs.t.Fatalf("publish the merge: %v", err)
	}
	hs.nothingStaged()
	return p
}

// mergeRefused says that the merge cannot be made and why, and that no ref moved.
func (hs *history) mergeRefused(m gitview.Merge, why, words string) gitview.NoMerge {
	hs.t.Helper()
	before := hs.bare("for-each-ref")
	_, err := hs.h.srv.PrepareMerge(hs.t.Context(), hs.caller, m)
	var no *gitview.NoMerge
	if !errors.As(err, &no) || no.Why != why || !strings.Contains(no.Detail, words) {
		hs.t.Fatalf("the merge: %v, want %s with %q", err, why, words)
	}
	if after := hs.bare("for-each-ref"); after != before {
		hs.t.Errorf("a merge that was refused moved a ref:\n%s\n%s", before, after)
	}
	hs.nothingStaged()
	return *no
}

// Each method lands the same files, in the shape that is its own.
func TestEachMethodLandsTheExpectedTree(t *testing.T) {
	for _, method := range gitview.Methods() {
		t.Run(string(method), func(t *testing.T) {
			hs := newHistory(t)
			_, _, target := hs.standard()
			head := hs.bare("rev-parse", "feature")
			p := hs.merge(merging(head, method))
			if tip := hs.bare("rev-parse", "main"); tip != p.Commit || p.Old != target {
				t.Fatalf("main is at %s, the merge made %s from %s", tip, p.Commit, p.Old)
			}
			if got := hs.bare("ls-tree", "-r", "--name-only", "main"); got != "README.md\ndocs/guide.md\nlogo.bin\nsrc/a.go\nsrc/b.go\nsrc/c.go" {
				t.Errorf("the files after the merge:\n%s", got)
			}
			if got := hs.bare("show", "main:src/c.go"); got != "package c\n\nfunc C() {}" {
				t.Errorf("the file of the source: %q", got)
			}
			hs.shape(method, target, head)
			if hs.bare("rev-parse", "feature") != head {
				t.Error("the source branch moved without being asked")
			}
			hs.bare("fsck", "--strict", "--no-dangling")
		})
	}
}

func (hs *history) shape(method gitview.Method, target, head string) {
	hs.t.Helper()
	parents, message, author := hs.bare("log", "-1", "--format=%P", "main"), hs.bare("log", "-1", "--format=%B", "main"), hs.bare("log", "-1", "--format=%an|%cn", "main")
	switch method {
	case gitview.MergeCommit:
		if parents != target+" "+head || message != "Land it\n\nWhy." || author != "Member 0a1b|Member 0a1b" {
			hs.t.Errorf("a merge: parents %s, %q by %s", parents, message, author)
		}
	case gitview.Squash:
		if parents != target || message != "Land it\n\nWhy." || author != "Member 0a1b|Member 0a1b" {
			hs.t.Errorf("a squash: parents %s, %q by %s", parents, message, author)
		}
	case gitview.Rebase:
		if got := hs.bare("log", "-2", "--format=%s|%an|%cn|%at", "main"); got != "feature two|Ann|Member 0a1b|1772359200\nfeature one|Ann|Member 0a1b|1772359200" {
			hs.t.Errorf("a rebase keeps each commit's author, date and message:\n%s", got)
		}
		if got := hs.bare("rev-parse", "main~2"); got != target {
			hs.t.Errorf("the first commit of a rebase follows %s, want %s", got, target)
		}
	}
}

func TestASquashCreditsEveryAuthorOnceAndNotTheOneWhoMerges(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	hs.git("checkout", "--quiet", "feature")
	hs.write(map[string]string{"d.txt": "d\n"})
	hs.git("add", "-A")
	hs.git("commit", "--quiet", "-m", "by the one who merges", "--author", "Member 0a1b <0a1b@users.noreply.example.test>")
	hs.git("checkout", "--quiet", "main")
	hs.push()
	m := merging(hs.bare("rev-parse", "feature"), gitview.Squash)
	m.CreditAuthors = true
	hs.merge(m)
	if got := hs.bare("log", "-1", "--format=%B", "main"); got != "Land it\n\nWhy.\n\nCo-authored-by: Ann <ann@example.invalid>" {
		t.Errorf("the message: %q", got)
	}
}

func TestARebaseOfABranchThatHoldsTheTargetMovesTheTargetToIt(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	hs.git("checkout", "--quiet", "feature")
	hs.git("merge", "--quiet", "--no-edit", "main")
	hs.git("checkout", "--quiet", "main")
	hs.push()
	head := hs.bare("rev-parse", "feature")
	if p := hs.merge(merging(head, gitview.Rebase)); p.Commit != head {
		t.Errorf("the rebase made %s, want the source itself, %s", p.Commit, head)
	}
}

func TestARebaseLeavesOutWhatTheTargetHasAlready(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	hs.git("cherry-pick", "-x", "feature~1")
	hs.push()
	hs.merge(merging(hs.bare("rev-parse", "feature"), gitview.Rebase))
	if got := hs.bare("log", "-2", "--format=%s", "main"); got != "feature two\nfeature one" {
		t.Errorf("the commits on main:\n%s", got)
	}
}

func TestAMergeThatCannotBeMadeSaysWhyAndMovesNothing(t *testing.T) {
	hs := newHistory(t)
	first, second, _ := hs.standard()
	head := hs.bare("rev-parse", "feature")
	hs.mergeRefused(merging(first, gitview.MergeCommit), gitview.SourceMoved, "moved since it was looked at")
	gone := merging(head, gitview.MergeCommit)
	gone.Target = "release"
	hs.mergeRefused(gone, gitview.TargetGone, "release is not there")
	gone = merging(head, gitview.MergeCommit)
	gone.Source = "left"
	hs.mergeRefused(gone, gitview.SourceGone, "left is not there")

	hs.git("branch", "old", second)
	hs.git("checkout", "--quiet", "--orphan", "other")
	hs.commit("another history", map[string]string{"x": "x\n"})
	hs.git("checkout", "--quiet", "main")
	hs.push()
	old := merging(second, gitview.Squash)
	old.Source = "old"
	hs.mergeRefused(old, gitview.NothingToMerge, "nothing to merge")
	other := merging(hs.bare("rev-parse", "other"), gitview.Squash)
	other.Source = "other"
	hs.mergeRefused(other, gitview.Unrelated, "share no history")
}

func TestARebaseRefusesAMergeCommitInTheSource(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	hs.git("checkout", "--quiet", "-b", "side", "feature~1")
	hs.commit("side", map[string]string{"side.txt": "s\n"})
	hs.git("checkout", "--quiet", "feature")
	hs.git("merge", "--quiet", "--no-edit", "side")
	hs.git("checkout", "--quiet", "main")
	hs.push()
	head := hs.bare("rev-parse", "feature")
	hs.mergeRefused(merging(head, gitview.Rebase), gitview.NotRebased, "holds a merge commit")
	hs.merge(merging(head, gitview.Squash))
}

func TestAMergeWithConflictsNamesTheFiles(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	hs.commit("main has a c too", map[string]string{"src/c.go": "package other\n"})
	hs.push()
	head := hs.bare("rev-parse", "feature")
	for _, method := range gitview.Methods() {
		no := hs.mergeRefused(merging(head, method), gitview.Conflicts, "src/c.go")
		if !slices.Equal(no.Files, []string{"src/c.go"}) || no.More {
			t.Errorf("%s: the files in conflict: %v %v", method, no.Files, no.More)
		}
	}
}

// The test that matters most: a push lands on the target between the moment the merge was made and the moment it is published.
func TestAPushDuringAMergeIsNeverLost(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	m := merging(hs.bare("rev-parse", "feature"), gitview.MergeCommit)
	m.DeleteSource = true
	p, err := hs.h.srv.PrepareMerge(t.Context(), hs.caller, m)
	if err != nil {
		t.Fatal(err)
	}
	pushed := hs.save(written(third, add("pushed.txt", "meanwhile\n")))
	var c *gitview.Conflict
	if _, err = hs.h.srv.PublishWrite(t.Context(), hs.caller, p); !errors.As(err, &c) || c.Branch != "main" || c.Tip != pushed.Commit {
		t.Fatalf("a merge onto a target that moved: %v", err)
	}
	if hs.bare("rev-parse", "main") != pushed.Commit || hs.bare("rev-parse", "feature") != m.Head {
		t.Fatal("a merge that was refused moved a branch, or removed the source")
	}
	again := hs.merge(m)
	if again.Parent != pushed.Commit || !strings.Contains(hs.bare("ls-tree", "--name-only", "main"), "pushed.txt") {
		t.Errorf("made again it follows %s, want the push %s", again.Parent, pushed.Commit)
	}
}

func TestTheSourceIsRemovedInTheSameMoveAndOnlyWhereItWasMerged(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	head := hs.bare("rev-parse", "feature")
	m := merging(head, gitview.Squash)
	m.DeleteSource = true
	p, err := hs.h.srv.PrepareMerge(t.Context(), hs.caller, m)
	if err != nil {
		t.Fatal(err)
	}
	w := written(head, add("late.txt", "late\n"))
	w.Branch = "feature"
	late := hs.save(w)
	var c *gitview.Conflict
	if _, err = hs.h.srv.PublishWrite(t.Context(), hs.caller, p); !errors.As(err, &c) || c.Branch != "feature" || c.Tip != late.Commit {
		t.Fatalf("a source that a push reached meanwhile: %v", err)
	}
	if hs.bare("rev-parse", "main") != third || hs.bare("rev-parse", "feature") != late.Commit {
		t.Fatal("one of two moves was made")
	}
	m.Head = late.Commit
	hs.merge(m)
	if got := hs.bare("for-each-ref", "--format=%(refname)", "refs/heads/"); got != "refs/heads/main" {
		t.Errorf("the branches after the merge: %s", got)
	}
}

func TestTryingAMergeWritesNothingAndSaysWhetherItCanBeMade(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	before := hs.bare("count-objects", "-v")
	m := merging(hs.bare("rev-parse", "feature"), gitview.MergeCommit)
	m = gitview.Merge{Source: m.Source, Target: m.Target, Head: m.Head, Method: m.Method, Try: true} // as the question about a pull request asks
	p, err := hs.h.srv.PrepareMerge(t.Context(), hs.caller, m)
	if err != nil || p.Pack != nil || p.Commit == "" {
		t.Errorf("trying it: %+v %v", p, err)
	}
	if after := hs.bare("count-objects", "-v"); after != before {
		t.Errorf("trying it wrote objects:\n%s\n%s", before, after)
	}
	hs.nothingStaged()
}

// The gate judges both moves of a merge that removes its source, and Git is not asked when it refuses one.
func TestTheGateJudgesEveryMoveOfAMerge(t *testing.T) {
	var asked []RefUpdate
	hs := newHistory(t, func(c *Config) {
		c.Gate = ctxGate(func(_ context.Context, p Push) error {
			asked = p.Updates
			for _, u := range p.Updates {
				if u.Deleted() {
					return &Refusal{Message: "not this branch"}
				}
			}
			return nil
		})
	})
	hs.standard()
	head := hs.bare("rev-parse", "feature")
	m := merging(head, gitview.MergeCommit)
	m.DeleteSource = true
	p, err := hs.h.srv.PrepareMerge(t.Context(), hs.caller, m)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = hs.h.srv.PublishWrite(t.Context(), hs.caller, p); err == nil || len(asked) != 2 {
		t.Errorf("the gate was asked about %v, and the merge: %v", asked, err)
	}
	if hs.bare("rev-parse", "main") != p.Old || hs.bare("rev-parse", "feature") != head {
		t.Error("a merge the gate refused moved a branch")
	}
}

func TestAMergeOfWhatIsNoMergeIsRefused(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	head := hs.bare("rev-parse", "feature")
	for name, change := range map[string]func(*gitview.Merge){
		"a branch into itself": func(m *gitview.Merge) { m.Source = "main" },
		"no head":              func(m *gitview.Merge) { m.Head = "feature" },
		"an unknown method":    func(m *gitview.Merge) { m.Method = "octopus" },
		"no message":           func(m *gitview.Merge) { m.Message = " \n" },
		"no branch":            func(m *gitview.Merge) { m.Target = "-x..y" },
	} {
		m := merging(head, gitview.MergeCommit)
		change(&m)
		if _, err := hs.h.srv.PrepareMerge(t.Context(), hs.caller, m); !errors.Is(err, gitview.ErrInvalid) {
			t.Errorf("%s: %v", name, err)
		}
	}
	other := hs.caller
	other.Repository = uuid.New()
	if _, err := hs.h.srv.PrepareMerge(t.Context(), other, merging(head, gitview.MergeCommit)); err == nil {
		t.Error("a merge in a repository that is not there")
	}
}

// A merge that is kept to be tested moves the server's own ref and no branch, asks no gate, and says what the source changes in the target. Made
// again it is the same commit, and the merge of another change takes its place although it does not follow it.
func TestAKeptMergeMovesNoBranch(t *testing.T) {
	const kept = gitview.ServerRefs + "pull/7/merge"
	hs := newHistory(t, func(c *Config) {
		c.Gate = ctxGate(func(context.Context, Push) error { return &Refusal{Message: "nobody pushes here"} })
	})
	hs.standard()
	branches := hs.bare("for-each-ref", "refs/heads")
	keep := func(head string) gitview.Prepared {
		t.Helper()
		m := merging(head, gitview.MergeCommit)
		m.Keep = kept
		p, err := hs.h.srv.PrepareMerge(t.Context(), hs.caller, m)
		if err != nil {
			t.Fatal(err)
		}
		got, err := hs.h.srv.PublishWrite(t.Context(), hs.caller, p)
		if err != nil || !got.ChangedKnown || !slices.Equal(got.Changed, []string{"src/c.go"}) {
			t.Fatalf("the merge changes %v (known: %v), %v", got.Changed, got.ChangedKnown, err)
		}
		if at := hs.bare("rev-parse", kept); at != p.Commit || p.Parent != hs.bare("rev-parse", "main") || !p.Kept {
			t.Errorf("the ref is at %s, the merge %+v", at, p)
		}
		return p
	}
	head := hs.bare("rev-parse", "feature")
	first := keep(head)
	if again := keep(head); again.Commit != first.Commit {
		t.Errorf("made again it is %s, want %s", again.Commit, first.Commit)
	}
	if after := hs.bare("for-each-ref", "refs/heads"); after != branches {
		t.Errorf("the branches moved:\n%s\n%s", branches, after)
	}
	hs.git("checkout", "--quiet", "feature")
	next := hs.commit("feature three", map[string]string{"src/c.go": "package c\n\nfunc D() {}\n"})
	hs.git("push", "--quiet", hs.barePath(), "HEAD:refs/heads/feature")
	if second := keep(next); second.Commit == first.Commit || second.Old != first.Commit {
		t.Errorf("the merge of a newer change: %+v", second)
	}
}

// What says that it is kept by the server is asked no gate, so it moves nothing but a ref of the server's own; and no other write moves one.
func TestWhatIsKeptMovesNoBranchByItsOwnWord(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	made, err := hs.h.srv.PrepareMerge(t.Context(), hs.caller, merging(hs.bare("rev-parse", "feature"), gitview.MergeCommit))
	if err != nil {
		t.Fatal(err)
	}
	before := hs.bare("for-each-ref")
	for name, change := range map[string]func(*gitview.Prepared){
		"a branch that says it is kept":   func(p *gitview.Prepared) { p.Kept = true },
		"a ref of the server's, not kept": func(p *gitview.Prepared) { p.Ref = gitview.ServerRefs + "x" },
		"one kept that drops a branch": func(p *gitview.Prepared) {
			p.Kept, p.Ref, p.Drop, p.DropAt = true, gitview.ServerRefs+"x", "refs/heads/feature", hs.bare("rev-parse", "feature")
		},
	} {
		p := made
		change(&p)
		if _, err := hs.h.srv.PublishWrite(t.Context(), hs.caller, p); err == nil {
			t.Errorf("%s was written", name)
		}
	}
	if after := hs.bare("for-each-ref"); after != before {
		t.Errorf("the refs moved:\n%s\n%s", before, after)
	}
}

// A merge is kept under the server's own refs and nowhere else, as one commit that takes no branch away.
func TestAMergeIsKeptOnlyUnderTheServersOwnRefs(t *testing.T) {
	head := strings.Repeat("a", 40)
	for name, change := range map[string]func(*gitview.Merge){
		"a branch":               func(m *gitview.Merge) { m.Keep = "refs/heads/x" },
		"a name Git refuses":     func(m *gitview.Merge) { m.Keep = gitview.ServerRefs + "a..b" },
		"one that drops":         func(m *gitview.Merge) { m.DeleteSource = true },
		"one that is a rebase":   func(m *gitview.Merge) { m.Method = gitview.Rebase },
		"one that is only tried": func(m *gitview.Merge) { m.Try = true },
	} {
		m := merging(head, gitview.MergeCommit)
		m.Keep = gitview.ServerRefs + "pull/7/merge"
		if err := m.Check(); err != nil {
			t.Fatal(err)
		}
		if change(&m); m.Check() == nil {
			t.Errorf("%s was taken", name)
		}
	}
}
