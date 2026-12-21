package git_test

import (
	"context"
	"fmt"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/actortest"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
	"github.com/jk-magic-creations/launchway-kernel/kernel/records/entry"
	"github.com/jk-magic-creations/launchway-kernel/kernel/work"
	"github.com/jk-magic-creations/launchway-kernel/modules/git"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitdb"
	"github.com/jk-magic-creations/launchway-kernel/modules/git/gitview"
)

// blockRow holds the row of a pull request in a unit of its own until it is let go, and answers how the unit ended.
func (w *mirrorWorld) blockRow(errs chan<- error, id uuid.UUID, held chan<- struct{}, release <-chan struct{}) {
	errs <- w.tryIn(context.Background(), func(ctx context.Context, u *work.Unit) error {
		if _, err := gitdb.New(u.Tx()).LockPullRequestByID(ctx, gitdb.LockPullRequestByIDParams{OrgID: u.Organization(), ID: id}); err != nil {
			return err
		}
		close(held)
		<-release
		return u.Record(ctx, entry.Entry{Kind: git.KindPullReopened, Target: entry.Ref{Kind: git.TargetPull, ID: id}, Facts: map[string]any{"number": int64(1)}})
	})
}

// writeRead reads what a read job took and writes it in the unit the job returns, and answers how the unit ended.
func (w *mirrorWorld) writeRead(errs chan<- error, payload []byte) {
	write, err := w.h.ReadPulls(context.Background(), w.scope.Organization().ID(), payload)
	if err != nil || write == nil {
		errs <- err
		return
	}
	errs <- w.tryIn(context.Background(), write)
}

// bothRefs is a push of the two refs, each from one commit to another.
func bothRefs(from, to int) map[string][2]string {
	return map[string][2]string{
		"refs/heads/r1": {fmt.Sprintf("%040x", from), fmt.Sprintf("%040x", to)},
		"refs/heads/r2": {fmt.Sprintf("%040x", from), fmt.Sprintf("%040x", to)},
	}
}

// spinWhileQueued gives the other goroutines time to run and queue on the locks they wait for.
func spinWhileQueued() {
	for range 300000 {
		runtime.Gosched()
	}
}

// crossPulls makes the pull requests of the first ref (in name order) the ones with the larger ids, and those of the second the smaller.
func (w *mirrorWorld) crossPulls(t *testing.T, ids []uuid.UUID, each int32) {
	t.Helper()
	w.do(t, func(ctx context.Context, u *work.Unit) error {
		for i := range each {
			if err := w.insertPull(ctx, u, ids[each+i], i+1, "r1", "ta"+strconv.Itoa(int(i))); err != nil {
				return err
			}
			if err := w.insertPull(ctx, u, ids[i], each+i+1, "r2", "tb"+strconv.Itoa(int(i))); err != nil {
				return err
			}
		}
		return nil
	})
}

// A push that moves two refs advances the pull requests of the first and then those of the second, while the write of a read settles the
// pull requests it read in the order of their ids. With the ids in the opposite order to the refs the two would wait for each other in a
// circle if only the push took the pull lock of the repository: every writer of several pull requests takes it first, so one waits for the
// other holding no row. Many rounds of pushes race the writes, and every push is recorded with no deadlock.
func TestAPushOfTwoRefsAndTheWriteOfASettleOverPullRequestsInTheOppositeOrderDoNotDeadlock(t *testing.T) {
	w := newMirrorWorld(t)
	w.h.SetBrowserForTest(&cmpBrowser{got: gitview.Compare{MergeBase: hex("9")}})
	const each = 6
	ids := make([]uuid.UUID, 2*each)
	for i := range ids {
		ids[i] = uuid.New()
	}
	slices.SortFunc(ids, func(a, b uuid.UUID) int { return strings.Compare(a.String(), b.String()) })
	w.crossPulls(t, ids, each)
	racer, _ := w.beside(t)
	push := func(units worktest.Units, from, to int) error {
		ctx, cancel := context.WithTimeout(actortest.User(context.Background(), uuid.New(), uuid.New()), recordBudget)
		defer cancel()
		return units.Do(ctx, w.scope, false, func(ctx context.Context, u *work.Unit) error {
			return w.h.RecordTransport(ctx, u, w.repo.ID, bothRefs(from, to))
		})
	}
	// The pull requests start at head 1 and the first push is from there.
	for round := range 12 {
		from, to := 16+3*round, 17+3*round
		if round == 0 {
			from = 1
		}
		if err := push(w.units, from, to); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		w.do(t, func(ctx context.Context, u *work.Unit) error {
			return w.h.SettlePulls(ctx, u, []byte(`{"repository":"`+w.repo.ID.String()+`"}`))
		})
		raws := w.jobs.payloads(t, git.KindPullRead)
		// A unit that holds the row of the first pull request the write touches (the smallest id) holds the write and then the push at that row:
		// the write comes to it first, and then the push, which holds the pull requests of its first ref by then. Without the pull lock the
		// write, let go first, takes the row and waits for the row of the push, which waits for it.
		held, release, errs := make(chan struct{}), make(chan struct{}), make(chan error, 3)
		go w.blockRow(errs, ids[0], held, release)
		<-held
		go w.writeRead(errs, raws[len(raws)-1])
		spinWhileQueued()
		go func() { errs <- push(racer, to, to+1) }()
		spinWhileQueued()
		close(release)
		for range 3 {
			if err := <-errs; err != nil {
				t.Errorf("round %d: %v", round, err)
			}
		}
		// Make the next round start from where the racing push left the branches.
		if round < 11 {
			next := 16 + 3*(round+1)
			if err := push(w.units, to+1, next); err != nil {
				t.Fatalf("round %d: %v", round, err)
			}
		}
	}
}
