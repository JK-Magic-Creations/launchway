package data

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5/pgconn"
)

// The reasons a transaction can end without committing, as errors a caller can tell apart with errors.Is. Each is
// wrapped around the driver's own error, which errors.Is and errors.As still reach.
var (
	// ErrCanceled means the caller's context was cancelled.
	ErrCanceled = errors.New("data: canceled")
	// ErrDeadline means the caller's context ran out of time.
	ErrDeadline = errors.New("data: deadline exceeded")
	// ErrStatementTimeout means a statement ran longer than the statement timeout of the pool.
	ErrStatementTimeout = errors.New("data: statement timeout")
	// ErrLockTimeout means a statement waited longer than the lock timeout of the pool for a lock.
	ErrLockTimeout = errors.New("data: lock timeout")
	// ErrIdleInTransaction means the transaction sat idle longer than the idle-in-transaction timeout and the
	// database ended it.
	ErrIdleInTransaction = errors.New("data: idle in transaction too long")
	// ErrTransactionTimeout means the transaction lasted longer than the TxOptions.MaxDuration it was opened with and the
	// database ended it: nothing of it was committed.
	ErrTransactionTimeout = errors.New("data: the transaction lasted longer than it may")
	// ErrStatementRunning means a statement (rows left open, or work in another goroutine) was still running when the function
	// returned. Nothing is committed: the connection is abandoned and the database rolls the transaction back. It is a bug of
	// the caller, which must end every statement before it returns.
	ErrStatementRunning = errors.New("data: a statement was still running when the function returned")
	// ErrCheckFailed means the check TxOptions.Check runs before the commit refused it; the transaction was rolled back.
	ErrCheckFailed = errors.New("data: the check before commit refused the transaction")
	// ErrNoClock means Migrate was given no Clock.
	ErrNoClock = errors.New("data: Migrate needs a Clock")
	// ErrNoCheck means a transaction was asked for with no check before its commit and without saying it is unbound, or
	// with both a check and the unbound option.
	ErrNoCheck = errors.New("data: a transaction needs a Check, or the Unbound option and nothing else")
	// ErrPastLongestTransaction means a transaction was asked for with a MaxDuration longer than LongestTransaction, the longest
	// the logins the server connects as are set up to allow.
	ErrPastLongestTransaction = errors.New("data: a transaction may not be given longer than the longest transaction")
	// ErrNoLongestTransaction means the login of a pool is not held to LongestTransaction: it carries no transaction_timeout
	// stored on the login in the database, a longer one, or one the address overrides.
	ErrNoLongestTransaction = errors.New("data: the login is not held to the longest transaction (transaction_timeout); the database's administrator runs the setup's access.sql on this database again (server database-script prints it), then the server starts")
	// ErrStaleBinding means a connection carried an Organization binding at the start of a transaction: it was
	// changed outside a transaction. The transaction was not run and the connection was closed.
	ErrStaleBinding = errors.New("data: the connection carries an Organization binding from outside a transaction")
	// ErrPoolExhausted means no connection became free within the pool's AcquireTimeout: every connection is held, by work
	// that is slow or by callers that wait for one another. The transaction was not run.
	ErrPoolExhausted = errors.New("data: pool exhausted: no connection became free in time")
	// errRollback marks a rollback that failed, so the connection is not reused.
	errRollback = errors.New("rollback failed")
	// ErrConflict means the transaction kept failing with a serialization failure or a deadlock until the retries
	// were used up.
	ErrConflict = errors.New("data: conflicting transactions, retries exhausted")
	// ErrOutcomeUnknown means the commit did not return (the caller's context ended, or the connection was lost while
	// it ran) and the database may or may not have applied the transaction. It is not a cancellation: the caller must
	// look, by reading, before it decides to do the work again.
	ErrOutcomeUnknown = errors.New("data: commit outcome unknown")
	// ErrReadOnly means a write was attempted in a read-only transaction.
	ErrReadOnly = errors.New("data: write in a read-only transaction")
)

// SQLSTATE codes of the reasons above.
const (
	codeSerialization  = "40001"
	codeCheckViolation = "23514"
	codeDeadlock       = "40P01"
	codeQueryCanceled  = "57014"
	codeLockTimeout    = "55P03"
	codeIdleInTx       = "25P03"
	codeTxTimeout      = "25P04"
	codeReadOnly       = "25006"
)

// sqlState returns the SQLSTATE code of a driver error, or "".
func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// lockLost says whether a migration ended because it could not have a lock: it waited too long for one, or the database ended it to break
// a deadlock with another transaction. Its transaction has rolled back whole either way, so it can be run again.
func lockLost(err error) bool {
	switch sqlState(err) {
	case codeLockTimeout, codeDeadlock:
		return true
	}
	return false
}

// retryable says whether the database asks the caller to run the whole transaction again.
func retryable(err error) bool {
	switch sqlState(err) {
	case codeSerialization, codeDeadlock:
		return true
	}
	// A conflict found by the program: a part returns ErrConflict when it sees that a run again would answer.
	return errors.Is(err, ErrConflict) || lateSpan(err)
}

// lateSpan says whether the database refused to end a span of the software graph before it began: the transaction began before the
// one that wrote the span, so its now() is too early, and a run again has a new one.
func lateSpan(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == codeCheckViolation && (pgErr.ConstraintName == "graph_nodes_span_check" || pgErr.ConstraintName == "graph_edges_span_check")
}

// classify turns the end of a transaction into the error callers see. An error that is none of the known reasons
// is returned as it is, so an error the function itself returned reaches the caller unchanged.
func classify(ctx context.Context, err error) error {
	if err == nil {
		return nil
	}
	// A commit that did not answer may have been applied: say so, whatever ended the wait.
	var unknown *outcomeUnknown
	if errors.As(err, &unknown) {
		return fmt.Errorf("%w: %w", ErrOutcomeUnknown, unknown.err)
	}
	// A context that has ended explains every error that follows it, whatever shape the driver gave it.
	switch ctxErr := ctx.Err(); {
	case errors.Is(ctxErr, context.DeadlineExceeded):
		return fmt.Errorf("%w: %w", ErrDeadline, err)
	case ctxErr != nil:
		return fmt.Errorf("%w: %w", ErrCanceled, err)
	}
	switch sqlState(err) {
	case codeQueryCanceled:
		return fmt.Errorf("%w: %w", ErrStatementTimeout, err)
	case codeLockTimeout:
		return fmt.Errorf("%w: %w", ErrLockTimeout, err)
	case codeIdleInTx:
		return fmt.Errorf("%w: %w", ErrIdleInTransaction, err)
	case codeTxTimeout:
		return fmt.Errorf("%w: %w", ErrTransactionTimeout, err)
	case codeReadOnly:
		return fmt.Errorf("%w: %w", ErrReadOnly, err)
	}
	return err
}
