package git_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/pulls"
)

// pullServer is a server with a repository named payments, a Browser that says branch topic is two commits ahead of trunk, and the way to
// record a push to the repository beside the API's own requests.
type pullServer struct {
	w     *serverWorld
	fb    *fakeBrowser
	h     *git.Hosting
	repo  uuid.UUID
	units worktest.Units
	rec   *recordtest.MemoryRecorder
}

func newPullServer(t *testing.T) pullServer {
	t.Helper()
	var h *git.Hosting
	fb := &fakeBrowser{compare: gitview.Compare{Base: tipTarget, Head: tipSource, MergeBase: tipTarget, Ahead: 2}, tips: tipsOf("topic", "a")}
	w := newServerWorldWith(t, git.WithHostingTaken(git.Module{}, fb, &h))
	made := w.call(t, "POST", "/repositories", `{"name":"payments","default_branch":"trunk"}`, "Idempotency-Key", key())
	expect(t, "create", made, 201)
	repo, err := uuid.Parse(fmt.Sprint(made.body["id"]))
	if err != nil {
		t.Fatal(err)
	}
	rec := recordtest.Memory()
	if err = rec.Registry().Declare(git.Name, git.Module{}.Manifest().Records...); err != nil {
		t.Fatal(err)
	}
	return pullServer{w: w, fb: fb, h: h, repo: repo, units: worktest.Units{Module: git.Name, Recorder: rec, Checker: w.units}, rec: rec}
}

// push records that a push moved a branch of the repository from one commit to another.
func (p pullServer) push(t *testing.T, branch, from, to string) {
	t.Helper()
	by := actortest.User(t.Context(), ann, uuid.New())
	if err := p.units.Do(by, p.w.scope, false, func(ctx context.Context, u *work.Unit) error {
		return p.h.RecordTransport(ctx, u, p.repo, map[string][2]string{"refs/heads/" + branch: {from, to}})
	}); err != nil {
		t.Fatal(err)
	}
}

// open opens the pull request of the opening in the tests, topic into trunk.
func (p pullServer) close(t *testing.T, number int) {
	t.Helper()
	expect(t, "close", p.w.call(t, "POST", fmt.Sprintf("/repositories/payments/pulls/%d/close", number), "", "If-Match", "*", "Idempotency-Key", key()), 200, "state", "closed")
}

// reopen answers the reopening of the pull request with the number.
func (p pullServer) reopen(t *testing.T, number int) answer {
	t.Helper()
	return p.w.call(t, "POST", fmt.Sprintf("/repositories/payments/pulls/%d/reopen", number), "", "If-Match", "*", "Idempotency-Key", key())
}

func (p pullServer) open(t *testing.T) {
	t.Helper()
	expect(t, "open", openPull(t, p.w, opening), 201)
}

// The revisions of a pull request are listed a page at a time, oldest first, and a cursor that is not one of this list is refused.
func TestTheRevisionsOfAPullRequestArePagedAndACursorOfAnotherListIsRefused(t *testing.T) {
	p := newPullServer(t)
	p.open(t)
	tip := tipSource
	for _, to := range []string{hex("a"), hex("b"), hex("c")} {
		p.push(t, "topic", tip, to)
		tip = to
	}
	first := p.w.call(t, "GET", "/repositories/payments/pulls/1/revisions?limit=3", "")
	expect(t, "first page", first, 200)
	if got := items(t, first); len(got) != 3 || first.body["next_cursor"] == nil || object(t, got[0])["seq"] != float64(1) || object(t, got[2])["head"] != hex("b") {
		t.Fatalf("the first page: %+v", first)
	}
	second := p.w.call(t, "GET", "/repositories/payments/pulls/1/revisions?limit=3&cursor="+fmt.Sprint(first.body["next_cursor"]), "")
	expect(t, "second page", second, 200)
	if got := items(t, second); len(got) != 1 || second.body["next_cursor"] != nil || !flag(object(t, got[0])["pending"]) {
		t.Errorf("the second page: %+v", second)
	}
	// A cursor made by another list holds a name where a number is wanted.
	p.w.call(t, "POST", "/repositories", `{"name":"ledger"}`, "Idempotency-Key", key())
	other := p.w.call(t, "GET", "/repositories?limit=1", "")
	for _, c := range []string{"zzz", fmt.Sprint(other.body["next_cursor"])} {
		if a := p.w.call(t, "GET", "/repositories/payments/pulls/1/revisions?cursor="+c, ""); a.status != 400 && a.status != 422 {
			t.Errorf("a cursor %q: %d %v", c, a.status, a.body)
		}
	}
	expect(t, "a pull request that is not there", p.w.call(t, "GET", "/repositories/payments/pulls/9/revisions", ""), 404)
	expect(t, "not a number", p.w.call(t, "GET", "/repositories/payments/pulls/x/revisions", ""), 400)
}

