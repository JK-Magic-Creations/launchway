package git_test

import (
	"context"
	"fmt"
	"net/http"
	"runtime"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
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
		"nul title":    `{"title":"a\u0000b","source_branch":"topic","target_branch":"trunk"}`,
		"line break":   `{"title":"a\nb","source_branch":"topic","target_branch":"trunk"}`,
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
	expect(t, "a branch that is not there", openPull(t, w, `{"title":"y","source_branch":"nope","target_branch":"trunk"}`), 422, "detail~", "source_branch")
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
	if _, hasBody := top["body"]; top["number"] != float64(3) || hasBody {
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

// Two opens at once between the same branches: one wins and the other is told, with a sentence, that one is open already. After the first is
// closed another may be opened, and the first then cannot be reopened while the second is live (GIT-21).
func TestOnlyOneLivePullRequestExistsBetweenTwoBranches(t *testing.T) {
	w, _ := pullWorld(t)
	const racers = 6
	statuses := make(chan int, racers)
	var wg sync.WaitGroup
	for range racers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			statuses <- openPull(t, w, opening).status
		}()
	}
	wg.Wait()
	close(statuses)
	won, refused := 0, 0
	for s := range statuses {
		switch s {
		case 201:
			won++
		case 409:
			refused++
		default:
			t.Errorf("an open answered %d", s)
		}
	}
	if won != 1 || refused != racers-1 {
		t.Fatalf("%d opens won and %d were refused, want 1 and %d", won, refused, racers-1)
	}
	first := w.call(t, "GET", "/repositories/payments/pulls/1", "")
	closed := w.call(t, "POST", "/repositories/payments/pulls/1/close", "", "Idempotency-Key", key(), "If-Match", first.etag)
	expect(t, "close the first", closed, 200, "state", "closed")
	expect(t, "open another", openPull(t, w, opening), 201, "number", "2")
	expect(t, "reopen the first", w.call(t, "POST", "/repositories/payments/pulls/1/reopen", "", "Idempotency-Key", key(), "If-Match", closed.etag), 409, "detail~", "already open")
	expect(t, "the first stays closed", w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "state", "closed")
}

// The people of the tests that need more than one: each is known by the text of its token. The agent acts for ann.
var (
	ann   = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60")
	bob   = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61")
	cy    = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a62")
	robot = uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a70")
)

type people struct{}

