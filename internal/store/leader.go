package store

import (
	"context"
	"database/sql"
	"sync"
)

// Leader says whether this process holds a PostgreSQL session advisory lock, which one process at a
// time can. The lock is held on a connection of its own and goes with it: a process that dies, or
// loses the database, gives it up without saying so, and another process takes it at its next try.
type Leader struct {
	db  *sql.DB
	key int64
	// legacy are the numbers servers before this one used for the same leadership (see LockScalingLegacy).
	legacy []int64
	mu     sync.Mutex
	conn   *sql.Conn
	solo   bool
}

// NewLeader makes a leader check for the advisory lock key. legacy are the numbers older servers lead by: before it takes the
// leadership this process looks that none of them is held (it takes each for an instant and gives it back, never keeps it, so
// it blocks nothing else that uses the number), and a held one means an older server leads and this one does not. The look is
// made when the leadership is taken, not each time it is asked: an older server that starts later is a downgrade, and then
// two lead until this one restarts.
func NewLeader(db *sql.DB, key int64, legacy ...int64) *Leader {
	return &Leader{db: db, key: key, legacy: legacy}
}

// AlwaysLeader is the check for a database only one process can use (SQLite): it always leads.
func AlwaysLeader() *Leader { return &Leader{solo: true} }

// Lead reports whether this process leads now, trying for the lock when it does not hold it.
func (l *Leader) Lead(ctx context.Context) bool {
	if l.solo {
		return true
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.conn != nil {
		// The lock lives as long as the connection: a connection that answers still holds it.
		if err := l.conn.PingContext(ctx); err == nil {
			return true
		}
		l.drop()
	}
	conn, err := l.db.Conn(ctx)
	if err != nil {
		return false
	}
	for _, old := range l.legacy {
		var free bool
		if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, old).Scan(&free); err != nil || !free {
			_ = conn.Close()
			return false
		}
		_, _ = conn.ExecContext(ctx, `SELECT pg_advisory_unlock($1)`, old)
	}
	var got bool
	if err := conn.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1)`, l.key).Scan(&got); err != nil || !got {
		_ = conn.Close()
		return false
	}
	l.conn = conn
	return true
}

// Release gives the lock up, when the process shuts down.
func (l *Leader) Release() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.drop()
}

func (l *Leader) drop() {
	if l.conn == nil {
		return
	}
	_, _ = l.conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1)`, l.key)
	_ = l.conn.Close()
	l.conn = nil
}
