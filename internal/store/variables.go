package store

import (
	"database/sql"
	"errors"
	"fmt"
)

// Variables set at levels, and the audit of their changes (schema 29, base_id from schema 80). What a variable is
// (names, types, values, the rule that orders levels) is internal/settings; this file is storage, and every method
// takes the Scope of the Organization it is for. A secret variable is only a reference to a secret store, and a
// reference is read, resolved and audited inside one Organization: another Organization's variable of the same name
// is another row.

// VariableRow is one stored variable.
type VariableRow struct {
	Level, Scope, Name, Environment string
	Type, Of, Value, Description    string
	Locked                          bool
	LockReason, LockedBy            string
	LockedAt                        int64
	Version                         int64
	CreatedAt                       int64
	CreatedBy                       string
	UpdatedAt                       int64
	UpdatedBy                       string
}

// VariableKeyRow names a variable.
type VariableKeyRow struct{ Level, Scope, Name, Environment string }

// VariableChangeRow is one entry of the audit.
type VariableChangeRow struct {
	ID                                     int64
	At                                     int64
	Actor, Level, Scope, Name, Environment string
	Action, Old, New, Detail               string
}

// Variables is the store of variables.
type Variables struct{ env *Env }

// NewVariables returns the variable store on the environment.
func NewVariables(env *Env) *Variables { return &Variables{env: env} }

// variableGroup is the Group slot of the variable tables: one Group per Organization.
const variableGroup = "default"

const variableCols = `level, scope, name, environment, type, of_type, value, description, locked, lock_reason, locked_by, locked_at,
	version, created_at, created_by, updated_at, updated_by`

func scanVariableRow(sc interface{ Scan(...any) error }) (VariableRow, error) {
	var v VariableRow
	var locked int
	err := sc.Scan(&v.Level, &v.Scope, &v.Name, &v.Environment, &v.Type, &v.Of, &v.Value, &v.Description, &locked, &v.LockReason, &v.LockedBy,
		&v.LockedAt, &v.Version, &v.CreatedAt, &v.CreatedBy, &v.UpdatedAt, &v.UpdatedBy)
	v.Locked = locked != 0
	return v, err
}

// All returns every variable of the Organization, widest level first.
func (s *Variables) All(sc Scope) ([]VariableRow, error) {
	out := []VariableRow{}
	err := s.env.Do(sc, false, func(q *Q) error {
		rows, err := q.Query(`SELECT `+variableCols+` FROM variables WHERE base_id = ? AND org = ? ORDER BY level, scope, name, environment`, q.Base(), variableGroup)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			v, err := scanVariableRow(rows)
			if err != nil {
				return err
			}
			out = append(out, v)
		}
		return rows.Err()
	})
	return out, err
}

// Get returns one variable, or ErrNotFound.
func (s *Variables) Get(sc Scope, k VariableKeyRow) (*VariableRow, error) {
	var out *VariableRow
	err := s.env.Do(sc, false, func(q *Q) error {
		v, err := getVariableRow(q, k)
		out = v
		return err
	})
	return out, err
}

