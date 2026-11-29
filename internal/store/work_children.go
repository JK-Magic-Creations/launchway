package store

// What hangs on a work item: its labels, assignees, watchers and acceptance criteria (schema 50, base_id from schema 93).
// Each is keyed by the item's id; none of these reads or writes crosses to another Organization's item.

// LabelAdd puts a label on an item.
func (w *WorkTx) LabelAdd(item, label string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO work_labels(base_id, item_id, label) VALUES(?,?,?)`, q.Base(), item, label)
		return err
	})
}

// LabelsClear takes every label off an item.
func (w *WorkTx) LabelsClear(item string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM work_labels WHERE base_id = ? AND item_id = ?`, q.Base(), item)
		return err
	})
}

// LabelRows reads (item, label) of up to a few hundred items into scan.
func (w *WorkTx) LabelRows(items []string, scan func(Row) error) error {
	in, args := WhereIn("item_id", items)
	return w.run(false, func(q *Q) error {
		return rowsScan(q, `SELECT item_id, label FROM work_labels WHERE base_id = ? AND `+in+` ORDER BY label`, append([]any{q.Base()}, args...), scan)
	})
}

// AssigneeAdd assigns someone to an item.
func (w *WorkTx) AssigneeAdd(item, who, kind string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO work_assignees(base_id, item_id, who, kind) VALUES(?,?,?,?)`, q.Base(), item, who, kind)
		return err
	})
}

// AssigneeAddOnce is AssigneeAdd for a person, and nothing when they are already assigned.
func (w *WorkTx) AssigneeAddOnce(item, who string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO work_assignees(base_id, item_id, who, kind) SELECT ?,?,?,'person' WHERE NOT EXISTS (SELECT 1 FROM work_assignees WHERE base_id = ? AND item_id = ? AND who = ?)`,
			q.Base(), item, who, q.Base(), item, who)
		return err
	})
}

// AssigneesClear takes everyone off an item.
func (w *WorkTx) AssigneesClear(item string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM work_assignees WHERE base_id = ? AND item_id = ?`, q.Base(), item)
		return err
	})
}

// AssigneesClearAgents takes the agents off an item.
func (w *WorkTx) AssigneesClearAgents(item string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM work_assignees WHERE base_id = ? AND item_id = ? AND kind = 'agent'`, q.Base(), item)
		return err
	})
}

// AssigneeRemove takes one person or agent off an item.
func (w *WorkTx) AssigneeRemove(item, who string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM work_assignees WHERE base_id = ? AND item_id = ? AND who = ?`, q.Base(), item, who)
		return err
	})
}

// AssigneeRemoveAgent takes one agent off an item.
func (w *WorkTx) AssigneeRemoveAgent(item, who string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM work_assignees WHERE base_id = ? AND item_id = ? AND who = ? AND kind = 'agent'`, q.Base(), item, who)
		return err
	})
}

// AssigneeRows reads (item, who, kind) of up to a few hundred items into scan.
func (w *WorkTx) AssigneeRows(items []string, scan func(Row) error) error {
	in, args := WhereIn("item_id", items)
	return w.run(false, func(q *Q) error {
		return rowsScan(q, `SELECT item_id, who, kind FROM work_assignees WHERE base_id = ? AND `+in+` ORDER BY who`, append([]any{q.Base()}, args...), scan)
	})
}

// AssigneeCount counts the items a person (or an agent) is assigned.
func (w *WorkTx) AssigneeCount(who, kind string) (int, error) {
	var n int
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM work_assignees WHERE base_id = ? AND who = ? AND kind = ?`, q.Base(), who, kind).Scan(&n)
	})
	return n, err
}

// AssigneesRemoveAgentEverywhere takes an agent off every item of the Organization.
func (w *WorkTx) AssigneesRemoveAgentEverywhere(who string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM work_assignees WHERE base_id = ? AND who = ? AND kind = 'agent'`, q.Base(), who)
		return err
	})
}

