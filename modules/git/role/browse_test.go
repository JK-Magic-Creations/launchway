package role

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// A history the read tests share, made with a plain Git in a work directory and pushed whole into the server's repository on disk.
type history struct {
	t         *testing.T
	h         *harness
	org, repo uuid.UUID
	work      string
	caller    gitview.Caller
}

func (hs *history) git(args ...string) string {
	hs.t.Helper()
	cmd := exec.CommandContext(hs.t.Context(), "/bin/true")
	cmd.Path, cmd.Args = hs.h.git, append([]string{hs.h.git, "-c", "user.name=Ann", "-c", "user.email=ann@example.invalid", "-c", "init.defaultBranch=main",
		"-c", "protocol.file.allow=always", "-c", "commit.gpgsign=false"}, args...)
	cmd.Dir = hs.work
	cmd.Env = append(testlib.Env(hs.work), "HOME="+hs.work, "GIT_CONFIG_GLOBAL=/dev/null", "GIT_CONFIG_NOSYSTEM=1",
		"GIT_AUTHOR_DATE=2026-03-01T10:00:00Z", "GIT_COMMITTER_DATE=2026-03-01T10:00:00Z")
	out, err := cmd.CombinedOutput()
	if err != nil {
		hs.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (hs *history) write(files map[string]string) {
	hs.t.Helper()
	for name, body := range files {
		p := filepath.Join(hs.work, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			hs.t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			hs.t.Fatal(err)
		}
	}
}

func (hs *history) commit(msg string, files map[string]string) string {
	hs.t.Helper()
	hs.write(files)
	hs.git("add", "-A")
	hs.git("commit", "--quiet", "-m", msg)
	return hs.git("rev-parse", "HEAD")
}

// push sends every branch and tag of the work directory into the server's repository.
func (hs *history) push() {
	hs.t.Helper()
	path, err := hs.h.storage.path(hs.org, hs.repo)
	if err != nil {
		hs.t.Fatal(err)
	}
	hs.git("push", "--quiet", "--force", "--prune", path, "refs/heads/*:refs/heads/*", "refs/tags/*:refs/tags/*")
}

func newHistory(t *testing.T, tune ...func(*Config)) *history {
	t.Helper()
	h := newHarness(t, tune...)
	hs := &history{t: t, h: h, org: uuid.New(), repo: uuid.New(), work: t.TempDir()}
	h.repository(hs.org, hs.repo, "main", policy{})
	hs.caller = gitview.Caller{Key: "ann", Organization: hs.org, Repository: hs.repo}
	hs.git("init", "--quiet")
	return hs
}

// standard makes the history most tests read: main with three commits (a directory, a rename and a binary file), a branch two commits
// ahead and one behind, an annotated and a light tag.
func (hs *history) standard() (first, second, third string) {
	first = hs.commit("first: readme and source", map[string]string{"README.md": "# hi\n", "src/a.go": "package a\n", "src/b.go": "package b\n"})
	second = hs.commit("second: change a, add docs", map[string]string{"src/a.go": "package a\n\nfunc A() {}\n", "docs/guide.md": "guide\n"})
	hs.git("tag", "v1")
	hs.git("tag", "-a", "v2", "-m", "release two")
	third = hs.commit("third: binary", map[string]string{"logo.bin": "\x00\x01\x02binary"})
	hs.git("checkout", "--quiet", "-b", "feature", second)
	hs.commit("feature one", map[string]string{"src/c.go": "package c\n"})
	hs.commit("feature two", map[string]string{"src/c.go": "package c\n\nfunc C() {}\n"})
	hs.git("checkout", "--quiet", "main")
	hs.push()
	return first, second, third
}

func TestRefsListBranchesByNameWithTheirTipsAndCounts(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	page, err := hs.h.srv.Refs(t.Context(), hs.caller, gitview.RefQuery{Kind: "branch", Limit: 10, Default: "main"})
	if err != nil || len(page.Items) != 2 || page.More {
		t.Fatalf("the branches: %+v %v", page, err)
	}
	feature, main := page.Items[0], page.Items[1]
	if feature.Name != "feature" || main.Name != "main" || !main.IsDefault || feature.IsDefault {
		t.Errorf("the order and the default: %+v", page.Items)
	}
	checkTip(t, main.Tip, third)
	checkCounts(t, feature, main)
}

func checkTip(t *testing.T, tip gitview.CommitSummary, want string) {
	t.Helper()
	if tip.ID != want || tip.Subject != "third: binary" || tip.Author != "Ann" || tip.AuthoredAt.IsZero() {
		t.Errorf("the tip of main: %+v", tip)
	}
}

func checkCounts(t *testing.T, feature, main gitview.Ref) {
	t.Helper()
	if feature.Ahead != 2 || feature.Behind != 1 || feature.CountsBounded || main.Ahead != 0 || main.Behind != 0 {
		t.Errorf("the counts: feature %d/%d main %d/%d", feature.Ahead, feature.Behind, main.Ahead, main.Behind)
	}
}

func TestRefsArePagedByNameAndFiltered(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	for _, n := range []string{"b1", "b2", "b3"} {
		hs.git("branch", n, "main")
	}
	hs.push()
	var names []string
	after := ""
	for range 4 {
		page, err := hs.h.srv.Refs(t.Context(), hs.caller, gitview.RefQuery{Kind: "branch", Limit: 2, After: after, Default: "main"})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page.Items {
			names = append(names, r.Name)
		}
		if !page.More {
			break
		}
		after = page.Items[len(page.Items)-1].Name
	}
	if strings.Join(names, ",") != "b1,b2,b3,feature,main" {
		t.Errorf("the pages: %v", names)
	}
	found, err := hs.h.srv.Refs(t.Context(), hs.caller, gitview.RefQuery{Kind: "branch", Limit: 10, Contains: "EAT", Default: "main"})
	if err != nil || len(found.Items) != 1 || found.Items[0].Name != "feature" {
		t.Errorf("the filter: %+v %v", found, err)
	}
}

func TestRefsListTagsAnnotatedOrNot(t *testing.T) {
	hs := newHistory(t)
	_, second, _ := hs.standard()
	page, err := hs.h.srv.Refs(t.Context(), hs.caller, gitview.RefQuery{Kind: "tag", Limit: 10})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("the tags: %+v %v", page, err)
	}
	v1, v2 := page.Items[0], page.Items[1]
	if v1.Name != "v1" || v1.Annotated || v1.Tip.ID != second || v2.Name != "v2" || !v2.Annotated || v2.TagMessage != "release two" || v2.Tip.ID != second {
		t.Errorf("the tags: %+v %+v", v1, v2)
	}
	if v2.Tip.Subject != "second: change a, add docs" || v1.Ahead != -1 {
		t.Errorf("the tip of an annotated tag is the commit: %+v", v2.Tip)
	}
}

func TestTheCountsStopAtTheBoundAndSayAtLeast(t *testing.T) {
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.MaxCount = 1 })
	hs.standard()
	page, err := hs.h.srv.Refs(t.Context(), hs.caller, gitview.RefQuery{Kind: "branch", Limit: 10, Default: "main"})
	if err != nil {
		t.Fatal(err)
	}
	feature := page.Items[0]
	if !feature.CountsBounded || feature.Ahead+feature.Behind != 1 {
		t.Errorf("a count past a bound of 1: %+v", feature)
	}
}

