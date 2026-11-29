package engine

import "context"

// writeLockCtx is writeLock that stops waiting when ctx ends: a caller with a bound is not held behind another writer past
// it. The lock, if it is taken after the caller left, is given back at once.
func (e *Engine) writeLockCtx(ctx context.Context) (func(), error) {
	if e.db.pg {
		return func() {}, nil
	}
	got := make(chan struct{})
	go func() {
		e.writeMu.Lock()
		close(got)
	}()
	select {
	case <-got:
		return e.writeMu.Unlock, nil
	case <-ctx.Done():
		go func() { <-got; e.writeMu.Unlock() }()
		return nil, ctx.Err()
	}
}
