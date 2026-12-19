package core

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
)

// A steady stream of writers at the levels that read the Organization's row for a snapshot (repeatable read and serializable)
// must not keep the deletion waiting: the deletion takes the Organization's lock exclusively, and the writers wait behind it,
// so it finishes in a moment however many writers there are. Sixteen writers keep a write in flight at every instant.
func TestAStreamOfWritersNeverKeepTheDeletionWaiting(t *testing.T) {
	for name, level := range map[string]Isolation{"repeatable read": RepeatableRead, "serializable": Serializable} {
		t.Run(name, func(t *testing.T) {
			w := newWorld(t)
			var committed atomic.Int64
			var started, done sync.WaitGroup
			stop := make(chan struct{})
			for i := range 16 {
				started.Add(1)
				done.Add(1)
				go func() {
					defer done.Done()
					holdUntilRefused(t, w, level, i, &committed, &started, stop)
				}()
			}
			started.Wait()
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			begun := time.Now()
			_, err := w.cell.BeginDeletion(ctx, w.a.ID())
			took := time.Since(begun)
			close(stop)
			done.Wait()
			if err != nil {
				t.Fatalf("the deletion did not begin in %s with writers running: %v", took, err)
			}
			if took > time.Second {
				t.Fatalf("the deletion waited %s for the writers", took)
			}
			if testing.Verbose() {
				t.Logf("deletion began after %s", took)
			}
			if errors.Is(err, ErrGone) {
				t.Fatal("the deletion was refused")
			}
		})
	}
}

// holdUntilRefused is writeUntilRefused with writes that each hold the Organization for a tenth of a second, so the writers
// overlap: at every instant some writer holds the Organization, the stream the deletion must get through.
func holdUntilRefused(t *testing.T, w *world, level Isolation, who int, committed *atomic.Int64, started *sync.WaitGroup, stop <-chan struct{}) {
	first := true
	release := func() {
		if first {
			first = false
			started.Done()
		}
	}
	defer release()
	for {
		err := InOrg(context.Background(), OrgScope(w.a), Options{Isolation: level, RerunUpTo: 5}, func(ctx context.Context, tx Tx) error {
			if e := fixturedb.New(tx).Sleep(ctx, 0.1); e != nil {
				return e
			}
			_, e := fixturedb.New(tx).CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: w.a.ID(), ID: newID(t), Name: fmt.Sprintf("h%d", who)})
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
	}
}
