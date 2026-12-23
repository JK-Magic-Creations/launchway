package git_test

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/wall"
	"github.com/jk-magic-creations/launchway-kernel/kernel/api"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// fakeBrowser answers the read operations with what a test set, and remembers what it was asked.
type fakeBrowser struct {
	mu      sync.Mutex
	calls   []string
	callers []gitview.Caller
	err     error
	refs    gitview.RefPage
	commits gitview.CommitPage
	commit  gitview.Commit
	tree    gitview.Tree
	blob    gitview.Blob
	raw     []byte
	compare gitview.Compare
	blame   gitview.Blame
	lastRef gitview.RefQuery
	lastLog gitview.CommitQuery
	lastTr  gitview.TreeQuery
	lastCmp gitview.CompareQuery
	lastBl  gitview.BlameQuery
	lastRev string
	lastPth string
	// tips, when set, are the commits the branches are at, by full ref name: the first commit of a log of a ref that is not in it is not found.
	tips map[string]string
	// blobErr is what a read of a file answers when it is set, whatever else can be read; absent are the full ref names that a read of a
	// single commit does not find.
	blobErr, compareErr error
	absent              map[string]bool
	// afterTips, when set, is called after each read of a tip with how many there were, so that a test moves a branch between two reads.
	afterTips func(n int)
	tipReads  int
	fakeWriter
}

func (f *fakeBrowser) note(name string, c gitview.Caller, keep ...func()) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, name)
	f.callers = append(f.callers, c)
	for _, k := range keep {
		k()
	}
}

func (f *fakeBrowser) Refs(_ context.Context, c gitview.Caller, q gitview.RefQuery) (gitview.RefPage, error) {
	f.note("refs", c, func() { f.lastRef = q })
	return f.refs, f.err
}

func (f *fakeBrowser) Names(_ context.Context, c gitview.Caller) ([]gitview.RefAt, error) {
	f.note("names", c)
	return nil, f.err
}

func (f *fakeBrowser) Commits(_ context.Context, c gitview.Caller, q gitview.CommitQuery) (gitview.CommitPage, error) {
	f.note("commits", c, func() { f.lastLog = q })
	if f.tips != nil {
		f.mu.Lock()
		tip, ok := f.tips[q.Rev]
		f.tipReads++
		reads, after := f.tipReads, f.afterTips
		f.mu.Unlock()
		if after != nil {
			defer after(reads)
		}
		if !ok {
			return gitview.CommitPage{}, gitview.Missing("there is no branch, tag or commit %q", q.Rev)
		}
		return gitview.CommitPage{Tip: tip, Items: []gitview.CommitEntry{{CommitSummary: summary(tip)}}}, f.err
	}
	return f.commits, f.err
}

// setTip moves a branch of the fake's repository.
func (f *fakeBrowser) setTip(branch, commit string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.tips[branchRef+branch] = commit
}

// dropTip makes a branch of the fake's repository gone.
func (f *fakeBrowser) dropTip(branch string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.tips, branchRef+branch)
}

const branchRef = "refs/heads/"

func (f *fakeBrowser) Commit(_ context.Context, c gitview.Caller, rev, path string) (gitview.Commit, error) {
	f.note("commit", c, func() { f.lastRev, f.lastPth = rev, path })
	if f.absent[rev] {
		return gitview.Commit{}, gitview.Missing("there is no branch, tag or commit %q", rev)
	}
	return f.commit, f.err
}

func (f *fakeBrowser) Tree(_ context.Context, c gitview.Caller, q gitview.TreeQuery) (gitview.Tree, error) {
	f.note("tree", c, func() { f.lastTr = q })
	return f.tree, f.err
}

func (f *fakeBrowser) Blob(_ context.Context, c gitview.Caller, rev, path string) (gitview.Blob, error) {
	f.note("blob", c, func() { f.lastRev, f.lastPth = rev, path })
	if f.blobErr != nil {
		return gitview.Blob{}, f.blobErr
	}
	return f.blob, f.err
}

func (f *fakeBrowser) Archive(_ context.Context, c gitview.Caller, q gitview.ArchiveQuery) (io.ReadCloser, int64, error) {
	f.note("archive", c, func() { f.lastRev = q.Rev })
	return io.NopCloser(strings.NewReader(string(f.raw))), int64(len(f.raw)), f.err
}

func (f *fakeBrowser) Raw(_ context.Context, c gitview.Caller, rev, path string) ([]byte, error) {
	f.note("raw", c, func() { f.lastRev, f.lastPth = rev, path })
	return f.raw, f.err
}

