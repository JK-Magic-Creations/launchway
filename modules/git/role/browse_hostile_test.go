package role

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// separators are every byte the records of a read were once told apart by, and the ones a record could be forged with.
const separators = "\x01\x1e\x1f\x1e\x1f"

// forged is a subject that, in the old formats, ended a record and began another that named a commit nobody made.
func forged(fake string) string {
	return "innocent" + separators + fake + "\x1f" + "Mallory" + "\x1f" + "2020-01-01T00:00:00Z" + "\x1f" + "Mallory" + "\x1f" + "2020-01-01T00:00:00Z" + "\x1f\x1f" + "forged" + "\x1e"
}

const fakeID = "0123456789abcdef0123456789abcdef01234567"

func TestASubjectWithEveryRecordSeparatorForgesNoCommit(t *testing.T) {
	hs := newHistory(t)
	hs.commit("first", map[string]string{"a": "1"})
	subject := forged(fakeID)
	hs.commit(subject, map[string]string{"a": "2"})
	hs.git("commit", "--quiet", "--allow-empty", "-m", "third", "--author=Eve"+separators+" <eve@example.invalid>")
	hs.push()
	page, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: "main", Limit: 50})
	if err != nil || len(page.Items) != 3 {
		t.Fatalf("the log has %d commits, want 3: %v", len(page.Items), err)
	}
	for _, c := range page.Items {
		if c.ID == fakeID || c.Author == "Mallory" {
			t.Errorf("a forged commit in the log: %+v", c)
		}
	}
	if page.Items[1].Subject != strings.Join(strings.Fields(subject), " ") && page.Items[1].Subject == "" {
		t.Errorf("the subject was lost: %q", page.Items[1].Subject)
	}
	cmp, err := hs.h.srv.Compare(t.Context(), hs.caller, gitview.CompareQuery{Base: page.Items[2].ID, Head: "main"})
	if err != nil || len(cmp.Commits) != 2 {
		t.Errorf("the comparison has %d commits, want 2: %v", len(cmp.Commits), err)
	}
	one, err := hs.h.srv.Commit(t.Context(), hs.caller, page.Items[1].ID, "")
	if err != nil || one.ID != page.Items[1].ID || one.Author != "Ann" {
		t.Errorf("the commit: %+v %v", one, err)
	}
}

func TestATagMessageWithEverySeparatorForgesNoRef(t *testing.T) {
	hs := newHistory(t)
	hs.commit("first", map[string]string{"a": "1"})
	hs.git("tag", "-a", "v1", "-m", "release"+separators+"refs/tags/evil"+separators+fakeID)
	hs.git("tag", "v2")
	hs.push()
	page, err := hs.h.srv.Refs(t.Context(), hs.caller, gitview.RefQuery{Kind: "tag", Limit: 10})
	if err != nil || len(page.Items) != 2 {
		t.Fatalf("the tags: %+v %v", page, err)
	}
	for _, r := range page.Items {
		if r.Name == "evil" || r.Tip.ID == fakeID {
			t.Errorf("a forged tag: %+v", r)
		}
	}
}

func TestTheLastCommitOfAFileCannotBeForgedBySeparatorsInASubject(t *testing.T) {
	hs := newHistory(t)
	hs.commit("first", map[string]string{"old.txt": "1"})
	made := hs.commit("\x01"+fakeID+separators+":100644 100644 aaaa bbbb M new.txt", map[string]string{"new.txt": "2"})
	hs.push()
	tree, err := hs.h.srv.Tree(t.Context(), hs.caller, gitview.TreeQuery{Rev: "main", WithLast: true})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range tree.Entries {
		if e.Name == "new.txt" && (e.Last == nil || e.Last.ID != made) {
			t.Errorf("the last commit of new.txt: %+v, want %s", e.Last, made)
		}
		if e.Last != nil && e.Last.ID == fakeID {
			t.Errorf("a forged last commit on %s", e.Name)
		}
	}
}