func TestCommitsArePagedAtAFixedTipAndByPath(t *testing.T) {
	hs := newHistory(t)
	_, second, third := hs.standard()
	first, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: "main", Limit: 2})
	if err != nil || first.Tip != third || len(first.Items) != 2 || !first.More || first.Items[0].Subject != "third: binary" {
		t.Fatalf("the first page: %+v %v", first, err)
	}
	// The branch moves; the second page is read from the tip the first was, so no commit shifts into it.
	hs.git("checkout", "--quiet", "main")
	hs.commit("fourth", map[string]string{"x.txt": "x\n"})
	hs.push()
	next, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: first.Tip, Skip: 2, Limit: 2})
	if err != nil || len(next.Items) != 1 || next.More || next.Items[0].Subject != "first: readme and source" {
		t.Fatalf("the second page: %+v %v", next, err)
	}
	if first.Items[1].ID != second || len(first.Items[0].Parents) != 1 || first.Items[0].Parents[0] != second {
		t.Errorf("the parents: %+v", first.Items)
	}
	byPath, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: "main", Path: "src/a.go", Limit: 10})
	if err != nil || len(byPath.Items) != 2 {
		t.Errorf("the log of a file: %+v %v", byPath, err)
	}
}

func TestALogIsNotPagedIntoDeeperThanTheBound(t *testing.T) {
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.MaxSkip = 1 })
	hs.standard()
	if _, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: "main", Skip: 2, Limit: 1}); !errors.Is(err, gitview.ErrTooLarge) {
		t.Errorf("a page past the skip bound: %v, want ErrTooLarge", err)
	}
}

func TestACommitHasItsFilesWithCountsRenamesAndBinaries(t *testing.T) {
	hs := newHistory(t)
	_, second, _ := hs.standard()
	c, err := hs.h.srv.Commit(t.Context(), hs.caller, second, "")
	if err != nil || c.Subject != "second: change a, add docs" || c.Message != "second: change a, add docs" || len(c.Parents) != 1 || c.Signature.Present {
		t.Fatalf("the commit: %+v %v", c, err)
	}
	got := map[string]gitview.FileChange{}
	for _, f := range c.Files {
		got[f.Path] = f
	}
	if a := got["src/a.go"]; a.Status != "M" || a.Additions != 2 || a.Deletions != 0 || got["docs/guide.md"].Status != "A" || c.Additions != 3 {
		t.Errorf("the files: %+v", c.Files)
	}
}

func TestACommitOfABinaryFileSaysSo(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	b, err := hs.h.srv.Commit(t.Context(), hs.caller, third, "")
	if err != nil || len(b.Files) != 1 || !b.Files[0].Binary || b.Files[0].Path != "logo.bin" {
		t.Errorf("a binary file: %+v %v", b.Files, err)
	}
}

