package git_test

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/recordtest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// recordBudget is far longer than the five seconds a push record has, so a record that has to wait for a read that is held would fail it.
const recordBudget = 30 * time.Second

// beside makes units that can run at the same time as the world's own: one recorder runs the units that use it one at a time.
func (w *mirrorWorld) beside(t *testing.T) (worktest.Units, *recordtest.MemoryRecorder) {
	t.Helper()
	rec := recordtest.Memory()
	if err := rec.Registry().Declare(git.Name, git.Module{}.Manifest().Records...); err != nil {
		t.Fatal(err)
	}
	units := w.units
	units.Recorder = rec
	return units, rec
}

func (w *mirrorWorld) pushBeside(units worktest.Units, ref, from, to string) error {
	ctx, cancel := context.WithTimeout(actortest.User(context.Background(), uuid.New(), uuid.New()), recordBudget)
	defer cancel()
	return units.Do(ctx, w.scope, false, func(ctx context.Context, u *work.Unit) error {
		return w.h.RecordTransport(ctx, u, w.repo.ID, map[string][2]string{ref: {from, to}})
	})
}

func countOf(rec *recordtest.MemoryRecorder, kind entry.Kind) int {
	n := 0
	for _, e := range rec.Entries() {
		if e.Kind == kind {
			n++
		}
	}
	return n
}

// holdingBrowser reads the tips the branches are at now, and on its first comparison holds the reader until the test lets it go: a pull
// request being opened has then read the tips of its branches and has not yet been made.
type holdingBrowser struct {
	*fakeBrowser
	armed   atomic.Bool
	once    sync.Once
	reading chan struct{}
	proceed chan struct{}
}

func (b *holdingBrowser) tipOf(ref string) string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.tips[ref]
}

func (b *holdingBrowser) Compare(ctx context.Context, c gitview.Caller, q gitview.CompareQuery) (gitview.Compare, error) {
	got, err := b.fakeBrowser.Compare(ctx, c, q)
	got.Base, got.Head = b.tipOf(q.Base), b.tipOf(q.Head)
	if b.armed.Load() {
		b.once.Do(func() {
			close(b.reading)
			<-b.proceed
		})
	}
	return got, err
}

// A push to a branch a pull request names is recorded, with its entry, while the read of a pull request being opened is held for longer than
// a record may take: the opening holds no lock of the repository while Git works. The pull request is then made at the tip the push left,
// the branches having been read again.
func TestAPushIsRecordedWhileAnOpenReadsGit(t *testing.T) {
	var h *git.Hosting
	fb := &holdingBrowser{fakeBrowser: &fakeBrowser{compare: gitview.Compare{Base: tipTarget, Head: tipSource, MergeBase: tipTarget, Ahead: 1}, tips: tipsOf("topic")},
		reading: make(chan struct{}), proceed: make(chan struct{})}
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
	// A pull request from topic to another branch already exists, so a push to topic does take the lock of the repository.
	fb.setTip("other", tipTarget)
	expect(t, "an earlier pull request", openPull(t, w, `{"title":"Earlier","source_branch":"topic","target_branch":"other"}`), 201, "number", "1")
	fb.armed.Store(true)
	opened := make(chan answer, 1)
	var letGo sync.Once
	proceed := func() { letGo.Do(func() { close(fb.proceed) }) }
	defer proceed()
	go func() { opened <- openPull(t, w, opening) }()
	<-fb.reading
	// The opening has read the tips of its branches and holds no lock. The branch moves and the push is recorded, while the read is held.
	newTip := hex("a")
	fb.setTip("topic", newTip)
	ctx, cancel := context.WithTimeout(actortest.User(t.Context(), ann, uuid.New()), recordBudget)
	defer cancel()
	if err = units.Do(ctx, w.scope, false, func(ctx context.Context, u *work.Unit) error {
		return h.RecordTransport(ctx, u, repo, map[string][2]string{"refs/heads/topic": {tipSource, newTip}})
	}); err != nil {
		t.Fatalf("a push could not be recorded while a read was held: %v", err)
	}
	if n := countOf(rec, git.KindPushRefUpdated); n != 1 {
		t.Errorf("%d entries of the push, want 1", n)
	}
	proceed()
	expect(t, "the pull request is opened", <-opened, 201, "number", "2", "head", newTip, "revisions", "1")
	expect(t, "the earlier pull request was moved by the push", w.call(t, "GET", "/repositories/payments/pulls/1", ""), 200, "head", newTip, "revisions", "2")
}

