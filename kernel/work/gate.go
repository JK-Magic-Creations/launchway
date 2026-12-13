package work

import (
	"sync"
	"sync/atomic"
)

// gate is what the handle of a piece of work asks before each statement. It lets statements through while it is open and its
// work's context is not done, and shuts once: shutting waits for every statement already let through to be sent, so no
// statement passes the check before the work ends and reaches the transaction after it (after the end check, or the commit).
// The zero gate is shut.
type gate struct {
	mu   sync.RWMutex
	open atomic.Bool
	// done is closed when the context of the work ends; nil for work with no context of its own.
	done <-chan struct{}
}

// err is nil while the gate lets statements through, and ErrUnitEnded once it does not.
func (g *gate) err() error {
	if !g.open.Load() {
		return ErrUnitEnded
	}
	select {
	case <-g.done:
		return ErrUnitEnded
	default:
		return nil
	}
}

// Enter is asked before a statement is sent: when it returns nil the statement may be sent, and Leave must be called once it was.
func (g *gate) Enter() error {
	g.mu.RLock()
	if err := g.err(); err != nil {
		g.mu.RUnlock()
		return err
	}
	return nil
}

// Leave says the statement Enter let through was sent.
func (g *gate) Leave() { g.mu.RUnlock() }

// shut closes the gate, after the statements in flight were sent.
func (g *gate) shut() {
	g.mu.Lock()
	g.open.Store(false)
	g.mu.Unlock()
}
