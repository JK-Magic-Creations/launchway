package store

// Comments on work items and the earlier texts of an edited comment (schema 50, base_id from schema 93).

// CommentAdd adds a comment to an item.
func (w *WorkTx) CommentAdd(id, item, author, authorKind, body string, at int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO work_comments(base_id, id, item_id, author, author_kind, body, created_at, edited_at) VALUES(?,?,?,?,?,?,?,0)`,
			q.Base(), id, item, author, authorKind, body, at)
		return err
	})
}

// CommentAddOnce is CommentAdd for an import: nothing when the item already has a comment with this author, text and time.
func (w *WorkTx) CommentAddOnce(id, item, author, authorKind, body string, created, edited int64) error {
	return w.run(true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO work_comments(base_id, id, item_id, author, author_kind, body, created_at, edited_at) SELECT ?,?,?,?,?,?,?,?
			WHERE NOT EXISTS (SELECT 1 FROM work_comments WHERE base_id = ? AND item_id = ? AND author = ? AND created_at = ? AND body = ?)`,
			q.Base(), id, item, author, authorKind, body, created, edited, q.Base(), item, author, created, body)
		return err
	})
}

// CommentCountOf counts an item's comments.
func (w *WorkTx) CommentCountOf(item string) (int, error) {
	var n int
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM work_comments WHERE base_id = ? AND item_id = ?`, q.Base(), item).Scan(&n)
	})
	return n, err
}

// CommentHas says whether the item has a comment with this author, time and text.
func (w *WorkTx) CommentHas(item, author string, created int64, body string) (bool, error) {
	var n int
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM work_comments WHERE base_id = ? AND item_id = ? AND author = ? AND created_at = ? AND body = ?`, q.Base(), item, author, created, body).Scan(&n)
	})
	return n > 0, err
}

// CommentHead is a comment's item, author and text, or ErrNotFound.
func (w *WorkTx) CommentHead(id string) (item, author, body string, err error) {
	err = w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT item_id, author, body FROM work_comments WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&item, &author, &body)
	})
	return item, author, body, noRowsToNotFound(err)
}

// CommentItem is the item a comment is on, or ErrNotFound.
func (w *WorkTx) CommentItem(id string) (string, error) {
	var item string
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT item_id FROM work_comments WHERE base_id = ? AND id = ?`, q.Base(), id).Scan(&item)
	})
	return item, noRowsToNotFound(err)
}

// CommentRow reads one comment (id, author, kind, text, created, edited, number of edits) into scan, or ErrNotFound.
func (w *WorkTx) CommentRow(id string, scan func(Row) error) error {
	return noRowsToNotFound(w.run(false, func(q *Q) error {
		return scan(q.QueryRow(`SELECT id, author, author_kind, body, created_at, edited_at,
			(SELECT COUNT(*) FROM work_comment_edits e WHERE e.base_id = work_comments.base_id AND e.comment_id = work_comments.id)
			FROM work_comments WHERE base_id = ? AND id = ?`, q.Base(), id))
	}))
}

// CommentsOf reads an item's comments (as CommentRow does), oldest first, at most limit of them.
func (w *WorkTx) CommentsOf(item string, limit int, scan func(Row) error) error {
	return w.run(false, func(q *Q) error {
		return rowsScan(q, `SELECT id, author, author_kind, body, created_at, edited_at,
			(SELECT COUNT(*) FROM work_comment_edits e WHERE e.base_id = work_comments.base_id AND e.comment_id = work_comments.id)
			FROM work_comments WHERE base_id = ? AND item_id = ? ORDER BY created_at, id LIMIT ?`, []any{q.Base(), item, limit}, scan)
	})
}

// CommentEditNext is the number of the next edit of a comment.
func (w *WorkTx) CommentEditNext(comment string) (int, error) {
	var rev int
	err := w.run(false, func(q *Q) error {
		return q.QueryRow(`SELECT COALESCE(MAX(rev), 0) + 1 FROM work_comment_edits WHERE base_id = ? AND comment_id = ?`, q.Base(), comment).Scan(&rev)
	})
	return rev, err
}

// CommentEdit keeps the old text of a comment and puts the new one in its place.
func (w *WorkTx) CommentEdit(comment string, rev int, old, body, by string, at int64) error {
	return w.run(true, func(q *Q) error {
		if _, err := q.Exec(`INSERT INTO work_comment_edits(base_id, comment_id, rev, body, edited_by, at) VALUES(?,?,?,?,?,?)`, q.Base(), comment, rev, old, by, at); err != nil {
			return err
		}
		_, err := q.Exec(`UPDATE work_comments SET body = ?, edited_at = ? WHERE base_id = ? AND id = ?`, body, at, q.Base(), comment)
		return err
	})
}

// CommentEdits reads the earlier texts of a comment (rev, text, editor, time), oldest first, at most limit of them.
func (w *WorkTx) CommentEdits(comment string, limit int, scan func(Row) error) error {
	return w.run(false, func(q *Q) error {
		return rowsScan(q, `SELECT rev, body, edited_by, at FROM work_comment_edits WHERE base_id = ? AND comment_id = ? ORDER BY rev LIMIT ?`, []any{q.Base(), comment, limit}, scan)
	})
}
