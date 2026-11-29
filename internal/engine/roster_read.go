package engine

import (
	"github.com/jk-magic-creations/launchway/internal/store"
)

// rosterRead runs fn on a reader that sees the default Organization's roster. The engine's reads that join the roster to the
// runs and leases (the Flight engine's tables, stage S2) read through it. They are the default Organization's until that
// stage, and every join says so (o.base_id = scope0).
//
// On PostgreSQL the read ALWAYS runs in a transaction bound to the Organization (BEGIN, set_config, the reads, rolled back):
// row-level security is installed one way by any server or command that opens the database with several Organizations on, and
// it binds every role including the owner, so a server's own configuration says nothing about whether a read of the roster sees
// rows without the setting. There is no switch on the mode here. One bound transaction can carry several reads of the same poll.
func (e *Engine) rosterRead(fn func(r rosterReader) error) error {
	if !e.db.pg {
		return fn(e.db)
	}
	tx, err := e.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err := e.bindTx(tx, e.scope0()); err != nil {
		return err
	}
	return fn(tx)
}

// rosterMetrics runs fn with the store's reader for the metrics that join the roster to the leases, inside the Organization's
// own transaction (store.Env.Do).
func (e *Engine) rosterMetrics(fn func(q *store.Q) error) error {
	return e.wall.env.Do(e.scope0(), false, fn)
}

// rosterJoin is the condition that names the default Organization's roster in a join with the roster; the argument it
// binds comes first among the statement's.
func (e *Engine) rosterJoin(alias string) (cond string, args []any) {
	return alias + ".base_id = ? AND ", []any{string(e.scope0().ID())}
}

// targetObservers is who observes each deployment target (the roster names the Station): one read for all of them.
func (e *Engine) targetObservers() (map[string][2]any, error) {
	out := map[string][2]any{}
	cond, args := e.rosterJoin("r")
	err := e.rosterRead(func(rd rosterReader) error {
		rows, err := rd.Query(`SELECT o.target, COALESCE(r.name, o.runner), o.expires_at FROM target_observers o
			LEFT JOIN runners r ON `+cond+`r.id = o.runner`, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t, who string
			var until int64
			if err := rows.Scan(&t, &who, &until); err != nil {
				return err
			}
			out[t] = [2]any{who, until}
		}
		return rows.Err()
	})
	return out, err
}