// A branch that keeps moving while a pull request is made is not waited for: the branches are read twice, and the answer is a conflict that
// says to try again, with no pull request made.
func TestAnOpenWhoseBranchKeepsMovingIsAskedToTryAgain(t *testing.T) {
	_, fb := pullWorld(t)
	moving := &movingBrowser{fakeBrowser: fb}
	w := newServerWorldWith(t, git.WithBrowser(git.Module{}, moving))
	expect(t, "create", w.call(t, "POST", "/repositories", `{"name":"payments","default_branch":"trunk"}`, "Idempotency-Key", key()), 201)
	expect(t, "moving", openPull(t, w, opening), 409, "detail~", "Try again")
	if n := moving.reads.Load(); n != 2 {
		t.Errorf("the branches were read %d times, want twice", n)
	}
	expect(t, "no pull request was made", w.call(t, "GET", "/repositories/payments/pulls/1", ""), 404)
}

// movingBrowser moves the source branch after every comparison, as a branch pushed to all the time does.
type movingBrowser struct {
	*fakeBrowser
	reads atomicInt
}

func (m *movingBrowser) Compare(ctx context.Context, c gitview.Caller, q gitview.CompareQuery) (gitview.Compare, error) {
	got, err := m.fakeBrowser.Compare(ctx, c, q)
	next := m.reads.Add(1)
	m.mu.Lock()
	got.Head = m.tips[q.Head]
	m.mu.Unlock()
	m.setTip("topic", fmt.Sprintf("%040x", 4096+next))
	return got, err
}

// The read of the settle job is held for longer than a record may take, and a push that moves the pull request being read is recorded
// meanwhile: the job holds no transaction and no lock while it reads, so the push neither waits nor is lost; the revision it gave is
// read by the next run.
func TestAPushIsRecordedWhileTheSettleJobReadsGit(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}, entered: make(chan struct{}), release: make(chan struct{})}
	w.h.SetBrowserForTest(fb)
	id := w.pull(t, 1, "topic", "main", "open")
	w.moved(t, "refs/heads/topic", hex("1"), hex("3"))
	read := make(chan error, 1)
	var letGo sync.Once
	proceed := func() { letGo.Do(func() { close(fb.release) }) }
	defer proceed()
	go func() { read <- w.trySettle(context.Background()) }()
	<-fb.entered
	units, rec := w.beside(t)
	if err := w.pushBeside(units, "refs/heads/topic", hex("3"), hex("4")); err != nil {
		t.Fatalf("a push could not be recorded while the settle job read Git: %v", err)
	}
	if n := countOf(rec, git.KindPushRefUpdated); n != 1 {
		t.Errorf("%d entries of the push, want 1", n)
	}
	proceed()
	if err := <-read; err != nil {
		t.Fatal(err)
	}
	if got := w.pending(t, id); !slices.Equal(got, []int32{3}) {
		t.Errorf("pending after the first read and a push: %v, want the revision the push gave", got)
	}
	w.settle(t)
	w.wants(t, "after the revision the push gave was read", 1, hex("4"), hex("2"), hex("9"), 3)
}

