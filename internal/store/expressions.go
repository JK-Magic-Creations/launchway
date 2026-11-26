package store

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
)

// ExpressionSum is the fingerprint of the expressions of a definition as stored (the mapping is its JSON text). A
// server writes it in the same statement as the text, and a row whose text no longer matches it was edited by a
// server that does not write it.
func ExpressionSum(filter, dedupeKey, mapping string) string {
	h := sha256.New()
	for _, p := range []string{filter, dedupeKey, mapping} {
		fmt.Fprintf(h, "%d:%s", len(p), p)
	}
	return hex.EncodeToString(h.Sum(nil))[:32]
}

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
	// RawMapping is the mapping as stored, which ConvertExpressions compares against so that a definition saved
	// again since it was read is left alone. Problem says why the stored text could not be read, if it could not.
	RawMapping string `json:"-"`
	Problem    string `json:"-"`
}

// LegacyExpressions lists the definitions whose expressions are still in the old syntax.
func LegacyExpressions(q Queryer) ([]SavedExpressions, error) {
	var out []SavedExpressions
	for _, s := range []struct{ kind, sql string }{
		{SavedEventSource, `SELECT id, project, name, filter_expr, dedupe_expr, mapping, expr_version, expr_sum FROM event_sources`},
		{SavedRunTrigger, `SELECT id, project, name, filter_expr, '', mapping, expr_version, expr_sum FROM run_triggers`},
	} {
		rows, err := q.Query(s.sql)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			r := SavedExpressions{Kind: s.kind}
			var mapping, sum string
			var version int
			if err := rows.Scan(&r.ID, &r.Project, &r.Name, &r.Filter, &r.DedupeKey, &mapping, &version, &sum); err != nil {
				rows.Close()
				return nil, err
			}
			if version >= 2 && sum == ExpressionSum(r.Filter, r.DedupeKey, mapping) {
				continue // written by a server that knows the new languages, and not edited since
			}
			r.Mapping = map[string]string{}
			r.RawMapping = mapping
			if err := json.Unmarshal([]byte(mapping), &r.Mapping); err != nil {
				r.Problem = "the stored mapping is not readable: " + err.Error()
			}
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
		res, err = x.Exec(`UPDATE event_sources SET filter_expr = ?, dedupe_expr = ?, mapping = ?, expr_original = ?, expr_version = 2, expr_sum = ?
			WHERE id = ? AND filter_expr = ? AND dedupe_expr = ? AND mapping = ?`,
			converted.Filter, converted.DedupeKey, string(mapping), string(original), ExpressionSum(converted.Filter, converted.DedupeKey, string(mapping)),
			old.ID, old.Filter, old.DedupeKey, old.RawMapping)
	case SavedRunTrigger:
		res, err = x.Exec(`UPDATE run_triggers SET filter_expr = ?, mapping = ?, expr_original = ?, expr_version = 2, expr_sum = ?
			WHERE id = ? AND filter_expr = ? AND mapping = ?`,
			converted.Filter, string(mapping), string(original), ExpressionSum(converted.Filter, "", string(mapping)),
			old.ID, old.Filter, old.RawMapping)
	default:
		return false, fmt.Errorf("no saved definition of kind %q", old.Kind)
	}
	if err != nil {
		return false, err
	}
	n, _ := res.RowsAffected()
	return n == 1, nil
}
