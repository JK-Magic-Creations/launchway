package engine

func (e *Engine) waitChan() <-chan struct{} {
	e.wakeMu.Lock()
	defer e.wakeMu.Unlock()
	return e.wake
}

// broadcast wakes every long poll that waits on the shared channel: the deploy
// runners' polls, which are few. Lease does not wait on it (see leasewait.go).
func (e *Engine) broadcast() {
	e.wakeMu.Lock()
	close(e.wake)
	e.wake = make(chan struct{})
	e.wakeMu.Unlock()
}

// notify says that work may have become available, without saying what: the
// deploy polls all look, and one waiting Station of each kind looks.
func (e *Engine) notify() {
	e.broadcast()
	e.leases.wakeOnePerKind(nil)
}

// notifyQueued is notify for steps a command has just queued, which it can
// describe, so that only the Stations that could take them look.
func (e *Engine) notifyQueued(c *cmd) {
	e.broadcast()
	e.wakeLeases(c.wakeHint())
}

// wakeLeases wakes the Stations that may take newly queued steps; a missing
// hint (an older server sent none) wakes one Station of each kind.
func (e *Engine) wakeLeases(h *wakeHint) {
	if h == nil {
		e.leases.wakeOnePerKind(nil)
		return
	}
	e.leases.wakeFor(e, *h, leaseHops)
}