func (f *fakeBrowser) Compare(_ context.Context, c gitview.Caller, q gitview.CompareQuery) (gitview.Compare, error) {
	f.note("compare", c, func() { f.lastCmp = q })
	if f.compareErr != nil {
		return gitview.Compare{}, f.compareErr
	}
	return f.compare, f.err
}

func (f *fakeBrowser) Blame(_ context.Context, c gitview.Caller, q gitview.BlameQuery) (gitview.Blame, error) {
	f.note("blame", c, func() { f.lastBl = q })
	return f.blame, f.err
}

func (f *fakeBrowser) asked() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.calls)
}

// browseWorld is a server of the module with the fake Browser and a repository named payments.
func browseWorld(t *testing.T, tune ...func(*api.Config)) (*serverWorld, *fakeBrowser) {
	t.Helper()
	fb := &fakeBrowser{}
	w := newServerWorldWith(t, git.WithBrowser(git.Module{}, fb), tune...)
	expect(t, "create", w.call(t, "POST", "/repositories", `{"name":"payments","default_branch":"trunk"}`, "Idempotency-Key", key()), 201)
	return w, fb
}

var when = time.Date(2026, 3, 1, 10, 0, 0, 0, time.UTC)

func summary(id string) gitview.CommitSummary {
	return gitview.CommitSummary{ID: id, Subject: "subject " + id, Author: "Ann", AuthoredAt: when}
}

// A list of refs is a page by name: the repository's default branch is what is counted against and marked, a page that has more gives a
// cursor made of the last name, and the next page is asked for after it.
func TestRefsArePagedByNameAndKnowTheDefaultBranch(t *testing.T) {
	w, fb := browseWorld(t)
	fb.refs = gitview.RefPage{Items: []gitview.Ref{{Name: "a", Kind: "branch", Tip: summary("1")}, {Name: "b", Kind: "branch", Tip: summary("2")}}, More: true}
	first := w.call(t, "GET", "/repositories/payments/refs?limit=2&q=x&base=dev", "")
	expect(t, "first page", first, 200)
	if got := items(t, first); len(got) != 2 || first.body["next_cursor"] == nil {
		t.Fatalf("the page: %+v", first)
	}
	if q := fb.lastRef; q.Kind != "branch" || q.Default != "trunk" || q.Limit != 2 || q.Contains != "x" || q.Base != "dev" || q.After != "" {
		t.Errorf("what the Browser was asked: %+v", q)
	}
	fb.refs = gitview.RefPage{Items: []gitview.Ref{{Name: "c", Kind: "branch", Tip: summary("3")}}}
	cursor := fmt.Sprint(first.body["next_cursor"])
	second := w.call(t, "GET", "/repositories/payments/refs?limit=2&q=x&base=dev&cursor="+cursor, "")
	expect(t, "second page", second, 200)
	if fb.lastRef.After != "b" || second.body["next_cursor"] != nil {
		t.Errorf("the second page: after %q, cursor %v", fb.lastRef.After, second.body["next_cursor"])
	}
	expect(t, "a kind that is neither", w.call(t, "GET", "/repositories/payments/refs?kind=remote", ""), 400)
}

// A log is paged at the tip the first page was read from, and the cursor carries it with how deep the page went.
func TestCommitsArePagedFromTheTipTheFirstPageWasReadFrom(t *testing.T) {
	w, fb := browseWorld(t)
	tip := strings.Repeat("a", 40)
	fb.commits = gitview.CommitPage{Tip: tip, More: true, Items: []gitview.CommitEntry{{CommitSummary: summary("1")}, {CommitSummary: summary("2")}}}
	first := w.call(t, "GET", "/repositories/payments/commits?limit=2&path=src", "")
	expect(t, "first page", first, 200)
	if q := fb.lastLog; q.Rev != "refs/heads/trunk" || q.Path != "src" || q.Skip != 0 || q.Limit != 2 {
		t.Errorf("the first query: %+v", q)
	}
	fb.commits = gitview.CommitPage{Tip: tip, Items: []gitview.CommitEntry{{CommitSummary: summary("3")}}}
	second := w.call(t, "GET", "/repositories/payments/commits?limit=2&path=src&cursor="+fmt.Sprint(first.body["next_cursor"]), "")
	expect(t, "second page", second, 200)
	if q := fb.lastLog; q.Rev != tip || q.Skip != 2 || q.Path != "src" {
		t.Errorf("the second query: %+v", q)
	}
}

