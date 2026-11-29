package store

// The issues and comments imported from another server (schema 39, base_id from schema 89): a read-only record of a
// repository. Every statement names base_id, so a repository ID of another Organization lists nothing, reads nothing
// and imports into nothing, exactly as one that does not exist.

// ImportedIssueRow is one row of imported_issues.
type ImportedIssueRow struct {
	Number                                                        int
	Title, State, Author, Body, Labels, Milestone, Assignees, URL string
	IsPull                                                        bool
	CreatedAt, UpdatedAt, ClosedAt                                int64
	CommentCount                                                  int
	Source                                                        string
	ImportedAt                                                    int64
	ImportedBy                                                    string
}

// ImportedCommentRow is one row of imported_comments (Number is the issue's).
type ImportedCommentRow struct {
	Number                 int
	Position               int
	SourceID, Author, Body string
	CreatedAt, UpdatedAt   int64
}

// ImportedIssueWith is an issue and its comments, to be stored together.
type ImportedIssueWith struct {
	Issue    ImportedIssueRow
	Comments []ImportedCommentRow
}

// ImportedResult is what ImportIssues did.
type ImportedResult struct{ Issues, Comments, Replaced, Total int }

const importedIssueCols = `number, title, state, author, body, labels, milestone, assignees, url, is_pull, created_at, updated_at, closed_at, comment_count`

func scanImportedIssue(sc Row) (ImportedIssueRow, error) {
	var r ImportedIssueRow
	var pull int
	err := sc.Scan(&r.Number, &r.Title, &r.State, &r.Author, &r.Body, &r.Labels, &r.Milestone, &r.Assignees, &r.URL, &pull, &r.CreatedAt, &r.UpdatedAt, &r.ClosedAt, &r.CommentCount)
	r.IsPull = pull != 0
	return r, err
}

