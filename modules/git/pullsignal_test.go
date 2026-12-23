package git_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/module"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// tested runs the job of the number given and answers the signals it sent.
func (w *mirrorWorld) tested(t *testing.T, i int) ([]git.PullTestSignal, error) {
	t.Helper()
	w.events.take()
	write, err := w.h.TestPull(t.Context(), w.scope.Organization().ID(), w.jobs.rawPayloads(git.KindPullTest)[i])
	if err != nil {
		return nil, err
	}
	if write != nil {
		w.do(t, write)
	}
	var out []git.PullTestSignal
	for _, raw := range w.events.take() {
		var body module.SignalBody
		var ev git.PullTestSignal
		if err = errors.Join(json.Unmarshal(raw, &body), json.Unmarshal(body.Payload, &ev)); err != nil || body.Signal != git.SignalPullTestMerge {
			t.Fatalf("the signal %s: %v", raw, err)
		}
		out = append(out, ev)
	}
	return out, nil
}

// A push to the source of a pull request has the change merged with the target, under a ref of the server's own, and the signal carries what a
// run needs: both commits, the merge, what the pull request changes and what the pusher holds. A push to the target has nothing merged.
func TestAPushToThePullRequestHasItMergedWithItsTargetToBeTested(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &fakeBrowser{merged: gitview.Prepared{Ref: "refs/launchway/pull/1/merge", Commit: hex("8"), Parent: hex("2"), Old: hex("0"), Kept: true},
		published: gitview.Published{Changed: []string{"web/a.ts"}, ChangedKnown: true}}
	w.h.SetBrowserForTest(fb)
	w.pull(t, 1, "topic", "main", "open")
	events := w.recordedEvents(t, "refs/heads/topic", hex("1"), hex("3"))
	ev := refEvent(t, events[0])
	w.deliver(t, events...)
	if n := w.jobs.count(git.KindPullTest); n != 1 {
		t.Fatalf("%d merges to test after a push to the source, want 1", n)
	}
	got, err := w.tested(t, 0)
	if err != nil || len(got) != 1 {
		t.Fatalf("%d signals, %v", len(got), err)
	}
	s := got[0]
	if s.Repository != w.repo.ID || s.Number != 1 || s.Order != 1 || s.Head != hex("3") || s.Base != hex("2") || s.Into != "main" || s.Commit != hex("8") || s.Ref != "refs/launchway/pull/1/merge" {
		t.Errorf("the signal: %+v", s)
	}
	if !s.ChangedKnown || !slices.Equal(s.Changed, []string{"web/a.ts"}) || s.Pusher != ev.Pusher || s.PusherKind != ev.PusherKind || !slices.Equal(s.Holds, ev.Holds) {
		t.Errorf("what it changes and who pushed: %+v, the push %+v", s, ev)
	}
	if m := fb.lastMerge; m.Keep != s.Ref || m.Source != "topic" || m.Target != "main" || m.Head != hex("3") || m.Method != gitview.MergeCommit || m.Check() != nil {
		t.Errorf("the merge asked for: %+v (%v)", m, m.Check())
	}
	if n := w.entriesOf(git.KindPullTestMerged); n != 1 {
		t.Errorf("%d entries of the merge, want 1", n)
	}
	w.deliver(t, w.recordedEvents(t, "refs/heads/main", hex("2"), hex("4"))...)
	if n := w.jobs.count(git.KindPullTest); n != 1 {
		t.Errorf("%d merges to test after a push to the target, want no other", n)
	}
}

// A change with conflicts says nothing and is not tried again; a repository that does not answer is tried again; and a change that is no
// longer what the source is at is left to the job of the newer one.
func TestAMergeToTestThatCannotBeMadeSaysNothing(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &fakeBrowser{mergeErr: gitview.Unmergeable(gitview.Conflicts, "it has conflicts")}
	w.h.SetBrowserForTest(fb)
	w.pull(t, 1, "topic", "main", "open")
	w.deliver(t, w.recordedEvents(t, "refs/heads/topic", hex("1"), hex("3"))...)
	if got, err := w.tested(t, 0); err != nil || len(got) != 0 || fb.times("publish") != 0 {
		t.Errorf("a change with conflicts: %d signals, %v", len(got), err)
	}
	fb.mergeErr = gitview.ErrBusy
	if _, err := w.tested(t, 0); !errors.Is(err, gitview.ErrBusy) {
		t.Errorf("a repository that is busy: %v, want the job tried again", err)
	}
	fb.mergeErr, fb.merged = nil, gitview.Prepared{Ref: "refs/launchway/pull/1/merge", Commit: hex("8"), Parent: hex("2"), Kept: true}
	w.deliver(t, w.recordedEvents(t, "refs/heads/topic", hex("3"), hex("5"))...)
	if got, err := w.tested(t, 0); err != nil || len(got) != 0 || w.entriesOf(git.KindPullTestMerged) != 0 {
		t.Errorf("a change that was replaced: %d signals, %v", len(got), err)
	}
	if got, err := w.tested(t, 1); err != nil || len(got) != 1 || got[0].Head != hex("5") || got[0].Order != 2 {
		t.Errorf("the newer change: %+v, %v", got, err)
	}
}

// A pull request is merged to be tested when it is opened, for the one who opened it.
func TestAnOpenedPullRequestIsMergedWithItsTargetToBeTested(t *testing.T) {
	s, q := newReviewServer(t), &fakeQueue{}
	s.h.SetQueueForTest(q)
	expect(t, "ann closes the first", s.w.as(t, "ann", "POST", pullOne+"/close", ""), 200)
	expect(t, "ann opens", s.w.as(t, "ann", "POST", "/repositories/payments/pulls", opening), 201, "number", "2")
	raw := q.payloads(t, git.KindPullTest)
	if len(raw) != 1 {
		t.Fatalf("%d merges to test, want 1", len(raw))
	}
	var task struct {
		Number int32 `json:"number"`
		Test   int64 `json:"test"`
		By     struct {
			ID string `json:"id"`
		} `json:"by"`
	}
	if err := json.Unmarshal(raw[0], &task); err != nil || task.Number != 2 || task.Test != 1 || task.By.ID != ann.String() {
		t.Errorf("the merge to test: %s %v", raw[0], err)
	}
}
