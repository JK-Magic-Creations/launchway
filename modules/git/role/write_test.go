package role

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

func text(s string) *string { return &s }

func add(p, body string) gitview.Change {
	return gitview.Change{Action: gitview.ActionAdd, Path: p, Text: text(body)}
}

func update(p, body string) gitview.Change {
	return gitview.Change{Action: gitview.ActionUpdate, Path: p, Text: text(body)}
}

func deleted(p string) gitview.Change {
	return gitview.Change{Action: gitview.ActionDelete, Path: p}
}

func rename(from, to string) gitview.Change {
	return gitview.Change{Action: gitview.ActionRename, From: from, Path: to}
}

// written is a write to main as one person at one time.
func written(base string, changes ...gitview.Change) gitview.Write {
	return gitview.Write{Branch: "main", Base: base, Changes: changes, Message: "Change files\n\nWhy.\n",
		By: gitview.Person{Name: "Member 0a1b", Address: "0a1b@users.noreply.example.test"}, When: time.Unix(1_790_000_000, 0)}
}

func (hs *history) prepare(w gitview.Write) gitview.Prepared {
	hs.t.Helper()
	p, err := hs.h.srv.PrepareWrite(hs.t.Context(), hs.caller, w)
	if err != nil {
		hs.t.Fatalf("prepare: %v", err)
	}
	return p
}

// save prepares and publishes a write.
func (hs *history) save(w gitview.Write) gitview.Prepared {
	hs.t.Helper()
	p := hs.prepare(w)
	if _, err := hs.h.srv.PublishWrite(hs.t.Context(), hs.caller, p); err != nil {
		hs.t.Fatalf("publish: %v", err)
	}
	return p
}

// saysOf is the sentence of a refused commit.
func saysOf(err error) string {
	if c := (*gitview.Conflict)(nil); errors.As(err, &c) {
		return c.Detail
	}
	if r := (*gitview.Refusal)(nil); errors.As(err, &r) {
		return r.Detail
	}
	return ""
}

// refuses says a write is refused with the words, as err, and that the branch and the staging directory are as they were.
func (hs *history) refuses(what string, w gitview.Write, as error, words string) {
	hs.t.Helper()
	if err := hs.refusal(what, w, as, words); err == nil {
		hs.t.Errorf("%s: accepted", what)
	}
}

// refusal is refuses that gives the error.
func (hs *history) refusal(what string, w gitview.Write, as error, words string) error {
	hs.t.Helper()
	before := hs.bare("for-each-ref")
	_, err := hs.h.srv.PrepareWrite(hs.t.Context(), hs.caller, w)
	if !errors.Is(err, as) || !strings.Contains(saysOf(err), words) {
		hs.t.Errorf("%s: %v, want %v with %q", what, err, as, words)
	}
	if after := hs.bare("for-each-ref"); after != before {
		hs.t.Errorf("%s moved a ref:\n%s\n%s", what, before, after)
	}
	hs.nothingStaged()
	return err
}

func (hs *history) nothingStaged() {
	hs.t.Helper()
	left, err := os.ReadDir(filepath.Join(hs.h.storage.root, ".staging"))
	if err != nil || len(left) != 0 {
		hs.t.Errorf("the staging directory holds %v %v", left, err)
	}
}