func TestAHugeSubjectIsCutWhereverACommitIsShown(t *testing.T) {
	hs := newHistory(t)
	hs.write(map[string]string{"a": "1"})
	file := filepath.Join(t.TempDir(), "msg")
	if err := os.WriteFile(file, []byte(strings.Repeat("s", 200<<10)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	hs.git("add", "-A")
	hs.git("commit", "--quiet", "-F", file)
	hs.git("tag", "-a", "v1", "-F", file)
	hs.push()
	type shown struct{ where, text string }
	var checks []shown
	page, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: "main", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	checks = append(checks, shown{"log", page.Items[0].Subject})
	tree, err := hs.h.srv.Tree(t.Context(), hs.caller, gitview.TreeQuery{Rev: "main", WithLast: true})
	if err != nil || len(tree.Entries) != 1 || tree.Entries[0].Last == nil {
		t.Fatalf("the tree: %+v %v", tree, err)
	}
	checks = append(checks, shown{"tree", tree.Entries[0].Last.Subject})
	tags, err := hs.h.srv.Refs(t.Context(), hs.caller, gitview.RefQuery{Kind: "tag", Limit: 5})
	if err != nil || len(tags.Items) != 1 {
		t.Fatalf("the tags: %+v %v", tags, err)
	}
	checks = append(checks, shown{"tag", tags.Items[0].Tip.Subject}, shown{"tag message", tags.Items[0].TagMessage})
	blame, err := hs.h.srv.Blame(t.Context(), hs.caller, gitview.BlameQuery{Rev: "main", Path: "a"})
	if err != nil {
		t.Fatal(err)
	}
	checks = append(checks, shown{"blame", blame.Commits[0].Subject})
	for _, c := range checks {
		if len(c.text) == 0 || len(c.text) > maxText {
			t.Errorf("the subject in the %s is %d bytes, want 1 to %d", c.where, len(c.text), maxText)
		}
	}
}

func TestAnAnswerOverTheBoundIsRefusedAndATreeDropsItsLastCommits(t *testing.T) {
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.MaxAnswer = 1500 })
	files := map[string]string{}
	for _, n := range []string{"a", "b", "c", "d", "e", "f", "g", "h"} {
		files[n+".txt"] = n
	}
	hs.commit("first", files)
	for range 12 {
		hs.git("commit", "--quiet", "--allow-empty", "-m", strings.Repeat("long subject ", 20))
	}
	hs.push()
	if _, err := hs.h.srv.Commits(t.Context(), hs.caller, gitview.CommitQuery{Rev: "main", Limit: 12}); !errors.Is(err, gitview.ErrTooLarge) {
		t.Errorf("a page over the answer bound: %v, want ErrTooLarge", err)
	}
	plain, err := hs.h.srv.Tree(t.Context(), hs.caller, gitview.TreeQuery{Rev: "main"})
	if err != nil {
		t.Fatal(err)
	}
	size, err := json.Marshal(plain)
	if err != nil {
		t.Fatal(err)
	}
	hs.h.srv.limits.Browse.MaxAnswer = int64(len(size)) + 50
	out, err := hs.h.srv.Tree(t.Context(), hs.caller, gitview.TreeQuery{Rev: "main", WithLast: true})
	if err != nil || !out.LastBounded {
		t.Fatalf("a tree whose last commits do not fit: %+v %v", out, err)
	}
	for _, e := range out.Entries {
		if e.Last != nil {
			t.Errorf("%s kept its last commit past the bound", e.Name)
		}
	}
}

func TestACommitNoRefReachesIsNotReadableByItsIDAndAPrefixIsNoRev(t *testing.T) {
	hs := newHistory(t)
	_, _, third := hs.standard()
	hs.git("checkout", "--quiet", "feature")
	secret := hs.git("rev-parse", "HEAD")
	hs.git("checkout", "--quiet", "main")
	if _, err := hs.h.srv.Commit(t.Context(), hs.caller, secret, ""); err != nil {
		t.Fatalf("a commit of a branch: %v", err)
	}
	hs.git("branch", "-D", "feature")
	hs.push()
	hs.h.srv.lasts = newLastCache() // the short memory of the answers that were yes
	if _, err := hs.h.srv.Commit(t.Context(), hs.caller, secret, ""); !errors.Is(err, gitview.ErrNotFound) {
		t.Errorf("a commit that no ref reaches: %v, want not found", err)
	}
	if _, err := hs.h.srv.Commit(t.Context(), hs.caller, third[:10], ""); !errors.Is(err, gitview.ErrNotFound) {
		t.Errorf("an abbreviated id: %v, want not found", err)
	}
	if _, err := hs.h.srv.Commit(t.Context(), hs.caller, third, ""); err != nil {
		t.Errorf("a whole id of a commit of main: %v", err)
	}
	if _, err := hs.h.srv.Tree(t.Context(), hs.caller, gitview.TreeQuery{Rev: secret}); !errors.Is(err, gitview.ErrNotFound) {
		t.Errorf("a tree of a commit that no ref reaches: %v, want not found", err)
	}
}

func TestAWholeReadHasOneDeadline(t *testing.T) {
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.Total = time.Nanosecond })
	hs.standard()
	if _, err := hs.h.srv.Commit(t.Context(), hs.caller, "main", ""); err == nil {
		t.Error("a read past its total time succeeded")
	}
}

