package git_test

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/crypttest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/jobs"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// pushBudget is the time a push record has (kernel/api: five seconds, not retried): a record that waits for a lock a slow read holds ends
// after it.
const pushBudget = 5 * time.Second

// holds stops each call of a fake, one at a time, until the test lets it go: the call says it is held (reading) and waits for release. The
// test sees a call held, does what must be possible meanwhile, and lets it go; so a step that is held while a lock is taken is seen by
// the work the test does in between, never by waiting a time. Nothing is held until armed.
type holds struct {
	armed   atomic.Bool
	taken   atomic.Bool
	reading chan struct{}
	release chan struct{}
	calls   atomic.Int32
}

func newHolds() *holds { return &holds{reading: make(chan struct{}), release: make(chan struct{})} }

// holdFirst holds the first call after the holds were armed, and no other: the calls that follow, of the work the test does while the first is
// held, are not held, as a key service that answers one call slowly answers the others.
func (h *holds) holdFirst(ctx context.Context) {
	if h.armed.Load() && h.taken.CompareAndSwap(false, true) {
		h.hold(ctx)
	}
}

func (h *holds) hold(ctx context.Context) {
	if !h.armed.Load() {
		return
	}
	h.calls.Add(1)
	select {
	case h.reading <- struct{}{}:
	case <-ctx.Done():
		return
	}
	select {
	case <-h.release:
	case <-ctx.Done():
	}
}

// heldBrowser answers what the tips of the branches are now, and holds every read of Git (a comparison and a read of a tip) after it read.
type heldBrowser struct {
	*fakeBrowser
	holds *holds
}

func (b *heldBrowser) tipOf(ref string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tips[ref]
}

func (b *heldBrowser) Compare(ctx context.Context, c gitview.Caller, q gitview.CompareQuery) (gitview.Compare, error) {
	got, err := b.fakeBrowser.Compare(ctx, c, q)
	got.Base, got.Head = b.tipOf(q.Base), b.tipOf(q.Head)
	b.holds.hold(ctx)
	return got, err
}

func (b *heldBrowser) PrepareWrite(ctx context.Context, c gitview.Caller, w gitview.Write) (gitview.Prepared, error) {
	got, err := b.fakeBrowser.PrepareWrite(ctx, c, w)
	b.holds.hold(ctx)
	return got, err
}

func (b *heldBrowser) PublishWrite(ctx context.Context, c gitview.Caller, p gitview.Prepared) (gitview.Published, error) {
	got, err := b.fakeBrowser.PublishWrite(ctx, c, p)
	b.holds.hold(ctx)
	return got, err
}

func (b *heldBrowser) Commits(ctx context.Context, c gitview.Caller, q gitview.CommitQuery) (gitview.CommitPage, error) {
	got, err := b.fakeBrowser.Commits(ctx, c, q)
	b.holds.hold(ctx)
	return got, err
}

// heldServer is a server with a repository named payments whose Git and key service can be held, the queue of its jobs, and the way to
// record a push beside the API's own requests.
type heldServer struct {
	pullServer
	q    *fakeQueue
	git  *holds
	keys *holds
	// readsRun is how many of the jobs of each kind that were queued runReads has run.
	readsRun map[string]int
}

func newHeldServer(t *testing.T) *heldServer { return newHeldServerWith(t, git.Config{}) }

// newHeldServerWith is newHeldServer for a module with the configuration given. Its queue seals the payloads of the jobs in the unit that
// queues them, as the kernel's does, so a job queued under a lock is a call to the key service under it unless the keys were warmed before.
func newHeldServerWith(t *testing.T, cfg git.Config) *heldServer {
	t.Helper()
	var h *git.Hosting
	q := &fakeQueue{}
	gate := newHolds()
	fb := &heldBrowser{fakeBrowser: &fakeBrowser{compare: gitview.Compare{MergeBase: tipTarget, Ahead: 1}, tips: tipsOf("topic", "fresh", "other")}, holds: gate}
	w := newServerWorldWith(t, git.WithQueue(git.Module{Config: cfg}, fb, &h, q))
	q.sealing = func(ctx context.Context, u *work.Unit) error {
		_, err := h.SealerForTest().SealIn(ctx, u, "git.pull_requests", "body_sealed", uuid.New(), []byte("the payload of a job"))
		return err
	}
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
	events := &eventLog{}
	h.SetSignalsForTest(events)
	s := &heldServer{q: q, git: gate, keys: w.keyHold, readsRun: map[string]int{}}
	s.pullServer = pullServer{w: w, fb: fb.fakeBrowser, h: h, repo: repo, units: worktest.Units{Module: git.Name, Recorder: rec, Checker: w.units, Clock: w.clk}, rec: rec, events: events}
	return s
}