func TestACommitOfFilesAddsChangesDeletesAndRenamesInOneCommit(t *testing.T) {
	hs := newHistory(t)
	hs.write(map[string]string{"run.sh": "#!/bin/sh\n", "old/name.txt": "kept\n"})
	hs.git("config", "core.fileMode", "false") // the mode is the index's, not the one the test's disk gives
	hs.git("add", "-A")
	hs.git("update-index", "--chmod=+x", "run.sh")
	_, _, third := hs.standard()
	p := hs.save(written(third, add("new/deep/file.txt", "new\n"), update("run.sh", "#!/bin/sh\nexit 0\n"), deleted("docs/guide.md"), rename("old/name.txt", "moved/name.txt")))
	if got := hs.bare("rev-parse", "refs/heads/main"); got != p.Commit || p.Parent != third || p.Old != third || p.BaseMoved || p.Repeated {
		t.Errorf("main is at %s, prepared %+v", got, p)
	}
	want := "D\tdocs/guide.md\nA\tmoved/name.txt\nA\tnew/deep/file.txt\nD\told/name.txt\nM\trun.sh"
	if got := hs.bare("diff-tree", "-r", "--no-renames", "--name-status", third, p.Commit); got != want {
		t.Errorf("the commit did:\n%s", got)
	}
	if got := hs.bare("ls-tree", p.Commit, "run.sh"); !strings.HasPrefix(got, "100755 ") {
		t.Errorf("the mode was not kept: %s", got)
	}
	if got := hs.bare("show", p.Commit+":moved/name.txt"); got != "kept" {
		t.Errorf("the renamed file holds %q", got)
	}
	got := hs.bare("log", "-1", "--format=%an|%ae|%cn|%ce|%at|%ct|%B", p.Commit)
	if got != "Member 0a1b|0a1b@users.noreply.example.test|Member 0a1b|0a1b@users.noreply.example.test|1790000000|1790000000|Change files\n\nWhy." {
		t.Errorf("the commit says %q", got)
	}
	hs.bare("fsck", "--strict", "--full")
	hs.nothingStaged()
}

func TestPreparingACommitPutsNothingInTheRepository(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	before := hs.bare("count-objects", "-v")
	p := hs.prepare(written(third, add("x.txt", "x\n")))
	if after := hs.bare("count-objects", "-v"); after != before {
		t.Errorf("the objects changed:\n%s\n%s", before, after)
	}
	if got := hs.bare("rev-parse", "main"); got != third {
		t.Errorf("main moved to %s", got)
	}
	if held, err := hs.h.srv.Holds(t.Context(), hs.caller, "main", p.Commit); held || err != nil {
		t.Errorf("a commit that was not published is held: %v %v", held, err)
	}
	hs.nothingStaged()
}

func TestABranchHoldsAPublishedCommitAlsoOnceItMovedOn(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	first := hs.save(written(third, add("x.txt", "x\n")))
	hs.save(written(first.Commit, add("y.txt", "y\n")))
	for branch, want := range map[string]bool{"main": true, "feature": false, "none": false} {
		if held, err := hs.h.srv.Holds(t.Context(), hs.caller, branch, first.Commit); held != want || err != nil {
			t.Errorf("%s holds the commit: %v %v", branch, held, err)
		}
	}
}

// The commit a branch is at was made, also when its object can no longer be read: the branch says so.
func TestABranchHoldsItsTipAlsoWhenTheObjectIsLost(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	p := hs.save(written(third, add("x.txt", "x\n")))
	path, err := hs.h.storage.path(hs.org, hs.repo)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.Remove(filepath.Join(path, "objects", p.Commit[:2], p.Commit[2:])); err != nil {
		t.Fatal(err)
	}
	for branch, want := range map[string]bool{"main": true, "feature": false} {
		if held, err := hs.h.srv.Holds(t.Context(), hs.caller, branch, p.Commit); held != want || err != nil {
			t.Errorf("%s holds the commit whose object is lost: %v %v, want %v", branch, held, err, want)
		}
	}
}

// Only Git's own word says that a commit is not there. A Git that could not be started, that was killed or that says what is wrong is an error,
// so whoever asks asks again and does not take the commit for one that was never made.
func TestAGitThatFailsDoesNotSayThatACommitIsNotThere(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	p := hs.save(written(third, add("x.txt", "x\n")))
	hs.save(written(p.Commit, add("y.txt", "y\n"))) // the tip itself is answered without the object
	inner := hs.h.srv.storage.git.runner
	for name, fail := range map[string]func(Process) error{
		"not started":    func(Process) error { return errors.New("fork: resource temporarily unavailable") },
		"killed":         func(Process) error { return exited(-1) },
		"another status": func(Process) error { return exited(128) },
		"its status, a word": func(pr Process) error {
			_, err := io.WriteString(pr.Stderr, "error: object is corrupt")
			return errors.Join(err, exited(1))
		},
	} {
		hs.h.srv.storage.git.runner = runnerFunc(func(ctx context.Context, pr Process) error {
			if slices.Contains(pr.Args, "rev-parse") {
				return fail(pr)
			}
			return inner.Run(ctx, pr)
		})
		if held, err := hs.h.srv.Holds(t.Context(), hs.caller, "main", p.Commit); held || err == nil {
			t.Errorf("%s: %v %v, want an error", name, held, err)
		}
	}
	hs.h.srv.storage.git.runner = inner
	if held, err := hs.h.srv.Holds(t.Context(), hs.caller, "main", p.Commit); !held || err != nil {
		t.Errorf("Git answers again: %v %v", held, err)
	}
}

