package online

// The roster of running servers (cell_servers) and the record of what operators decided (migration_actions). Both are read and
// written on the database's clock.

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
)

// Roster is the table of running servers.
type Roster struct {
	Q  Execer
	PG bool
}

func (r Roster) rb(q string) string { return store.Rebind(r.PG, q) }

// RunnerRole is the role a server's online runner records in the roster, in a row of its own.
const RunnerRole = "online-runner"

// Beat writes the server's row: its build, the newest schema it knows and that it is alive now.
func (r Roster) Beat(ctx context.Context, id, build string, schema int, roles string) error {
	n := NowSQL(r.PG)
	_, err := r.Q.ExecContext(ctx, r.rb(`INSERT INTO cell_servers(server_id, build, schema_known, roles, started_at, seen_at) VALUES(?, ?, ?, ?, `+n+`, `+n+`)
		ON CONFLICT(server_id) DO UPDATE SET build = excluded.build, schema_known = excluded.schema_known, roles = excluded.roles, seen_at = excluded.seen_at`),
		id, build, schema, roles)
	return err
}

// Prune removes the rows of servers not seen for longer than silent milliseconds.
func (r Roster) Prune(ctx context.Context, silent int64) error {
	_, err := r.Q.ExecContext(ctx, r.rb(`DELETE FROM cell_servers WHERE seen_at < `+NowSQL(r.PG)+` - ?`), silent)
	return err
}

// Below lists the servers seen within live milliseconds whose newest known schema is below v: the ones a change that needs v
// would break. A server that has never written a row (a build before the roster) is not here; the caller also looks at the
// database's connections.
func (r Roster) Below(ctx context.Context, v int, live int64) ([]string, error) {
	rows, err := r.Q.QueryContext(ctx, r.rb(`SELECT server_id || ' (build ' || build || ', schema ' || CAST(schema_known AS TEXT) || ')' FROM cell_servers
		WHERE schema_known < ? AND seen_at > `+NowSQL(r.PG)+` - ? AND roles NOT LIKE '%`+RunnerRole+`%' ORDER BY server_id`), v, live)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			return nil, err
		}
		out = append(out, s)
	}
	return out, rows.Err()
}

// Actions is the table of operator decisions.
type Actions struct {
	Q  Execer
	PG bool
}

// Action is one decision.
type Action struct {
	ID        string `json:"id"`
	At        int64  `json:"at_ms"`
	Actor     string `json:"actor"`
	Action    string `json:"action"` // release or retry
	Migration int    `json:"migration"`
	Step      string `json:"step,omitempty"`
	Reason    string `json:"reason"`
	AuditedAt int64  `json:"audited_at_ms,omitempty"`
}

// Record writes a decision.
func (a Actions) Record(ctx context.Context, id, actor, action string, migration int, step, reason string) error {
	_, err := a.Q.ExecContext(ctx, store.Rebind(a.PG, `INSERT INTO migration_actions(id, at, actor, action, migration, step, reason) VALUES(?, `+NowSQL(a.PG)+`, ?, ?, ?, ?, ?)`),
		id, actor, action, migration, step, reason)
	return err
}

// Released says whether an operator released migration n.
func (a Actions) Released(ctx context.Context, n int) (bool, error) {
	var c int
	err := a.Q.QueryRowContext(ctx, store.Rebind(a.PG, `SELECT count(*) FROM migration_actions WHERE action = 'release' AND migration = ?`), n).Scan(&c)
	return c > 0, err
}

// Unaudited lists the decisions not yet written to the audit log.
func (a Actions) Unaudited(ctx context.Context) ([]Action, error) {
	rows, err := a.Q.QueryContext(ctx, `SELECT id, at, actor, action, migration, step, reason FROM migration_actions WHERE audited_at = 0 ORDER BY at`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Action
	for rows.Next() {
		var x Action
		if err := rows.Scan(&x.ID, &x.At, &x.Actor, &x.Action, &x.Migration, &x.Step, &x.Reason); err != nil {
			return nil, err
		}
		out = append(out, x)
	}
	return out, rows.Err()
}

// ClaimAudit marks a decision as being written to the audit log, so that servers starting together write it once; it reports
// whether this caller got it. ReleaseAudit gives it back if the write failed.
func (a Actions) ClaimAudit(ctx context.Context, id string) (bool, error) {
	res, err := a.Q.ExecContext(ctx, store.Rebind(a.PG, `UPDATE migration_actions SET audited_at = `+NowSQL(a.PG)+` WHERE id = ? AND audited_at = 0`), id)
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}

// ReleaseAudit undoes ClaimAudit.
func (a Actions) ReleaseAudit(ctx context.Context, id string) error {
	_, err := a.Q.ExecContext(ctx, store.Rebind(a.PG, `UPDATE migration_actions SET audited_at = 0 WHERE id = ?`), id)
	return err
}

// Lock is the session advisory lock of one step, held on a connection of its own.
type Lock struct {
	c      *sql.Conn
	class  int
	number int
}

// Release gives the lock up and returns its connection.
func (l *Lock) Release() {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = l.c.ExecContext(ctx, `SELECT pg_advisory_unlock($1, $2)`, l.class, l.number)
	l.c.Close()
}

// Alive says whether the connection still holds the lock: it answers, and the server shows the lock held by that very session. A
// connection that dropped (the lock goes with it), or a connection pool in transaction mode that sends each statement to another backend (a
// session lock means nothing through one), is an error, and the step must stop: it is no longer protected.
func (l *Lock) Alive(ctx context.Context) error {
	var n int
	err := l.c.QueryRowContext(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND pid = pg_backend_pid() AND classid = $1::oid AND objid = $2::oid AND objsubid = 2 AND granted`,
		l.class, l.number).Scan(&n)
	if err != nil {
		return fmt.Errorf("the connection that holds the step's lock is gone: %w", err)
	}
	if n == 0 {
		return errors.New("the step's advisory lock is not held by this connection any more: the connection was replaced, or a connection pool in transaction mode sits between this server and the database (online migrations need a direct or session-mode connection)")
	}
	return nil
}

// StepLock takes the session advisory lock of one step on a connection of its own. ok is false when another session holds it:
// another server is running that step's work, whatever the job row says. PostgreSQL only.
func StepLock(ctx context.Context, db *sql.DB, migration, ordinal int) (lock *Lock, ok bool, err error) {
	c, err := db.Conn(ctx)
	if err != nil {
		return nil, false, err
	}
	n := migration*100 + ordinal
	var got bool
	if err := c.QueryRowContext(ctx, `SELECT pg_try_advisory_lock($1, $2)`, store.LockClassOnline, n).Scan(&got); err != nil {
		c.Close()
		return nil, false, err
	}
	if !got {
		c.Close()
		return nil, false, nil
	}
	l := &Lock{c: c, class: store.LockClassOnline, number: n}
	if err := l.Alive(ctx); err != nil {
		l.Release()
		return nil, false, err
	}
	return l, true, nil
}

// Delete removes a server's row (it stopped cleanly).
func (r Roster) Delete(ctx context.Context, id string) error {
	_, err := r.Q.ExecContext(ctx, r.rb(`DELETE FROM cell_servers WHERE server_id = ? OR server_id = ?`), id, id+"/online")
	return err
}
