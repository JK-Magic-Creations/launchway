package store

// Reads and writes that join the work items of an Organization with the tables of planning (sprints, milestones), history and
// usage, which have not moved behind the wall yet. They are keyed by ids of items, so the item is always looked up in the
// Organization first.

// MaxPlanningRows bounds what one read of the items of a sprint, a milestone or a scope's history returns.
const MaxPlanningRows = 100000

// SprintItemStates reads (estimate, added at, committed, state, closed at) of the items in a sprint into scan.
func (w *WorkTx) SprintItemStates(sprint string, scan func(Row) error) (more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT si.estimate_milli, si.added_at, si.committed, i.state, i.closed_at FROM work_sprint_items si JOIN work_items i ON i.base_id = ? AND i.id = si.item_id
			WHERE si.sprint_id = ? LIMIT ?`, []any{q.Base(), sprint}, ceilings.planning, scan)
		return err
	})
	return more, err
}

// SprintItemRows reads (item, state, estimate) of the items in a sprint into scan.
func (w *WorkTx) SprintItemRows(sprint string, scan func(Row) error) (more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT si.item_id, i.state, i.estimate_milli FROM work_sprint_items si JOIN work_items i ON i.base_id = ? AND i.id = si.item_id
			WHERE si.sprint_id = ? LIMIT ?`, []any{q.Base(), sprint}, ceilings.planning, scan)
		return err
	})
	return more, err
}

// SprintProgressRows reads (estimate at commit, committed, completed, state, current estimate) of the items in a sprint into scan.
func (w *WorkTx) SprintProgressRows(sprint string, scan func(Row) error) (more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT si.estimate_milli, si.committed, si.completed, i.state, i.estimate_milli FROM work_sprint_items si JOIN work_items i ON i.base_id = ? AND i.id = si.item_id
			WHERE si.sprint_id = ? LIMIT ?`, []any{q.Base(), sprint}, ceilings.planning, scan)
		return err
	})
	return more, err
}

// SprintCommit marks the items of a sprint as committed to, at the estimate each has now.
func (w *WorkTx) SprintCommit(sprint string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_sprint_items SET committed = 1, estimate_milli = COALESCE((SELECT i.estimate_milli FROM work_items i WHERE i.base_id = ? AND i.id = work_sprint_items.item_id), estimate_milli)
			WHERE sprint_id = ?`, q.Base(), sprint)
		return err
	})
}

// ItemsOfMilestone reads (state, estimate, confidential, reporter, id) of the items in a milestone into scan.
func (w *WorkTx) ItemsOfMilestone(milestone string, scan func(Row) error) (more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT state, estimate_milli, confidential, reporter, id FROM work_items WHERE base_id = ? AND milestone_id = ? ORDER BY id LIMIT ?`, []any{q.Base(), milestone}, ceilings.planning, scan)
		return err
	})
	return more, err
}

// ItemStateEvents reads (item, time, kind, data) of the history of a scope's items that tells when each entered each state, at
// most MaxPlanningRows of them (more says there were others). Confidential items' history is read only with confidential: a chart
// of counts for a reader who may not see them must not be built from them, however many items the scope holds.
func (w *WorkTx) ItemStateEvents(kind, scopeID string, confidential bool, scan func(Row) error) (more bool, err error) {
	conf := 0
	if confidential {
		conf = 1
	}
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT e.item_id, e.at, e.kind, e.data FROM work_events e JOIN work_items i ON i.base_id = ? AND i.id = e.item_id
			WHERE i.scope_kind = ? AND i.scope_id = ? AND (? = 1 OR i.confidential = 0) AND e.kind IN ('created','state','claimed','review_requested','agent_released','agent_handed_back','lease_expired')
			ORDER BY e.item_id, e.seq LIMIT ?`, []any{q.Base(), kind, scopeID, conf}, ceilings.planning, scan)
		return err
	})
	return more, err
}

// UsageByScope reads (scope kind, scope id, cents, tokens, seconds) of what agents reported spending on the Organization's items,
// by scope, the most spent first.
func (w *WorkTx) UsageByScope(scan func(Row) error) (more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT i.scope_kind, i.scope_id, COALESCE(SUM(u.cents),0), COALESCE(SUM(u.tokens),0), COALESCE(SUM(u.seconds),0) FROM work_usage u JOIN work_items i ON i.base_id = ? AND i.id = u.item_id
			GROUP BY i.scope_kind, i.scope_id ORDER BY 3 DESC, i.scope_kind, i.scope_id LIMIT ?`, []any{q.Base()}, ceilings.scopes, scan)
		return err
	})
	return more, err
}

// UsageByItem reads (item id, cents, tokens, seconds, an agent that worked it) of the Organization's costliest items, the most
// spent first, at most limit: ranked among this Organization's items alone, so another's spending never fills the list.
func (w *WorkTx) UsageByItem(limit int, scan func(Row) error) error {
	return w.run(false, func(q *Q) error {
		return rowsScan(q, `SELECT u.item_id, COALESCE(SUM(u.cents),0), COALESCE(SUM(u.tokens),0), COALESCE(SUM(u.seconds),0), MAX(u.agent) FROM work_usage u JOIN work_items i ON i.base_id = ? AND i.id = u.item_id
			GROUP BY u.item_id ORDER BY 2 DESC, u.item_id LIMIT ?`, []any{q.Base(), limit}, scan)
	})
}

// ItemsCarriedOver counts the history entries that say an item of the Organization was carried over from the sprint of this
// name (the entry's text holds the name; another Organization's sprint of the same name is not counted).
func (w *WorkTx) ItemsCarriedOver(sprintName string) (int, error) {
	var n int
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM work_events e JOIN work_items i ON i.base_id = ? AND i.id = e.item_id WHERE e.kind = 'carried_over' AND e.data LIKE ?`,
			q.Base(), `%"from":"`+sprintName+`"%`).Scan(&n)
	})
	return n, err
}
