package store

// The work items of an Organization and what hangs on them (schema 50, base_id from schema 93): the numbering and settings of
// each scope (work_scopes), the items, their labels, assignees, watchers and acceptance criteria, the comments and their
// edits, and the links between items and to code. What an item means (workflow, visibility, who may do what) is
// internal/work; this is storage. Every method acts for the Organization of the Scope the handle was made with, and a row of
// another Organization is not found, whatever it is called.
//
// A WorkTx is made in one of two ways. Env.Work gives a handle that runs each method as a call of its own (on PostgreSQL a
// transaction that sets the Organization first), for a read that is one statement. Env.WorkIn gives the handle of a
// transaction the caller began and bound with Env.Bind, so that the statements of the tables behind the wall and those that
// have not moved yet are one transaction.

// WorkTx is the work tables of one Organization.
type WorkTx struct {
	q   *Q    // the bound transaction; nil for a handle that begins its own
	env *Env  // with sc, when q is nil
	sc  Scope // the Organization
}

// WorkOf is the work tables of an Organization for calls that each stand alone.
func (e *Env) WorkOf(sc Scope) *WorkTx { return &WorkTx{env: e, sc: sc} }

// WorkIn is the work tables of the Organization a transaction is bound to (see Env.Bind).
func (e *Env) WorkIn(tx *ScopedTx) *WorkTx { return &WorkTx{q: e.In(tx), sc: tx.sc} }

// run runs fn on the bound transaction, or in a call of its own.
func (w *WorkTx) run(write bool, fn func(q *Q) error) error {
	if w.q != nil {
		return fn(w.q)
	}
	return w.env.Do(w.sc, write, fn)
}

// MaxWorkScopes bounds how many scopes (projects with work in them) one read of an Organization's scopes returns. The list is
// read to work out which of them a person may read, so it grows with the Organization's projects, not with its items.
const MaxWorkScopes = 20000

// rowsScanMore is rowsScan for a read that has a ceiling: the query ends in LIMIT ? (its argument is added here), at most limit
// rows go to scan, and it says whether there were more. A ceiling that cuts a list short without saying so is a wrong answer.
func rowsScanMore(q *Q, query string, args []any, limit int, scan func(Row) error) (more bool, err error) {
	n := 0
	err = rowsScan(q, query, append(args, limit+1), func(r Row) error {
		if n == limit {
			more = true
			return nil
		}
		n++
		return scan(r)
	})
	return more, err
}

// rowsScan runs a query and hands each row to scan; the rows are closed before it returns.
func rowsScan(q *Q, query string, args []any, scan func(Row) error) error {
	rows, err := q.Query(query, args...)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		if err := scan(rows); err != nil {
			return err
		}
	}
	return rows.Err()
}

// ---- scopes: the numbering, prefix and settings of each project's work ----

// ScopeHas says whether the scope has its record.
func (w *WorkTx) ScopeHas(kind, id string) (bool, error) {
	var n int
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM work_scopes WHERE base_id = ? AND scope_kind = ? AND scope_id = ?`, q.Base(), kind, id).Scan(&n)
	})
	return n > 0, err
}

// ScopePrefixCount says how many scopes of the Organization use the prefix.
func (w *WorkTx) ScopePrefixCount(prefix string) (int, error) {
	var n int
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM work_scopes WHERE base_id = ? AND prefix = ?`, q.Base(), prefix).Scan(&n)
	})
	return n, err
}

// ScopePrefixHeldByOther says how many scopes other than this one use the prefix.
func (w *WorkTx) ScopePrefixHeldByOther(prefix, kind, id string) (int, error) {
	var n int
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM work_scopes WHERE base_id = ? AND prefix = ? AND NOT (scope_kind = ? AND scope_id = ?)`, q.Base(), prefix, kind, id).Scan(&n)
	})
	return n, err
}

// ScopeAdd makes the scope's record.
func (w *WorkTx) ScopeAdd(kind, id, prefix string, createdAt int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO work_scopes(base_id, scope_kind, scope_id, prefix, next_number, settings, created_at) VALUES(?,?,?,?,?,?,?)`,
			q.Base(), kind, id, prefix, 1, `{}`, createdAt)
		return err
	})
}