// AgentLoad counts the items an agent holds that wait to be started (in backlog or ready, and not in one of the closed states a
// workflow may have given those names), and those it holds in review.
func (w *WorkTx) AgentLoad(who string, closed []string) (queued, inReview int, err error) {
	in, args := WhereIn("i.state", closed)
	err = w.run(false, func(q *Q) error {
		if err := q.QueryRow(`SELECT COUNT(*) FROM work_assignees x JOIN work_items i ON i.base_id = x.base_id AND i.id = x.item_id
			WHERE x.base_id = ? AND x.who = ? AND x.kind = 'agent' AND NOT (`+in+`) AND i.state IN ('backlog','ready')`, append([]any{q.Base(), who}, args...)...).Scan(&queued); err != nil {
			return err
		}
		return q.QueryRow(`SELECT COUNT(*) FROM work_assignees x JOIN work_items i ON i.base_id = x.base_id AND i.id = x.item_id
			WHERE x.base_id = ? AND x.who = ? AND x.kind = 'agent' AND i.state = 'in_review'`, q.Base(), who).Scan(&inReview)
	})
	return queued, inReview, err
}

// WatcherAddOnce makes someone a watcher of an item (once).
func (w *WorkTx) WatcherAddOnce(item, who string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO work_watchers(base_id, item_id, who) SELECT ?, ?, ? WHERE NOT EXISTS (SELECT 1 FROM work_watchers WHERE base_id = ? AND item_id = ? AND who = ?)`,
			q.Base(), item, who, q.Base(), item, who)
		return err
	})
}

// WatcherSet makes someone a watcher of an item or not.
func (w *WorkTx) WatcherSet(item, who string, on bool) error {
	return w.run(true, func(q *Q) error {
		if _, err := q.Exec(`DELETE FROM work_watchers WHERE base_id = ? AND item_id = ? AND who = ?`, q.Base(), item, who); err != nil {
			return err
		}
		if !on {
			return nil
		}
		_, err := q.Exec(`INSERT INTO work_watchers(base_id, item_id, who) VALUES(?,?,?)`, q.Base(), item, who)
		return err
	})
}

// MaxWatchers bounds what one read of an item's watchers returns.
const MaxWatchers = 10000

// MaxBlockerRows bounds what one read of the blockers of a page of items returns.
const MaxBlockerRows = 50000

// WatchersOf lists an item's watchers, at most MaxWatchers; more says there were others.
func (w *WorkTx) WatchersOf(item string) (out []string, more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT who FROM work_watchers WHERE base_id = ? AND item_id = ? ORDER BY who LIMIT ?`, []any{q.Base(), item}, ceilings.watchers, func(r Row) error {
			var s string
			err := r.Scan(&s)
			out = append(out, s)
			return err
		})
		return err
	})
	return out, more, err
}

// WatcherRows reads (item, who) of up to a few hundred items into scan.
func (w *WorkTx) WatcherRows(items []string, scan func(Row) error) error {
	in, args := WhereIn("item_id", items)
	return w.run(false, func(q *Q) error {
		return rowsScan(q, `SELECT item_id, who FROM work_watchers WHERE base_id = ? AND `+in+` ORDER BY who`, append([]any{q.Base()}, args...), scan)
	})
}

// CriterionAdd adds an acceptance criterion at a position.
func (w *WorkTx) CriterionAdd(id, item string, pos int, text string, done bool) error {
	d := 0
	if done {
		d = 1
	}
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO work_criteria(base_id, id, item_id, pos, text, done) VALUES(?,?,?,?,?,?)`, q.Base(), id, item, pos, text, d)
		return err
	})
}

// CriteriaClear removes an item's criteria.
func (w *WorkTx) CriteriaClear(item string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM work_criteria WHERE base_id = ? AND item_id = ?`, q.Base(), item)
		return err
	})
}

// CriteriaRows reads (item, id, text, done) of up to a few hundred items into scan.
func (w *WorkTx) CriteriaRows(items []string, scan func(Row) error) error {
	in, args := WhereIn("item_id", items)
	return w.run(false, func(q *Q) error {
		return rowsScan(q, `SELECT item_id, id, text, done FROM work_criteria WHERE base_id = ? AND `+in+` ORDER BY item_id, pos`, append([]any{q.Base()}, args...), scan)
	})
}

// BlockerRows reads, for each of the items, the open-or-not items that block it: (blocked id, blocker's state, scope kind,
// scope id, number), at most MaxBlockerRows; more says there were others.
func (w *WorkTx) BlockerRows(items []string, scan func(Row) error) (more bool, err error) {
	in, args := WhereIn("l.to_id", items)
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT l.to_id, b.state, b.scope_kind, b.scope_id, b.number FROM work_links l JOIN work_items b ON b.base_id = l.base_id AND b.id = l.from_id
			WHERE l.base_id = ? AND l.kind = 'blocks' AND `+in+` ORDER BY l.to_id, l.from_id LIMIT ?`, append([]any{q.Base()}, args...), ceilings.blockers, scan)
		return err
	})
	return more, err
}
