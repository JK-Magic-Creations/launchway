package git_test

import (
	"fmt"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// A burst of pull requests finds the server making as many merges as it will. None is given up for that: each is queued again, at no cost of
// an attempt, however often it takes, and is tested once there is a place. The merges are asked for as work nobody waits for.
func TestABurstOfPullRequestsIsAllTestedHoweverBusyTheServerIs(t *testing.T) {
	w := newMirrorWorld(t)
	fb := &fakeBrowser{merged: gitview.Prepared{Ref: "refs/launchway/pull/1/merge", Commit: hex("8"), Parent: hex("2"), Kept: true}}
	w.h.SetBrowserForTest(fb)
	const burst = 12
	for n := range burst {
		w.pull(t, int32(n)+1, "topic", fmt.Sprintf("main-%d", n), "open")
	}
	w.deliver(t, w.recordedEvents(t, "refs/heads/topic", hex("1"), hex("3"))...)
	if n := w.jobs.count(git.KindPullTest); n != burst {
		t.Fatalf("%d merges to test, want %d", n, burst)
	}
	done := 0
	run := func(first, last int) {
		for i := first; i < last; i++ {
			got, err := w.tested(t, i)
			if err != nil {
				t.Fatalf("job %d: %v", i, err)
			}
			done += len(got)
		}
	}
	// Seven rounds that all find it busy, or not there: more than a job has attempts.
	busy := []error{gitview.ErrBusy, gitview.ErrNotReady, gitview.ErrBusy, gitview.ErrBusy, gitview.ErrBusy, gitview.ErrBusy, gitview.ErrBusy}
	from := 0
	for _, why := range busy {
		fb.mergeErr = why
		run(from, from+burst)
		from += burst
		if n := w.jobs.count(git.KindPullTest); n != from+burst {
			t.Fatalf("%d merges queued after %d that found no place, want %d", n, from, from+burst)
		}
	}
	fb.mergeErr, fb.publishErr = nil, gitview.ErrBusy
	run(from, from+burst)
	from += burst
	fb.publishErr = nil
	run(from, from+burst)
	if done != burst || w.entriesOf(git.KindPullTestEnded) != 0 {
		t.Errorf("%d of %d pull requests were tested, %d given up", done, burst, w.entriesOf(git.KindPullTestEnded))
	}
	if !fb.callers[len(fb.callers)-1].Unattended {
		t.Error("the merge was not asked for as work nobody waits for")
	}

	// A day of it ends the tries, and says so.
	fb.mergeErr = gitview.ErrBusy
	w.deliver(t, w.recordedEvents(t, "refs/heads/topic", hex("3"), hex("5"))...)
	last := w.jobs.count(git.KindPullTest) - 1
	w.clk.Advance(25 * time.Hour)
	if _, err := w.tested(t, last); err != nil {
		t.Fatal(err)
	}
	if n := w.jobs.count(git.KindPullTest); n != last+1 || w.entriesOf(git.KindPullTestEnded) != 1 {
		t.Errorf("after a day: %d merges queued, %d given up", n-last-1, w.entriesOf(git.KindPullTestEnded))
	}
}
