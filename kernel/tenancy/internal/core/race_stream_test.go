package core

import (
	"context"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A steady stream of writers at the levels that read the Organization's row for a snapshot (repeatable read and serializable)
// must not keep the deletion waiting: the deletion takes the Organization's lock exclusively, and the writers wait behind it,
// so it finishes in a moment however many writers there are. Sixteen writers, each holding the Organization for a tenth of a
// second, keep a write in flight at every instant; the pool has a connection for each, so the deletion does not first queue
// for one. No write commits once the deletion began.
func TestAStreamOfWritersNeverKeepTheDeletionWaiting(t *testing.T) {
	for name, level := range map[string]Isolation{"repeatable read": RepeatableRead, "serializable": Serializable} {
		t.Run(name, func(t *testing.T) {
			w := newWorldConns(t, 20)
			var committed atomic.Int64
			var started, done sync.WaitGroup
			stop := make(chan struct{})
			for i := range 16 {
				started.Add(1)
				done.Add(1)
				go func() {
					defer done.Done()
					writeUntilRefused(t, w, level, i, 0.1, func(err error) { t.Errorf("a writer failed for a reason other than the deletion: %v", err) }, &committed, &started, stop)
				}()
			}
			started.Wait()
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			begun := time.Now()
			_, err := w.cell.BeginDeletion(ctx, w.a.ID())
			took := time.Since(begun)
			if err != nil {
				close(stop) // the writers end on their own only once the Organization is going
				done.Wait()
				t.Fatalf("the deletion did not begin in %s with writers running: %v", took, err)
			}
			atBegin := rowsLeft(t, w, w.a)
			done.Wait()
			close(stop)
			after := rowsLeft(t, w, w.a)
			if took > time.Second {
				t.Errorf("the deletion waited %s for the writers", took)
			}
			if after != atBegin || atBegin == 0 {
				t.Errorf("%d rows when the deletion began and %d after the writers stopped (committed %d)", atBegin, after, committed.Load())
			}
		})
	}
}
