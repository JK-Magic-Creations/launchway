package engine

import (
	"github.com/jk-magic-creations/launchway/internal/store"
)

// rosterRead runs fn on a reader that sees the default Organization's roster. The engine's reads that join the roster to the
// runs and leases (the Flight engine's tables, stage S2) read through it. They are the default Organization's until that
// stage, and every join says so (o.base_id = scope0).
//
// On PostgreSQL every statement of the read ALWAYS runs as one transaction bound to the Organization, sent as one batch
// (BEGIN, the setting, the statement, COMMIT: one round trip each): row-level security is installed one way by any server or
// command that opens the database with several Organizations on, and it binds every role including the owner, so a server's
// own configuration says nothing about whether a read of the roster sees rows without the setting. There is no switch on the
// mode here. Several reads of one poll are several such transactions, which under READ COMMITTED is what they always were.
func (e *Engine) rosterRead(sc store.Scope, fn func(r rosterReader) error) error {
	err := e.rosterReadOnce(sc, fn)
	if err != nil && rosterErrorHook(e, err) {
		err = e.rosterReadOnce(sc, fn) // a test database that was given the columns just now (wall_fixture_test.go)
	}
	return err
}

func (e *Engine) rosterReadOnce(sc store.Scope, fn func(r rosterReader) error) error {
	if !e.db.pg {
		return fn(e.db)
	}
	if !sc.Valid() {
		return store.ErrNotFound
	}
	return fn(e.readerFor(sc))
}

// rosterMetrics runs fn with the store's reader for the metrics that join the roster to the leases, inside the Organization's
// own transaction (store.Env.Do).
func (e *Engine) rosterMetrics(sc store.Scope, fn func(q *store.Q) error) error {
	return e.wall.env.Do(sc, false, fn)
}

// rosterJoin is the condition that names an Organization's roster in a join with the roster; the argument it binds comes first
// among the statement's.
func (e *Engine) rosterJoin(sc store.Scope, alias string) (cond string, args []any) {
	return alias + ".base_id = ? AND ", []any{string(sc.ID())}
}

// targetObservers is who observes each deployment target (the roster names the Station): one read for all of them.
func (e *Engine) targetObservers() (map[string][2]any, error) {
	list, err := e.wall.roster.TargetObservers(e.scope0())
	out := map[string][2]any{}
	for _, o := range list {
		out[o.Target] = [2]any{o.Who, o.Until}
	}
	return out, err
}

// The roster's own reads, each tried once more when a test database was just given the columns (wall_fixture_test.go).

func (e *Engine) rosterLive(since int64) (out []store.RosterRow, err error) {
	for try := 0; try < 2; try++ {
		if out, err = e.wall.roster.Live(e.scope0(), since); err == nil || !rosterErrorHook(e, err) {
			break
		}
	}
	return out, err
}

func (e *Engine) rosterList(sc store.Scope, identity bool) (out []store.RosterRow, err error) {
	for try := 0; try < 2; try++ {
		if out, err = e.wall.roster.List(sc, identity); err == nil || !rosterErrorHook(e, err) {
			break
		}
	}
	return out, err
}

func (e *Engine) rosterCount(since int64, feature, prefix, middle string) (n int, err error) {
	for try := 0; try < 2; try++ {
		if n, err = e.wall.roster.CountWithFeature(e.scope0(), since, feature, prefix, middle); err == nil || !rosterErrorHook(e, err) {
			break
		}
	}
	return n, err
}