// pushTo records a push that moves a branch from one commit to another, in a unit of its own that has the budget of a push record, and moves
// the branch in the fake Git as the push did.
func (s *heldServer) pushTo(branch, from, to string) error {
	s.fb.setTip(branch, to)
	ctx, cancel := context.WithTimeout(actortest.User(context.Background(), ann, uuid.New()), pushBudget)
	defer cancel()
	if err := s.units.Do(ctx, s.w.scope, false, func(ctx context.Context, u *work.Unit) error {
		return s.h.RecordTransport(ctx, u, s.repo, map[string][2]string{"refs/heads/" + branch: {from, to}})
	}); err != nil {
		return err
	}
	return s.deliver(ctx)
}

// deliver runs the subscriber of the pull requests for the signals sent since the last delivery, each in a unit of its own that has the
// budget of a job.
func (s *heldServer) deliver(ctx context.Context) error {
	for _, raw := range s.events.take() {
		if err := s.units.Do(ctx, s.w.scope, false, func(ctx context.Context, u *work.Unit) error { return s.h.FollowPush(ctx, u, raw) }); err != nil {
			return err
		}
	}
	return nil
}

// recordedWhileHeld runs a call of the API on its own goroutine with the holds armed, and every time it is held in a call (a read of Git, or
// a call to the key service) records a push to the branch topic, which a live pull request names, so the push takes the pull lock of the
// repository; each push must be recorded within the budget of a push record. It lets the call go after each push and answers what the call
// answered and how many times it was held.
func (s *heldServer) recordedWhileHeld(t *testing.T, h *holds, branch string, call func() answer) (answer, int) {
	t.Helper()
	if h == s.keys {
		// The keys in the cache have less than half of their time to live: a call that seals or opens a value first goes on with them, and the
		// call that warms the keys before the lock reads them again from the provider, which holds it. (A cache that was emptied would let the
		// seal that comes before the lock make the held call, and show nothing of the warming.)
		s.w.keyClk.Advance(crypttest.CacheTTL * 4 / 5)
	}
	h.taken.Store(false)
	h.armed.Store(true)
	done := make(chan answer, 1)
	go func() { done <- call() }()
	tip := tipSource
	pushes, before := 0, countOf(s.rec, git.KindPushRefUpdated)
	for {
		select {
		case <-h.reading:
			next := fmt.Sprintf("%040x", 0xabc0+pushes)
			if h == s.keys {
				// The key service holds the keys of the Organization for every call that needs them, so the follow of the push (which seals the
				// job it queues) waits behind it, and is run after: what is shown is that the push is recorded and that the locks the follow takes
				// are free, which a lock held across the call to the key service would not be.
				if err := s.recordedBeside(branch, tip, next); err != nil {
					t.Fatalf("a push could not be recorded while a call was held: %v", err)
				}
				s.lockFree(t)
			} else if err := s.pushTo(branch, tip, next); err != nil {
				t.Fatalf("a push could not be recorded while a call was held: %v", err)
			}
			tip = next
			pushes++
			select {
			case h.release <- struct{}{}:
			case a := <-done:
				// The call ended on its own while it was held: it gave up waiting for something the push held.
				h.armed.Store(false)
				t.Errorf("the call ended while it was held: %d %v", a.status, a.body)
				return a, pushes
			}
		case a := <-done:
			h.armed.Store(false)
			if err := s.deliver(actortest.User(context.Background(), ann, uuid.New())); err != nil {
				t.Errorf("the pull requests could not follow the pushes after the call: %v", err)
			}
			if got := countOf(s.rec, git.KindPushRefUpdated) - before; got != pushes {
				t.Errorf("%d entries of the pushes, want %d", got, pushes)
			}
			return a, pushes
		}
	}
}

