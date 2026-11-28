package store

import (
	"database/sql"
	"errors"
)

// The statements of the Home dashboards (schema 76): one JSON document for each person and one for each role whose
// default an administrator changed. The api checks a document against the widget catalog before it is stored.

// Dashboard kinds: whose document a row is.
const (
	DashboardUser = "user"
	DashboardRole = "role"
)

// DashboardGet returns the document of an owner, and whether there is one.
func (i *Identity) DashboardGet(sc Scope, kind, owner string) (string, bool, error) {
	var doc string
	err := i.env.Do(sc, false, func(q *Q) error {
		return q.QueryRow(`SELECT layout FROM dashboard_layouts WHERE base_id = ? AND kind = ? AND owner = ?`, q.Base(), kind, owner).Scan(&doc)
	})
	if errors.Is(err, sql.ErrNoRows) {
		return "", false, nil
	}
	return doc, err == nil, err
}

// DashboardPut keeps the document of an owner, replacing the earlier one.
func (i *Identity) DashboardPut(sc Scope, kind, owner, doc string, now int64, by string) error {
	return i.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO dashboard_layouts(base_id, kind, owner, layout, updated_at, updated_by) VALUES(?,?,?,?,?,?)
			ON CONFLICT(base_id, kind, owner) DO UPDATE SET layout = excluded.layout, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			q.Base(), kind, owner, doc, now, by)
		return err
	})
}

// DashboardDelete removes the document of an owner: the person or the role goes back to the default.
func (i *Identity) DashboardDelete(sc Scope, kind, owner string) error {
	return i.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`DELETE FROM dashboard_layouts WHERE base_id = ? AND kind = ? AND owner = ?`, q.Base(), kind, owner)
		return err
	})
}

// More kinds of document share the table (no new schema): a Project's shared layout (kind project, owner the Project's
// name), the Project a person follows (kind follow, owner the person) and a custom widget (kind widget, owner
// "user:NAME:ID", "project:NAME:ID" or "org::ID").
const (
	DashboardProject = "project"
	DashboardFollow  = "follow"
	DashboardWidget  = "widget"
)

// DashboardRow is one stored document with who kept it and when.
type DashboardRow struct {
	Owner, Doc, By string
	At             int64
}

// DashboardList returns the documents of a kind whose owner begins with prefix, by owner, at most limit.
func (i *Identity) DashboardList(sc Scope, kind, prefix string, limit int) ([]DashboardRow, error) {
	var out []DashboardRow
	err := i.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT owner, layout, updated_at, updated_by FROM dashboard_layouts
			WHERE base_id = ? AND kind = ? AND substr(owner, 1, ?) = ? ORDER BY owner LIMIT ?`, q.Base(), kind, len([]rune(prefix)), prefix, limit)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r DashboardRow
			if err := rows.Scan(&r.Owner, &r.Doc, &r.At, &r.By); err != nil {
				return err
			}
			out = append(out, r)
		}
		return rows.Err()
	})
	return out, err
}