// Two revisions are compared by their heads, the latest and the one before it unless the caller names others; what cannot be compared is
// answered in words: a pull request with one revision has nothing to compare, a number must be a revision's, and a revision is there or not.
func TestTwoRevisionsOfAPullRequestAreComparedByTheirHeads(t *testing.T) {
	p := newPullServer(t)
	p.open(t)
	expect(t, "one revision", p.w.call(t, "GET", "/repositories/payments/pulls/1/compare", ""), 422, "detail~", "one revision")
	expect(t, "from none", p.w.call(t, "GET", "/repositories/payments/pulls/1/compare?to=1", ""), 422, "detail~", "no revision before")
	p.push(t, "topic", tipSource, hex("a"))
	p.push(t, "topic", hex("a"), hex("b"))
	p.fb.compare = gitview.Compare{Base: hex("a"), Head: hex("b"), Ahead: 1}
	got := p.w.call(t, "GET", "/repositories/payments/pulls/1/compare?path=x.go", "")
	expect(t, "the latest two", got, 200, "head", hex("b"))
	if q := p.fb.lastCmp; q.Base != hex("a") || q.Head != hex("b") || q.Path != "x.go" {
		t.Errorf("what was compared: %+v", q)
	}
	expect(t, "named revisions", p.w.call(t, "GET", "/repositories/payments/pulls/1/compare?from=1&to=3", ""), 200)
	if q := p.fb.lastCmp; q.Base != tipSource || q.Head != hex("b") {
		t.Errorf("what was compared: %+v", q)
	}
	expect(t, "to alone", p.w.call(t, "GET", "/repositories/payments/pulls/1/compare?to=2", ""), 200)
	if q := p.fb.lastCmp; q.Base != tipSource || q.Head != hex("a") {
		t.Errorf("what was compared: %+v", q)
	}
	for _, bad := range []string{"?to=x", "?from=0", "?from=-1&to=2"} {
		if a := p.w.call(t, "GET", "/repositories/payments/pulls/1/compare"+bad, ""); a.status != 400 {
			t.Errorf("%s: %d %v", bad, a.status, a.body)
		}
	}
	expect(t, "a revision that is not there", p.w.call(t, "GET", "/repositories/payments/pulls/1/compare?from=1&to=9", ""), 404, "detail~", "no such revision")
	expect(t, "an older one that is not there", p.w.call(t, "GET", "/repositories/payments/pulls/1/compare?from=7&to=3", ""), 404)
	p.fb.err = gitview.ErrNotReady
	if a := p.w.call(t, "GET", "/repositories/payments/pulls/1/compare", ""); a.status < 500 {
		t.Errorf("a storage that cannot be read: %d", a.status)
	}
}

// The patch of one file is read at the commits of the pull request: the file must be named, and one that did not change has no patch.
func TestThePatchOfOneFileOfAPullRequest(t *testing.T) {
	p := newPullServer(t)
	p.open(t)
	p.fb.compare.Patch = &gitview.Patch{Path: "a.go", Text: "@@ -1 +1 @@\n-a\n+b\n"}
	expect(t, "the patch", p.w.call(t, "GET", "/repositories/payments/pulls/1/diff?path=a.go", ""), 200, "path", "a.go", "text~", "+b")
	if q := p.fb.lastCmp; q.Base != tipTarget || q.Head != tipSource || q.Path != "a.go" {
		t.Errorf("what was read: %+v", q)
	}
	expect(t, "no path", p.w.call(t, "GET", "/repositories/payments/pulls/1/diff", ""), 400)
	p.fb.compare.Patch = nil
	expect(t, "a file that did not change", p.w.call(t, "GET", "/repositories/payments/pulls/1/diff?path=b.go", ""), 404, "detail~", "did not change")
	expect(t, "no such pull request", p.w.call(t, "GET", "/repositories/payments/pulls/4/diff?path=b.go", ""), 404)
}

