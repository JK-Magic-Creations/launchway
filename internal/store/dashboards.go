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