// retips runs the retip jobs the module queued, in order, as the queue would, and answers the first error.
func (s *heldServer) retips(t *testing.T) error {
	t.Helper()
	var first error
	for _, raw := range s.q.rawPayloads(git.KindPullRetip) {
		if err := s.retip(t, raw); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// retip runs one retip job with the payload given, and the unit it returns; settleBranch the same of the read of a branch.
func (s *heldServer) retip(t *testing.T, raw []byte) error {
	t.Helper()
	write, err := s.h.RetipPull(t.Context(), s.w.scope.Organization().ID(), raw)
	return s.writeOf(t, write, err)
}

func (s *heldServer) settleBranch(t *testing.T, raw []byte) error {
	t.Helper()
	write, err := s.h.SettleBranch(t.Context(), s.w.scope.Organization().ID(), raw)
	return s.writeOf(t, write, err)
}

// writeOf runs the unit a job that read returned, when it returned one.
func (s *heldServer) writeOf(t *testing.T, write jobs.Record, err error) error {
	t.Helper()
	if err != nil || write == nil {
		return err
	}
	return s.units.Do(actortest.User(t.Context(), ann, uuid.New()), s.w.scope, false, write)
}

// A pull request already names topic, so a push to it takes the pull lock.
func (s *heldServer) withEarlierPull(t *testing.T) {
	t.Helper()
	expect(t, "an earlier pull request", openPull(t, s.w, `{"title":"Earlier","source_branch":"topic","target_branch":"other"}`), 201, "number", "1")
}

const openFresh = `{"title":"Fresh work","body":"Secret plans: acme-launch-code","source_branch":"fresh","target_branch":"trunk"}`

// Every read of Git an opening makes is held, one after the other, and a push to a branch a pull request names is recorded within its budget
// each time: the opening holds no lock of the repository while Git works.
func TestAPushIsRecordedWithinItsBudgetWhileEveryGitReadOfAnOpenIsHeld(t *testing.T) {
	s := newHeldServer(t)
	s.withEarlierPull(t)
	a, held := s.recordedWhileHeld(t, s.git, "topic", func() answer { return openPull(t, s.w, opening) })
	expect(t, "the pull request is opened", a, 201, "number", "2")
	if held < 1 {
		t.Errorf("%d reads of Git were held, want at least the comparison", held)
	}
}

// The same for a reopening: both tips are read with no lock of the repository held.
func TestAPushIsRecordedWithinItsBudgetWhileEveryGitReadOfAReopenIsHeld(t *testing.T) {
	s := newHeldServer(t)
	s.withEarlierPull(t)
	expect(t, "a pull request", openPull(t, s.w, `{"title":"Second","source_branch":"fresh","target_branch":"trunk"}`), 201, "number", "2")
	s.close(t, 2)
	a, held := s.recordedWhileHeld(t, s.git, "topic", func() answer { return s.reopen(t, 2) })
	expect(t, "the pull request is reopened", a, 200, "state", "open")
	if held != 2 {
		t.Errorf("%d reads of Git were held, want the two tips", held)
	}
}

// The same while the key service is held, with the cache of keys empty so that the call reaches the provider (the first call is held until the
// test lets it go): an opening seals the description, an edit opens the old one and seals the new, a close and a reopening open it. Every
// push is to a branch the pull request being changed names (the source of the second pull request), so the push follows into that very
// pull request: it is recorded, and followed, within its budget, so no lock of the repository or of the row is held across the call.
func TestAPushIsRecordedWithinItsBudgetWhileTheKeyServiceIsHeldForAnOpenAnEditACloseAndAReopen(t *testing.T) {
	s := newHeldServer(t)
	s.withEarlierPull(t)
	a, held := s.recordedWhileHeld(t, s.keys, "topic", func() answer { return openPull(t, s.w, openFresh) })
	expect(t, "the opening", a, 201, "number", "2")
	if held != 1 {
		t.Errorf("an opening was held %d times at the key service, want 1", held)
	}
	a, held = s.recordedWhileHeld(t, s.keys, "fresh", func() answer {
		return s.w.call(t, "PATCH", "/repositories/payments/pulls/2", `{"body":"New words"}`, "If-Match", "*", "Idempotency-Key", key())
	})
	expect(t, "the edit", a, 200, "body", "New words")
	if held != 1 {
		t.Errorf("an edit was held %d times at the key service, want 1", held)
	}
	a, held = s.recordedWhileHeld(t, s.keys, "fresh", func() answer {
		return s.w.call(t, "POST", "/repositories/payments/pulls/2/close", "", "If-Match", "*", "Idempotency-Key", key())
	})
	expect(t, "the close", a, 200, "state", "closed")
	if held != 1 {
		t.Errorf("a close was held %d times at the key service, want 1", held)
	}
	a, held = s.recordedWhileHeld(t, s.keys, "fresh", func() answer { return s.reopen(t, 2) })
	expect(t, "the reopening", a, 200, "state", "open")
	if held != 1 {
		t.Errorf("a reopening was held %d times at the key service, want 1", held)
	}
}

// A push that lands between the read of the branches of an opening and its commit, for a source branch no pull request named, finds no
// pull request to give a revision to: the job queued by the opening reads the tips again and gives the pull request the revision.
func TestAPushThatLandsBetweenAnOpensReadAndItsCommitIsPickedUpByTheRetipJob(t *testing.T) {
	s := newHeldServer(t)
	s.git.armed.Store(true)
	opened := make(chan answer, 1)
	go func() { opened <- openPull(t, s.w, openFresh) }()
	<-s.git.reading
	s.git.armed.Store(false)
	pushed := hex("d")
	if err := s.pushTo("fresh", tipSource, pushed); err != nil {
		t.Fatal(err)
	}
	s.git.release <- struct{}{}
	expect(t, "opened at the commits it read", <-opened, 201, "number", "1", "head", tipSource, "revisions", "1")
	if n := countKind(s.q.kinds(), git.KindPullRetip); n != 1 {
		t.Fatalf("%d retip jobs queued by the opening, want 1", n)
	}
	if err := s.retips(t); err != nil {
		t.Fatal(err)
	}
	expect(t, "the pull request is at the tip the push left", s.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "head", pushed, "base", tipTarget, "revisions", "2")
	revs := items(t, s.w.call(t, "GET", "/repositories/payments/pulls/1/revisions", ""))
	if len(revs) != 2 || object(t, revs[1])["head"] != pushed || !flag(object(t, revs[1])["pending"]) {
		t.Errorf("the revisions: %+v", revs)
	}
	if n := countOf(s.rec, git.KindPullRetipped); n != 1 {
		t.Errorf("%d entries of a retip, want 1", n)
	}
	if !s.q.has(git.KindPullSettle) {
		t.Error("the revision of a retip was not queued to be read")
	}
}

// A repository that goes to the trash while an opening reads its branches gets no pull request: the opening looks again once it holds the lock.
func TestARepositoryTrashedWhileAnOpenReadsGitGetsNoPullRequest(t *testing.T) {
	s := newHeldServer(t)
	s.git.armed.Store(true)
	opened := make(chan answer, 1)
	go func() { opened <- openPull(t, s.w, openFresh) }()
	<-s.git.reading
	s.git.armed.Store(false)
	if err := s.units.Do(t.Context(), s.w.scope, false, func(ctx context.Context, u *work.Unit) error {
		_, err := s.h.Trash(ctx, u, s.repo, 1)
		return err
	}); err != nil {
		t.Fatal(err)
	}
	s.git.release <- struct{}{}
	expect(t, "the opening", <-opened, 404)
	if err := s.units.Do(t.Context(), s.w.scope, true, func(ctx context.Context, u *work.Unit) error {
		rows, err := gitdb.New(u.Tx()).ListPullRequests(ctx, gitdb.ListPullRequestsParams{OrgID: u.Organization(), RepositoryID: s.repo, PageSize: 10})
		if len(rows) != 0 {
			t.Errorf("%d pull requests in a repository of the trash, want none", len(rows))
		}
		return err
	}); err != nil {
		t.Fatal(err)
	}
	if s.q.has(git.KindPullRetip) || countOf(s.w.rec, git.KindPullOpened) != 0 {
		t.Error("the opening that was refused left a job or an entry")
	}
}

// The same for a reopening whose source branch no live pull request names.
func TestAPushThatLandsBetweenAReopensReadAndItsCommitIsPickedUpByTheRetipJob(t *testing.T) {
	s := newHeldServer(t)
	expect(t, "a pull request", openPull(t, s.w, openFresh), 201, "number", "1")
	s.close(t, 1)
	before := len(s.q.rawPayloads(git.KindPullRetip))
	s.git.armed.Store(true)
	reopened := make(chan answer, 1)
	go func() { reopened <- s.reopen(t, 1) }()
	<-s.git.reading
	s.git.armed.Store(false)
	pushed := hex("e")
	if err := s.pushTo("fresh", tipSource, pushed); err != nil {
		t.Fatal(err)
	}
	s.git.release <- struct{}{}
	expect(t, "reopened at the tips it read", <-reopened, 200, "state", "open", "head", tipSource, "revisions", "1")
	raws := s.q.rawPayloads(git.KindPullRetip)
	if len(raws) != before+1 {
		t.Fatalf("%d retip jobs queued by the reopening, want 1", len(raws)-before)
	}
	if err := s.retip(t, raws[len(raws)-1]); err != nil {
		t.Fatal(err)
	}
	expect(t, "the pull request is at the tip the push left", s.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "head", pushed, "revisions", "2")
}

// A retip queued for a revision that a later push already replaced writes nothing: the push gave the pull request its own revision.
func TestARetipWhoseRevisionWasMovedOnByAPushWritesNothing(t *testing.T) {
	s := newHeldServer(t)
	expect(t, "opened", openPull(t, s.w, openFresh), 201, "number", "1")
	pushed := hex("f")
	if err := s.pushTo("fresh", tipSource, pushed); err != nil {
		t.Fatal(err)
	}
	expect(t, "the push gave its revision", s.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "head", pushed, "revisions", "2")
	if err := s.retips(t); err != nil {
		t.Fatal(err)
	}
	expect(t, "nothing was added", s.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "head", pushed, "revisions", "2")
	if n := countOf(s.rec, git.KindPullRetipped); n != 0 {
		t.Errorf("%d entries of a retip, want none", n)
	}
}

// A retip is for the revision it was queued at, not only for the commits: when pushes moved the branch away and back, the pull request holds
// the same commits it did, at a later revision, and what the job reads is the business of the push that moved it last, so it writes nothing.
func TestARetipWhoseCommitsAreTheSameAtALaterRevisionWritesNothing(t *testing.T) {
	s := newHeldServer(t)
	expect(t, "opened", openPull(t, s.w, openFresh), 201, "number", "1")
	away := hex("f")
	for _, move := range [][2]string{{tipSource, away}, {away, tipSource}} {
		if err := s.pushTo("fresh", move[0], move[1]); err != nil {
			t.Fatal(err)
		}
	}
	s.fb.setTip("fresh", hex("e"))
	expect(t, "two pushes, two revisions", s.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "head", tipSource, "revisions", "3")
	if err := s.retips(t); err != nil {
		t.Fatal(err)
	}
	expect(t, "nothing was added", s.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "head", tipSource, "revisions", "3")
	if n := countOf(s.rec, git.KindPullRetipped); n != 0 {
		t.Errorf("%d entries of a retip, want none", n)
	}
}

// A retip that finds the pull request closed writes nothing, and a branch that is gone leaves the pull request as it is.
func TestARetipOfAClosedPullRequestOrOfABranchThatIsGoneWritesNothing(t *testing.T) {
	s := newHeldServer(t)
	expect(t, "opened", openPull(t, s.w, openFresh), 201, "number", "1")
	expect(t, "another", openPull(t, s.w, `{"title":"Other","source_branch":"topic","target_branch":"trunk"}`), 201, "number", "2")
	s.fb.setTip("fresh", hex("1"))
	s.fb.dropTip("topic")
	s.close(t, 1)
	if err := s.retips(t); err != nil {
		t.Fatal(err)
	}
	expect(t, "closed", s.w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "state", "closed", "head", tipSource, "revisions", "1")
	expect(t, "source gone", s.w.call(t, "GET", "/repositories/payments/pulls/2", ""), 200, "state", "open", "head", tipSource, "revisions", "1")
	if n := countOf(s.rec, git.KindPullRetipped); n != 0 {
		t.Errorf("%d entries of a retip, want none", n)
	}
}

// A read of the tips that cannot be made now (the role is not ready, busy, or the transport failed) is not a failure of the pull request: the
// job queues itself again with one more retry and no attempt of the queue is used; it stops being queued once the pull request is closed or moved.
func TestARetipThatCannotReadQueuesItselfAgainAndStopsWhenThePullRequestMovesOn(t *testing.T) {
	s := newHeldServer(t)
	expect(t, "opened", openPull(t, s.w, openFresh), 201, "number", "1")
	for _, failure := range []error{gitview.ErrNotReady, gitview.ErrBusy, gitview.ErrTooLarge, fmt.Errorf("transport: connection reset")} {
		s.fb.mu.Lock()
		s.fb.err = failure
		s.fb.mu.Unlock()
		before := len(s.q.rawPayloads(git.KindPullRetip))
		if err := s.retips(t); err != nil {
			t.Fatalf("%v: a read that could not be made failed the job: %v", failure, err)
		}
		after := s.q.rawPayloads(git.KindPullRetip)
		if len(after) <= before {
			t.Fatalf("%v: no retip was queued again", failure)
		}
	}
	retries := s.retriesOf(t)
	if !slices.Contains(retries, 1) || !slices.Contains(retries, 2) {
		t.Errorf("the retries counted in the payloads: %v, want them to grow", retries)
	}
	// Once the pull request is closed no further job is queued.
	s.fb.mu.Lock()
	s.fb.err = nil
	s.fb.mu.Unlock()
	s.close(t, 1)
	total := len(s.q.rawPayloads(git.KindPullRetip))
	s.fb.mu.Lock()
	s.fb.err = gitview.ErrBusy
	s.fb.mu.Unlock()
	if err := s.retip(t, s.q.rawPayloads(git.KindPullRetip)[0]); err != nil {
		t.Fatal(err)
	}
	if got := len(s.q.rawPayloads(git.KindPullRetip)); got != total {
		t.Errorf("a retip of a closed pull request queued itself again: %d jobs, had %d", got, total)
	}
}

// retriesOf lists the retry counts the payloads of the retip jobs queued hold.
func (s *heldServer) retriesOf(t *testing.T) []int {
	t.Helper()
	var out []int
	for _, raw := range s.q.rawPayloads(git.KindPullRetip) {
		var p struct {
			Retries int `json:"retries"`
		}
		if err := json.Unmarshal(raw, &p); err != nil {
			t.Fatal(err)
		}
		out = append(out, p.Retries)
	}
	return out
}

// recordedBeside records a push that moves a branch in a unit that has the budget of a push record, and delivers nothing.
func (s *heldServer) recordedBeside(branch, from, to string) error {
	s.fb.setTip(branch, to)
	ctx, cancel := context.WithTimeout(actortest.User(context.Background(), ann, uuid.New()), pushBudget)
	defer cancel()
	return s.units.Do(ctx, s.w.scope, false, func(ctx context.Context, u *work.Unit) error {
		return s.h.RecordTransport(ctx, u, s.repo, map[string][2]string{"refs/heads/" + branch: {from, to}})
	})
}

// lockFree takes, in a unit that has the budget of a push record, what the follow of a push takes: the pull lock of the repository and the
// rows of its pull requests. It fails if the unit waits for them, as it would when a call that holds them is waiting for the key service.
func (s *heldServer) lockFree(t *testing.T) {
	t.Helper()
	ctx, cancel := context.WithTimeout(actortest.User(context.Background(), ann, uuid.New()), pushBudget)
	defer cancel()
	if err := s.units.Do(ctx, s.w.scope, false, func(ctx context.Context, u *work.Unit) error {
		if err := s.h.HoldPullLock(ctx, u, s.repo); err != nil {
			return err
		}
		q := gitdb.New(u.Tx())
		for _, number := range []int32{1, 2} {
			row, err := q.GetPullRequest(ctx, gitdb.GetPullRequestParams{OrgID: u.Organization(), RepositoryID: s.repo, Number: number})
			if err != nil {
				continue
			}
			if _, err = q.LockPullRequestByID(ctx, gitdb.LockPullRequestByIDParams{OrgID: u.Organization(), ID: row.ID}); err != nil {
				return err
			}
		}
		return nil
	}); err != nil {
		t.Fatalf("the locks of the pull requests were not free while a call waited for the key service: %v", err)
	}
}