func TestOneOrganizationHasAShareOfTheReads(t *testing.T) {
	slow := &slowRunner{marker: "for-each-ref", release: make(chan struct{}), started: make(chan struct{})}
	hs := newHistory(t, func(c *Config) {
		c.Limits.Browse.MaxConcurrent = 4
		c.Limits.Browse.MaxPerOrg = 1
		c.Limits.Browse.QueueWait = 50 * time.Millisecond
	})
	hs.standard()
	slow.inner = hs.h.srv.storage.git.runner
	hs.h.srv.storage.git.runner = slow
	done := make(chan error, 1)
	go func() {
		_, err := hs.h.srv.Refs(t.Context(), hs.caller, gitview.RefQuery{Kind: "branch", Limit: 5, Default: "main"})
		done <- err
	}()
	<-slow.started
	other := hs.caller
	other.Key = "bob"
	if _, err := hs.h.srv.Commit(t.Context(), other, "main", ""); !errors.Is(err, gitview.ErrBusy) {
		t.Errorf("a second caller of an Organization at its share: %v, want ErrBusy", err)
	}
	close(slow.release)
	if err := <-done; err != nil {
		t.Errorf("the first read: %v", err)
	}
}

func TestReadsWaitingAreBounded(t *testing.T) {
	hs := newHistory(t, func(c *Config) { c.Limits.Browse.MaxPending = 1 })
	hs.standard()
	leave, err := hs.h.srv.reads.admit()
	if err != nil {
		t.Fatal(err)
	}
	defer leave()
	if _, err := hs.h.srv.Commit(t.Context(), hs.caller, "main", ""); !errors.Is(err, gitview.ErrBusy) {
		t.Errorf("a read when as many wait as may: %v, want ErrBusy", err)
	}
}

func TestACraftedAuthorTimeIsNoErrorInBlame(t *testing.T) {
	hs := newHistory(t)
	hs.write(map[string]string{"a": "1\n"})
	hs.git("add", "-A")
	hs.git("commit", "--quiet", "-m", "far", "--date=99999999999 +0000")
	hs.push()
	b, err := hs.h.srv.Blame(t.Context(), hs.caller, gitview.BlameQuery{Rev: "main", Path: "a"})
	if err != nil || len(b.Commits) != 1 {
		t.Fatalf("the blame: %+v %v", b, err)
	}
	if _, err := json.Marshal(b); err != nil {
		t.Errorf("the answer cannot be written: %v", err)
	}
}

// A commit that was reached by a ref a moment ago, and that a push then scrubbed out of every ref, is not readable by its id after that
// push: what the reads remember of a repository is dropped when a push to it ends.
func TestAPushThatScrubsACommitMakesItUnreadableByItsIDAtOnce(t *testing.T) {
	h := newHarness(t)
	org, repo := newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice")})
	alice := h.client("alice")
	work := alice.workdir(h.url(org, repo))
	alice.commit(work, "a", "one", "one")
	alice.must(work, "push", "--quiet", "origin", "main")
	alice.must(work, "checkout", "--quiet", "-b", "secret")
	secret := alice.commit(work, "key", "hunter2", "a secret")
	alice.must(work, "push", "--quiet", "origin", "secret")
	caller := gitview.Caller{Key: "ann", Organization: org, Repository: repo}
	if _, err := h.srv.Commit(t.Context(), caller, secret, ""); err != nil {
		t.Fatalf("a commit of a branch: %v", err)
	}
	alice.must(work, "push", "--quiet", "origin", ":secret")
	if _, err := h.srv.Commit(t.Context(), caller, secret, ""); !errors.Is(err, gitview.ErrNotFound) {
		t.Errorf("a commit the last push scrubbed out of every ref: %v, want not found", err)
	}
}

func TestForgettingARepositoryDropsOnlyItsOwnEntries(t *testing.T) {
	c := newLastCache()
	now := time.Now()
	a, b := lastKey{repo: "a", commit: "1"}, lastKey{repo: "b", commit: "1"}
	for _, k := range []lastKey{a, b} {
		c.reachedPut(k, now)
		c.put(k, lastVal{found: map[string]gitview.CommitSummary{"x": {ID: "1"}}})
	}
	c.forgetRepo("a")
	if c.reachedAt(a, now) {
		t.Error("a forgotten repository's commit is still known to be reached")
	}
	if _, ok := c.get(a); ok {
		t.Error("a forgotten repository's last commits are still kept")
	}
	if !c.reachedAt(b, now) {
		t.Error("another repository's entry was dropped")
	}
	if _, ok := c.get(b); !ok || c.bytes != (lastVal{found: map[string]gitview.CommitSummary{"x": {ID: "1"}}}).size() {
		t.Errorf("another repository's last commits, or the bytes held: %v", c.bytes)
	}
}
