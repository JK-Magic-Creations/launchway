package store

import (
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

// The change policy of a Base, its standard changes and the Clearances given to a change.

// Policy returns the Base's change policy as JSON and when it was last set, or "" if it has never been set (the
// defaults then apply).
func (s *Changes) Policy(sc Scope) (text string, updatedAt int64, updatedBy string, err error) {
	err = s.env.Do(sc, false, func(q *Q) error {
		e := q.QueryRow(`SELECT policy, updated_at, updated_by FROM risk_policies WHERE base_id = ?`, q.Base()).Scan(&text, &updatedAt, &updatedBy)
		if errors.Is(e, sql.ErrNoRows) {
			return nil
		}
		return e
	})
	return
}

// SetPolicy saves the Base's change policy, given as JSON.
func (s *Changes) SetPolicy(sc Scope, text string, at int64, by string) error {
	return s.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO risk_policies(base_id, policy, updated_at, updated_by) VALUES(?,?,?,?)
			ON CONFLICT (base_id) DO UPDATE SET policy = excluded.policy, updated_at = excluded.updated_at, updated_by = excluded.updated_by`,
			q.Base(), text, at, by)
		return err
	})
}

// Template is a standard change as last read from Git.
type Template struct {
	Name         string   `json:"name"`
	When         string   `json:"when"`
	Repositories []string `json:"repositories"`
	Description  string   `json:"description,omitempty"`
	Source       string   `json:"source,omitempty"`
	Version      string   `json:"version,omitempty"`
	LoadedAt     int64    `json:"loaded_at,omitempty"`
}

// ReplaceTemplates makes the standard changes of a source exactly the ones given: those the source no longer has are
// removed. Templates of other sources stay.
func (s *Changes) ReplaceTemplates(sc Scope, source string, ts []Template, at int64) error {
	return s.env.Do(sc, true, func(q *Q) error {
		if _, err := q.Exec(`DELETE FROM change_templates WHERE base_id = ? AND source = ?`, q.Base(), source); err != nil {
			return err
		}
		for _, t := range ts {
			if _, err := q.Exec(`INSERT INTO change_templates(base_id, name, condition, repositories, description, source, version, loaded_at) VALUES(?,?,?,?,?,?,?,?)
				ON CONFLICT (base_id, name) DO UPDATE SET condition = excluded.condition, repositories = excluded.repositories, description = excluded.description,
					source = excluded.source, version = excluded.version, loaded_at = excluded.loaded_at`,
				q.Base(), t.Name, t.When, jsonOr(t.Repositories, "[]"), t.Description, source, t.Version, at); err != nil {
				return err
			}
		}
		return nil
	})
}

// Templates lists the Base's standard changes by name.
func (s *Changes) Templates(sc Scope) ([]Template, error) {
	out := []Template{}
	err := s.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT name, condition, repositories, description, source, version, loaded_at FROM change_templates WHERE base_id = ? ORDER BY name`, q.Base())
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var t Template
			var repos string
			if err := rows.Scan(&t.Name, &t.When, &repos, &t.Description, &t.Source, &t.Version, &t.LoadedAt); err != nil {
				return err
			}
			t.Repositories = []string{}
			_ = json.Unmarshal([]byte(repos), &t.Repositories)
			out = append(out, t)
		}
		return rows.Err()
	})
	return out, err
}

// The stages a Clearance is given at: the approvers of a normal change, or the board (the CAB) for a high risk.
const (
	ApprovalStageClearance = "clearance"
	ApprovalStageCAB       = "cab"
)

// Approval is one person's decision on a change.
type Approval struct {
	Actor    string `json:"actor"`
	Decision string `json:"decision"` // approve or reject
	Stage    string `json:"stage"`    // clearance or cab
	Comment  string `json:"comment,omitempty"`
	At       int64  `json:"at"`
}

// AddApproval records a person's decision. A person decides once: a second decision is a conflict.
func (s *Changes) AddApproval(sc Scope, changeID string, a Approval) error {
	err := s.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`INSERT INTO change_approvals(base_id, change_id, actor, decision, stage, comment, at) VALUES(?,?,?,?,?,?,?)`,
			q.Base(), changeID, strings.ToLower(a.Actor), a.Decision, a.Stage, clipText(a.Comment, 2000), a.At)
		return err
	})
	if err != nil && IsConflict(err) {
		return ErrConflict
	}
	return err
}

// Approvals lists the decisions on a change in the order they were given.
func (s *Changes) Approvals(sc Scope, changeID string) ([]Approval, error) {
	out := []Approval{}
	err := s.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT actor, decision, stage, comment, at FROM change_approvals WHERE base_id = ? AND change_id = ? ORDER BY at, actor`, q.Base(), changeID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var a Approval
			if err := rows.Scan(&a.Actor, &a.Decision, &a.Stage, &a.Comment, &a.At); err != nil {
				return err
			}
			out = append(out, a)
		}
		return rows.Err()
	})
	return out, err
}

// OverdueReviews lists the emergency changes launched before the time that nobody has reviewed.
func (s *Changes) OverdueReviews(sc Scope, before int64) ([]Change, error) {
	out := []Change{}
	err := s.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+changeRecordCols+` FROM changes WHERE base_id = ? AND change_type = 'emergency' AND receipt = 0 AND reviewed_at = 0 AND created_at < ?
			ORDER BY created_at, id`, q.Base(), before)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			c, err := scanChangeRecord(rows)
			if err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}

// SetEmailVerified records whether the identity provider vouched for a person's address when they signed in.
func (s *Changes) SetEmailVerified(sc Scope, user string, verified bool) error {
	return s.env.Do(sc, true, func(q *Q) error {
		_, err := q.Exec(`UPDATE users SET email_verified = ? WHERE base_id = ? AND username = ?`, b2i(verified), q.Base(), user)
		return err
	})
}
