package data

import (
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// IsNoRows reports whether err says a query that must return one row returned none. Code outside the data layer cannot
// import the driver, so this is how it asks.
func IsNoRows(err error) bool { return errors.Is(err, pgx.ErrNoRows) }

// ViolationKind is the kind of rule of the database a statement broke.
type ViolationKind int

// The kinds of violation a caller can tell apart.
const (
	// UniqueViolation means a unique index or constraint refused a duplicate.
	UniqueViolation ViolationKind = iota + 1
	// CheckViolation means a CHECK constraint refused a row.
	CheckViolation
	// ForeignKeyViolation means a foreign key refused a row.
	ForeignKeyViolation
	// NotNullViolation means a NOT NULL column got no value.
	NotNullViolation
	// PolicyViolation means row-level security refused a row: a write to an Organization that is not the bound one.
	PolicyViolation
	// PermissionDenied means the login has no right to the statement (SQLSTATE 42501 without a table named): a grant is
	// missing or was taken away, which is not the wall.
	PermissionDenied
)

// Violation says which rule of the database an error broke: its kind and the name of the constraint (empty for a policy
// or a NOT NULL, which have none). ok is false when the error is none of the kinds above. The answer comes from the
// error's code and fields, never from its text.
func Violation(err error) (kind ViolationKind, constraint string, ok bool) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) {
		return 0, "", false
	}
	switch pgErr.Code {
	case "23505":
		return UniqueViolation, pgErr.ConstraintName, true
	case "23514":
		return CheckViolation, pgErr.ConstraintName, true
	case "23503":
		return ForeignKeyViolation, pgErr.ConstraintName, true
	case "23502":
		return NotNullViolation, "", true
	case "42501":
		// Both refusals carry the same code and no table field. What tells them apart, without reading the text, is the
		// routine of the server that raised the error (a field of its own): a row-level security policy is refused by
		// ExecWithCheckOptions, a missing right by the checks of privileges. The name is the server's, not ours: a test
		// that provokes both refusals fails if a new major version renames it.
		if pgErr.Routine == "ExecWithCheckOptions" {
			return PolicyViolation, "", true
		}
		return PermissionDenied, "", true
	}
	return 0, "", false
}

// UnrecordedCode is the SQLSTATE the check of a unit of work raises at its commit (kernel.unit_commit) when the unit wrote a row
// behind the wall that needs an entry and wrote no entry of the ledger.
const UnrecordedCode = "LWU01"

// Unrecorded says whether err is the refusal of a unit's commit by the database, and the tables behind the wall the unit wrote
// that needed an entry, sorted as the check listed them (from the error's detail, which the check fills with them).
func Unrecorded(err error) (tables []string, ok bool) {
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != UnrecordedCode {
		return nil, false
	}
	if pgErr.Detail != "" {
		tables = strings.Split(pgErr.Detail, ",")
	}
	return tables, true
}
