package operate

import (
	"sync/atomic"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/worktest"
)

// Every run is a unit of work with the end check: a handler that changes a row of a table behind the wall that is not
// bookkeeping and records nothing fails its attempt, and its change does not commit.
func TestAJobThatChangesARowAndRecordsNothingFails(t *testing.T) {
	var runs atomic.Int64
	w := newWorld(t, func(w *world) {
		if err := w.reg.register("note", noteHandler(&runs), KindOptions{}); err != nil {
			t.Fatal(err)
		}
	}, func(c *Config) {
		c.Units = worktest.Checker(t, c.Cell) // the notes are not bookkeeping here
	})
	a := w.org("unit-a")
	w.enqueue(a, "note", `"silent"`, MaxAttempts(1))
	w.drain(w.q)
	if runs.Load() != 1 || len(notes(t, a)) != 0 || w.obs.count(Failed) != 1 {
		t.Errorf("ran %d times, left %d notes, %d failed", runs.Load(), len(notes(t, a)), w.obs.count(Failed))
	}
}
