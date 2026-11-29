package store

// The links between work items, and from an item to code (schema 50, base_id from schema 93).

// LinkHas counts the links from one item to another of a kind.
func (w *WorkTx) LinkHas(from, to, kind string) (bool, error) {
	var n int
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM work_links WHERE base_id = ? AND from_id = ? AND to_id = ? AND kind = ?`, q.Base(), from, to, kind).Scan(&n)
	})
	return n > 0, err
}

// LinkAdd links two items.
func (w *WorkTx) LinkAdd(id, from, to, kind, by string, at int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO work_links(base_id, id, from_id, to_id, kind, created_by, created_at) VALUES(?,?,?,?,?,?,?)`, q.Base(), id, from, to, kind, by, at)
		return err
	})
}

// LinkBlocks lists the items an item blocks (the ends of its "blocks" links), at most limit of them; more says there were others.
func (w *WorkTx) LinkBlocks(from string, limit int) (out []string, more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT to_id FROM work_links WHERE base_id = ? AND from_id = ? AND kind = 'blocks' ORDER BY to_id LIMIT ?`, []any{q.Base(), from}, limit, func(r Row) error {
			var s string
			err := r.Scan(&s)
			out = append(out, s)
			return err
		})
		return err
	})
	return out, more, err
}

// LinkEnds is a link's two ends and kind, or ErrNotFound.
func (w *WorkTx) LinkEnds(id string) (from, to, kind string, err error) {
	err = w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT from_id, to_id, kind FROM work_links WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&from, &to, &kind)
	})
	return from, to, kind, noRowsToNotFound(err)
}

// LinkRemove removes a link.
func (w *WorkTx) LinkRemove(id string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM work_links WHERE base_id = ? AND id = ?`, q.Base(), id)
		return err
	})
}

// LinksOf reads an item's links in both directions (id, from, to, kind, who, when), oldest first, at most limit; more says there were others.
func (w *WorkTx) LinksOf(item string, limit int, scan func(Row) error) (more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT id, from_id, to_id, kind, created_by, created_at FROM work_links WHERE base_id = ? AND (from_id = ? OR to_id = ?) ORDER BY created_at, id LIMIT ?`,
			[]any{q.Base(), item, item}, limit, scan)
		return err
	})
	return more, err
}

// CodeLinkFind is an item's link to a piece of code (id, state), or ErrNotFound.
func (w *WorkTx) CodeLinkFind(item, kind, repo, ref string) (id, state string, err error) {
	err = w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT id, state FROM work_code_links WHERE base_id = ? AND item_id = ? AND kind = ? AND repo = ? AND ref = ?`, q.Base(), item, kind, repo, ref).Scan(&id, &state)
	})
	return id, state, noRowsToNotFound(err)
}

// CodeLinkHas counts an item's links to a piece of code.
func (w *WorkTx) CodeLinkHas(item, kind, repo, ref string) (bool, error) {
	var n int
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM work_code_links WHERE base_id = ? AND item_id = ? AND kind = ? AND repo = ? AND ref = ?`, q.Base(), item, kind, repo, ref).Scan(&n)
	})
	return n > 0, err
}

// CodeLinkAdd ties an item to a piece of code.
func (w *WorkTx) CodeLinkAdd(id, item, kind, repo, ref, title, state string, closes int, source string, at int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO work_code_links(base_id, id, item_id, kind, repo, ref, title, state, closes, source, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`,
			q.Base(), id, item, kind, repo, ref, title, state, closes, source, at, at)
		return err
	})
}

// CodeLinkUpdate changes what is known of a link to code.
func (w *WorkTx) CodeLinkUpdate(id, title, state string, closes int, at int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`UPDATE work_code_links SET title = CASE WHEN ? <> '' THEN ? ELSE title END, state = ?, closes = ?, updated_at = ? WHERE base_id = ? AND id = ?`,
			title, title, state, closes, at, q.Base(), id)
		return err
	})
}

// CodeLinksOf reads an item's links to code (id, kind, repo, ref, title, state, closes, source, created, updated), at most limit; more says there were others.
func (w *WorkTx) CodeLinksOf(item string, limit int, scan func(Row) error) (more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT id, kind, repo, ref, title, state, closes, source, created_at, updated_at FROM work_code_links WHERE base_id = ? AND item_id = ? ORDER BY kind, created_at, id LIMIT ?`,
			[]any{q.Base(), item}, limit, scan)
		return err
	})
	return more, err
}

// CodeLinkItems lists the items tied to a piece of code, at most limit of them; more says there were others.
func (w *WorkTx) CodeLinkItems(kind, repo, ref string, limit int) (out []string, more bool, err error) {
	err = w.run(false, func(q *Q) error {
		var err error
		more, err = rowsScanMore(q, `SELECT item_id FROM work_code_links WHERE base_id = ? AND kind = ? AND repo = ? AND ref = ? ORDER BY item_id LIMIT ?`, []any{q.Base(), kind, repo, ref}, limit, func(r Row) error {
			var s string
			err := r.Scan(&s)
			out = append(out, s)
			return err
		})
		return err
	})
	return out, more, err
}

// CodeLinkDropPullPlaceholder removes the placeholder pull link a closing-only apply makes for a repository.
func (w *WorkTx) CodeLinkDropPullPlaceholder(repo string) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM work_code_links WHERE base_id = ? AND kind = 'pull' AND repo = ? AND ref = '-1'`, q.Base(), repo)
		return err
	})
}
