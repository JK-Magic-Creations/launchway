package store

import "strings"

// Work items (schema 50, base_id from schema 93). The columns are read and written in this order; internal/work scans them.

// WorkItemCols are the columns of an item, in the order a row is read and written.
const WorkItemCols = `id, scope_kind, scope_id, number, type, title, body, state, resolution, priority, estimate_milli, parent_id, milestone_id, sprint_id, rank,
 start_at, due_at, reporter, reporter_kind, confidential, difficulty, custom, source_key, version, created_at, updated_at, closed_at`

// workItemColsI is WorkItemCols qualified by the alias i.
var workItemColsI = func() string {
	var out []string
	for _, c := range strings.Split(WorkItemCols, ",") {
		out = append(out, "i."+strings.TrimSpace(c))
	}
	return strings.Join(out, ", ")
}()

// ItemIDByRef finds an item from its scope's prefix and its number, or ErrNotFound.
func (w *WorkTx) ItemIDByRef(prefix string, number int) (string, error) {
	var id string
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT i.id FROM work_items i JOIN work_scopes sc ON sc.base_id = i.base_id AND sc.scope_kind = i.scope_kind AND sc.scope_id = i.scope_id
			WHERE i.base_id = ? AND sc.prefix = ? AND i.number = ?`, q.Base(), prefix, number).Scan(&id)
	})
	return id, noRowsToNotFound(err)
}

// ItemRow reads one item (in WorkItemCols order) into scan, or ErrNotFound.
func (w *WorkTx) ItemRow(id string, scan func(Row) error) error {
	return noRowsToNotFound(w.run(false, func(q *Q) error {
		return scan(q.QueryRow(`SELECT `+WorkItemCols+` FROM work_items WHERE base_id = ? AND id = ?`, q.Base(), id))
	}))
}

// ItemPlace is where an item lives and its number (for its ref), or ErrNotFound.
func (w *WorkTx) ItemPlace(id string) (kind, scopeID string, number int, err error) {
	err = w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT scope_kind, scope_id, number FROM work_items WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&kind, &scopeID, &number)
	})
	return kind, scopeID, number, noRowsToNotFound(err)
}

// ItemTitle is an item's title, or ErrNotFound.
func (w *WorkTx) ItemTitle(id string) (string, error) {
	var t string
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT title FROM work_items WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&t)
	})
	return t, noRowsToNotFound(err)
}

// ItemParentOf is an item's parent's id ("" for none), or ErrNotFound.
func (w *WorkTx) ItemParentOf(id string) (string, error) {
	var p string
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT parent_id FROM work_items WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&p)
	})
	return p, noRowsToNotFound(err)
}

// ItemDescendants reads an item's children and grandchildren (state, estimate, id, type) into scan, at most MaxPlanningRows of
// them; more says there were others.
func (w *WorkTx) ItemDescendants(id string, scan func(Row) error) (more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT c.state, c.estimate_milli, c.id, c.type FROM work_items c WHERE c.base_id = ? AND c.parent_id = ?
			UNION ALL SELECT g.state, g.estimate_milli, g.id, g.type FROM work_items g JOIN work_items c ON c.base_id = g.base_id AND g.parent_id = c.id WHERE g.base_id = ? AND c.parent_id = ? LIMIT ?`,
			[]any{q.Base(), id, q.Base(), id}, ceilings.planning, scan)
		return err
	})
	return more, err
}

// ItemInsert writes a new item; vals are in WorkItemCols order.
func (w *WorkTx) ItemInsert(vals ...any) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO work_items(base_id, `+WorkItemCols+`) VALUES(?,`+strings.TrimSuffix(strings.Repeat("?,", len(vals)), ",")+`)`, append([]any{q.Base()}, vals...)...)
		return err
	})
}

// ItemUpdate sets columns of an item that is still at the version. sets are "column = ?" texts written by the caller from its
// own fixed list (never from a request), args their values; it says whether the item was changed.
func (w *WorkTx) ItemUpdate(sets []string, args []any, id string, version int) (bool, error) {
	var ok bool
	err := w.run(true, func(q *Q) error {
		var err error
		ok, err = changed(q.Exec(`UPDATE work_items SET `+strings.Join(sets, ", ")+` WHERE base_id = ? AND id = ? AND version = ?`, append(append([]any{}, args...), q.Base(), id, version)...))
		return err
	})
	return ok, err
}

// ItemTouch records that something on an item changed (without a new version).
func (w *WorkTx) ItemTouch(id string, at int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_items SET updated_at = ? WHERE base_id = ? AND id = ?`, at, q.Base(), id)
		return err
	})
}

