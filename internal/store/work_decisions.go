package store

import "strings"

// The statements of decision records (schema 68, base_id from schema 93): a work item of type decision has a row here once it is accepted. No
// row is a proposed decision.

// DecisionRow is what a decision adds to its item.
type DecisionRow struct {
	Item         string
	Status       string // accepted or superseded
	Answer       string
	DecidedBy    string
	DecidedAt    int64
	SupersededBy string // the item id of the decision that replaced it
	SupersededAt int64
}

// DecisionStatusSQL is the status of a work item (alias i) that is a decision: its row's, or proposed.
const DecisionStatusSQL = `COALESCE((SELECT d.status FROM work_decisions d WHERE d.base_id = i.base_id AND d.item_id = i.id), 'proposed')`

// WorkIsDecisionSQL is the condition of an item (alias i) that is a decision with the status given as the argument.
const WorkIsDecisionSQL = `(i.type = 'decision' AND ` + DecisionStatusSQL + ` = ?)`

// DecisionGet returns an item's decision row.
func (w *WorkTx) DecisionGet(item string) (DecisionRow, bool, error) {
	var r DecisionRow
	found := false
	err := w.run(false, func(q *Q) error {
		return rowsScan(q, `SELECT item_id, status, answer, decided_by, decided_at, superseded_by, superseded_at FROM work_decisions WHERE base_id = ? AND item_id = ?`, []any{q.Base(), item}, func(row Row) error {
			found = true
			return row.Scan(&r.Item, &r.Status, &r.Answer, &r.DecidedBy, &r.DecidedAt, &r.SupersededBy, &r.SupersededAt)
		})
	})
	return r, found && err == nil, err
}

// DecisionAccept records the answer of a proposed decision; false when it already has a row.
func (w *WorkTx) DecisionAccept(item, answer, by string, at int64) (bool, error) {
	var ok bool
	err := w.run(true, func(q *Q) error {
		var err error
		ok, err = changed(q.Exec(`INSERT INTO work_decisions(base_id, item_id, status, answer, decided_by, decided_at) VALUES(?,?,'accepted',?,?,?) ON CONFLICT DO NOTHING`, q.Base(), item, answer, by, at))
		return err
	})
	return ok, err
}

// DecisionSupersede marks an accepted decision as replaced by another; false when it is not accepted.
func (w *WorkTx) DecisionSupersede(item, by string, at int64) (bool, error) {
	var ok bool
	err := w.run(true, func(q *Q) error {
		var err error
		ok, err = changed(q.Exec(`UPDATE work_decisions SET status = 'superseded', superseded_by = ?, superseded_at = ? WHERE base_id = ? AND item_id = ? AND status = 'accepted'`, by, at, q.Base(), item))
		return err
	})
	return ok, err
}

// MaxDecisions bounds what one read of the decisions an item replaced returns.
const MaxDecisions = 1000

// DecisionsSuperseded lists the decisions that the given one replaced, at most MaxDecisions; more says there were others.
func (w *WorkTx) DecisionsSuperseded(by string) (out []string, more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT item_id FROM work_decisions WHERE base_id = ? AND superseded_by = ? ORDER BY superseded_at, item_id LIMIT ?`, []any{q.Base(), by}, ceilings.decisions, func(r Row) error {
			var id string
			err := r.Scan(&id)
			out = append(out, id)
			return err
		})
		return err
	})
	return out, more, err
}

// DecisionListed is a decision as the list shows it, with the item's place for its reference.
type DecisionListed struct {
	DecisionRow
	ScopeKind string
	ScopeID   string
	Number    int
	Title     string
	ItemState string
}

// DecisionsList lists decisions over the items a reader may see: vis is the condition on work_items (alias i), repo
// (when not empty) keeps one repository's, status (when not empty) one status; at most limit, and more says there were others.
func (w *WorkTx) DecisionsList(vis string, visArgs []any, repo, status string, limit int) (out []DecisionListed, more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		where, args := []string{`i.type = 'decision'`, `(` + vis + `)`}, append([]any{q.Base()}, visArgs...)
		if repo != "" {
			where, args = append(where, WorkInRepositorySQL), append(args, repo, repo)
		}
		if status != "" {
			where, args = append(where, DecisionStatusSQL+` = ?`), append(args, status)
		}
		more, err = rowsScanMore(q, `SELECT i.id, i.scope_kind, i.scope_id, i.number, i.title, i.state, `+DecisionStatusSQL+`,
			COALESCE(d.answer,''), COALESCE(d.decided_by,''), COALESCE(d.decided_at,0), COALESCE(d.superseded_by,''), COALESCE(d.superseded_at,0)
			FROM work_items i LEFT JOIN work_decisions d ON d.base_id = i.base_id AND d.item_id = i.id WHERE i.base_id = ? AND (`+strings.Join(where, " AND ")+`)`+
			` ORDER BY i.number, i.id LIMIT ?`, args, limit, func(r Row) error {
			var d DecisionListed
			if err := r.Scan(&d.Item, &d.ScopeKind, &d.ScopeID, &d.Number, &d.Title, &d.ItemState, &d.Status, &d.Answer, &d.DecidedBy, &d.DecidedAt, &d.SupersededBy, &d.SupersededAt); err != nil {
				return err
			}
			out = append(out, d)
			return nil
		})
		return err
	})
	return out, more, err
}

// ItemFinish moves an item to done (it keeps the time it was first closed) and counts it as changed.
func (w *WorkTx) ItemFinish(id string, now int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_items SET state = 'done', closed_at = CASE WHEN closed_at = 0 THEN ? ELSE closed_at END, updated_at = ?, version = version + 1 WHERE base_id = ? AND id = ?`, now, now, q.Base(), id)
		return err
	})
}
