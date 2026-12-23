package git_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// codeBrowser is a fakeBrowser that has files: each by its commit and path, and the patch of a file between two commits.
type codeBrowser struct {
	*fakeBrowser
	mu      sync.Mutex
	files   map[string]string
	patches map[string]string
	// rewritten are the pairs of commits, "from to", of which the second does not hold the first.
	rewritten map[string]bool
	err       error
	// whole makes a comparison the one of the fakeBrowser.
	whole bool
}

func (b *codeBrowser) put(commit, path, text string) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.files[commit+":"+path] = text
}

func (b *codeBrowser) Blob(_ context.Context, _ gitview.Caller, rev, path string) (gitview.Blob, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return gitview.Blob{}, b.err
	}
	text, ok := b.files[rev+":"+path]
	if !ok {
		return gitview.Blob{}, gitview.ErrNoPath
	}
	return gitview.Blob{Commit: rev, Path: path, Kind: "file", Encoding: "utf8", Content: text, Binary: strings.Contains(text, "\x00")}, nil
}

func (b *codeBrowser) Compare(ctx context.Context, c gitview.Caller, q gitview.CompareQuery) (gitview.Compare, error) {
	if b.whole {
		return b.fakeBrowser.Compare(ctx, c, q)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.err != nil {
		return gitview.Compare{}, b.err
	}
	out := gitview.Compare{Base: q.Base, Head: q.Head, MergeBase: q.Base, Ahead: 1}
	if b.rewritten[q.Base+" "+q.Head] {
		out.MergeBase = hex("0")
	}
	if p, ok := b.patches[q.Base+" "+q.Head+" "+q.Path]; ok {
		out.Patch = &gitview.Patch{Path: q.Path, Text: p}
	}
	return out, nil
}

type threadServer struct {
	reviewServer
	code *codeBrowser
	q    *fakeQueue
}

const code = "one\ntwo\nthree\nfour\nfive\n"

func newThreadServer(t *testing.T) threadServer {
	t.Helper()
	s := newReviewServer(t)
	b := &codeBrowser{fakeBrowser: s.fb, files: map[string]string{}, patches: map[string]string{}, rewritten: map[string]bool{}}
	b.put(tipSource, "a.go", code)
	b.put(tipSource, "logo.png", "\x00")
	b.put(tipTarget, "a.go", "one\nfive\n")
	b.put(tipTarget, "gone.go", "was\n")
	s.h.SetBrowserForTest(b)
	q := &fakeQueue{}
	s.h.SetQueueForTest(q)
	return threadServer{s, b, q}
}

func (s threadServer) comment(t *testing.T, who, body string) answer {
	t.Helper()
	return s.w.as(t, who, "POST", pullOne+"/threads", body)
}

func on(path string, start, line int, side, head string) string {
	from, of := "", ""
	if start != 0 {
		from = fmt.Sprintf(`"start_line":%d,`, start)
	}
	if side != "" {
		of = fmt.Sprintf(`"side":%q,`, side)
	}
	return fmt.Sprintf(`{"head":%q,"path":%q,%s%s"line":%d,"body":"Why?"}`, head, path, from, of, line)
}

// settles runs the jobs a push leaves behind: the read of the revisions, and what looks for the comments.
func (s threadServer) settles(t *testing.T) error {
	t.Helper()
	settle := s.q.payloads(t, git.KindPullSettle)
	s.in(t, ann, func(ctx context.Context, u *work.Unit) error { return s.h.SettlePulls(ctx, u, settle[len(settle)-1]) })
	reads := s.q.payloads(t, git.KindPullRead)
	write, err := s.h.ReadPulls(t.Context(), s.w.scope.Organization().ID(), reads[len(reads)-1])
	if err != nil {
		t.Fatal(err)
	}
	before := s.q.count(git.KindPullPlace)
	s.in(t, ann, write)
	return s.places(t, before)
}

// places runs the jobs that look for comments, from the one with the number given on.
func (s threadServer) places(t *testing.T, from int) error {
	t.Helper()
	for i := from; i < s.q.count(git.KindPullPlace); i++ {
		write, err := s.h.PlaceThreads(t.Context(), s.w.scope.Organization().ID(), s.q.payloads(t, git.KindPullPlace)[i])
		if err != nil {
			return err
		}
		s.in(t, ann, write)
	}
	return nil
}

// now is the place of the first thread, as "state start-line at commit".
func (s threadServer) now(t *testing.T) string {
	t.Helper()
	a := s.w.as(t, "bob", "GET", pullOne+"/threads", "")
	expect(t, "threads", a, 200)
	n := object(t, object(t, items(t, a)[0])["now"])
	return fmt.Sprintf("%v %v-%v at %.1s", n["state"], n["start_line"], n["line"], n["commit"])
}

func TestReviewCommentsNeedARealLine(t *testing.T) {
	s := newThreadServer(t)
	made := s.comment(t, "bob", on("a.go", 2, 3, "", tipSource))
	expect(t, "two lines", made, 201, "path", "a.go", "side", "new", "start_line", "2", "line", "3", "lines", "two\nthree\n", "commit", tipSource, "revision", "1", "resolved", "false")
	for name, c := range map[string]struct {
		body   string
		status int
		words  string
	}{
		"past the end":           {on("a.go", 0, 6, "new", tipSource), 422, "has 5 lines"},
		"backwards":              {on("a.go", 4, 2, "new", tipSource), 422, "after its last"},
		"no such file":           {on("b.go", 0, 1, "new", tipSource), 422, "There is no file b.go"},
		"a file that is gone":    {on("gone.go", 0, 1, "new", tipSource), 422, "new side"},
		"outside":                {on("../a.go", 0, 1, "new", tipSource), 422, "not a path"},
		"a picture's line":       {on("logo.png", 0, 1, "new", tipSource), 422, "not a text file"},
		"lines of no file":       {fmt.Sprintf(`{"head":%q,"line":3,"body":"x"}`, tipSource), 422, "Name the file"},
		"no words":               {fmt.Sprintf(`{"head":%q,"body":" "}`, tipSource), 422, "needs words"},
		"a side that is none":    {on("a.go", 0, 1, "left", tipSource), 400, ""},
		"a commit it is not at":  {on("a.go", 0, 1, "new", hex("a")), 409, "the code changed"},
		"a line below the first": {fmt.Sprintf(`{"head":%q,"path":"a.go","line":-1,"body":"x"}`, tipSource), 400, ""},
	} {
		if a := s.comment(t, "bob", c.body); a.status != c.status || !strings.Contains(fmt.Sprint(a.body["detail"]), c.words) {
			t.Errorf("%s: %+v", name, a)
		}
	}
	expect(t, "a line that is gone", s.comment(t, "bob", on("gone.go", 0, 1, "old", tipSource)), 201, "side", "old", "commit", tipTarget, "lines", "was\n")
	expect(t, "a whole picture", s.comment(t, "bob", on("logo.png", 0, 0, "new", tipSource)), 400)
	expect(t, "a whole picture, said rightly", s.comment(t, "bob", fmt.Sprintf(`{"head":%q,"path":"logo.png","body":"Too blue"}`, tipSource)), 201)
	expect(t, "the whole pull request", s.comment(t, "bob", fmt.Sprintf(`{"head":%q,"body":"Nice"}`, hex("a"))), 201)
}

// A push that only adds moves a comment with its lines; one that changes them makes it outdated, and it still shows the code it was about.
func TestCommentsFollowTheCodeOrBecomeOutdated(t *testing.T) {
	s := newThreadServer(t)
	expect(t, "comment", s.comment(t, "bob", on("a.go", 2, 3, "new", tipSource)), 201)
	if got := s.now(t); got != "current 2-3 at 0" {
		t.Errorf("at first: %s", got)
	}
	s.code.patches[tipSource+" "+hex("a")+" a.go"] = "@@ -1,2 +1,3 @@\n one\n+and\n two\n"
	s.pushAs(t, ann, "topic", tipSource, hex("a"))
	if got := s.now(t); got != "pending 2-3 at 0" {
		t.Errorf("after the push: %s", got)
	}
	if err := s.settles(t); err != nil {
		t.Fatal(err)
	}
	if got := s.now(t); got != "current 3-4 at a" {
		t.Errorf("a line above: %s", got)
	}
	s.code.patches[hex("a")+" "+hex("b")+" a.go"] = "@@ -3,2 +3,2 @@\n-two\n+2\n three\n"
	s.pushAs(t, ann, "topic", hex("a"), hex("b"))
	if err := s.settles(t); err != nil {
		t.Fatal(err)
	}
	if got := s.now(t); got != "outdated <nil>-<nil> at b" {
		t.Errorf("a line changed: %s", got)
	}
	list := items(t, s.w.as(t, "bob", "GET", pullOne+"/threads", ""))
	if th := object(t, list[0]); th["lines"] != "two\nthree\n" || th["commit"] != tipSource || th["line"] != float64(3) {
		t.Errorf("an outdated thread shows what it was about: %v", th)
	}
	if n := kindCount(kindsIn(s.rec), git.KindPullThreadsPlaced); n != 2 {
		t.Errorf("%d entries of looking for comments, want 2", n)
	}
}

// After a push that rewrote history the lines are looked for in the new file, and found only when they are there once.
func TestACommentStaysAtItsRevisionAndShowsOutdated(t *testing.T) {
	s := newThreadServer(t)
	expect(t, "comment", s.comment(t, "bob", on("a.go", 0, 2, "new", tipSource)), 201)
	s.code.rewritten[tipSource+" "+hex("a")] = true
	s.code.put(hex("a"), "a.go", "zero\none\ntwo\n")
	s.pushAs(t, ann, "topic", tipSource, hex("a"))
	if err := s.settles(t); err != nil {
		t.Fatal(err)
	}
	if got := s.now(t); got != "current 3-3 at a" {
		t.Errorf("after a rewrite: %s", got)
	}
	s.code.rewritten[hex("a")+" "+hex("b")] = true
	s.code.put(hex("b"), "a.go", "two\none\ntwo\n")
	s.pushAs(t, ann, "topic", hex("a"), hex("b"))
	if err := s.settles(t); err != nil {
		t.Fatal(err)
	}
	if got := s.now(t); got != "outdated <nil>-<nil> at b" {
		t.Errorf("there twice: %s", got)
	}
}

// A storage that does not answer leaves the place pending, and the job says so to the queue, which runs it again.
func TestACommentWaitsForAStorageThatDoesNotAnswer(t *testing.T) {
	s := newThreadServer(t)
	expect(t, "comment", s.comment(t, "bob", on("a.go", 0, 2, "new", tipSource)), 201)
	s.pushAs(t, ann, "topic", tipSource, hex("a"))
	if err := s.settles(t); err != nil {
		t.Fatal(err)
	}
	s.pushAs(t, ann, "topic", hex("a"), hex("b"))
	pull := s.pull(t)
	s.in(t, ann, func(ctx context.Context, u *work.Unit) error { return s.h.EnqueuePlace(ctx, u, pull) })
	last := s.q.count(git.KindPullPlace) - 1
	for name, failure := range map[string]error{"busy": gitview.ErrBusy, "killed": errors.Join(gitview.ErrNotReady, gitview.ErrCommandFailed)} {
		s.code.err = failure
		if err := s.places(t, last); !errors.Is(err, failure) {
			t.Fatalf("a storage that is %s: %v", name, err)
		}
		if got := s.now(t); got != "pending 2-2 at a" {
			t.Errorf("a storage that is %s, meanwhile: %s", name, got)
		}
	}
	s.code.err = nil
	if err := s.places(t, last); err != nil {
		t.Fatal(err)
	}
	if got := s.now(t); got != "current 2-2 at b" {
		t.Errorf("then: %s", got)
	}
}

func (s threadServer) pull(t *testing.T) uuid.UUID {
	t.Helper()
	return uuid.MustParse(fmt.Sprint(s.w.as(t, "ann", "GET", pullOne, "").body["id"]))
}

// A thread is replied to, resolved and opened again; its comments are changed by their writers only, and deleted by them or a maintainer,
// which removes the words for good and leaves that there was one.
func TestAThreadIsRepliedToResolvedAndItsCommentsChangedByTheirWriters(t *testing.T) {
	s := newThreadServer(t)
	made := s.comment(t, "bob", on("a.go", 0, 2, "new", tipSource))
	expect(t, "comment", made, 201)
	thread := pullOne + "/threads/" + fmt.Sprint(made.body["id"])
	first := thread + "/comments/" + fmt.Sprint(object(t, itemsOf(t, made.body["comments"])[0])["id"])
	reply := s.w.as(t, "robot", "POST", thread+"/comments", `{"body":"Secret plans: because"}`)
	expect(t, "an agent replies", reply, 201, "seq", "2", "writer_kind", "agent", "on_behalf_of", ann.String())
	second := thread + "/comments/" + fmt.Sprint(reply.body["id"])
	expect(t, "someone else's words", s.w.as(t, "ann", "PATCH", first, `{"body":"No"}`), 403)
	expect(t, "nor a maintainer", s.w.as(t, "cy", "PATCH", first, `{"body":"No"}`), 403)
	expect(t, "nor the one it acts for", s.w.as(t, "ann", "PATCH", second, `{"body":"No"}`), 403)
	if a := s.w.as(t, "bob", "PATCH", first, `{"body":"Why so?"}`); a.status != 200 || a.body["body"] != "Why so?" || a.body["edited_at"] == nil {
		t.Errorf("its writer: %+v", a)
	}
	expect(t, "someone deletes", s.w.as(t, "bob", "DELETE", second, ""), 403)
	if a := s.w.as(t, "cy", "DELETE", second, ""); a.status != 200 || a.body["body"] != "" || a.body["deleted_at"] == nil {
		t.Errorf("a maintainer deletes: %+v", a)
	}
	expect(t, "it is gone", s.w.as(t, "robot", "PATCH", second, `{"body":"Again"}`), 404)
	expect(t, "resolve", s.w.as(t, "ann", "PUT", thread+"/resolved", `{"resolved":true}`), 200, "resolved", "true", "resolved_by", ann.String())
	expect(t, "again", s.w.as(t, "bob", "PUT", thread+"/resolved", `{"resolved":true}`), 200, "resolved_by", ann.String())
	if got := items(t, s.w.as(t, "bob", "GET", pullOne+"/threads?open=true", "")); len(got) != 0 {
		t.Errorf("the open threads: %v", got)
	}
	expect(t, "open it again", s.w.as(t, "bob", "PUT", thread+"/resolved", `{"resolved":false}`), 200, "resolved", "false")
	open := items(t, s.w.as(t, "bob", "GET", pullOne+"/threads?open=true", ""))
	if len(open) != 1 || len(itemsOf(t, object(t, open[0])["comments"])) != 2 {
		t.Errorf("the open threads: %v", open)
	}
	expect(t, "a thread of no pull request", s.w.as(t, "bob", "POST", pullOne+"/threads/"+uuid.NewString()+"/comments", `{"body":"x"}`), 404)
	for _, e := range s.w.rec.Entries() {
		if strings.Contains(string(e.Facts), "Secret plans") || strings.Contains(string(e.Facts), "Why") {
			t.Errorf("an entry holds what was written: %s", e.Facts)
		}
	}
	kinds := s.w.kinds()
	if r, o := kindCount(kinds, git.KindPullThreadResolved), kindCount(kinds, git.KindPullThreadReopened); r != 1 || o != 1 {
		t.Errorf("%d resolved and %d reopened on the trail, want one of each", r, o)
	}
}

// The comments of a review are sent with it, all of them or none.
func TestAReviewCarriesItsCommentsAllOrNone(t *testing.T) {
	s := newThreadServer(t)
	send := func(second int) answer {
		return s.w.as(t, "bob", "POST", pullOne+"/reviews", fmt.Sprintf(`{"verdict":"request_changes","head":%q,"comments":[{"body":"One","path":"a.go","line":1},{"body":"Two","path":"a.go","line":%d}]}`, tipSource, second))
	}
	expect(t, "one of them is wrong", send(9), 422, "detail~", "Comment 2 of 2: ")
	if got := items(t, s.w.as(t, "bob", "GET", pullOne+"/threads", "")); len(got) != 0 {
		t.Fatalf("a refused review left comments: %v", got)
	}
	made := send(2)
	expect(t, "the review", made, 201)
	got := items(t, s.w.as(t, "bob", "GET", pullOne+"/threads", ""))
	if len(got) != 2 {
		t.Fatalf("the comments: %v", got)
	}
	for _, th := range got {
		if c := object(t, itemsOf(t, object(t, th)["comments"])[0]); c["review"] != made.body["id"] {
			t.Errorf("a comment of the review: %v", c)
		}
	}
}

// kindsIn are the kinds of what a recorder was given.
func kindsIn(rec *recordtest.MemoryRecorder) []entry.Kind {
	var out []entry.Kind
	for _, e := range rec.Entries() {
		out = append(out, e.Kind)
	}
	return out
}
