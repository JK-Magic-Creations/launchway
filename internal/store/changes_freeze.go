package store

import (
	"database/sql"
	"errors"
)

// Freezes: spans of time in which Launches wait (docs/guide/changes.md).

// Freeze is one freeze. An empty Environment means every Environment.
type Freeze struct {
	ID          string `json:"id"`
	Environment string `json:"environment,omitempty"`
	StartsAt    int64  `json:"starts_at"`
	EndsAt      int64  `json:"ends_at"`
	Reason      string `json:"reason"`
	CreatedBy   string `json:"created_by,omitempty"`
	CreatedAt   int64  `json:"created_at"`
}

// AddFreeze records a freeze.
func (s *Changes) AddFreeze(sc Scope, f Freeze) error {
	return s.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO change_freezes(base_id, id, environment, starts_at, ends_at, reason, created_by, created_at) VALUES(?,?,?,?,?,?,?,?)`,
			q.Base(), f.ID, f.Environment, f.StartsAt, f.EndsAt, clipText(f.Reason, 500), f.CreatedBy, f.CreatedAt)
		return err
	})
}

// DeleteFreeze removes a freeze.
func (s *Changes) DeleteFreeze(sc Scope, id string) error {
	return s.env.Do(sc, true, func(q *Q) error {
		res, err := q.Exec(`DELETE FROM change_freezes WHERE base_id = ? AND id = ?`, q.Base(), id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return notFound("freeze " + id)
		}
		return nil
	})
}

// Freezes lists the freezes that end after the time (0: all), soonest first.
func (s *Changes) Freezes(sc Scope, endsAfter int64) ([]Freeze, error) {
	out := []Freeze{}
	err := s.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT id, environment, starts_at, ends_at, reason, created_by, created_at FROM change_freezes WHERE base_id = ? AND ends_at > ?
			ORDER BY starts_at, id`, q.Base(), endsAfter)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var f Freeze
			if err := rows.Scan(&f.ID, &f.Environment, &f.StartsAt, &f.EndsAt, &f.Reason, &f.CreatedBy, &f.CreatedAt); err != nil {
				return err
			}
			out = append(out, f)
		}
		return rows.Err()
	})
	return out, err
}

// ActiveFreeze returns the freeze in force at the time for the Environment, the one that ends last if several are, or
// ErrNotFound.
func (s *Changes) ActiveFreeze(sc Scope, environment string, at int64) (Freeze, error) {
	var f Freeze
	err := s.env.Do(sc, false, func(q *Q) error {
		e := q.QueryRow(`SELECT id, environment, starts_at, ends_at, reason, created_by, created_at FROM change_freezes
			WHERE base_id = ? AND (environment = '' OR environment = ?) AND starts_at <= ? AND ends_at > ? ORDER BY ends_at DESC, id LIMIT 1`,
			q.Base(), environment, at, at).Scan(&f.ID, &f.Environment, &f.StartsAt, &f.EndsAt, &f.Reason, &f.CreatedBy, &f.CreatedAt)
		if errors.Is(e, sql.ErrNoRows) {
			return notFound("freeze")
		}
		return e
	})
	return f, err
}