// ImportIssues stores the issues for a repository, each replacing the one with its number (its comments too), all in
// one transaction. The repository must be the Organization's.
func (f *Forge) ImportIssues(sc Scope, repoID string, in []ImportedIssueWith) (ImportedResult, error) {
	var res ImportedResult
	err := f.env.Do(sc, true, func(q *Q) error {
		res = ImportedResult{}
		if err := q.hasRepo(repoID); err != nil {
			return err
		}
		for _, x := range in {
			is := x.Issue
			var had int
			if err := q.QueryRow(`SELECT COUNT(*) FROM imported_issues WHERE base_id = ? AND repo_id = ? AND number = ?`, q.Base(), repoID, is.Number).Scan(&had); err != nil {
				return err
			}
			if had > 0 {
				res.Replaced++
				if _, err := q.Exec(`DELETE FROM imported_comments WHERE base_id = ? AND repo_id = ? AND issue_number = ?`, q.Base(), repoID, is.Number); err != nil {
					return err
				}
				if _, err := q.Exec(`DELETE FROM imported_issues WHERE base_id = ? AND repo_id = ? AND number = ?`, q.Base(), repoID, is.Number); err != nil {
					return err
				}
			}
			pull := 0
			if is.IsPull {
				pull = 1
			}
			if _, err := q.Exec(`INSERT INTO imported_issues(base_id, repo_id, number, title, state, author, body, labels, milestone, assignees, url, is_pull,
				created_at, updated_at, closed_at, comment_count, source, imported_at, imported_by) VALUES(?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
				q.Base(), repoID, is.Number, is.Title, is.State, is.Author, is.Body, is.Labels, is.Milestone, is.Assignees, is.URL, pull,
				is.CreatedAt, is.UpdatedAt, is.ClosedAt, is.CommentCount, is.Source, is.ImportedAt, is.ImportedBy); err != nil {
				return err
			}
			for _, c := range x.Comments {
				if _, err := q.Exec(`INSERT INTO imported_comments(base_id, repo_id, issue_number, position, source_id, author, body, created_at, updated_at) VALUES(?,?,?,?,?,?,?,?,?)`,
					q.Base(), repoID, is.Number, c.Position, c.SourceID, c.Author, c.Body, c.CreatedAt, c.UpdatedAt); err != nil {
					return err
				}
				res.Comments++
			}
			res.Issues++
		}
		return q.QueryRow(`SELECT COUNT(*) FROM imported_issues WHERE base_id = ? AND repo_id = ?`, q.Base(), repoID).Scan(&res.Total)
	})
	return res, err
}

// ImportedQuery narrows a list: State is "open", "closed" or "" for both; Pattern is a LIKE pattern, already lower case
// and escaped with a backslash, matched in titles, bodies and comments.
type ImportedQuery struct {
	State, Pattern string
	Limit, Offset  int
}

// ImportedPage is one page of a list with the totals the interface shows.
type ImportedPage struct {
	Items               []ImportedIssueRow
	Total, Open, Closed int
}

// ImportedIssues lists a repository's imported issues, newest number first.
func (f *Forge) ImportedIssues(sc Scope, repoID string, qy ImportedQuery) (ImportedPage, error) {
	var pg ImportedPage
	err := f.env.Do(sc, false, func(q *Q) error {
		pg = ImportedPage{}
		var where []string // what narrows the list, after the Organization and the repository
		args := []any{q.Base(), repoID}
		if qy.State != "" {
			where, args = append(where, "state = ?"), append(args, qy.State)
		}
		if qy.Pattern != "" {
			where = append(where, `(LOWER(title) LIKE ? ESCAPE '\' OR LOWER(body) LIKE ? ESCAPE '\' OR EXISTS (SELECT 1 FROM imported_comments c
				WHERE c.base_id = imported_issues.base_id AND c.repo_id = imported_issues.repo_id AND c.issue_number = imported_issues.number AND LOWER(c.body) LIKE ? ESCAPE '\'))`)
			args = append(args, qy.Pattern, qy.Pattern, qy.Pattern)
		}
		w := ""
		for _, c := range where {
			w += " AND " + c
		}
		if err := q.QueryRow(`SELECT COUNT(*) FROM imported_issues WHERE base_id = ? AND repo_id = ?`+w, args...).Scan(&pg.Total); err != nil {
			return err
		}
		counts, err := q.Query(`SELECT state, COUNT(*) FROM imported_issues WHERE base_id = ? AND repo_id = ? GROUP BY state`, q.Base(), repoID)
		if err != nil {
			return err
		}
		for counts.Next() {
			var st string
			var n int
			if err := counts.Scan(&st, &n); err != nil {
				counts.Close()
				return err
			}
			if st == "open" {
				pg.Open = n
			} else {
				pg.Closed = n
			}
		}
		if err := counts.Err(); err != nil {
			counts.Close()
			return err
		}
		counts.Close()
		rows, err := q.Query(`SELECT `+importedIssueCols+` FROM imported_issues WHERE base_id = ? AND repo_id = ?`+w+` ORDER BY number DESC LIMIT ? OFFSET ?`, append(args, qy.Limit, qy.Offset)...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanImportedIssue(rows)
			if err != nil {
				return err
			}
			pg.Items = append(pg.Items, r)
		}
		return rows.Err()
	})
	return pg, err
}

// ImportedIssue returns one imported issue and its comments in the order they had; ErrNotFound when there is none.
func (f *Forge) ImportedIssue(sc Scope, repoID string, number int) (ImportedIssueRow, []ImportedCommentRow, error) {
	var out ImportedIssueRow
	var cs []ImportedCommentRow
	err := f.env.Do(sc, false, func(q *Q) error {
		is, err := scanImportedIssue(q.QueryRow(`SELECT `+importedIssueCols+` FROM imported_issues WHERE base_id = ? AND repo_id = ? AND number = ?`, q.Base(), repoID, number))
		if err := noRowsToNotFound(err); err != nil {
			return err
		}
		out = is
		cs, err = importedComments(q, repoID, number)
		return err
	})
	return out, cs, err
}

func importedComments(q *Q, repoID string, number int) ([]ImportedCommentRow, error) {
	rows, err := q.Query(`SELECT position, source_id, author, body, created_at, updated_at FROM imported_comments WHERE base_id = ? AND repo_id = ? AND issue_number = ? ORDER BY position`, q.Base(), repoID, number)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ImportedCommentRow
	for rows.Next() {
		c := ImportedCommentRow{Number: number}
		if err := rows.Scan(&c.Position, &c.SourceID, &c.Author, &c.Body, &c.CreatedAt, &c.UpdatedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

// ImportedIssuesOf lists every imported issue of a repository by number (the work tracker promotes them).
func (f *Forge) ImportedIssuesOf(sc Scope, repoID string) ([]ImportedIssueRow, error) {
	var out []ImportedIssueRow
	err := f.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+importedIssueCols+` FROM imported_issues WHERE base_id = ? AND repo_id = ? ORDER BY number`, q.Base(), repoID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			r, err := scanImportedIssue(rows)
			if err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}

// ImportedCommentsOf lists the comments of one imported issue in their order.
func (f *Forge) ImportedCommentsOf(sc Scope, repoID string, number int) ([]ImportedCommentRow, error) {
	var out []ImportedCommentRow
	err := f.env.Do(sc, false, func(q *Q) error {
		var err error
		out, err = importedComments(q, repoID, number)
		return err
	})
	return out, err
}

// ImportedCommentCount is how many comments an imported issue has.
func (f *Forge) ImportedCommentCount(sc Scope, repoID string, number int) (int, error) {
	var n int
	err := f.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT COUNT(*) FROM imported_comments WHERE base_id = ? AND repo_id = ? AND issue_number = ?`, q.Base(), repoID, number).Scan(&n)
	})
	return n, err
}