// exited is the error of a process that ended with a status.
type exited int

func (exited) Error() string   { return "the process ended with a status" }
func (e exited) ExitCode() int { return int(e) }

// A commit waits for a place at Git for seconds at most, whatever a read may wait: what its caller may do was asked just before.
func TestACommitWaitsForAPlaceAtGitForSecondsOnly(t *testing.T) {
	hs := newHistory(t, func(c *Config) {
		c.Limits.MaxConcurrent, c.Limits.MaxPerCaller, c.Limits.Browse.QueueWait = 1, 1, time.Minute
	})
	_, _, third := hs.standard()
	p := hs.prepare(written(third, add("x.txt", "x\n")))
	release, err := hs.h.srv.slots.acquire(t.Context(), "another", time.Second, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	limit, stop := context.WithTimeout(t.Context(), 20*time.Second)
	defer stop()
	if _, err = hs.h.srv.PublishWrite(limit, hs.caller, p); !errors.Is(err, gitview.ErrBusy) {
		t.Errorf("a commit that found no place: %v, want ErrBusy within 20 seconds", err)
	}
}

func TestASaveOfAFileNobodyTouchedGoesOnTheNewTipAndSaysSo(t *testing.T) {
	hs := newHistory(t)
	_, second, third := hs.standard()
	p := hs.save(written(second, update("README.md", "# hello\n"), add("n.txt", "n\n")))
	if !p.BaseMoved || p.Parent != third {
		t.Errorf("the commit: %+v, want one on %s", p, third)
	}
	if got := hs.bare("diff-tree", "-r", "--name-only", third, p.Commit); got != "README.md\nn.txt" {
		t.Errorf("the commit changed %q", got)
	}
}

func TestASaveOfAFileThatChangedIsAConflictThatNamesIt(t *testing.T) {
	hs := newHistory(t)
	first, _, third := hs.standard()
	err := hs.refusal("a file changed", written(first, update("src/a.go", "mine\n"), update("README.md", "x\n"), add("docs/guide.md", "mine\n")), gitview.ErrConflict, "2 files")
	var c *gitview.Conflict
	if !errors.As(err, &c) || c.Tip != third || len(c.Files) != 2 || c.Files[0].Path != "src/a.go" || c.Files[1].Path != "docs/guide.md" ||
		c.Files[0].Blob != hs.bare("rev-parse", "main:src/a.go") {
		t.Errorf("the conflict: %+v", c)
	}
	stale := update("src/a.go", "mine\n")
	stale.Blob = hs.bare("rev-parse", first+":src/a.go")
	hs.refuses("the version read is old", written("", stale), gitview.ErrConflict, `"src/a.go" changed`)
	stale.Blob = hs.bare("rev-parse", "main:src/a.go")
	hs.save(written("", stale))
	gone := update("logo.bin", "x\n")
	hs.save(written(hs.bare("rev-parse", "main"), deleted("logo.bin")))
	hs.refuses("the file was deleted", written(third, gone), gitview.ErrConflict, `"logo.bin" changed`)
}

func TestACommitThatNoBranchHoldsAnyMoreIsAConflict(t *testing.T) {
	hs := newHistory(t)
	_, second, _ := hs.standard()
	hs.git("checkout", "--quiet", "-B", "main", second)
	lost := hs.commit("to be taken away", map[string]string{"z.txt": "z\n"})
	hs.push()
	hs.git("reset", "--quiet", "--hard", second)
	hs.push()
	hs.refuses("the base is gone", written(lost, add("q.txt", "q\n")), gitview.ErrConflict, "in no branch")
}

// Two people who send the same change at once make two commits, each in its own name: the branch takes one, the other person is told what changed
// and is never answered with the first one's commit as their own.
func TestTheSameChangeOfTwoPeopleIsNotOneCommit(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	mine := written(third, update("src/a.go", "same\n"))
	theirs := mine
	theirs.By = gitview.Person{Name: mine.By.Name, Address: "someone-else@users.noreply.example.invalid"}
	first, second := hs.prepare(mine), hs.prepare(theirs)
	if first.Commit == second.Commit {
		t.Fatal("two people made one commit")
	}
	if _, err := hs.h.srv.PublishWrite(t.Context(), hs.caller, first); err != nil {
		t.Fatal(err)
	}
	if _, err := hs.h.srv.PublishWrite(t.Context(), hs.caller, second); !errors.Is(err, gitview.ErrConflict) {
		t.Errorf("the second person's commit: %v", err)
	}
	if held, err := hs.h.srv.Holds(t.Context(), hs.caller, "main", second.Commit); err != nil || held {
		t.Errorf("the branch holds the second person's commit: %v %v", held, err)
	}
	hs.refuses("the second person again", theirs, gitview.ErrConflict, "src/a.go")
	if again := hs.prepare(mine); !again.Repeated || again.Commit != first.Commit {
		t.Errorf("the first person again: %+v", again)
	}
}

func TestANewBranchStartsAtTheCommitThatWasReadSoItIsNeverAConflict(t *testing.T) {
	hs := newHistory(t)
	first, _, _ := hs.standard()
	w := written(first, update("src/a.go", "mine\n"))
	w.NewBranch = "ann/edit"
	p := hs.save(w)
	if p.Ref != "refs/heads/ann/edit" || p.Parent != first || !isZeroID(p.Old) || hs.bare("rev-parse", "ann/edit") != p.Commit {
		t.Errorf("the new branch: %+v", p)
	}
	w.Changes = []gitview.Change{update("src/a.go", "other\n")}
	hs.refuses("the branch is there", w, gitview.ErrConflict, "already a branch ann/edit")
	w.NewBranch = "main/under"
	refused := hs.prepare(w)
	if _, err := hs.h.srv.PublishWrite(t.Context(), hs.caller, refused); !errors.Is(err, gitview.ErrInvalid) {
		t.Errorf("a branch under a branch: %v", err)
	}
}

func TestTheSameSaveSentAgainIsAnsweredWithTheCommitItMade(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	w := written(third, update("README.md", "# again\n"), rename("src/b.go", "src/d.go"), deleted("docs/guide.md"))
	p := hs.save(w)
	hs.save(written(p.Commit, add("later.txt", "later\n")))
	again := hs.prepare(w)
	if !again.Repeated || again.Commit != p.Commit || again.Parent != third || len(again.Pack) != 0 {
		t.Errorf("the second answer: %+v, want %s", again, p.Commit)
	}
	other := w
	other.By.Address = "ffff@users.noreply.example.test"
	hs.refuses("another person's", other, gitview.ErrConflict, "")
	other = w
	other.Changes = append([]gitview.Change{add("more.txt", "m\n")}, w.Changes...)
	hs.refuses("one more file", other, gitview.ErrConflict, "")
	other.Changes = w.Changes[:1]
	hs.refuses("one file fewer", other, gitview.ErrConflict, "README.md")
	branch := written(third, add("b.txt", "b\n"))
	branch.NewBranch = "ann/again"
	made := hs.save(branch)
	if got := hs.prepare(branch); !got.Repeated || got.Commit != made.Commit {
		t.Errorf("the new branch asked for again: %+v", got)
	}
}

func TestTheFirstCommitOfAnEmptyRepositoryGoesToItsDefaultBranch(t *testing.T) {
	for _, f := range []Format{{}, {Refs: "reftable"}, {Hash: "sha256"}} {
		hs := newHistory(t)
		hs.repo = uuid.New()
		hs.caller.Repository = hs.repo
		hs.h.repositoryFormat(hs.org, hs.repo, "main", f, policy{})
		w := written("", add(".launchway/pipeline.yaml", "name: x\n"))
		w.Branch = "other"
		hs.refuses("another branch", w, gitview.ErrInvalid, "default branch, main")
		w.Branch, w.NewBranch = "main", "other"
		hs.refuses("a new branch", w, gitview.ErrInvalid, "empty")
		w.NewBranch = ""
		p := hs.save(w)
		if p.Parent != "" || hs.bare("rev-parse", "main") != p.Commit || hs.bare("ls-tree", "-r", "--name-only", "main") != ".launchway/pipeline.yaml" {
			t.Errorf("the first commit: %+v", p)
		}
		if again := hs.prepare(w); !again.Repeated || again.Commit != p.Commit {
			t.Errorf("the first commit asked for again: %+v", again)
		}
		hs.refuses("no branch of that name", gitview.Write{Branch: "none", Base: p.Commit, Changes: []gitview.Change{add("a", "a")}, Message: "m"}, gitview.ErrNotFound, "none")
	}
}

func TestPathsGitWouldNotTakeAndPathsThatLeadElsewhereAreRefused(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	if err := os.Symlink("src", filepath.Join(hs.work, "link")); err != nil {
		t.Fatal(err)
	}
	hs.git("add", "-A")
	hs.git("update-index", "--add", "--cacheinfo", "160000,"+hs.git("rev-parse", "HEAD")+",sub")
	hs.git("commit", "--quiet", "-m", "a link and a submodule")
	hs.push()
	base := hs.git("rev-parse", "HEAD")
	for _, c := range []struct {
		change gitview.Change
		words  string
	}{
		{add(".git/config", "x"), ".git"},
		{add("a/.GIT/x", "x"), ".git"},
		{add("../x", "x"), "path"},
		{add("/x", "x"), "plain path"},
		{add("a//x", "x"), "path"},
		{add("a\nb", "x"), "control"},
		{add("git~1/x", "x"), "Git does not take"},
		{add("a/.g\u200cit/x", "x"), "Git does not take"},
		{add("link/x.go", "x"), "symbolic link"},
		{update("link", "x"), "symbolic link"},
		{rename("link", "l2"), "symbolic link"},
		{add("sub/x", "x"), "not a directory"},
		{deleted("sub"), "another repository"},
		{add("README.md/x", "x"), "not a directory"},
		{add("readme.MD", "x"), "differ only in case"},
		{add("SRC/x.go", "x"), "differ only in case"},
		{add("src", "x"), "already"},
		{add("README.md", "x"), "already"},
		{update("nope.txt", "x"), "no file"},
		{deleted("src"), "directory"},
		{update("README.md", "# hi\n"), "change nothing"},
		{update("README.md", "\x00"), "not text"},
		{update("README.md", "\xff"), "not text"},
		{update("README.md", strings.Repeat("a", gitview.MaxFileText+1)), "larger"},
	} {
		hs.refuses(c.change.Action+" "+c.change.Path, written(base, c.change), gitview.ErrInvalid, c.words)
	}
	hs.refuses("two new names", written(base, add("New.txt", "a"), add("new.txt", "b")), gitview.ErrInvalid, "differ only in case")
	hs.refuses("two new directories", written(base, add("Dir/a", "a"), add("dir/b", "b")), gitview.ErrInvalid, "differ only in case")
	hs.save(written(base, rename("README.md", "readme.md"), deleted("link"), add("logo.bin.d/x", "x")))
}

func TestABranchThatMovesBetweenTheTwoStepsIsAConflictAndKeepsWhatItHas(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	mine := hs.prepare(written(third, add("mine.txt", "mine\n")))
	theirs := hs.save(written(third, add("theirs.txt", "theirs\n")))
	_, err := hs.h.srv.PublishWrite(t.Context(), hs.caller, mine)
	var c *gitview.Conflict
	if !errors.As(err, &c) || c.Tip != theirs.Commit {
		t.Errorf("publishing on a branch that moved: %v", err)
	}
	if got := hs.bare("rev-parse", "main"); got != theirs.Commit {
		t.Errorf("main is at %s, want %s", got, theirs.Commit)
	}
}

func TestACommitOfFilesPassesTheGateAndTheObjectChecksOfAPush(t *testing.T) {
	asked := 0
	refuse := false
	hs := newHistory(t, func(c *Config) {
		c.Gate = ctxGate(func(_ context.Context, p Push) error {
			asked++
			if refuse {
				return &Refusal{Message: "the gate says no to " + p.Updates[0].Ref}
			}
			return nil
		})
	})
	_, _, third := hs.standard()
	p := hs.prepare(written(third, add(".gitmodules", "[submodule \"a\"]\n\tpath = a\n\turl = --upload-pack=evil\n")))
	if _, err := hs.h.srv.PublishWrite(t.Context(), hs.caller, p); !errors.Is(err, gitview.ErrInvalid) || !strings.Contains(saysOf(err), "refused") {
		t.Errorf("a commit with an object Git's check refuses: %v", err)
	}
	refuse = true
	p = hs.prepare(written(third, add("ok.txt", "ok\n")))
	if _, err := hs.h.srv.PublishWrite(t.Context(), hs.caller, p); err == nil || !strings.Contains(saysOf(err), "the gate says no to refs/heads/main") {
		t.Errorf("the gate's refusal: %v", err)
	}
	if got := hs.bare("rev-parse", "main"); got != third || asked != 2 {
		t.Errorf("main is at %s and the gate was asked %d times", got, asked)
	}
}

// hang makes every Git process of the server wait until it is ended, and answers how many are waiting as they come.
func (hs *history) hang() <-chan struct{} {
	entered := make(chan struct{}, 64)
	hs.h.srv.storage.git.runner = runnerFunc(func(ctx context.Context, _ Process) error {
		entered <- struct{}{}
		<-ctx.Done()
		return ctx.Err()
	})
	return entered
}

// A Git that hangs ends a commit after the time a commit has, with the answer to send it again, and leaves nothing.
func TestAGitThatHangsEndsTheCommitInItsTimeAndLeavesNothing(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	if hs.h.srv.prepareTime != 10*time.Second {
		t.Errorf("a commit has %v", hs.h.srv.prepareTime)
	}
	hs.h.srv.prepareTime = 50 * time.Millisecond
	git := hs.h.srv.storage.git.runner
	hs.hang()
	start := time.Now()
	_, err := hs.h.srv.PrepareWrite(t.Context(), hs.caller, written(third, add("x", "x")))
	if took := time.Since(start); !errors.Is(err, gitview.ErrBusy) || took > 5*time.Second {
		t.Errorf("a commit Git hangs on: %v after %v, want ErrBusy", err, took)
	}
	hs.nothingStaged()
	hs.h.srv.storage.git.runner, hs.h.srv.prepareTime = git, prepareTime
	hs.save(written(third, add("x", "x"))) // its place was given back
}

// While Git hangs, one Organization holds its share of the commits being made and the server its bound; the next is told at once to try again,
// as its caller may hold a connection to the database.
func TestCommitsPastTheBoundAreToldAtOnceToTryAgain(t *testing.T) {
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.QueueWait = time.Minute })
	_, _, third := hs.standard()
	others := make([]gitview.Caller, WritesAtOnce)
	for i := range others {
		others[i] = gitview.Caller{Key: uuid.NewString(), Organization: uuid.New(), Repository: uuid.New()}
		hs.h.repository(others[i].Organization, others[i].Repository, "main", policy{})
	}
	entered := hs.hang()
	ctx, stop := context.WithCancel(t.Context())
	var running sync.WaitGroup
	defer func() { stop(); running.Wait() }()
	begin := func(c gitview.Caller) {
		running.Go(func() {
			if _, err := hs.h.srv.PrepareWrite(ctx, c, written("", add("x", "x"))); !errors.Is(err, context.Canceled) {
				t.Errorf("a commit that was stopped: %v", err)
			}
		})
		<-entered
	}
	busy := func(what string, c gitview.Caller) {
		start := time.Now()
		_, err := hs.h.srv.PrepareWrite(t.Context(), c, written(third, add("x", "x")))
		if took := time.Since(start); !errors.Is(err, gitview.ErrBusy) || took > 5*time.Second {
			t.Errorf("%s: %v after %v, want ErrBusy at once", what, err, took)
		}
	}
	for i := range writesPerOrg {
		c := hs.caller
		c.Key = strconv.Itoa(i)
		begin(c)
	}
	busy("past an Organization's share", hs.caller)
	for _, c := range others[:WritesAtOnce-writesPerOrg] {
		begin(c)
	}
	busy("past the server's bound", others[WritesAtOnce-1])
}

