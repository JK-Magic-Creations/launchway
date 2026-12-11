package operate

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

func TestAJobRunsOnceAndLeavesItsEffectAndNothingElse(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) {
		if err := w.reg.Register("note", noteHandler(&runs), KindOptions{}); err != nil {
			t.Fatal(err)
		}
	}, nil)
	a := w.org("basic-a")
	w.enqueue(a, "note", `"first"`)
	w.enqueue(a, "note", `"second"`)
	if n := w.drain(w.q); n != 2 {
		t.Fatalf("ran %d jobs, want 2", n)
	}
	if runs.Load() != 2 || len(notes(t, a)) != 2 {
		t.Errorf("handler ran %d times and wrote %d notes", runs.Load(), len(notes(t, a)))
	}
	err := tenancy.InOrg(t.Context(), a, tenancy.Options{ReadOnly: true}, func(ctx context.Context, tx tenancy.Tx) error {
		s, err := w.q.Stats(ctx, tx, a)
		if err != nil {
			return err
		}
		if s != (Stats{}) {
			return errors.New("a job is left behind")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
