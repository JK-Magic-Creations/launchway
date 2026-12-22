package core

import (
	"errors"
	"fmt"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// What a module may ask about an error a query returned. A module cannot import the data layer or the driver, so these are
// the questions it can ask: each answers from the error's code and fields, never from its text.

// IsNoRows reports whether a query that must return one row returned none.
func IsNoRows(err error) bool { return data.IsNoRows(err) }

// IsIdleInTransaction reports whether the database ended a transaction because it sat idle longer than the pool allows.
func IsIdleInTransaction(err error) bool { return errors.Is(err, data.ErrIdleInTransaction) }

// IsDuplicate reports whether the database refused a row because a unique index or constraint already holds it.
func IsDuplicate(err error) bool { return violated(err, data.UniqueViolation) }

// IsRefusedValue reports whether the database refused a row because a CHECK or a NOT NULL says its values are not allowed. A row
// no partition takes (IsNoPartition) is not a refused value: the values are fine and the table is short of partitions.
func IsRefusedValue(err error) bool {
	return (violated(err, data.CheckViolation) && !IsNoPartition(err)) || violated(err, data.NotNullViolation)
}

// IsNoPartition reports whether the database refused a row because no partition of the table takes it: for the tables
// partitioned by month, the months ahead ran out. The database reports it as a broken check with no constraint name, which
// every named check has; it is the server's fault, never the caller's input.
func IsNoPartition(err error) bool {
	kind, constraint, ok := data.Violation(err)
	return ok && kind == data.CheckViolation && constraint == ""
}

// IsViolation reports whether the database refused a statement because it broke one of its rules (any kind data.Violation
// names), as against a lost connection, a time-out or a cancelled context.
func IsViolation(err error) bool {
	_, _, ok := data.Violation(err)
	return ok
}

// IsWallViolation reports whether the database refused a write because the row belongs to another Organization than the one
// the transaction is bound to: the wall's policy said no.
func IsWallViolation(err error) bool { return violated(err, data.PolicyViolation) }

func violated(err error, want data.ViolationKind) bool {
	kind, _, ok := data.Violation(err)
	return ok && kind == want
}

// IsBusy reports whether the work was refused for want of a connection or a lock, or because the caller's context ended: nothing
// was done, and trying again later may work.
func IsBusy(err error) bool {
	return errors.Is(err, data.ErrPoolExhausted) || errors.Is(err, data.ErrLockTimeout) || errors.Is(err, data.ErrCanceled)
}

// IsTimeout reports whether a statement or the caller's deadline ran out.
func IsTimeout(err error) bool {
	return errors.Is(err, data.ErrStatementTimeout) || errors.Is(err, data.ErrDeadline)
}

// RunAgain is what a kernel part returns when it finds that the unit of work has to run again, having been passed by a
// concurrent one: the same conflict the database reports, which IsConflicting matches. why says what was found.
func RunAgain(why string) error { return fmt.Errorf("%w: %s", data.ErrConflict, why) }

// IsConflicting reports whether the transaction kept failing against concurrent ones until its retries were used up.
func IsConflicting(err error) bool { return errors.Is(err, data.ErrConflict) }

// IsOutcomeUnknown reports whether the commit did not answer: the work may or may not have been done.
func IsOutcomeUnknown(err error) bool { return errors.Is(err, data.ErrOutcomeUnknown) }