// The owners file is read at the base commit. A file that cannot be read, is not plain text, or is cut makes the answer incomplete and says why,
// and one that is not there is a repository with no owners.
func TestTheOwnersAnswerSaysWhenTheOwnersFileCannotBeRelied(t *testing.T) {
	p := newPullServer(t)
	p.fb.compare.Files = []gitview.FileChange{{Path: "a.go", Status: "M", Additions: 1}}
	p.open(t)
	p.fb.blobErr = gitview.Missing("no such file")
	owners := func() map[string]any {
		a := p.w.call(t, "GET", "/repositories/payments/pulls/1/files", "")
		expect(t, "files", a, 200)
		return objectOf(a.body["owners"])
	}
	if o := owners(); !flag(o["complete"]) || flag(o["present"]) {
		t.Errorf("no owners file: %v", o)
	}
	for name, c := range map[string]struct {
		blob gitview.Blob
		err  error
		say  string
	}{
		"a read that fails": {err: gitview.ErrNotReady, say: "could not be read"},
		"a binary file":     {blob: gitview.Blob{Kind: "file", Binary: true, Encoding: "base64"}, say: "not a plain text"},
		"a cut file":        {blob: gitview.Blob{Kind: "file", Truncated: true, Encoding: "utf8", Content: "a.go @ann"}, say: "not a plain text"},
		"a link":            {blob: gitview.Blob{Kind: "symlink", Encoding: "utf8"}, say: "not a plain text"},
	} {
		p.fb.blob, p.fb.blobErr = c.blob, c.err
		if o := owners(); flag(o["complete"]) || !strings.Contains(fmt.Sprint(o["reason"]), c.say) {
			t.Errorf("%s: %v", name, o)
		}
	}
	p.fb.blobErr = nil
	p.fb.blob = gitview.Blob{Kind: "file", Encoding: "utf8", Content: "a.go @ann\n"}
	p.fb.compare.FilesCut = true
	if o := owners(); flag(o["complete"]) || !strings.Contains(fmt.Sprint(o["reason"]), "more files") {
		t.Errorf("a list of files that was cut: %v", o)
	}
}

// A pull request is not opened, edited or reopened in an archived repository, as no other change to one is made there, while it can still
// be read and closed: the refusal says why.
func TestAnArchivedRepositoryRefusesToOpenEditAndReopenButNotToReadAndClose(t *testing.T) {
	p := newPullServer(t)
	p.open(t)
	expect(t, "a second", openPull(t, p.w, `{"title":"Second","source_branch":"a","target_branch":"trunk"}`), 201, "number", "2")
	p.close(t, 2)
	repo := p.w.call(t, "GET", "/repositories/payments", "")
	expect(t, "archive", p.w.call(t, "PATCH", "/repositories/payments", `{"archived":true}`, "If-Match", repo.etag, "Idempotency-Key", key()), 200, "archived", "true")
	expect(t, "open", openPull(t, p.w, `{"title":"Third","source_branch":"a","target_branch":"trunk"}`), 409, "detail~", "archived")
	expect(t, "edit", p.w.call(t, "PATCH", "/repositories/payments/pulls/1", `{"title":"New"}`, "If-Match", "*", "Idempotency-Key", key()), 409, "detail~", "archived")
	expect(t, "reopen", p.reopen(t, 2), 409, "detail~", "archived")
	expect(t, "read", p.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "title", "Add the retry budget")
	expect(t, "list", p.w.call(t, "GET", "/repositories/payments/pulls", ""), 200)
	p.close(t, 1)
	// Out of the archive, the same changes are made.
	repo = p.w.call(t, "GET", "/repositories/payments", "")
	expect(t, "unarchive", p.w.call(t, "PATCH", "/repositories/payments", `{"archived":false}`, "If-Match", repo.etag, "Idempotency-Key", key()), 200, "archived", "false")
	expect(t, "reopen", p.reopen(t, 2), 200, "state", "open")
}