// What a read answers when the Browser refuses, and when there is none: a missing thing is not found, input Git must not see is
// unprocessable and says why, a read past its bounds is unprocessable, a busy server says when to try again, and a server whose
// Git storage is not there answers unavailable.
func TestTheErrorsOfAReadAreTheAPIsErrors(t *testing.T) {
	w, fb := browseWorld(t)
	for name, c := range map[string]struct {
		err    error
		status int
		code   string
		detail string
	}{
		"not found":   {gitview.Missing("there is no branch, tag or commit %q", "x"), 404, "not_found", "no branch"},
		"invalid":     {gitview.Invalid("%q is not a path inside a repository", "../x"), 422, "unprocessable", "not a path"},
		"too large":   {gitview.ErrTooLarge, 422, "unprocessable", "larger than a read"},
		"busy":        {gitview.ErrBusy, 503, "unavailable", "busy"},
		"killed":      {fmt.Errorf("%w: %w: %w", gitview.ErrUnreachable, gitview.ErrNotReady, gitview.ErrCommandFailed), 503, "unavailable", "cannot be reached"},
		"killed far":  {errors.Join(gitview.ErrNotReady, gitview.ErrCommandFailed), 503, "unavailable", "not ready"},
		"not found 2": {gitview.ErrNotFound, 404, "not_found", "no such"},
	} {
		fb.err = c.err
		a := w.call(t, "GET", "/repositories/payments/blob?path=a.txt", "")
		if a.status != c.status || a.body["code"] != c.code || !strings.Contains(fmt.Sprint(a.body["detail"]), c.detail) {
			t.Errorf("%s: %+v", name, a)
		}
	}
	fb.err = nil
	bare := newServerWorld(t)
	expect(t, "create", bare.call(t, "POST", "/repositories", `{"name":"payments"}`, "Idempotency-Key", key()), 201)
	expect(t, "no Git storage", bare.call(t, "GET", "/repositories/payments/refs", ""), 503, "code", "unavailable")
}

// A read that Git did not answer is logged with why (Git may be killed since a disk is failing), and the caller is told none of it.
func TestAReadGitDidNotAnswerIsLoggedWithItsCauseAndTheAnswerHoldsNone(t *testing.T) {
	const why = "git log failed: signal: bus error"
	for name, failure := range map[string]error{
		"the server cannot be reached": fmt.Errorf("%w: %w: %s", gitview.ErrUnreachable, gitview.ErrNotReady, why),
		"the storage is not ready":     fmt.Errorf("%w: %s", gitview.ErrNotReady, why),
	} {
		var log bytes.Buffer
		w, fb := browseWorld(t, func(c *api.Config) { c.Logger = slog.New(slog.NewTextHandler(&log, nil)) })
		fb.err = failure
		a := w.call(t, "GET", "/repositories/payments/blob?path=a.txt", "")
		if a.status != 503 || strings.Contains(fmt.Sprintf("%+v", a), "bus error") {
			t.Errorf("%s: the answer %+v", name, a)
		}
		if !strings.Contains(log.String(), why) {
			t.Errorf("%s: the log does not say %q:\n%s", name, why, log.String())
		}
	}
}

// Every operation gives the Browser the right ref (the default branch when none is named), path and caller, and the caller is the
// principal of the request with the repository of the route in the Organization of the route.
func TestEveryReadAsksTheBrowserForTheRightThing(t *testing.T) {
	w, fb := browseWorld(t)
	id := strings.Repeat("c", 40)
	fb.commit, fb.tree, fb.blob, fb.compare, fb.blame = gitview.Commit{Message: "m", Files: []gitview.FileChange{}}, gitview.Tree{Entries: []gitview.TreeEntry{}},
		gitview.Blob{ID: "1", Kind: "file", Mode: "100644", Encoding: "utf8"}, gitview.Compare{Commits: []gitview.CommitEntry{}, Files: []gitview.FileChange{}}, gitview.Blame{Lines: []gitview.BlameLine{}, Commits: []gitview.BlameCommit{}}
	for _, p := range []string{"/commits/" + id, "/tree?path=src&last_commits=true", "/blob?path=src/a.go&ref=v1", "/compare?head=feature&path=a.go", "/blame?path=a.go&from=2&to=4"} {
		expect(t, p, w.call(t, "GET", "/repositories/payments"+p, ""), 200)
	}
	checkAsked(t, fb)
	expect(t, "the blob of the default branch", w.call(t, "GET", "/repositories/payments/blob?path=a.go", ""), 200)
	if fb.lastRev != "refs/heads/trunk" {
		t.Errorf("the blob of the default branch was asked for at %q", fb.lastRev)
	}
	repo := w.call(t, "GET", "/repositories/payments", "")
	for _, c := range fb.callers {
		if c.Repository.String() != fmt.Sprint(repo.body["id"]) || c.Key == "" || c.Key == uuid.Nil.String() || c.Organization == uuid.Nil {
			t.Errorf("the caller of a read: %+v", c)
		}
	}
	expect(t, "a blob needs a path", w.call(t, "GET", "/repositories/payments/blob", ""), 400)
	expect(t, "a comparison needs a head", w.call(t, "GET", "/repositories/payments/compare", ""), 400)
}

