package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
)

// Eight writers write as fast as they can while the deletion of their Organization begins. Once BeginDeletion has returned
// no write may commit: the rows counted then are the rows the sweep finds, at every isolation level, so nothing is left
// behind (no orphans) and no writer ever succeeded after the state changed.
func TestWritersNeverCommitAfterTheDeletionBeganAtAnyIsolationLevel(t *testing.T) {
	for name, level := range map[string]Isolation{"read committed": ReadCommitted, "repeatable read": RepeatableRead, "serializable": Serializable} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			var committed atomic.Int64
			var started sync.WaitGroup
			var done sync.WaitGroup
			stop := make(chan struct{})
			for i := range 8 {
				started.Add(1)
				done.Add(1)
				go func() {
					defer done.Done()
					writeUntilRefused(t, w, level, i, 0.02, nil, &committed, &started, stop)
				}()
			}
			started.Wait()
			if _, err := w.cell.BeginDeletion(t.Context(), w.a.ID()); err != nil {
				close(stop)
				done.Wait()
				t.Fatal(err)
			}
			atBegin := rowsLeft(t, w, w.a)
			done.Wait()
			close(stop)
			after := rowsLeft(t, w, w.a)
			if after != atBegin || atBegin == 0 {
				t.Fatalf("%d rows when the deletion began and %d after the writers stopped (committed %d)", atBegin, after, committed.Load())
			}
			res, err := w.cell.Sweep(t.Context(), w.a.ID(), SweepOptions{})
			if err != nil || !res.Done || res.Removed != atBegin {
				t.Fatalf("the sweep: %+v, %v: want it to remove exactly the %d rows there were", res, err, atBegin)
			}
		})
	}
}

// writeUntilRefused writes widgets one transaction after another until told to stop or refused because the Organization is
// going; it calls started.Done once, after its first write or on leaving. Each write holds the Organization for hold seconds.
// A refusal because the Organization is going (ErrGone) or a busy one (a lock that timed out behind the deletion: nothing
// committed) is expected; any other error goes to unexpected when it is not nil.
func writeUntilRefused(t *testing.T, w *world, level Isolation, who int, hold float64, unexpected func(error), committed *atomic.Int64, started *sync.WaitGroup, stop <-chan struct{}) {
	first := true
	release := func() {
		if first {
			first = false
			started.Done()
		}
	}
	defer release()
	for n := 0; ; n++ {
		err := InOrg(context.Background(), OrgScope(w.a), Options{Isolation: level, RerunUpTo: 5}, func(ctx context.Context, tx Tx) error {
			// The write takes a moment, so some are always in flight when the deletion begins.
			if e := fixturedb.New(tx).Sleep(ctx, hold); e != nil {
				return e
			}
			_, e := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: w.a.ID(), ID: newID(t), Name: fmt.Sprintf("w%d-%d", who, n)})
			return e
		})
		if err == nil {
			committed.Add(1)
			release()
		}
		select {
		case <-stop:
			return
		default:
		}
		if errors.Is(err, ErrGone) {
			return
		}
		if err != nil && unexpected != nil && !IsBusy(err) {
			unexpected(err)
		}
	}
}