func getVariableRow(q *Q, k VariableKeyRow) (*VariableRow, error) {
	v, err := scanVariableRow(q.QueryRow(`SELECT `+variableCols+` FROM variables
		WHERE base_id = ? AND org = ? AND level = ? AND scope = ? AND name = ? AND environment = ?`, q.Base(), variableGroup, k.Level, k.Scope, k.Name, k.Environment))
	if errors.Is(err, sql.ErrNoRows) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// VariableTx is the handle of one change: the statements and the audit entry are one transaction.
type VariableTx struct{ q *Q }

// Get returns a variable, or ErrNotFound.
func (t *VariableTx) Get(k VariableKeyRow) (*VariableRow, error) { return getVariableRow(t.q, k) }

// SameName returns the places a name is set, for the rule that a name has one type everywhere in the Organization.
func (t *VariableTx) SameName(name string) ([]VariableRow, error) {
	rows, err := t.q.Query(`SELECT `+variableCols+` FROM variables WHERE base_id = ? AND org = ? AND name = ?
		ORDER BY CASE level WHEN 'installation' THEN 0 WHEN 'organization' THEN 1 WHEN 'unit' THEN 2 ELSE 3 END, scope`, t.q.Base(), variableGroup, name)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []VariableRow
	for rows.Next() {
		v, err := scanVariableRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// Insert stores a new variable at version 1.
func (t *VariableTx) Insert(v VariableRow, now int64, actor string) error {
	_, err := t.q.Exec(`INSERT INTO variables(base_id, org, level, scope, name, environment, type, of_type, value, description,
		version, created_at, created_by, updated_at, updated_by) VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, 1, ?, ?, ?, ?)`,
		t.q.Base(), variableGroup, v.Level, v.Scope, v.Name, v.Environment, v.Type, v.Of, v.Value, v.Description, now, actor, now, actor)
	return err
}

// UpdateValue changes a variable's type, value and description; its lock stays.
func (t *VariableTx) UpdateValue(v VariableRow, now int64, actor string) error {
	_, err := t.q.Exec(`UPDATE variables SET type = ?, of_type = ?, value = ?, description = ?, version = version + 1,
		updated_at = ?, updated_by = ? WHERE base_id = ? AND org = ? AND level = ? AND scope = ? AND name = ? AND environment = ?`,
		v.Type, v.Of, v.Value, v.Description, now, actor, t.q.Base(), variableGroup, v.Level, v.Scope, v.Name, v.Environment)
	return err
}

// Delete removes a variable.
func (t *VariableTx) Delete(k VariableKeyRow) error {
	_, err := t.q.Exec(`DELETE FROM variables WHERE base_id = ? AND org = ? AND level = ? AND scope = ? AND name = ? AND environment = ?`,
		t.q.Base(), variableGroup, k.Level, k.Scope, k.Name, k.Environment)
	return err
}

// SetLockState locks or unlocks a variable.
func (t *VariableTx) SetLockState(k VariableKeyRow, locked bool, reason, by string, at, now int64, actor string) error {
	n := 0
	if locked {
		n = 1
	}
	_, err := t.q.Exec(`UPDATE variables SET locked = ?, lock_reason = ?, locked_by = ?, locked_at = ?, version = version + 1,
		updated_at = ?, updated_by = ? WHERE base_id = ? AND org = ? AND level = ? AND scope = ? AND name = ? AND environment = ?`,
		n, reason, by, at, now, actor, t.q.Base(), variableGroup, k.Level, k.Scope, k.Name, k.Environment)
	return err
}

// Audit appends to the audit. The ids count from 1 in each Organization.
func (t *VariableTx) Audit(c VariableChangeRow) error {
	if t.q.pg {
		// Two writers of one Organization must not take the same number.
		if _, err := t.q.Exec(`SELECT pg_advisory_xact_lock(hashtext(?))`, "variable_changes:"+t.q.Base()); err != nil {
			return err
		}
	}
	var next int64
	if err := t.q.QueryRow(`SELECT COALESCE(MAX(id), 0) + 1 FROM variable_changes WHERE base_id = ?`, t.q.Base()).Scan(&next); err != nil {
		return err
	}
	_, err := t.q.Exec(`INSERT INTO variable_changes(base_id, id, org, at, actor, level, scope, name, environment, action, old_value, new_value, detail)
		VALUES(?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, t.q.Base(), next, variableGroup, c.At, c.Actor, c.Level, c.Scope, c.Name, c.Environment, c.Action,
		c.Old, c.New, c.Detail)
	return err
}

// Do runs fn as one transaction in the Organization.
func (s *Variables) Do(sc Scope, fn func(tx *VariableTx) error) error {
	return s.env.Do(sc, true, func(q *Q) error { return fn(&VariableTx{q: q}) })
}

// Changes returns the audit, newest first; a name narrows it.
func (s *Variables) Changes(sc Scope, name string, limit int) ([]VariableChangeRow, error) {
	out := []VariableChangeRow{}
	err := s.env.Do(sc, false, func(q *Q) error {
		query, args := `SELECT id, at, actor, level, scope, name, environment, action, old_value, new_value, detail FROM variable_changes WHERE base_id = ? AND org = ?`,
			[]any{q.Base(), variableGroup}
		if name != "" {
			query += ` AND name = ?`
			args = append(args, name)
		}
		rows, err := q.Query(query+` ORDER BY id DESC LIMIT `+fmt.Sprint(limit), args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var c VariableChangeRow
			if err := rows.Scan(&c.ID, &c.At, &c.Actor, &c.Level, &c.Scope, &c.Name, &c.Environment, &c.Action, &c.Old, &c.New, &c.Detail); err != nil {
				return err
			}
			out = append(out, c)
		}
		return rows.Err()
	})
	return out, err
}