// Work nobody waits for leaves a place free for the people: of an Organization's share and of the server's bound it takes all but one.
func TestCommitsNobodyWaitsForLeaveAPlaceForPeople(t *testing.T) {
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.QueueWait = time.Minute })
	_, _, third := hs.standard()
	others := make([]gitview.Caller, WritesAtOnce)
	for i := range others {
		others[i] = gitview.Caller{Key: uuid.NewString(), Organization: uuid.New(), Repository: uuid.New(), Unattended: true}
		hs.h.repository(others[i].Organization, others[i].Repository, "main", policy{})
	}
	entered := hs.hang()
	ctx, stop := context.WithCancel(t.Context())
	var running sync.WaitGroup
	defer func() { stop(); running.Wait() }()
	begin := func(c gitview.Caller) {
		running.Go(func() {
			if _, err := hs.h.srv.PrepareWrite(ctx, c, written("", add("x", "x"))); !errors.Is(err, context.Canceled) {
				t.Errorf("a commit that was stopped: %v", err)
			}
		})
		<-entered
	}
	busy := func(what string, c gitview.Caller) {
		if _, err := hs.h.srv.PrepareWrite(t.Context(), c, written(third, add("x", "x"))); !errors.Is(err, gitview.ErrBusy) {
			t.Errorf("%s: %v, want ErrBusy", what, err)
		}
	}
	unattended := hs.caller
	unattended.Key, unattended.Unattended = "a job", true
	for range writesPerOrg - 1 {
		begin(unattended)
	}
	busy("another job of the Organization", unattended)
	for _, c := range others[:WritesAtOnce-1-(writesPerOrg-1)] {
		begin(c)
	}
	busy("a job past the server's bound for jobs", others[WritesAtOnce-1])
	begin(hs.caller) // the person has the place the jobs left
}