// ScopePrefix is the prefix of a scope's refs, or ErrNotFound when the scope has no record.
func (w *WorkTx) ScopePrefix(kind, id string) (string, error) {
	var p string
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT prefix FROM work_scopes WHERE base_id = ? AND scope_kind = ? AND scope_id = ?`, q.Base(), kind, id).Scan(&p)
	})
	return p, noRowsToNotFound(err)
}

// ScopeByPrefix finds the scope a prefix belongs to, or ErrNotFound.
func (w *WorkTx) ScopeByPrefix(prefix string) (kind, id string, err error) {
	err = w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT scope_kind, scope_id FROM work_scopes WHERE base_id = ? AND prefix = ?`, q.Base(), prefix).Scan(&kind, &id)
	})
	return kind, id, noRowsToNotFound(err)
}

// ScopeNext reads the next number of a scope; lock holds the row until the transaction ends (PostgreSQL; SQLite's write
// lock already does).
func (w *WorkTx) ScopeNext(kind, id string, lock bool) (int, error) {
	query := `SELECT next_number FROM work_scopes WHERE base_id = ? AND scope_kind = ? AND scope_id = ?`
	if lock && w.q != nil && w.q.pg {
		query += ` FOR UPDATE`
	}
	var n int
	err := w.run(lock, func(q *Q) error { return q.QueryRow(query, q.Base(), kind, id).Scan(&n) })
	return n, err
}

// ScopeSetNext sets the next number of a scope.
func (w *WorkTx) ScopeSetNext(kind, id string, n int) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_scopes SET next_number = ? WHERE base_id = ? AND scope_kind = ? AND scope_id = ?`, n, q.Base(), kind, id)
		return err
	})
}

// ScopeReserve makes the next number of a scope at least n+1 (an import that keeps the numbers it came with).
func (w *WorkTx) ScopeReserve(kind, id string, n int) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_scopes SET next_number = ? WHERE base_id = ? AND scope_kind = ? AND scope_id = ? AND next_number <= ?`, n+1, q.Base(), kind, id, n)
		return err
	})
}

// ScopeSettings is the settings stored at a scope as written, or ErrNotFound.
func (w *WorkTx) ScopeSettings(kind, id string) (string, error) {
	var raw string
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT settings FROM work_scopes WHERE base_id = ? AND scope_kind = ? AND scope_id = ?`, q.Base(), kind, id).Scan(&raw)
	})
	return raw, noRowsToNotFound(err)
}

// ScopeSetSettings stores a scope's settings.
func (w *WorkTx) ScopeSetSettings(kind, id, raw string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_scopes SET settings = ? WHERE base_id = ? AND scope_kind = ? AND scope_id = ?`, raw, q.Base(), kind, id)
		return err
	})
}

// ScopeSetPrefix sets a scope's prefix.
func (w *WorkTx) ScopeSetPrefix(kind, id, prefix string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_scopes SET prefix = ? WHERE base_id = ? AND scope_kind = ? AND scope_id = ?`, prefix, q.Base(), kind, id)
		return err
	})
}

// Scopes lists the scopes of the Organization (all of them, or only those with settings of their own), at most MaxWorkScopes; more
// says there were others.
func (w *WorkTx) Scopes(withSettings bool) (out [][2]string, more bool, err error) {
	query := `SELECT scope_kind, scope_id FROM work_scopes WHERE base_id = ? ORDER BY scope_kind, scope_id LIMIT ?`
	if withSettings {
		query = `SELECT scope_kind, scope_id FROM work_scopes WHERE base_id = ? AND settings <> '{}' ORDER BY scope_kind, scope_id LIMIT ?`
	}
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, query, []any{q.Base()}, ceilings.scopes, func(r Row) error {
			var s [2]string
			if err := r.Scan(&s[0], &s[1]); err != nil {
				return err
			}
			out = append(out, s)
			return nil
		})
		return err
	})
	return out, more, err
}

// ceilings are the limits in force of the reads that stop at one (the constants above and beside them); a test lowers them to
// reach a ceiling without seeding thousands of rows.
var ceilings = struct{ planning, scopes, watchers, blockers, decisions int }{MaxPlanningRows, MaxWorkScopes, MaxWatchers, MaxBlockerRows, MaxDecisions}
