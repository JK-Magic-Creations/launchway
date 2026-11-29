package store

import (
	"database/sql"
	"regexp"
	"slices"
	"strings"
)

// A database below the schema that gave a table its base_id (82 for the Runners' roster, 90 for the build caches) has no such
// column. The engine opens such a database only to be an older build in tests that limit the schema (a release is
// never run against a database older than its own schema: it migrates first), and in that world there is one Organization.
// The statements of the roster and of the caches then run with the Organization's column left out: dropBase takes it, and its
// argument, out of the statement. It knows the few shapes those statements have; a statement of another shape is a
// programming error that the tests of every schema find at once.

// legacyQuerier runs the statements of a table that has no base_id column yet.
type legacyQuerier struct{ Querier }

func (l legacyQuerier) Exec(q string, a ...any) (sql.Result, error) {
	q, a = dropBase(q, a)
	return l.Querier.Exec(q, a...)
}
func (l legacyQuerier) Query(q string, a ...any) (*sql.Rows, error) {
	q, a = dropBase(q, a)
	return l.Querier.Query(q, a...)
}
func (l legacyQuerier) QueryRow(q string, a ...any) Row {
	q, a = dropBase(q, a)
	return l.Querier.QueryRow(q, a...)
}

var (
	reCond     = regexp.MustCompile(`((?:\b\w+\.)?base_id = \?)( AND )?`)
	reInsert   = regexp.MustCompile(`(?s)(INSERT INTO \w+\()base_id, (.*?VALUES\()\?,\s*`)
	reConflict = regexp.MustCompile(`ON CONFLICT\(base_id, `)
)

// dropBase removes the base_id column from a statement written for a table that has it, with the argument that was bound to it.
func dropBase(q string, args []any) (string, []any) {
	if !strings.Contains(q, "base_id") {
		return q, args
	}
	args = slices.Clone(args)
	drop := func(at int) { args = slices.Delete(args, at, at+1) }
	// An insert: the column, and the first placeholder of its VALUES (the argument that was bound to it).
	if loc := reInsert.FindStringSubmatchIndex(q); loc != nil {
		drop(strings.Count(q[:loc[3]], "?"))
		q = q[:loc[0]] + q[loc[2]:loc[3]] + q[loc[4]:loc[5]] + q[loc[1]:]
	}
	q = reConflict.ReplaceAllString(q, "ON CONFLICT(")
	// Conditions: "base_id = ? AND " goes, and a lone "WHERE base_id = ?" becomes a condition that is always true.
	for {
		loc := reCond.FindStringSubmatchIndex(q)
		if loc == nil {
			break
		}
		drop(strings.Count(q[:loc[0]], "?"))
		repl := ""
		if loc[4] < 0 {
			repl = "1 = 1"
		}
		q = q[:loc[0]] + repl + q[loc[1]:]
	}
	return q, args
}

// legacyQueryer is legacyQuerier for the read-only Queryer of the metrics.
type legacyQueryer struct{ Queryer }

func (l legacyQueryer) Query(q string, a ...any) (*sql.Rows, error) {
	q, a = dropBase(q, a)
	return l.Queryer.Query(q, a...)
}

// WithoutBase is q for a database whose roster has no base_id column yet (see the top of this file).
func WithoutBase(q Queryer) Queryer { return legacyQueryer{q} }

// legacy says whether the table has no base_id column in this database.
func (e *Env) legacy(table string) bool { return e.Legacy != nil && e.Legacy(table) }