func TestTheSweepRemovesTheCommitACrashLeftUnfinished(t *testing.T) {
	hs := newHistory(t)
	if _, err := hs.h.storage.newWorkArea(written("")); err != nil {
		t.Fatal(err)
	}
	if err := hs.h.storage.Sweep(); err != nil {
		t.Fatal(err)
	}
	hs.nothingStaged()
}

// runnerFunc is a Runner in the place of the server's, for what happens around one process.
type runnerFunc func(ctx context.Context, p Process) error

func (f runnerFunc) Run(ctx context.Context, p Process) error { return f(ctx, p) }

func TestACommitGitHasGoesOnWhenTheCallerLeaves(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	p := hs.prepare(written(third, add("x.txt", "x\n")))
	ctx, leave := context.WithCancel(t.Context())
	defer leave()
	inner := hs.h.srv.storage.git.runner
	hs.h.srv.storage.git.runner = runnerFunc(func(ctx context.Context, pr Process) error {
		if slices.Contains(pr.Args, "receive-pack") {
			leave()
		}
		return inner.Run(ctx, pr)
	})
	if _, err := hs.h.srv.PublishWrite(ctx, hs.caller, p); err != nil || ctx.Err() == nil {
		t.Errorf("a commit whose caller left: %v (the caller: %v)", err, ctx.Err())
	}
	if got := hs.bare("rev-parse", "main"); got != p.Commit {
		t.Errorf("main is at %s, want %s", got, p.Commit)
	}
}

func TestACommitGitSaidNothingOfIsUnknownAndNotRefused(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	p := hs.prepare(written(third, add("x.txt", "x\n")))
	inner := hs.h.srv.storage.git.runner
	hs.h.srv.storage.git.runner = runnerFunc(func(ctx context.Context, pr Process) error {
		if slices.Contains(pr.Args, "receive-pack") {
			pr.Stdout = io.Discard
		}
		return inner.Run(ctx, pr)
	})
	if _, err := hs.h.srv.PublishWrite(t.Context(), hs.caller, p); !errors.Is(err, gitview.ErrUnknown) {
		t.Errorf("a push with no report: %v, want ErrUnknown", err)
	}
	if held, err := hs.h.srv.Holds(t.Context(), hs.caller, "main", p.Commit); !held || err != nil {
		t.Errorf("asked after it, the branch holds the commit: %v %v", held, err)
	}
}