// Reopening reads both branches again: a pull request whose branches did not move is as it was, one whose branch moved while it was closed
// gains the revision of the move (its facts are read afterwards, as for a push), and a branch that is gone refuses the reopening in words.
func TestAReopenedPullRequestFollowsTheBranchesThatMovedWhileItWasClosed(t *testing.T) {
	p := newPullServer(t)
	p.open(t)
	p.close(t, 1)
	expect(t, "reopen as it was", p.reopen(t, 1), 200, "state", "open", "revisions", "1", "head", tipSource)
	p.close(t, 1)
	p.fb.setTip("topic", hex("a"))
	expect(t, "reopen with the source moved", p.reopen(t, 1), 200, "revisions", "2", "head", hex("a"), "base", tipTarget)
	revs := items(t, p.w.call(t, "GET", "/repositories/payments/pulls/1/revisions", ""))
	if len(revs) != 2 || !flag(object(t, revs[1])["pending"]) || object(t, revs[1])["head"] != hex("a") {
		t.Errorf("the revision of the reopening: %+v", revs)
	}
	p.close(t, 1)
	p.fb.setTip("trunk", hex("b"))
	expect(t, "reopen with the target moved", p.reopen(t, 1), 200, "revisions", "3", "base", hex("b"), "head", hex("a"))
	p.close(t, 1)
	p.fb.dropTip("topic")
	expect(t, "the source is gone", p.reopen(t, 1), 422, "detail~", "source branch \"topic\" of this pull request is gone")
	p.fb.setTip("topic", hex("a"))
	p.fb.dropTip("trunk")
	expect(t, "the target is gone", p.reopen(t, 1), 422, "detail~", "target branch \"trunk\" of this pull request is gone")
	p.fb.setTip("trunk", hex("b"))
	// A branch that moves between the two reads of the tips is not waited for.
	p.fb.mu.Lock()
	p.fb.afterTips = func(n int) {
		if n == 2 {
			p.fb.setTip("topic", hex("c"))
		}
	}
	p.fb.tipReads = 0
	p.fb.mu.Unlock()
	expect(t, "a branch that moved while reopening", p.reopen(t, 1), 409, "detail~", "Try again")
	expect(t, "tips that stay", p.reopen(t, 1), 200, "head", hex("c"), "revisions", "4")
	expect(t, "not closed", p.reopen(t, 1), 409)
	expect(t, "no such pull request", p.reopen(t, 9), 404)
}

// A description or a title is edited alone or together, and a change that changes nothing records nothing.
func TestAnEditRecordsWhichOfTheTitleAndTheDescriptionChanged(t *testing.T) {
	p := newPullServer(t)
	p.open(t)
	patch := func(body string) answer {
		return p.w.call(t, "PATCH", "/repositories/payments/pulls/1", body, "If-Match", "*", "Idempotency-Key", key())
	}
	edited := func() int { return countOf(p.w.rec, git.KindPullEdited) }
	expect(t, "title only", patch(`{"title":"Better"}`), 200, "title", "Better", "body", "Secret plans: acme-launch-code")
	expect(t, "body only", patch(`{"body":"Other words"}`), 200, "title", "Better", "body", "Other words")
	if edited() != 2 {
		t.Fatalf("%d edits recorded, want 2", edited())
	}
	expect(t, "nothing changes", patch(`{"title":"Better","body":"Other words"}`), 200, "title", "Better")
	expect(t, "an empty change", patch(`{}`), 200)
	if edited() != 2 {
		t.Errorf("a change that changes nothing recorded %d edits, want 2", edited())
	}
	expect(t, "both", patch(`{"title":"Best","body":"More"}`), 200, "title", "Best", "body", "More")
	var title, body []bool
	for _, e := range p.w.rec.Entries() {
		if e.Kind == git.KindPullEdited {
			title, body = append(title, strings.Contains(string(e.Facts), `"title":true`)), append(body, strings.Contains(string(e.Facts), `"body":true`))
		}
	}
	if fmt.Sprint(title, body) != "[true false true] [false true true]" {
		t.Errorf("which of them changed: titles %v, descriptions %v", title, body)
	}
	expect(t, "a description over the limit", patch(`{"body":"`+strings.Repeat("é", 200000)+`"}`), 422, "detail~", "more than 256 KiB")
	expect(t, "a title that hides text", patch(`{"title":"fine\u202Eevil"}`), 422, "detail~", "reorders or hides")
	expect(t, "an empty title", patch(`{"title":" "}`), 422)
}

