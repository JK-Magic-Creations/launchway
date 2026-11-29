package engine

import (
	"github.com/jk-magic-creations/launchway/internal/store"
)

// rosterReader is what the engine's reads that join the roster to the runs and leases (the Flight engine's tables, stage S2)
// read through. They are the default Organization's until that stage, and every join says so (o.base_id = scope0).
//
// With one Organization the reads go straight to the database. With several on (row-level security is on, PostgreSQL) a
// read of the roster only sees rows inside a transaction that names the Organization, so the read runs in one: bound when
// it begins, rolled back when done. That costs the transaction's own round trips, and only where the wall is on.

// rosterRead runs fn on a reader that sees the default Organization's roster.
func (e *Engine) rosterRead(fn func(r rosterReader) error) error {
	if !e.db.pg || !e.wall.registry.Multi() {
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
func (e *Engine) rosterMetrics(fn func(q store.Queryer) error) error {
	return e.wall.env.Do(e.scope0(), false, func(q *store.Q) error { return fn(q) })
}

// rosterJoin is the condition that names the default Organization's roster in a join with the roster (the first argument it
// binds is rosterBase). A database below the schema that gave the roster its base_id (82, which a release is never run
// against: it migrates first) has the one roster and needs none.
func (e *Engine) rosterJoin(alias string) (cond string, args []any) {
	if !e.knows(schemaWallGit) {
		return "", nil
	}
	return alias + ".base_id = ? AND ", []any{string(e.scope0().ID())}
}