// ItemBump gives an item a new version.
func (w *WorkTx) ItemBump(id string, at int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_items SET version = version + 1, updated_at = ? WHERE base_id = ? AND id = ?`, at, q.Base(), id)
		return err
	})
}

// ItemSetState moves an item to a state with a new version.
func (w *WorkTx) ItemSetState(id, state string, at int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_items SET state = ?, version = version + 1, updated_at = ? WHERE base_id = ? AND id = ?`, state, at, q.Base(), id)
		return err
	})
}

// ItemSetSprint puts an item in a sprint ("" for none) with a new version.
func (w *WorkTx) ItemSetSprint(id, sprint string, at int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_items SET sprint_id = ?, version = version + 1, updated_at = ? WHERE base_id = ? AND id = ?`, sprint, at, q.Base(), id)
		return err
	})
}

// ItemSetText changes an item's title and body.
func (w *WorkTx) ItemSetText(id, title, body string, at int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_items SET title = ?, body = ?, updated_at = ? WHERE base_id = ? AND id = ?`, title, body, at, q.Base(), id)
		return err
	})
}

// ItemClose moves an item to a closed state with its resolution.
func (w *WorkTx) ItemClose(id, state, resolution string, closedAt, at int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_items SET state = ?, resolution = ?, closed_at = ?, version = version + 1, updated_at = ? WHERE base_id = ? AND id = ?`,
			state, resolution, closedAt, at, q.Base(), id)
		return err
	})
}

// ItemBySource finds the item of a scope that came from a source key, or ErrNotFound.
func (w *WorkTx) ItemBySource(kind, scopeID, key string) (string, error) {
	var id string
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT id FROM work_items WHERE base_id = ? AND scope_kind = ? AND scope_id = ? AND source_key = ?`, q.Base(), kind, scopeID, key).Scan(&id)
	})
	return id, noRowsToNotFound(err)
}

// ItemNumberTaken says how many items of the scope have the number.
func (w *WorkTx) ItemNumberTaken(kind, scopeID string, number int) (int, error) {
	var n int
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM work_items WHERE base_id = ? AND scope_kind = ? AND scope_id = ? AND number = ?`, q.Base(), kind, scopeID, number).Scan(&n)
	})
	return n, err
}

// ItemIDByNumber finds the item of a scope with a number, or ErrNotFound.
func (w *WorkTx) ItemIDByNumber(kind, scopeID string, number int) (string, error) {
	var id string
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT id FROM work_items WHERE base_id = ? AND scope_kind = ? AND scope_id = ? AND number = ?`, q.Base(), kind, scopeID, number).Scan(&id)
	})
	return id, noRowsToNotFound(err)
}

// ItemsBySourcePrefix reads (id, source key) of the scope's items whose source key matches a LIKE pattern (escape is
// a backslash) into scan, at most limit of them.
func (w *WorkTx) ItemsBySourcePrefix(kind, scopeID, pattern string, limit int, scan func(Row) error) error {
	return w.run(false, func(q *Q) error {
		return rowsScan(q, `SELECT id, source_key FROM work_items WHERE base_id = ? AND scope_kind = ? AND scope_id = ? AND source_key LIKE ? ESCAPE '\' ORDER BY id LIMIT ?`,
			[]any{q.Base(), kind, scopeID, pattern, limit}, scan)
	})
}

