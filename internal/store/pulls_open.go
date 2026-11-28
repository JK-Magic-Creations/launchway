package store

import "context"

// OpenPull is one open pull request, for the dashboard's list of pull requests across Repositories.
type OpenPull struct {
	RepoID    string
	Number    int
	Title     string
	Author    string
	Draft     bool
	UpdatedAt int64
}

// OpenPulls lists open pull requests, most recently changed first, a page at a time. The caller keeps the ones in
// Repositories the dashboard's filter lets through and asks for the next page while it has fewer than it wants, so a
// request reads a bounded number of rows however many pull requests an installation holds.
func OpenPulls(ctx context.Context, db CtxDB, limit, offset int) ([]OpenPull, error) {
	rows, err := db.Query(ctx, `SELECT repo_id, number, title, author, draft, updated_at FROM pull_requests WHERE state = 'open' ORDER BY updated_at DESC, repo_id, number LIMIT ? OFFSET ?`, limit, offset)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []OpenPull
	for rows.Next() {
		var p OpenPull
		var draft int
		if err := rows.Scan(&p.RepoID, &p.Number, &p.Title, &p.Author, &draft, &p.UpdatedAt); err != nil {
			return nil, err
		}
		p.Draft = draft != 0
		out = append(out, p)
	}
	return out, rows.Err()
}