func (people) Authenticate(_ context.Context, r *http.Request) (api.Principal, error) {
	switch strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ") {
	case "ann":
		return api.Principal{ID: ann, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
	case "bob":
		return api.Principal{ID: bob, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
	case "cy":
		return api.Principal{ID: cy, Kind: entry.ActorPerson, Via: entry.ViaToken}, nil
	case "robot":
		return api.Principal{ID: robot, Kind: entry.ActorAgent, Via: entry.ViaToken, OnBehalfOf: ann}, nil
	}
	return api.Principal{}, api.ErrUnauthenticated
}

// as is a request by the person whose token text is given, for the version of the pull request that person reads first when it changes one.
func (w *serverWorld) as(t *testing.T, who, method, path, body string) answer {
	t.Helper()
	headers := []string{"Authorization", "Bearer " + who, "Idempotency-Key", key()}
	if method == "PATCH" || strings.HasSuffix(path, "/close") || strings.HasSuffix(path, "/reopen") {
		read := w.call(t, "GET", path[:strings.Index(path, "/pulls/")+len("/pulls/")+1], "", "Authorization", "Bearer ann") // the version is read by someone who can read, whoever changes it
		headers = append(headers, "If-Match", read.etag)
	}
	return w.call(t, method, path, body, headers...)
}

// Who may edit, close and reopen a pull request: its author by the actor's own identity (as for a bypass of a rule of refs: an agent is
// not the person it acts for, and a deploy key or a pipeline item is never an author) and a maintainer (cy); another developer (bob) may
// not, and may still read it (GIT-21).
func TestOnlyTheAuthorOrAMaintainerChangesAPullRequest(t *testing.T) {
	fb := &fakeBrowser{compare: gitview.Compare{Base: tipTarget, Head: tipSource, MergeBase: tipTarget, Ahead: 2}}
	maintainer := func(_ context.Context, u *work.Unit) (bool, error) { return u.Actor().Ref == cy, nil }
	w := newServerWorldWith(t, git.WithMaintainerCheck(git.Module{}, fb, maintainer), func(c *api.Config) { c.Authenticator = people{} })
	expect(t, "create", w.as(t, "ann", "POST", "/repositories", `{"name":"payments","default_branch":"trunk"}`), 201)
	expect(t, "ann opens", w.as(t, "ann", "POST", "/repositories/payments/pulls", opening), 201, "number", "1")
	const edit = `{"title":"A better title"}`
	expect(t, "another developer edits", w.as(t, "bob", "PATCH", "/repositories/payments/pulls/1", edit), 403)
	expect(t, "another developer closes", w.as(t, "bob", "POST", "/repositories/payments/pulls/1/close", ""), 403)
	expect(t, "another developer reads", w.as(t, "bob", "GET", "/repositories/payments/pulls/1", ""), 200, "title", "Add the retry budget")
	expect(t, "the agent of the author is not the author", w.as(t, "robot", "PATCH", "/repositories/payments/pulls/1", edit), 403)
	expect(t, "the author edits", w.as(t, "ann", "PATCH", "/repositories/payments/pulls/1", edit), 200, "title", "A better title")
	expect(t, "a maintainer closes", w.as(t, "cy", "POST", "/repositories/payments/pulls/1/close", ""), 200, "state", "closed")
	expect(t, "another developer reopens", w.as(t, "bob", "POST", "/repositories/payments/pulls/1/reopen", ""), 403)
	expect(t, "the author reopens", w.as(t, "ann", "POST", "/repositories/payments/pulls/1/reopen", ""), 200, "state", "open")
	// What an agent opened is the agent's: the person it acts for is not that agent, and another developer is not either.
	expect(t, "the agent opens", w.as(t, "robot", "POST", "/repositories/payments/pulls", `{"title":"By agent","source_branch":"other","target_branch":"trunk"}`), 201, "number", "2")
	expect(t, "the agent edits its own", w.as(t, "robot", "PATCH", "/repositories/payments/pulls/2", edit), 200)
	expect(t, "ann does not edit the agent's", w.as(t, "ann", "PATCH", "/repositories/payments/pulls/2", edit), 403)
	expect(t, "a maintainer edits the agent's", w.as(t, "cy", "PATCH", "/repositories/payments/pulls/2", edit), 200)
	expect(t, "bob edits the agent's", w.as(t, "bob", "PATCH", "/repositories/payments/pulls/2", edit), 403)
}

// An owners file with a line that is not valid makes the owners answer incomplete (such a line owns nothing, which must never be read as
// "no owner is needed"); a source branch that is gone gives an answer that says so, not a bare "not found".
func TestAnOwnersFileWithABadLineIsIncompleteAndAGoneSourceIsSaid(t *testing.T) {
	w, fb := pullWorld(t)
	fb.compare.Files = []gitview.FileChange{{Path: "a.go", Status: "M", Additions: 1}}
	expect(t, "open", openPull(t, w, opening), 201)
	fb.blob = gitview.Blob{Kind: "file", Encoding: "utf8", Content: "a.go @group:platform\n"}
	files := w.call(t, "GET", "/repositories/payments/pulls/1/files", "")
	expect(t, "a good owners file", files, 200)
	if o := objectOf(files.body["owners"]); !flag(o["complete"]) {
		t.Errorf("a good owners file: %v", o)
	}
	fb.blob = gitview.Blob{Kind: "file", Encoding: "utf8", Content: "a.go @group:platform\n/ @group:all\n"}
	files = w.call(t, "GET", "/repositories/payments/pulls/1/files", "")
	o := objectOf(files.body["owners"])
	if flag(o["complete"]) || fmt.Sprint(o["reason"]) == "" || len(listOf(o["problems"])) == 0 {
		t.Errorf("a bad line: %v", o)
	}
	fb.err = gitview.Missing("there is no branch, tag or commit")
	expect(t, "files of a gone source", w.call(t, "GET", "/repositories/payments/pulls/1/files", ""), 404, "detail~", "source branch topic")
	expect(t, "diff of a gone source", w.call(t, "GET", "/repositories/payments/pulls/1/diff?path=a.go", ""), 404, "detail~", "source branch topic")
}

// listOf is a list of an answer, nil when the field is not one.
func listOf(v any) []any {
	if l, ok := v.([]any); ok {
		return l
	}
	return nil
}

// objectOf is an object of an answer, nil when the field is not one.
func objectOf(v any) map[string]any {
	if o, ok := v.(map[string]any); ok {
		return o
	}
	return nil
}

// flag is a field of an answer that is true.
func flag(v any) bool {
	b, ok := v.(bool)
	return ok && b
}

// holdingBrowser answers every comparison with the tips it holds, and on its first holds the reader until the test lets it go: a pull
// request being opened has then read the tips of its branches and has not yet been made.
type holdingBrowser struct {
	*fakeBrowser
	once    sync.Once
	reading chan struct{}
	proceed chan struct{}
}

func (b *holdingBrowser) Compare(ctx context.Context, c gitview.Caller, q gitview.CompareQuery) (gitview.Compare, error) {
	got, err := b.fakeBrowser.Compare(ctx, c, q)
	b.once.Do(func() {
		close(b.reading)
		<-b.proceed
	})
	return got, err
}

// A pull request being opened while a push moves its source branch is not left at the tips it read before the push: the open and the
// push take one lock of the repository, so the push is recorded after the pull request exists and gives it its revision. Without the
// lock on opening, the push is recorded before the pull request exists, moves nothing, and the pull request is made at the old tip.
func TestAPullRequestOpenedWhileAPushMovesItsBranchIsMovedByThePush(t *testing.T) {
	var h *git.Hosting
	fb := &holdingBrowser{fakeBrowser: &fakeBrowser{compare: gitview.Compare{Base: tipTarget, Head: tipSource, MergeBase: tipTarget, Ahead: 1}}, reading: make(chan struct{}), proceed: make(chan struct{})}
	w := newServerWorldWith(t, git.WithHostingTaken(git.Module{}, fb, &h))
	made := w.call(t, "POST", "/repositories", `{"name":"payments","default_branch":"trunk"}`, "Idempotency-Key", key())
	expect(t, "create", made, 201)
	text, isText := made.body["id"].(string)
	repo, err := uuid.Parse(text)
	if err != nil || !isText {
		t.Fatal(err)
	}
	rec := recordtest.Memory()
	if err = rec.Registry().Declare(git.Name, git.Module{}.Manifest().Records...); err != nil {
		t.Fatal(err)
	}
	units := worktest.Units{Module: git.Name, Recorder: rec, Checker: w.units}
	opened := make(chan answer, 1)
	go func() { opened <- openPull(t, w, opening) }()
	<-fb.reading
	// The pull request has read the tips. The branch moves and the push is recorded.
	pushed := make(chan error, 1)
	newTip := strings.Repeat("a", 40)
	push := func(ctx context.Context, u *work.Unit) error {
		return h.RecordTransport(ctx, u, repo, map[string][2]string{"refs/heads/topic": {tipSource, newTip}})
	}
	by := actortest.User(t.Context(), ann, uuid.New())
	go func() { pushed <- units.Do(by, w.scope, false, push) }()
	// Give the push every chance to be recorded before the opening is made: with the lock it cannot, without it it is.
	for range 200000 {
		if len(pushed) > 0 {
			break
		}
		runtime.Gosched()
	}
	close(fb.proceed)
	expect(t, "the pull request is opened", <-opened, 201, "number", "1")
	if err = <-pushed; err != nil {
		t.Fatal(err)
	}
	expect(t, "the pull request after the push", w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "head", newTip, "revisions", "2")
}

// The author is the actor's own identity of the same kind: a person is the author of what the person opened, an agent of what it opened,
// and the person an agent acts for is not the agent. A deploy key, a pipeline item, a Station, a service or the system is never an
// author, even when its id is the author's.
func TestOnlyAPersonOrAnAgentIsAnAuthorByItsOwnId(t *testing.T) {
	other := uuid.New()
	for _, c := range []struct {
		name         string
		by           entry.Actor
		kind         string
		author       uuid.UUID
		wantAuthored bool
	}{
		{"the person", entry.Actor{Kind: entry.ActorPerson, Ref: ann}, "person", ann, true},
		{"another person", entry.Actor{Kind: entry.ActorPerson, Ref: bob}, "person", ann, false},
		{"the agent", entry.Actor{Kind: entry.ActorAgent, Ref: robot, OnBehalfOf: ann}, "agent", robot, true},
		{"the agent of the author", entry.Actor{Kind: entry.ActorAgent, Ref: robot, OnBehalfOf: ann}, "person", ann, false},
		{"the person of an agent", entry.Actor{Kind: entry.ActorPerson, Ref: ann}, "agent", robot, false},
		{"a person of the id of an agent", entry.Actor{Kind: entry.ActorPerson, Ref: robot}, "agent", robot, false},
		{"a deploy key", entry.Actor{Kind: entry.ActorDeployKey, Ref: ann}, "person", ann, false},
		{"a pipeline item", entry.Actor{Kind: entry.ActorItem, Ref: ann}, "person", ann, false},
		{"a pipeline item of its own", entry.Actor{Kind: entry.ActorItem, Ref: other}, "item", other, false},
		{"a station", entry.Actor{Kind: entry.ActorStation, Ref: ann}, "person", ann, false},
		{"a service", entry.Actor{Kind: entry.ActorService, Ref: ann}, "person", ann, false},
		{"the system", entry.Actor{Kind: entry.ActorSystem, Ref: ann}, "person", ann, false},
	} {
		if got := git.PullAuthoredBy(c.by, c.kind, c.author); got != c.wantAuthored {
			t.Errorf("%s: author %v, want %v", c.name, got, c.wantAuthored)
		}
	}
}