func TestACommitSaysWhatWasRenamed(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	hs.git("mv", "src/b.go", "src/renamed.go")
	hs.git("commit", "--quiet", "-m", "rename")
	hs.push()
	r, err := hs.h.srv.Commit(t.Context(), hs.caller, "main", "")
	if err != nil || len(r.Files) != 1 || r.Files[0].Status != "R" || r.Files[0].OldPath != "src/b.go" || r.Files[0].Path != "src/renamed.go" {
		t.Errorf("a rename: %+v %v", r.Files, err)
	}
}

func TestAFirstCommitListsEveryFileAndAMergeIsReadAgainstItsFirstParent(t *testing.T) {
	hs := newHistory(t)
	first, _, _ := hs.standard()
	c, err := hs.h.srv.Commit(t.Context(), hs.caller, first, "")
	if err != nil || len(c.Parents) != 0 || len(c.Files) != 3 || c.Patch != nil {
		t.Errorf("the first commit: %+v %v", c, err)
	}
	// A first commit has nothing before it: its patch is against the empty tree.
	one, err := hs.h.srv.Commit(t.Context(), hs.caller, first, "src/a.go")
	if err != nil || one.Patch == nil || !strings.Contains(one.Patch.Text, "\n+package a") || one.Patch.Truncated {
		t.Errorf("a file of the first commit: %+v %v", one.Patch, err)
	}
	if _, err = hs.h.srv.Commit(t.Context(), hs.caller, first, "nothing"); !errors.Is(err, gitview.ErrNotFound) {
		t.Errorf("a file the commit did not change: %v", err)
	}
	hs.git("merge", "--quiet", "--no-ff", "-m", "merge feature", "feature")
	hs.push()
	m, err := hs.h.srv.Commit(t.Context(), hs.caller, "main", "")
	if err != nil || len(m.Parents) != 2 || len(m.Files) != 1 || m.Files[0].Path != "src/c.go" {
		t.Errorf("the merge: %+v %v", m, err)
	}
}

func TestTheFilesOfACommitStopAtTheBound(t *testing.T) {
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.MaxFiles = 2 })
	first, _, _ := hs.standard()
	c, err := hs.h.srv.Commit(t.Context(), hs.caller, first, "")
	if err != nil || len(c.Files) != 2 || !c.FilesTruncated {
		t.Errorf("a commit with three files and a bound of two: %+v %v", c.Files, err)
	}
}

func TestACommitSaysItIsSignedWithoutCheckingIt(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	tree := hs.git("rev-parse", "main^{tree}")
	parent := hs.git("rev-parse", "main")
	body := "tree " + tree + "\nparent " + parent + "\nauthor Ann <a@e.invalid> 1772359200 +0000\ncommitter Ann <a@e.invalid> 1772359200 +0000\n" +
		"gpgsig -----BEGIN SSH SIGNATURE-----\n U1NIU0lH\n -----END SSH SIGNATURE-----\n\nsigned\n"
	path := filepath.Join(hs.work, "commit.txt")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	id := hs.git("hash-object", "-t", "commit", "-w", "--literally", path)
	hs.git("update-ref", "refs/heads/signed", id)
	hs.push()
	c, err := hs.h.srv.Commit(t.Context(), hs.caller, "signed", "")
	if err != nil || !c.Signature.Present || c.Signature.Kind != "ssh" {
		t.Errorf("the signature: %+v %v", c.Signature, err)
	}
}

func TestATreeListsDirectoriesFirstWithTheirLastCommitsAndKeepsThem(t *testing.T) {
	hs := newHistory(t)
	first, second, _ := hs.standard()
	tr, err := hs.h.srv.Tree(t.Context(), hs.caller, gitview.TreeQuery{Rev: "main", WithLast: true})
	if err != nil || tr.Truncated || tr.LastBounded {
		t.Fatalf("the root: %+v %v", tr, err)
	}
	var names []string
	last := map[string]string{}
	for _, e := range tr.Entries {
		names = append(names, e.Kind+":"+e.Name)
		if e.Last != nil {
			last[e.Name] = e.Last.ID
		}
	}
	if strings.Join(names, " ") != "dir:docs dir:src file:README.md file:logo.bin" {
		t.Errorf("the entries: %v", names)
	}
	if last["README.md"] != first || last["src"] != second || last["docs"] != second {
		t.Errorf("the last commits: %v (first %s second %s)", last, first, second)
	}
}

// What was found for a directory at a commit is kept: reading it again runs no log.
func TestTheLastCommitsOfADirectoryAreKept(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	if _, err := hs.h.srv.Tree(t.Context(), hs.caller, gitview.TreeQuery{Rev: "main", WithLast: true}); err != nil {
		t.Fatal(err)
	}
	before := len(hs.h.runner.processes())
	again, err := hs.h.srv.Tree(t.Context(), hs.caller, gitview.TreeQuery{Rev: "main", WithLast: true})
	if err != nil || again.Entries[2].Last == nil {
		t.Fatalf("the cached root: %+v %v", again, err)
	}
	for _, p := range hs.h.runner.processes()[before:] {
		for _, a := range p.Args {
			if a == "log" {
				t.Errorf("a log was run for a directory whose last commits are kept")
			}
		}
	}
	sub, err := hs.h.srv.Tree(t.Context(), hs.caller, gitview.TreeQuery{Rev: "main", Path: "src"})
	if err != nil || len(sub.Entries) != 2 || sub.Entries[0].Path != "src/a.go" || sub.Entries[0].Last != nil {
		t.Errorf("a directory without the last commits: %+v %v", sub, err)
	}
}