// checkAsked checks what the Browser was last asked by each read: the ref (the default branch when none was named), the path and the range.
func checkAsked(t *testing.T, fb *fakeBrowser) {
	t.Helper()
	if fb.lastRev != "v1" || fb.lastPth != "src/a.go" {
		t.Errorf("the blob: %q %q", fb.lastRev, fb.lastPth)
	}
	if fb.lastTr.Rev != "refs/heads/trunk" || fb.lastTr.Path != "src" || !fb.lastTr.WithLast {
		t.Errorf("the tree: %+v", fb.lastTr)
	}
	if fb.lastCmp.Base != "refs/heads/trunk" || fb.lastCmp.Head != "feature" || fb.lastCmp.Path != "a.go" {
		t.Errorf("the comparison: %+v", fb.lastCmp)
	}
	if fb.lastBl.Rev != "refs/heads/trunk" || fb.lastBl.Path != "a.go" || fb.lastBl.From != 2 || fb.lastBl.To != 4 {
		t.Errorf("the blame: %+v", fb.lastBl)
	}
}

// A repository is found by its name or by a name it had; one that is not there, or is in another Organization, is not found, and the
// Browser is never asked.
func TestAReadFollowsARenameAndNeverReachesAnotherOrganization(t *testing.T) {
	w, fb := browseWorld(t)
	fb.refs = gitview.RefPage{Items: []gitview.Ref{}}
	made := w.call(t, "GET", "/repositories/payments", "")
	expect(t, "rename", w.call(t, "PATCH", "/repositories/payments", `{"name":"billing"}`, "Idempotency-Key", key(), "If-Match", made.etag), 200)
	before := fb.asked()
	expect(t, "an old name", w.call(t, "GET", "/repositories/payments/refs", ""), 200)
	expect(t, "the new name", w.call(t, "GET", "/repositories/billing/refs", ""), 200)
	if fb.asked() != before+2 {
		t.Errorf("the Browser was asked %d times, want 2", fb.asked()-before)
	}
	expect(t, "a name that is not there", w.call(t, "GET", "/repositories/nothing/refs", ""), 404)
	wall.NewOrganization(t, w.cell, "other")
	other := w.callIn(t, "other", "GET", "/repositories/billing/refs")
	if other.status != 404 {
		t.Errorf("a repository of another Organization: %+v", other)
	}
	if fb.asked() != before+2 {
		t.Errorf("the Browser was asked for a repository that is not the Organization's")
	}
}

// The permission of every read is git.read, and the read answers nothing to a caller the Authorizer refuses.
func TestEveryReadNeedsGitRead(t *testing.T) {
	var mu sync.Mutex
	asked := map[string]string{}
	deny := true
	w, fb := browseWorld(t, func(c *api.Config) {
		c.Authorizer = authorizerFunc(func(_ context.Context, r api.AuthzRequest) error {
			mu.Lock()
			defer mu.Unlock()
			asked[r.OperationID] = r.Permission + "/" + r.Safety
			if deny && browseOps[r.OperationID] {
				return api.ErrDenied
			}
			return nil
		})
	})
	for _, p := range []string{"/refs", "/commits", "/commits/main", "/tree", "/blob?path=a", "/compare?head=a", "/blame?path=a", "/raw?path=a"} {
		a := w.call(t, "GET", "/repositories/payments"+p, "")
		if a.status != 403 && a.status != 404 {
			t.Errorf("%s with the permission refused: %d", p, a.status)
		}
	}
	if fb.asked() != 0 {
		t.Errorf("the Browser was asked %d times for a caller who may not read", fb.asked())
	}
	mu.Lock()
	defer mu.Unlock()
	for _, op := range []string{"gitListRefs", "gitListCommits", "gitGetCommit", "gitListTree", "gitGetBlob", "gitCompare", "gitGetBlame", "gitGetRawFile"} {
		if asked[op] != "git.read/read" {
			t.Errorf("%s asks for %q, want git.read/read", op, asked[op])
		}
	}
	deny = false
}

