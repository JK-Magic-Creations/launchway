package work

import (
	"context"
	"errors"
	"runtime"
	"testing"

	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
)

// The end of a unit waits for a statement its handle let through: once Close returns, no statement that passed the unit's check
// before it is still on its way to the transaction, so none reaches it after the end check or the commit. A guarded handle
// enters the gate before it sends a statement and leaves it once the statement was sent (data's TestAGuardedHandleSendsInsideItsGate);
// here a statement is in flight between the two.
func TestCloseWaitsForTheStatementInFlight(t *testing.T) {
	u := &Unit{}
	u.gate.open.Store(true)
	end := &End{u: u}
	if err := u.gate.Enter(); err != nil {
		t.Fatal(err)
	}
	closed := make(chan struct{})
	closing := spawn.Go(t.Context(), "close", func(context.Context) error { end.Close(); close(closed); return nil })
	returned := func() bool {
		select {
		case <-closed:
			return true
		default:
			return false
		}
	}
	// Close is waiting once a writer is pending on the gate: a reader can no longer get in. Until then it must not have returned.
	for {
		if returned() {
			u.gate.Leave()
			t.Fatal("Close returned while a statement it let through was still being sent")
		}
		if !u.gate.mu.TryRLock() {
			break
		}
		u.gate.mu.RUnlock()
		runtime.Gosched()
	}
	if returned() {
		t.Fatal("Close returned while a statement it let through was still being sent")
	}
	u.gate.Leave()
	if err := closing.Wait(t.Context()); err != nil {
		t.Fatal(err)
	}
	if err := u.gate.Enter(); !errors.Is(err, ErrUnitEnded) {
		t.Errorf("a statement after Close: %v", err)
	}
	if err := u.Err(); !errors.Is(err, ErrUnitEnded) {
		t.Errorf("the unit after Close: %v", err)
	}
}