func TestATreeStopsAtTheBoundAndTheSearchForLastCommitsStopsAtItsBound(t *testing.T) {
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.MaxTreeEntries = 2; c.Limits.Browse.LastWalk = 1 })
	hs.standard()
	tr, err := hs.h.srv.Tree(t.Context(), hs.caller, gitview.TreeQuery{Rev: "main", WithLast: true})
	if err != nil || !tr.Truncated || len(tr.Entries) != 2 || !tr.LastBounded {
		t.Errorf("a root cut at two entries with a walk of one commit: %+v %v", tr, err)
	}
}

func TestAFileIsReadAsTextOrBase64WithItsFlags(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	b, err := hs.h.srv.Blob(t.Context(), hs.caller, "main", "src/a.go")
	if err != nil || b.Encoding != "utf8" || b.Content != "package a\n\nfunc A() {}\n" || b.Binary || b.Truncated || b.Kind != "file" || b.Size != 23 {
		t.Errorf("a text file: %+v %v", b, err)
	}
	bin, err := hs.h.srv.Blob(t.Context(), hs.caller, "main", "logo.bin")
	if err != nil || !bin.Binary || bin.Encoding != "base64" || bin.Content == "" || bin.Truncated {
		t.Errorf("a binary file: %+v %v", bin, err)
	}
	if _, err = hs.h.srv.Blob(t.Context(), hs.caller, "main", "src"); !errors.Is(err, gitview.ErrInvalid) {
		t.Errorf("a directory: %v, want ErrInvalid", err)
	}
	if _, err = hs.h.srv.Blob(t.Context(), hs.caller, "main", "nope.txt"); !errors.Is(err, gitview.ErrNotFound) {
		t.Errorf("a file that is not there: %v, want ErrNotFound", err)
	}
}

func TestAFileOverTheBoundIsNotReturnedWhole(t *testing.T) {
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.MaxBlob = 10 })
	hs.commit("big", map[string]string{"big.txt": strings.Repeat("0123456789\n", 20), "big.bin": "\x00" + strings.Repeat("x", 100)})
	hs.push()
	b, err := hs.h.srv.Blob(t.Context(), hs.caller, "main", "big.txt")
	if err != nil || !b.Truncated || len(b.Content) != 10 || b.Size != 220 || b.Binary {
		t.Errorf("a text file over the bound: %+v %v", b, err)
	}
	bin, err := hs.h.srv.Blob(t.Context(), hs.caller, "main", "big.bin")
	if err != nil || !bin.Truncated || !bin.Binary || bin.Content != "" {
		t.Errorf("a binary file over the bound: %+v %v", bin, err)
	}
}

func TestALinkAndASubmoduleAreNamedForWhatTheyAre(t *testing.T) {
	hs := newHistory(t)
	hs.commit("one", map[string]string{"a.txt": "a\n"})
	if err := os.Symlink("a.txt", filepath.Join(hs.work, "link")); err != nil {
		t.Fatal(err)
	}
	hs.git("add", "link")
	hs.git("update-index", "--add", "--cacheinfo", "160000,"+hs.git("rev-parse", "HEAD")+",sub")
	hs.git("commit", "--quiet", "-m", "link and submodule")
	hs.push()
	l, err := hs.h.srv.Blob(t.Context(), hs.caller, "main", "link")
	if err != nil || l.Kind != "symlink" || l.Content != "a.txt" {
		t.Errorf("a link: %+v %v", l, err)
	}
	sub, err := hs.h.srv.Blob(t.Context(), hs.caller, "main", "sub")
	if err != nil || sub.Kind != "submodule" || sub.ID == "" || sub.Content != "" {
		t.Errorf("a submodule: %+v %v", sub, err)
	}
}

func TestCompareGivesTheMergeBaseTheCommitsAndTheChangedFiles(t *testing.T) {
	hs := newHistory(t)
	_, second, third := hs.standard()
	c, err := hs.h.srv.Compare(t.Context(), hs.caller, gitview.CompareQuery{Base: "main", Head: "feature"})
	if err != nil || c.MergeBase != second || c.Ahead != 2 || c.Behind != 1 || len(c.Commits) != 2 || c.Commits[0].Subject != "feature two" {
		t.Fatalf("the comparison: %+v %v", c, err)
	}
	if len(c.Files) != 1 || c.Files[0].Path != "src/c.go" || c.Files[0].Status != "A" || c.Files[0].Additions != 3 || c.Additions != 3 || c.Patch != nil {
		t.Errorf("the files: %+v", c.Files)
	}
	if c.Base != third {
		t.Errorf("the base is the commit: %s", c.Base)
	}
}

