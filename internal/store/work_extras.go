package store

// The statements of the work features added with schema 68 (base_id from schema 93): the repository condition of a work list,
// and reactions. The work package calls them on the handle of the Organization it acts for.

// WorkInRepositorySQL is the condition of a work item (alias i) that belongs to a repository: it lives in the
// repository's own scope, or it is tied to code in the repository. It takes the repository path twice (scope, then code
// link). The code link is looked for in the item's own Organization.
const WorkInRepositorySQL = `((i.scope_kind = 'project' AND i.scope_id = ?) OR EXISTS (SELECT 1 FROM work_code_links rl WHERE rl.base_id = i.base_id AND rl.item_id = i.id AND rl.repo = ?))`

// ---- reactions ----

// ReactionRow is how many people made a reaction on a target, and whether the asker is one of them.
type ReactionRow struct {
	Target   string
	Reaction string
	Count    int
	Mine     bool
}

// ReactionSet records a person's reaction (again: nothing changes); it says whether it was new.
func (w *WorkTx) ReactionSet(kind, target, who, reaction string, now int64) (bool, error) {
	var ok bool
	err := w.run(true, func(q *Q) error {
		var err error
		ok, err = changed(q.Exec(`INSERT INTO work_reactions(base_id, target_kind, target_id, who, reaction, created_at) VALUES(?,?,?,?,?,?) ON CONFLICT DO NOTHING`, q.Base(), kind, target, who, reaction, now))
		return err
	})
	return ok, err
}

// ReactionClear removes a person's reaction; it says whether there was one.
func (w *WorkTx) ReactionClear(kind, target, who, reaction string) (bool, error) {
	var ok bool
	err := w.run(true, func(q *Q) error {
		var err error
		ok, err = changed(q.Exec(`DELETE FROM work_reactions WHERE base_id = ? AND target_kind = ? AND target_id = ? AND who = ? AND reaction = ?`, q.Base(), kind, target, who, reaction))
		return err
	})
	return ok, err
}

// ReactionCounts counts the reactions on the targets of one kind, by target and reaction, and marks the ones `me` made.
func (w *WorkTx) ReactionCounts(kind string, targets []string, me string) ([]ReactionRow, error) {
	if len(targets) == 0 {
		return nil, nil
	}
	in, inArgs := WhereIn("target_id", targets)
	var out []ReactionRow
	err := w.run(false, func(q *Q) error {
		return rowsScan(q, `SELECT target_id, reaction, COUNT(*), SUM(CASE WHEN who = ? THEN 1 ELSE 0 END) FROM work_reactions WHERE base_id = ? AND target_kind = ? AND `+in+
			` GROUP BY target_id, reaction ORDER BY target_id, reaction`, append([]any{me, q.Base(), kind}, inArgs...), func(r Row) error {
			var x ReactionRow
			var mine int
			if err := r.Scan(&x.Target, &x.Reaction, &x.Count, &mine); err != nil {
				return err
			}
			x.Mine = mine > 0
			out = append(out, x)
			return nil
		})
	})
	return out, err
}
