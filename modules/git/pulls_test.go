package git_test

import (
	"fmt"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

const (
	tipSource = "0123456789abcdef0123456789abcdef01234567"
	tipTarget = "89abcdef0123456789abcdef0123456789abcdef"
)

// pullWorld is a server with a repository named payments whose Browser says the branch topic is two commits ahead of trunk.
func pullWorld(t *testing.T) (*serverWorld, *fakeBrowser) {
	t.Helper()
	w, fb := browseWorld(t)
	fb.compare = gitview.Compare{Base: tipTarget, Head: tipSource, MergeBase: tipTarget, Ahead: 2}
	return w, fb
}

func openPull(t *testing.T, w *serverWorld, body string) answer {
	t.Helper()
	return w.call(t, "POST", "/repositories/payments/pulls", body, "Idempotency-Key", key())
}

const opening = `{"title":"Add the retry budget","body":"Secret plans: acme-launch-code","source_branch":"topic","target_branch":"trunk"}`

func TestAPullRequestIsOpenedAtTheCommitsOfItsBranchesAndReadBack(t *testing.T) {
	w, fb := pullWorld(t)
	made := openPull(t, w, opening)
	expect(t, "open", made, 201, "number", "1", "state", "open", "draft", "false", "head", tipSource, "base", tipTarget, "merge_base", tipTarget,
		"revisions", "1", "author_kind", "person", "body", "Secret plans: acme-launch-code")
	if fb.lastCmp.Base != "refs/heads/trunk" || fb.lastCmp.Head != "refs/heads/topic" {
		t.Errorf("the branches were read as %+v", fb.lastCmp)
	}
	got := w.call(t, "GET", "/repositories/payments/pulls/1", "")
	expect(t, "get", got, 200, "title", "Add the retry budget", "body", "Secret plans: acme-launch-code")
	if got.etag == "" || got.etag != made.etag {
		t.Errorf("etags: %q %q", got.etag, made.etag)
	}
	revs := w.call(t, "GET", "/repositories/payments/pulls/1/revisions", "")
	expect(t, "revisions", revs, 200)
	if list := items(t, revs); len(list) != 1 {
		t.Errorf("revisions: %+v", revs)
	}
	// What the ledger holds: kinds and branch names and numbers, never the title or the description.
	for _, e := range w.rec.Entries() {
		if e.Kind != git.KindPullOpened {
			continue
		}
		if text := string(e.Facts); strings.Contains(text, "retry budget") || strings.Contains(text, "acme-launch-code") {
			t.Errorf("the entry holds what a customer wrote: %v", e.Facts)
		}
	}
}

func TestAPullRequestWithNothingToMergeOrAnOpenTwinIsRefused(t *testing.T) {
	w, fb := pullWorld(t)
	for name, body := range map[string]string{
		"no title":     `{"title":" ","source_branch":"topic","target_branch":"trunk"}`,
		"same branch":  `{"title":"x","source_branch":"trunk","target_branch":"trunk"}`,
		"bad branch":   `{"title":"x","source_branch":"a b","target_branch":"trunk"}`,
		"missing body": `{"title":"x"}`,
	} {
		if a := openPull(t, w, body); a.status != 422 && a.status != 400 {
			t.Errorf("%s: %d %v", name, a.status, a.body)
		}
	}
	fb.compare.Ahead = 0
	expect(t, "nothing to merge", openPull(t, w, opening), 422, "detail~", "nothing to merge")
	fb.compare.Ahead = 2
	expect(t, "first", openPull(t, w, opening), 201)
	expect(t, "a twin", openPull(t, w, opening), 409, "detail~", "#1")
	fb.err = gitview.Missing("no such branch")
	expect(t, "a branch that is not there", openPull(t, w, `{"title":"y","source_branch":"nope","target_branch":"trunk"}`), 404)
}

func TestAListIsNewestFirstPagedAndNarrowedWithoutShowingDescriptions(t *testing.T) {
	w, _ := pullWorld(t)
	for i, branch := range []string{"a", "b", "c"} {
		expect(t, "open "+branch, openPull(t, w, fmt.Sprintf(`{"title":"Fix %s thing","body":"text %d","source_branch":%q,"target_branch":"trunk"}`, strings.ToUpper(branch), i, branch)), 201)
	}
	first := w.call(t, "GET", "/repositories/payments/pulls?limit=2", "")
	expect(t, "first page", first, 200)
	list := items(t, first)
	if len(list) != 2 || first.body["next_cursor"] == nil {
		t.Fatalf("the page: %+v", first)
	}
	top, ok := list[0].(map[string]any)
	if !ok {
		t.Fatalf("an item: %+v", list[0])
	}
	if top["number"] != float64(3) || top["body"] != "" {
		t.Errorf("newest first, no description: %+v", top)
	}
	second := w.call(t, "GET", "/repositories/payments/pulls?limit=2&cursor="+fmt.Sprint(first.body["next_cursor"]), "")
	if l := items(t, second); len(l) != 1 || second.body["next_cursor"] != nil {
		t.Errorf("second page: %+v", second)
	}
	for q, want := range map[string]int{"?q=fix%20b": 1, "?q=FIX": 3, "?state=closed": 0, "?source_branch=a": 1, "?target_branch=trunk": 3, "?q=%25": 0, "?author=0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60": 3, "?author=0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4aff": 0} {
		a := w.call(t, "GET", "/repositories/payments/pulls"+q, "")
		if l := items(t, a); len(l) != want {
			t.Errorf("%s: %d pull requests, want %d", q, len(l), want)
		}
	}
	for _, bad := range []string{"?state=weird", "?author=nobody", "?cursor=zzz"} {
		if a := w.call(t, "GET", "/repositories/payments/pulls"+bad, ""); a.status != 422 && a.status != 400 {
			t.Errorf("%s: %d", bad, a.status)
		}
	}
	expect(t, "no such pull", w.call(t, "GET", "/repositories/payments/pulls/99", ""), 404)
	expect(t, "not a number", w.call(t, "GET", "/repositories/payments/pulls/0", ""), 400)
}

func TestAPullRequestIsEditedAndMarkedReadyAndBackToDraft(t *testing.T) {
	w, _ := pullWorld(t)
	made := openPull(t, w, `{"title":"WIP thing","body":"first","source_branch":"topic","target_branch":"trunk","draft":true}`)
	expect(t, "open", made, 201, "draft", "true")
	edit := func(body, etag string) answer {
		return w.call(t, "PATCH", "/repositories/payments/pulls/1", body, "Idempotency-Key", key(), "If-Match", etag)
	}
	a := edit(`{"title":"Real thing","body":"second","draft":false}`, made.etag)
	expect(t, "edit", a, 200, "title", "Real thing", "body", "second", "draft", "false")
	expect(t, "a stale version", edit(`{"title":"x"}`, made.etag), 412)
	same := edit(`{"title":"Real thing"}`, a.etag)
	expect(t, "no change", same, 200)
	if same.etag != a.etag {
		t.Error("a change to what it has bumped the version")
	}
	expect(t, "back to draft", edit(`{"draft":true}`, a.etag), 200, "draft", "true")
	expect(t, "no title", edit(`{"title":" "}`, "*"), 422)
	got := w.call(t, "GET", "/repositories/payments/pulls/1", "")
	expect(t, "read", got, 200, "title", "Real thing", "body", "second", "draft", "true")
	want := []entry.Kind{git.KindPullOpened, git.KindPullEdited, git.KindPullReady, git.KindPullDrafted}
	var have []entry.Kind
	for _, k := range w.kinds() {
		for _, n := range want {
			if k == n {
				have = append(have, k)
			}
		}
	}
	if fmt.Sprint(have) != fmt.Sprint(want) {
		t.Errorf("entries %v, want %v", have, want)
	}
}

func TestAPullRequestIsClosedAndReopenedAndAClosedOneIsNotEdited(t *testing.T) {
	w, _ := pullWorld(t)
	made := openPull(t, w, opening)
	closed := w.call(t, "POST", "/repositories/payments/pulls/1/close", `{}`, "Idempotency-Key", key(), "If-Match", made.etag)
	expect(t, "close", closed, 200, "state", "closed")
	expect(t, "close twice", w.call(t, "POST", "/repositories/payments/pulls/1/close", `{}`, "Idempotency-Key", key(), "If-Match", closed.etag), 409, "detail~", "already closed")
	expect(t, "edit closed", w.call(t, "PATCH", "/repositories/payments/pulls/1", `{"title":"x"}`, "Idempotency-Key", key(), "If-Match", closed.etag), 409)
	reopened := w.call(t, "POST", "/repositories/payments/pulls/1/reopen", `{}`, "Idempotency-Key", key(), "If-Match", closed.etag)
	expect(t, "reopen", reopened, 200, "state", "open")
	expect(t, "reopen an open one", w.call(t, "POST", "/repositories/payments/pulls/1/reopen", `{}`, "Idempotency-Key", key(), "If-Match", reopened.etag), 409)
	expect(t, "a closed twin may be opened again", openPull(t, w, opening), 409)
	expect(t, "an unknown number", w.call(t, "POST", "/repositories/payments/pulls/9/close", `{}`, "Idempotency-Key", key(), "If-Match", "*"), 404)
	closedList := w.call(t, "GET", "/repositories/payments/pulls?state=open", "")
	if len(items(t, closedList)) != 1 {
		t.Errorf("%+v", closedList)
	}
}

func TestPullRequestsOfOneOrganizationAreNotSeenByAnother(t *testing.T) {
	w, _ := pullWorld(t)
	expect(t, "open", openPull(t, w, opening), 201)
	if other := w.callIn(t, "nobody", "GET", "/repositories/payments/pulls/1"); other.status != 404 {
		t.Errorf("another Organization: %d", other.status)
	}
}