func TestCompareGivesThePatchOfOneFileOnRequest(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	p, err := hs.h.srv.Compare(t.Context(), hs.caller, gitview.CompareQuery{Base: "main", Head: "feature", Path: "src/c.go"})
	if err != nil || p.Patch == nil || !strings.Contains(p.Patch.Text, "+func C() {}") || p.Patch.Truncated {
		t.Errorf("the patch: %+v %v", p.Patch, err)
	}
	if _, err = hs.h.srv.Compare(t.Context(), hs.caller, gitview.CompareQuery{Base: "main", Head: "feature", Path: "README.md"}); !errors.Is(err, gitview.ErrNotFound) {
		t.Errorf("the patch of a file that did not change: %v", err)
	}
}

func TestCompareCutsEachListAtItsBound(t *testing.T) {
	hs := newHistory(t, func(c *Config) {
		c.Limits.Browse.MaxCompareCommits = 1
		c.Limits.Browse.MaxFiles = 1
		c.Limits.Browse.MaxPatch = 20
	})
	hs.standard()
	hs.git("checkout", "--quiet", "feature")
	hs.commit("feature three", map[string]string{"src/d.go": strings.Repeat("line\n", 40)})
	hs.git("checkout", "--quiet", "main")
	hs.push()
	c, err := hs.h.srv.Compare(t.Context(), hs.caller, gitview.CompareQuery{Base: "main", Head: "feature", Path: "src/c.go"})
	if err != nil || !c.CommitsCut || len(c.Commits) != 1 || !c.FilesCut || len(c.Files) != 1 {
		t.Fatalf("the cuts: %+v %v", c, err)
	}
	if c.Patch == nil || !c.Patch.Truncated || len(c.Patch.Text) > 20 {
		t.Errorf("the patch cut: %+v", c.Patch)
	}
}

func TestCompareOfUnrelatedHistoriesHasNoMergeBase(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	hs.git("checkout", "--quiet", "--orphan", "other")
	hs.git("rm", "-rf", "--quiet", ".")
	hs.commit("other root", map[string]string{"o.txt": "o\n"})
	hs.git("checkout", "--quiet", "main")
	hs.push()
	c, err := hs.h.srv.Compare(t.Context(), hs.caller, gitview.CompareQuery{Base: "main", Head: "other"})
	if err != nil || c.MergeBase != "" || len(c.Files) != 1 || c.Files[0].Path != "o.txt" {
		t.Errorf("unrelated histories: %+v %v", c, err)
	}
}

func TestBlameNamesTheCommitOfEachLine(t *testing.T) {
	hs := newHistory(t)
	first, second, _ := hs.standard()
	b, err := hs.h.srv.Blame(t.Context(), hs.caller, gitview.BlameQuery{Rev: "main", Path: "src/a.go"})
	if err != nil || b.Total != 3 || len(b.Lines) != 3 || len(b.Commits) != 2 {
		t.Fatalf("the blame: %+v %v", b, err)
	}
	if b.Lines[0].Commit != first || b.Lines[2].Commit != second || b.Lines[2].Text != "func A() {}" || b.Commits[0].Author != "Ann" || b.Commits[0].Subject == "" {
		t.Errorf("the lines: %+v", b.Lines)
	}
	part, err := hs.h.srv.Blame(t.Context(), hs.caller, gitview.BlameQuery{Rev: "main", Path: "src/a.go", From: 3, To: 3})
	if err != nil || len(part.Lines) != 1 || part.Lines[0].N != 3 {
		t.Errorf("a range: %+v %v", part, err)
	}
}

func TestBlameRefusesWhatIsTooLargeOrNotText(t *testing.T) {
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.MaxBlameBytes = 5 })
	hs.standard()
	if _, err := hs.h.srv.Blame(t.Context(), hs.caller, gitview.BlameQuery{Rev: "main", Path: "src/a.go"}); !errors.Is(err, gitview.ErrTooLarge) {
		t.Errorf("a file over the bound: %v, want ErrTooLarge", err)
	}
	if _, err := hs.h.srv.Blame(t.Context(), hs.caller, gitview.BlameQuery{Rev: "main", Path: "logo.bin"}); !errors.Is(err, gitview.ErrInvalid) && !errors.Is(err, gitview.ErrTooLarge) {
		t.Errorf("a binary file: %v", err)
	}
	hs2 := newHistory(t, func(c *Config) { c.Limits.Browse.MaxBlameLines = 1 })
	hs2.standard()
	b, err := hs2.h.srv.Blame(t.Context(), hs2.caller, gitview.BlameQuery{Rev: "main", Path: "src/a.go"})
	if err != nil || len(b.Lines) != 1 || b.To != 1 || b.Total != 3 {
		t.Errorf("a range cut at the bound of lines: %+v %v", b, err)
	}
}

