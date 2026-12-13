package work

import (
	"strings"

	"github.com/jk-magic-creations/launchway-kernel/kernel/tenancy"
)

// Err is an error of this package. Match it with errors.Is; the text is for people and never read.
type Err string

func (e Err) Error() string { return string(e) }

// The errors of a unit of work.
const (
	// ErrUnitEnded means the unit was used after the work it was made for ended (its request, its step of a stream, its job), or
	// it is the zero Unit, which no kernel path made.
	ErrUnitEnded Err = "work: the unit of work has ended"
	// ErrUnrecorded means the transaction wrote a row of a table behind the wall that is not bookkeeping, and wrote no entry of
	// the ledger: it does not commit. A module records what it changes (Unit.Record).
	ErrUnrecorded Err = "work: the transaction changed data and recorded nothing"
	// ErrReadOnly means a read-only unit was asked to record.
	ErrReadOnly Err = "work: the unit of work is read-only"
	// ErrNotYourKind means a unit was asked to record an entry of a kind its module did not declare.
	ErrNotYourKind Err = "work: the kind of the entry is not one the unit's module declares"
	// ErrBadStart means a kernel path asked for a unit without what one needs (a transaction bound with the options of a unit, a
	// scope, a module, a clock, and for a unit that may write a recorder and a checker).
	ErrBadStart Err = "work: a unit of work cannot be made from this"
	// ErrBookkeeping means a declaration of bookkeeping that names no table behind the wall, names one twice, or gives no
	// reason.
	ErrBookkeeping Err = "work: a bookkeeping declaration is not allowed"
	// ErrNotMarked means a table behind the wall lacks the triggers that mark a write to it (kernel.wall gives them), so the end of
	// a unit could not see a write: the kernel does not start.
	ErrNotMarked Err = "work: a table behind the wall is not marked when written"
)

// UnrecordedError is ErrUnrecorded with the tables that were written.
type UnrecordedError struct {
	// Tables are the schema and name of each table written (the root of a partitioned one), sorted, each once: those the work's
	// code named and those the database wrote for it (a delete that cascades, a trigger).
	Tables []string
}

func (e *UnrecordedError) Error() string {
	return string(ErrUnrecorded) + ": " + strings.Join(e.Tables, ", ")
}

// Is reports that an UnrecordedError is ErrUnrecorded.
func (*UnrecordedError) Is(target error) bool { return target == ErrUnrecorded }

// AtCommit is the error of a unit's transaction as the path that opened it returns it: the database's refusal of the commit of a
// transaction that wrote a row behind the wall that needs an entry and recorded nothing (kernel.unit_commit) is an
// *UnrecordedError naming the tables, as the end check's is; any other error is itself. The end check refuses first, with the
// same error, when the unit's own code is what wrote; the database refuses what got past it.
func AtCommit(err error) error {
	if tables, ok := tenancy.Unrecorded(err); ok {
		return &UnrecordedError{Tables: tables}
	}
	return err
}