// A push to a branch no live pull request names asks one indexed question and takes no lock of any pull request: it is recorded while the
// lock of the repository is held by another unit. A push to a branch a pull request names does take it, and waits for that unit.
func TestAPushToABranchNoPullRequestNamesTakesNoPullLock(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}})
	w.pull(t, 1, "topic", "main", "open")
	w.pull(t, 2, "old", "main", "closed")
	held, release, ended := make(chan struct{}), make(chan struct{}), make(chan error, 1)
	var letGo sync.Once
	let := func() { letGo.Do(func() { close(release) }) }
	defer let()
	holding := func(ctx context.Context, u *work.Unit) error {
		if err := w.h.LockPullRepository(ctx, u, w.repo.ID); err != nil {
			return err
		}
		close(held)
		<-release
		return nil
	}
	go func() { ended <- w.tryIn(context.Background(), holding) }()
	<-held
	units, rec := w.beside(t)
	for _, ref := range []string{"refs/heads/unrelated", "refs/heads/old", "refs/tags/topic"} {
		if err := w.pushBeside(units, ref, hex("1"), hex("5")); err != nil {
			t.Fatalf("a push to %s waited for a lock it has no use for: %v", ref, err)
		}
	}
	if n := countOf(rec, git.KindPushRefUpdated); n != 3 {
		t.Errorf("%d entries of the pushes, want 3", n)
	}
	// A branch a pull request names takes the lock: it does not finish while the unit that holds it is open.
	pushed := make(chan error, 1)
	go func() { pushed <- w.pushBeside(units, "refs/heads/topic", hex("1"), hex("6")) }()
	for range 200000 {
		if len(pushed) > 0 {
			break
		}
		runtime.Gosched()
	}
	if len(pushed) > 0 {
		t.Error("a push to a branch a pull request names did not wait for the lock of the repository")
	}
	let()
	if err := <-ended; err != nil {
		t.Fatal(err)
	}
	if err := <-pushed; err != nil {
		t.Fatal(err)
	}
	w.wants(t, "the pull request the push moved", 1, hex("6"), hex("2"), hex("2"), 2)
}

// Two settle runs and a push over the same pull requests, each writing them in the order its own work gave, do not wait for one another in
// a circle: every writer takes pull requests in the order of their ids, and a revision a run settles is settled once.
func TestTwoSettleRunsAndAPushOverTheSamePullRequestsDoNotDeadlock(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}}
	w.h.SetBrowserForTest(fb)
	const many = 20
	for i := range many {
		w.pull(t, int32(i+1), "topic", "target"+strconv.Itoa(i), "open")
	}
	other, _ := w.beside(t)
	third, _ := w.beside(t)
	tip := hex("1")
	for round := range 8 {
		next := fmt.Sprintf("%040x", 16+2*round)
		w.moved(t, "refs/heads/topic", tip, next)
		w.do(t, func(ctx context.Context, u *work.Unit) error {
			return w.h.SettlePulls(ctx, u, []byte(`{"repository":"`+w.repo.ID.String()+`"}`))
		})
		raws := w.jobs.payloads(t, git.KindPullRead)
		writeOne, err := w.h.ReadPulls(t.Context(), w.scope.Organization().ID(), reversed(t, raws[len(raws)-1]))
		if err != nil {
			t.Fatal(err)
		}
		writeTwo, err := w.h.ReadPulls(t.Context(), w.scope.Organization().ID(), raws[len(raws)-1])
		if err != nil {
			t.Fatal(err)
		}
		after := fmt.Sprintf("%040x", 17+2*round)
		start, errs := make(chan struct{}), make(chan error, 3)
		run := func(f func() error) {
			go func() {
				<-start
				errs <- f()
			}()
		}
		run(func() error { return w.tryIn(context.Background(), writeOne) })
		run(func() error {
			return other.Do(actortest.User(context.Background(), uuid.New(), uuid.New()), w.scope, false, writeTwo)
		})
		run(func() error { return w.pushBeside(third, "refs/heads/topic", next, after) })
		close(start)
		for range 3 {
			if err = <-errs; err != nil {
				t.Errorf("round %d: %v", round, err)
			}
		}
		tip = after
	}
}

// reversed is the payload of a read job with its revisions in the opposite order, as a run that took them in another order gives them.
func reversed(t *testing.T, raw []byte) []byte {
	t.Helper()
	return reverseRevisions(t, raw)
}