// What the caller gives is checked before Git is started: not one process runs for a ref or a path Git could take for an option, a range,
// a revision expression or a place outside the repository.
func TestNothingHostileReachesGit(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	before := len(hs.h.runner.processes())
	bad := []string{"--upload-pack=x", "-n1", "a..b", "main@{1}", "@", "@{-1}", "@{upstream}", "refs/heads/main@{1}", "main^", "main~1", "HEAD:README.md", "ma*", "a b", "", "/etc/passwd", "main\n", "a\\b", "refs//x"}
	for _, rev := range bad {
		if _, err := hs.h.srv.Commit(t.Context(), hs.caller, rev, ""); !errors.Is(err, gitview.ErrInvalid) {
			t.Errorf("commit %q: %v, want ErrInvalid", rev, err)
		}
		if _, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: rev, Limit: 1}); !errors.Is(err, gitview.ErrInvalid) {
			t.Errorf("commits %q: %v, want ErrInvalid", rev, err)
		}
		if _, err := hs.h.srv.Compare(t.Context(), hs.caller, gitview.CompareQuery{Base: "main", Head: rev}); !errors.Is(err, gitview.ErrInvalid) {
			t.Errorf("compare %q: %v, want ErrInvalid", rev, err)
		}
	}
	for _, p := range []string{"../x", "a/../b", ".git/config", "a/.GIT/x", "a//b", "/../a", "a\\b", "a\x00b", "a\nb", strings.Repeat("a/", 3000)} {
		if _, err := hs.h.srv.Blob(t.Context(), hs.caller, "main", p); !errors.Is(err, gitview.ErrInvalid) {
			t.Errorf("blob %q: %v, want ErrInvalid", p, err)
		}
		if _, err := hs.h.srv.Tree(t.Context(), hs.caller, gitview.TreeQuery{Rev: "main", Path: p}); !errors.Is(err, gitview.ErrInvalid) {
			t.Errorf("tree %q: %v, want ErrInvalid", p, err)
		}
		if _, err := hs.h.srv.Blame(t.Context(), hs.caller, gitview.BlameQuery{Rev: "main", Path: p}); !errors.Is(err, gitview.ErrInvalid) {
			t.Errorf("blame %q: %v, want ErrInvalid", p, err)
		}
	}
	if _, err := hs.h.srv.Refs(t.Context(), hs.caller, gitview.RefQuery{Kind: "../heads", Limit: 1}); !errors.Is(err, gitview.ErrInvalid) {
		t.Errorf("a kind that is neither: %v", err)
	}
	if got := len(hs.h.runner.processes()); got != before {
		t.Errorf("%d Git processes ran for input that is refused", got-before)
	}
}

// A branch whose name holds an @ or braces, or is as long as a name may be, is read as the branch it is: by its commits, and compared.
func TestABranchWithAnAtOrBracesInItsNameIsRead(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	names := []string{"fix@home", "@", "{curly}", "a{b", strings.Repeat("b", 200)}
	tips := map[string]string{}
	for i, name := range names {
		hs.git("checkout", "--quiet", "--detach", "main")
		tips[name] = hs.commit("on "+name, map[string]string{"n.txt": strconv.Itoa(i)})
		hs.git("update-ref", "refs/heads/"+name, tips[name])
	}
	hs.push()
	for _, name := range names {
		rev := "refs/heads/" + name
		page, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: rev, Limit: 1})
		if err != nil || page.Tip != tips[name] {
			t.Errorf("%q is read at %q, want %q: %v", name, page.Tip, tips[name], err)
		}
		got, err := hs.h.srv.Compare(t.Context(), hs.caller, gitview.CompareQuery{Base: "refs/heads/main", Head: rev})
		if err != nil || got.Head != tips[name] || got.Ahead != 1 {
			t.Errorf("the comparison with %q: head %q, %d ahead, %v", name, got.Head, got.Ahead, err)
		}
	}
}

// A file that is not in a commit is told from a commit and from a repository that are not there: only the first says there is no such file.
func TestAMissingPathIsToldFromAMissingCommitAndAMissingRepository(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	gone := hs.caller
	gone.Repository = uuid.New()
	for name, c := range map[string]struct {
		caller gitview.Caller
		rev    string
		noPath bool
	}{
		"a path":       {hs.caller, "main", true},
		"a commit":     {hs.caller, strings.Repeat("d", 40), false},
		"a branch":     {hs.caller, "nothing", false},
		"a repository": {gone, "main", false},
	} {
		_, err := hs.h.srv.Blob(t.Context(), c.caller, c.rev, "CODEOWNERS")
		if !errors.Is(err, gitview.ErrNotFound) || errors.Is(err, gitview.ErrNoPath) != c.noPath {
			t.Errorf("%s that is not there: %v", name, err)
		}
	}
}

// A path that looks like a pattern is a path: it names a file or nothing, and never lists others.
func TestAPathIsALiteralAndNeverAPattern(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	if _, err := hs.h.srv.Blob(t.Context(), hs.caller, "main", "src/*.go"); !errors.Is(err, gitview.ErrNotFound) {
		t.Errorf("a glob as a path: %v, want ErrNotFound", err)
	}
	log, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: "main", Path: "src/*.go", Limit: 10})
	if err != nil || len(log.Items) != 0 {
		t.Errorf("the log of a glob: %+v %v", log, err)
	}
}