// ItemCount counts the items (alias i) that meet a condition the caller built; cond takes args.
func (w *WorkTx) ItemCount(cond string, args []any) (int, error) {
	var n int
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM work_items i WHERE i.base_id = ? AND (`+cond+`)`, append([]any{q.Base()}, args...)...).Scan(&n)
	})
	return n, err
}

// ItemList reads the items (alias i, columns in WorkItemCols order) that meet a condition the caller built, in the order it
// built, one page. cond and order are the caller's own text, never a request's.
func (w *WorkTx) ItemList(cond string, args []any, order string, limit, offset int, scan func(Row) error) error {
	return w.run(false, func(q *Q) error {
		return rowsScan(q, `SELECT `+workItemColsI+` FROM work_items i WHERE i.base_id = ? AND (`+cond+`) ORDER BY `+order+` LIMIT ? OFFSET ?`,
			append(append([]any{q.Base()}, args...), limit, offset), scan)
	})
}

// ---- backlog order ----

// ItemRankEdge is the lowest or highest rank among a scope's items other than one (0 for none).
func (w *WorkTx) ItemRankEdge(kind, scopeID, except string, highest bool) (int64, error) {
	query := `SELECT COALESCE(MIN(rank), 0) FROM work_items WHERE base_id = ? AND scope_kind = ? AND scope_id = ? AND id <> ?`
	if highest {
		query = `SELECT COALESCE(MAX(rank), 0) FROM work_items WHERE base_id = ? AND scope_kind = ? AND scope_id = ? AND id <> ?`
	}
	var v int64
	err := w.run(false, func(q *Q) error { return q.QueryRow(query, q.Base(), kind, scopeID, except).Scan(&v) })
	return v, err
}

// ItemRankOf is an item's rank and scope, or ErrNotFound.
func (w *WorkTx) ItemRankOf(id string) (rank int64, kind, scopeID string, err error) {
	err = w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT rank, scope_kind, scope_id FROM work_items WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&rank, &kind, &scopeID)
	})
	return rank, kind, scopeID, noRowsToNotFound(err)
}

// ItemSetRank gives an item a rank and a new version.
func (w *WorkTx) ItemSetRank(id string, rank, at int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_items SET rank = ?, version = version + 1, updated_at = ? WHERE base_id = ? AND id = ?`, rank, at, q.Base(), id)
		return err
	})
}

// ItemRankNeighbor counts the scope's items below (before) or above a rank, other than one, and gives the nearest rank.
func (w *WorkTx) ItemRankNeighbor(kind, scopeID, except string, rank int64, below bool) (count int, nearest int64, err error) {
	query := `SELECT COUNT(*), COALESCE(MIN(rank), 0) FROM work_items WHERE base_id = ? AND scope_kind = ? AND scope_id = ? AND rank > ? AND id <> ?`
	if below {
		query = `SELECT COUNT(*), COALESCE(MAX(rank), 0) FROM work_items WHERE base_id = ? AND scope_kind = ? AND scope_id = ? AND rank < ? AND id <> ?`
	}
	err = w.run(false, func(q *Q) error {
		return q.QueryRow(query, q.Base(), kind, scopeID, rank, except).Scan(&count, &nearest)
	})
	return count, nearest, err
}

// ItemRankShift moves every item of the scope at or above a rank (other than one) up by gap, to make room.
func (w *WorkTx) ItemRankShift(kind, scopeID, except string, from, gap int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_items SET rank = rank + ? WHERE base_id = ? AND scope_kind = ? AND scope_id = ? AND rank >= ? AND id <> ?`, gap, q.Base(), kind, scopeID, from, except)
		return err
	})
}

// AnalyzeItems refreshes the planner's statistics of the tables an import fills (PostgreSQL only; SQLite keeps its own).
// A table loaded in bulk has none until autovacuum gets to it, and until then a filtered list may take minutes. A role that
// does not own the tables is skipped by the database with a warning, so this is best effort and its error is the caller's to log.
func (w *WorkTx) AnalyzeItems() error {
	return w.run(true, func(q *Q) error {
		if !q.pg {
			return nil
		}
		for _, t := range []string{"work_items", "work_labels", "work_assignees", "work_comments", "work_links"} {
			if _, err := q.Exec(`ANALYZE ` + t); err != nil {
				return err
			}
		}
		return nil
	})
}
