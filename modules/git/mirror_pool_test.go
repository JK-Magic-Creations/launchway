package git_test

import (
	"context"
	"errors"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/kernel/access/stations"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
)

func TestAMirrorIsNotMadeOrChangedToAPoolThatIsNotThere(t *testing.T) {
	w := newMirrorWorld(t)
	bad := w.settings()
	bad.Pool = uuid.New()
	err := w.try(t, func(ctx context.Context, u *work.Unit) error {
		_, cerr := w.h.CreateMirror(ctx, u, w.repo.ID, bad)
		return cerr
	})
	if !errors.Is(err, git.ErrInvalid) {
		t.Errorf("a mirror made for a pool that is not there: %v, want ErrInvalid", err)
	}
	m := w.create(t, w.settings())
	err = w.try(t, func(ctx context.Context, u *work.Unit) error {
		_, uerr := w.h.UpdateMirror(ctx, u, w.repo.ID, m.ID, bad)
		return uerr
	})
	if !errors.Is(err, git.ErrInvalid) {
		t.Errorf("a mirror changed to a pool that is not there: %v, want ErrInvalid", err)
	}
}

// A pool that is gone is not a reason to queue for ever: the mirror rests as no_pool with the reason recorded, no push changes that, and
// a person who changes the mirror gets it pushed again.
func TestAMirrorWhosePoolIsGoneRestsAsNoPoolAndIsPushedAgainWhenChanged(t *testing.T) {
	w := newMirrorWorld(t)
	m := w.create(t, w.settings())
	item, fence := w.claim(t)
	w.finish(t, item, fence, stations.OutcomeSucceeded, "ok")
	w.poolGone.Store(true)
	w.push(t)
	got := w.read(t, m.ID)
	if got.State != git.MirrorNoPool || got.LastResult != "no_pool" || got.NextDueAt != nil {
		t.Fatalf("the mirror whose pool is gone: %+v", got)
	}
	w.push(t)
	if again := w.read(t, m.ID); again.State != git.MirrorNoPool {
		t.Errorf("a push moved a mirror with no pool: %+v", again)
	}
	if n := countKind(w.kindsOf("git.push_mirror_no_pool"), "git.push_mirror_no_pool"); n != 1 {
		t.Errorf("the reason was recorded %d times, want once", n)
	}
	w.poolGone.Store(false)
	changed := w.settings()
	changed.Refs = []string{"refs/heads/"}
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		_, err := w.h.UpdateMirror(ctx, u, w.repo.ID, m.ID, changed)
		return err
	})
	if back := w.read(t, m.ID); back.State != git.MirrorQueued {
		t.Errorf("a mirror given a pool again: %+v", back)
	}
}

func countKind(kinds []string, kind string) int {
	n := 0
	for _, k := range kinds {
		if k == kind {
			n++
		}
	}
	return n
}