func TestAnUnknownRepositoryAndAnUnknownRefAreNotFound(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	stranger := gitview.Caller{Key: "ann", Organization: hs.org, Repository: uuid.New()}
	if _, err := hs.h.srv.Commit(t.Context(), stranger, "main", ""); !errors.Is(err, gitview.ErrNotFound) {
		t.Errorf("a repository that is not there: %v", err)
	}
	if _, err := hs.h.srv.Commit(t.Context(), hs.caller, "nope", ""); !errors.Is(err, gitview.ErrNotFound) {
		t.Errorf("a ref that is not there: %v", err)
	}
}

// slowRunner holds every Git command whose arguments hold the marker until its release is closed or the command's context ends, as a
// Git command that takes long does.
type slowRunner struct {
	inner   Runner
	marker  string
	release chan struct{}
	started chan struct{}
	once    sync.Once
}

func (r *slowRunner) Run(ctx context.Context, p Process) error {
	for _, a := range p.Args {
		if a == r.marker {
			r.once.Do(func() { close(r.started) })
			select {
			case <-r.release:
			case <-ctx.Done():
				return ctx.Err()
			}
		}
	}
	return r.inner.Run(ctx, p)
}

// A read takes its own slot first: with a share of one, a second read is refused as busy while the first runs, and a read never holds
// the slots of fetches and pushes beyond that one.
func TestReadsHaveAShareOfTheirOwnAndNeverTakeTheWholeServer(t *testing.T) {
	slow := &slowRunner{marker: "for-each-ref", release: make(chan struct{}), started: make(chan struct{})}
	hs := newHistory(t, func(c *Config) {
		c.Limits.MaxConcurrent = 2
		c.Limits.Browse.MaxConcurrent = 1
		c.Limits.Browse.QueueWait = 50 * time.Millisecond
	})
	hs.standard()
	slow.inner = hs.h.srv.storage.git.runner
	hs.h.srv.storage.git.runner = slow
	done := make(chan error, 1)
	go func() {
		_, err := hs.h.srv.Refs(context.Background(), hs.caller, gitview.RefQuery{Kind: "branch", Limit: 5, Default: "main"})
		done <- err
	}()
	<-slow.started
	other := hs.caller
	other.Key = "bob"
	if _, err := hs.h.srv.Commit(t.Context(), other, "main", ""); !errors.Is(err, gitview.ErrBusy) {
		t.Errorf("a second read while the share of reads is taken: %v, want ErrBusy", err)
	}
	// One shared slot is free for a fetch while the read holds its own.
	release, err := hs.h.srv.slots.acquire(t.Context(), "carol", time.Second, make(chan struct{}))
	if err != nil {
		t.Errorf("a fetch could not take a slot while a read ran: %v", err)
	} else {
		release()
	}
	close(slow.release)
	if err := <-done; err != nil {
		t.Errorf("the first read: %v", err)
	}
}

// The command that is held is the one that lists the refs: a read of one ref by its name asks for-each-ref too, with more of it.
func TestOneCallerHasAShareOfTheReads(t *testing.T) {
	slow := &slowRunner{marker: "--format=%(refname)", release: make(chan struct{}), started: make(chan struct{})}
	hs := newHistory(t, func(c *Config) {
		c.Limits.Browse.MaxConcurrent = 4
		c.Limits.Browse.MaxPerCaller = 1
		c.Limits.Browse.QueueWait = 50 * time.Millisecond
	})
	hs.standard()
	slow.inner = hs.h.srv.storage.git.runner
	hs.h.srv.storage.git.runner = slow
	done := make(chan error, 1)
	go func() {
		_, err := hs.h.srv.Refs(context.Background(), hs.caller, gitview.RefQuery{Kind: "branch", Limit: 5, Default: "main"})
		done <- err
	}()
	<-slow.started
	if _, err := hs.h.srv.Commit(t.Context(), hs.caller, "main", ""); !errors.Is(err, gitview.ErrBusy) {
		t.Errorf("a second read of one caller: %v, want ErrBusy", err)
	}
	other := hs.caller
	other.Key = "bob"
	if _, err := hs.h.srv.Commit(t.Context(), other, "main", ""); err != nil {
		t.Errorf("a read of another caller: %v", err)
	}
	close(slow.release)
	if err := <-done; err != nil {
		t.Errorf("the first read: %v", err)
	}
}

// A Git command that runs past the time of a read is ended, and the read says it was too much; so is one that writes past its bound.
func TestAReadIsEndedAtItsTimeAndAtItsOutputBound(t *testing.T) {
	slow := &slowRunner{marker: "for-each-ref", release: make(chan struct{}), started: make(chan struct{})}
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.Timeout = 200 * time.Millisecond })
	hs.standard()
	slow.inner = hs.h.srv.storage.git.runner
	hs.h.srv.storage.git.runner = slow
	if _, err := hs.h.srv.Refs(t.Context(), hs.caller, gitview.RefQuery{Kind: "branch", Limit: 5, Default: "main"}); !errors.Is(err, gitview.ErrTooLarge) {
		t.Errorf("a read past its time: %v, want ErrTooLarge", err)
	}
	small := newHistory(t, func(c *Config) { c.Limits.Browse.MaxOutput = 100 })
	small.standard()
	if _, err := small.h.srv.Commits(t.Context(), small.caller, gitview.CommitQuery{Rev: "main", Limit: 50}); !errors.Is(err, gitview.ErrTooLarge) {
		t.Errorf("a log past its output bound: %v, want ErrTooLarge", err)
	}
}

