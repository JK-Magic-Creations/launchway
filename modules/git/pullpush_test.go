package git_test

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"sync"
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

// pushBeside records a push in a unit that runs beside the world's own, and then runs the job that follows it in the pull requests, in a unit of
// its own beside it too.
func (w *mirrorWorld) pushBeside(units worktest.Units, ref, from, to string) error {
	ctx, cancel := context.WithTimeout(actortest.User(context.Background(), uuid.New(), uuid.New()), recordBudget)
	defer cancel()
	if err := units.Do(ctx, w.scope, false, func(ctx context.Context, u *work.Unit) error {
		return w.h.RecordTransport(ctx, u, w.repo.ID, map[string][2]string{ref: {from, to}})
	}); err != nil {
		return err
	}
	for _, raw := range w.events.take() {
		if err := units.Do(ctx, w.scope, false, func(ctx context.Context, u *work.Unit) error { return w.h.FollowPush(ctx, u, raw) }); err != nil {
			return err
		}
	}
	return nil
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
