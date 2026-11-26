package store

import (
	"encoding/json"
	"fmt"
)

// The language of the expressions of event sources and run triggers (schema 71). Both tables are pending (stage S2), so
// their statements run on the connection or transaction the engine hands in, as those of step_usage do.

// Kinds of saved definitions that carry expressions.
const (
	SavedEventSource = "event_source"
	SavedRunTrigger  = "run_trigger"
)

// SavedExpressions is the filter, the dedupe key and the mapping of one saved definition.
type SavedExpressions struct {
	Kind      string            `json:"kind"`
	ID        string            `json:"id"`
	Project   string            `json:"project"`
	Name      string            `json:"name"`
	Filter    string            `json:"filter,omitempty"`
	DedupeKey string            `json:"dedupe_key,omitempty"`
	Mapping   map[string]string `json:"mapping,omitempty"`
}

// EventSourceExpressionsCurrent says that the expressions of a source are in CEL and expr (what a server writes now).
func EventSourceExpressionsCurrent(x Execer, project, name string) error {
	_, err := x.Exec(`UPDATE event_sources SET expr_version = 2 WHERE project = ? AND name = ?`, project, name)
	return err
}

// RunTriggerExpressionsCurrent says the same of a trigger.
func RunTriggerExpressionsCurrent(x Execer, id string) error {
	_, err := x.Exec(`UPDATE run_triggers SET expr_version = 2 WHERE id = ?`, id)
	return err
}

// LegacyExpressions lists the definitions whose expressions are still in the old syntax.
func LegacyExpressions(q Queryer) ([]SavedExpressions, error) {
	var out []SavedExpressions
	for _, s := range []struct{ kind, sql string }{
		{SavedEventSource, `SELECT id, project, name, filter_expr, dedupe_expr, mapping FROM event_sources WHERE expr_version < 2`},
		{SavedRunTrigger, `SELECT id, project, name, filter_expr, '', mapping FROM run_triggers WHERE expr_version < 2`},
	} {
		rows, err := q.Query(s.sql)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			r := SavedExpressions{Kind: s.kind}
			var mapping string
			if err := rows.Scan(&r.ID, &r.Project, &r.Name, &r.Filter, &r.DedupeKey, &mapping); err != nil {
				rows.Close()
				return nil, err
			}
			r.Mapping = map[string]string{}
			_ = json.Unmarshal([]byte(mapping), &r.Mapping)
			out = append(out, r)
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// ConvertExpressions replaces the expressions of a definition with their conversion and keeps the old ones. It
// changes nothing, and reports false, if another server converted the definition first or it was saved again since.
func ConvertExpressions(x Execer, old, converted SavedExpressions) (bool, error) {
	original, _ := json.Marshal(old)
	mapping, _ := json.Marshal(converted.Mapping)
	var res interface{ RowsAffected() (int64, error) }
	var err error
	switch old.Kind {
	case SavedEventSource:
		res, err = x.Exec(`UPDATE event_sources SET filter_expr = ?, dedupe_expr = ?, mapping = ?, expr_original = ?, expr_version = 2
			WHERE id = ? AND expr_version < 2 AND filter_expr = ? AND dedupe_expr = ?`,
			converted.Filter, converted.DedupeKey, string(mapping), string(original), old.ID, old.Filter, old.DedupeKey)
	case SavedRunTrigger:
		res, err = x.Exec(`UPDATE run_triggers SET filter_expr = ?, mapping = ?, expr_original = ?, expr_version = 2
			WHERE id = ? AND expr_version < 2 AND filter_expr = ?`,
			converted.Filter, string(mapping), string(original), old.ID, old.Filter)
	default:
		return false, fmt.Errorf("no saved definition of kind %q", old.Kind)
	}
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}