func TestEveryGitProcessOfAReadHasTheHardenedSettings(t *testing.T) {
	hs := newHistory(t)
	hs.standard()
	before := len(hs.h.runner.processes())
	if _, err := hs.h.srv.Commit(t.Context(), hs.caller, "main", ""); err != nil {
		t.Fatal(err)
	}
	ran := hs.h.runner.processes()[before:]
	if len(ran) == 0 {
		t.Fatal("no process ran")
	}
	for _, p := range ran {
		joined := strings.Join(p.Args, " ")
		if !strings.Contains(joined, "core.hooksPath=/dev/null") || !strings.Contains(joined, "--literal-pathspecs") || !strings.Contains(strings.Join(p.Env, " "), "GIT_DIR=") ||
			!strings.Contains(strings.Join(p.Env, " "), "GIT_CONFIG_GLOBAL=/dev/null") {
			t.Errorf("a process of a read without the hardened settings: %v", p.Args)
		}
	}
	_ = strconv.Itoa
}

// A directory with more entries than the bound lists the bound and says so; a blame that asks for more lines than the bound gives the bound.
func TestADirectoryAndABlameAreCutAtTheirBounds(t *testing.T) {
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.MaxTreeEntries = 2; c.Limits.Browse.MaxBlameLines = 1 })
	hs.commit("many", map[string]string{"a": "1\n2\n3\n", "b": "b\n", "c": "c\n", "d": "d\n"})
	hs.push()
	tr, err := hs.h.srv.Tree(t.Context(), hs.caller, gitview.TreeQuery{Rev: "main"})
	if err != nil || !tr.Truncated || len(tr.Entries) != 2 {
		t.Errorf("four entries and a bound of two: %+v %v", tr, err)
	}
	b, err := hs.h.srv.Blame(t.Context(), hs.caller, gitview.BlameQuery{Rev: "main", Path: "a", From: 1, To: 3})
	if err != nil || len(b.Lines) != 1 || b.To != 1 || b.Total != 3 {
		t.Errorf("three lines asked and a bound of one: %+v %v", b, err)
	}
}

// A read waits for a slot of the whole server as well as its own: with every shared slot taken (by fetches and pushes) a read is told
// the server is busy, so reads and transfers draw from the one pool.
func TestAReadNeedsASharedSlotToo(t *testing.T) {
	hs := newHistory(t, func(c *Config) {
		c.Limits.MaxConcurrent = 1
		c.Limits.MaxPerCaller = 1
		c.Limits.Browse.QueueWait = 50 * time.Millisecond
	})
	hs.standard()
	release, err := hs.h.srv.slots.acquire(t.Context(), "fetcher", time.Second, make(chan struct{}))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = hs.h.srv.Commit(t.Context(), hs.caller, "main", ""); !errors.Is(err, gitview.ErrBusy) {
		t.Errorf("a read with every shared slot taken: %v, want ErrBusy", err)
	}
	release()
	if _, err = hs.h.srv.Commit(t.Context(), hs.caller, "main", ""); err != nil {
		t.Errorf("a read once a slot is free: %v", err)
	}
}

func TestAFileIsReadAsItIsUpToTheBoundOfADownload(t *testing.T) {
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.MaxRaw = 10 })
	_, _, third := hs.standard()
	got, err := hs.h.srv.Raw(t.Context(), hs.caller, third, "logo.bin")
	if err != nil || string(got) != "\x00\x01\x02binary" {
		t.Errorf("a binary file: %q %v", got, err)
	}
	for path, want := range map[string]error{"src/a.go": gitview.ErrTooLarge, "src": gitview.ErrInvalid, "nothing": gitview.ErrNotFound, "": gitview.ErrInvalid} {
		if _, err = hs.h.srv.Raw(t.Context(), hs.caller, "main", path); !errors.Is(err, want) {
			t.Errorf("%q: %v, want %v", path, err, want)
		}
	}
}

// What a pattern covers is counted by the full name of each ref, and the first are named with the commit they end at: for a tag with a
// message of its own, the commit it points to.
func TestTheRefsAPatternCoversAreCountedAndTheFirstNamed(t *testing.T) {
	a, b, c := strings.Repeat("a", 40), strings.Repeat("b", 40), strings.Repeat("c", 40)
	lines := "refs/heads/live " + a + " \nrefs/heads/main " + b + " \nrefs/tags/v1 " + c + " " + a + "\nrefs/tags/v2 " + b + " \n"
	got := gitview.Cover(namesIn(lines), func(ref string) bool { return ref != "refs/heads/main" }, 2)
	want := gitview.CoveredRefs{Branches: 1, AllBranches: 2, Tags: 2, First: []gitview.RefAt{{Ref: "refs/heads/live", Commit: a}, {Ref: "refs/tags/v1", Commit: a}}}
	if fmt.Sprintf("%+v", got) != fmt.Sprintf("%+v", want) {
		t.Errorf("%+v, want %+v", got, want)
	}
}