type authorizerFunc func(context.Context, api.AuthzRequest) error

func (f authorizerFunc) Authorize(ctx context.Context, r api.AuthzRequest) error { return f(ctx, r) }

var browseOps = map[string]bool{"gitListRefs": true, "gitListCommits": true, "gitGetCommit": true, "gitListTree": true, "gitGetBlob": true, "gitCompare": true, "gitGetBlame": true, "gitGetRawFile": true}

// limitable is an authenticator whose callers are people until a limit is set, and then deploy keys limited to the repositories of the
// limit: the credential a repository limit is for.
type limitable struct{ limit atomic.Pointer[[]uuid.UUID] }

func (l *limitable) Authenticate(ctx context.Context, r *http.Request) (api.Principal, error) {
	ids := l.limit.Load()
	if ids == nil {
		return anyone{}.Authenticate(ctx, r)
	}
	if !strings.HasPrefix(r.Header.Get("Authorization"), "Bearer ") {
		return api.Principal{}, api.ErrUnauthenticated
	}
	return api.Principal{ID: uuid.MustParse("0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a61"), Kind: entry.ActorDeployKey, Via: entry.ViaToken, Repositories: &api.RepositoryScope{IDs: *ids}}, nil
}

// A credential limited to some repositories reads those and is answered, for every other one, as for a repository that is not there; every
// read is held to it.
func TestACredentialLimitedToOtherRepositoriesBrowsesNone(t *testing.T) {
	auth := &limitable{}
	w, fb := browseWorld(t, func(c *api.Config) { c.Authenticator = auth })
	ledger := w.call(t, "POST", "/repositories", `{"name":"ledger"}`, "Idempotency-Key", key())
	expect(t, "create the second repository", ledger, 201)
	idText, ok := ledger.body["id"].(string)
	if !ok {
		t.Fatalf("the repository made: %+v", ledger.body)
	}
	id, err := uuid.Parse(idText)
	if err != nil {
		t.Fatal(err)
	}
	auth.limit.Store(&[]uuid.UUID{id})
	for _, p := range []string{"/refs", "/commits", "/commits/main", "/tree", "/blob?path=a", "/compare?head=a", "/blame?path=a"} {
		if a := w.call(t, "GET", "/repositories/payments"+p, ""); a.status != 404 {
			t.Errorf("%s of a repository the credential does not name: %d, want 404", p, a.status)
		}
	}
	if fb.asked() != 0 {
		t.Errorf("the Browser was asked %d times for a credential that may not reach the repository", fb.asked())
	}
	if a := w.call(t, "GET", "/repositories/ledger/refs", ""); a.status != 200 {
		t.Errorf("a repository the credential names: %d, want 200", a.status)
	}
}

// A file is downloaded as an attachment of a type no browser shows, under a name a header may hold, whatever the repository calls it.
func TestAFileIsDownloadedAndNeverShown(t *testing.T) {
	w, fb := browseWorld(t)
	fb.raw = []byte("<script>alert(1)</script>")
	req, err := http.NewRequestWithContext(t.Context(), http.MethodGet, w.ts.URL+"/v1/organizations/acme/git/repositories/payments/raw?path=web%2F.%22odd%22%20page.html&ref=v1", nil)
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer x")
	res, err := w.ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := res.Body.Close(); cerr != nil {
			t.Error(cerr)
		}
	}()
	body, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK || string(body) != string(fb.raw) {
		t.Fatalf("%d %q %v", res.StatusCode, body, err)
	}
	for name, want := range map[string]string{
		"Content-Type": "application/octet-stream", "X-Content-Type-Options": "nosniff", "Content-Disposition": "attachment; filename=odd__page.html",
	} {
		if got := res.Header.Get(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if fb.lastRev != "v1" || fb.lastPth != `web/."odd" page.html` {
		t.Errorf("the file asked for: %q %q", fb.lastRev, fb.lastPth)
	}
	fb.err = gitview.ErrTooLarge
	expect(t, "a file over the bound", w.call(t, "GET", "/repositories/payments/raw?path=a", ""), 422)
}