// A branch that is not there is named, whichever of the two it is, and the words do not blame a branch that is there.
func TestTheBranchThatIsNotThereIsNamed(t *testing.T) {
	p := newPullServer(t)
	p.fb.compareErr = gitview.Missing("no such branch")
	p.fb.absent = map[string]bool{"refs/heads/trunk": true}
	expect(t, "the target", openPull(t, p.w, opening), 422, "detail~", "target_branch")
	p.fb.absent = map[string]bool{"refs/heads/topic": true}
	expect(t, "the source", openPull(t, p.w, opening), 422, "detail~", "source_branch")
	p.fb.absent = nil
	expect(t, "neither found missing", openPull(t, p.w, opening), 422, "detail~", "is not a branch of this repository")
	p.fb.compareErr = gitview.ErrNotReady
	if a := openPull(t, p.w, opening); a.status < 500 {
		t.Errorf("a repository that cannot be read: %d", a.status)
	}
}

// A change of a pull request made from a read that is out of date is refused in words, not lost: the row says the version moved.
func TestAChangeFromAnOldReadOfAPullRequestIsRefused(t *testing.T) {
	w := newMirrorWorld(t)
	id := w.pull(t, 1, "topic", "main", "open")
	read := w.row(t, 1)
	var after gitdb.GitPullRequest
	w.do(t, func(ctx context.Context, u *work.Unit) (err error) {
		after, err = git.MovePull(ctx, u, uuid.New(), read, gitEventClose)
		return err
	})
	if after.State != "closed" || after.ID != id || after.ClosedBy == nil {
		t.Fatalf("closed: %+v", after)
	}
	err := w.try(t, func(ctx context.Context, u *work.Unit) error {
		_, err := git.MovePull(ctx, u, uuid.New(), read, gitEventClose)
		return err
	})
	if !errors.Is(err, pulls.ErrConflict) {
		t.Errorf("a change from the version that was read before: %v", err)
	}
}

// followBrowser compares the branches at the commits they are at when it is asked, and moves the source branch once, right after its first
// answer, as a push that lands while a pull request is being opened does.
type followBrowser struct {
	*fakeBrowser
	once sync.Once
	move string
}

func (f *followBrowser) Compare(ctx context.Context, c gitview.Caller, q gitview.CompareQuery) (gitview.Compare, error) {
	got, err := f.fakeBrowser.Compare(ctx, c, q)
	f.mu.Lock()
	got.Base, got.Head = f.tips[q.Base], f.tips[q.Head]
	f.mu.Unlock()
	f.once.Do(func() { defer f.setTip("topic", f.move) })
	return got, err
}

// A branch that moved after the first read of an opening is read again, once, outside the lock, and the pull request is made at the tip
// the push left.
func TestAnOpenWhoseBranchMovedAfterTheFirstReadReadsAgainAndSucceeds(t *testing.T) {
	var h *git.Hosting
	fb := &followBrowser{fakeBrowser: &fakeBrowser{compare: gitview.Compare{MergeBase: tipTarget, Ahead: 1}, tips: tipsOf("topic")}, move: hex("a")}
	w := newServerWorldWith(t, git.WithHostingTaken(git.Module{}, fb, &h))
	expect(t, "create", w.call(t, "POST", "/repositories", `{"name":"payments","default_branch":"trunk"}`, "Idempotency-Key", key()), 201)
	expect(t, "opened at the tip the push left", openPull(t, w, opening), 201, "head", hex("a"), "revisions", "1")
}

// A pull request is made a draft and marked ready again by an edit, each change a move of the state machine that is recorded; one that
// asks for the state it is in changes nothing.
func TestADraftIsMadeAndMarkedReadyByAnEdit(t *testing.T) {
	p := newPullServer(t)
	p.open(t)
	patch := func(body string) answer {
		return p.w.call(t, "PATCH", "/repositories/payments/pulls/1", body, "If-Match", "*", "Idempotency-Key", key())
	}
	expect(t, "ready as it is", patch(`{"draft":false}`), 200, "draft", "false")
	expect(t, "a draft", patch(`{"draft":true}`), 200, "draft", "true")
	expect(t, "ready", patch(`{"draft":false}`), 200, "draft", "false")
	if n, m := countOf(p.w.rec, git.KindPullDrafted), countOf(p.w.rec, git.KindPullReady); n != 1 || m != 1 {
		t.Errorf("%d entries of a draft and %d of a ready, want one of each", n, m)
	}
}
