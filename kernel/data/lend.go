package data

import (
	"context"
	"errors"
	"strconv"
	"sync/atomic"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// DefaultLendTimeout is how long a lent transaction's statements may run when the caller gives none.
const DefaultLendTimeout = 10 * time.Second

// lendGrace is how long past the statement timeout the context of a lent call lives: the database ends a statement that runs too
// long at the timeout and leaves the transaction usable; the context ends a call that is stuck elsewhere.
const lendGrace = 5 * time.Second

// DetachGrace is how long the clean-up that runs when its caller's context has ended (the rollback of a savepoint, the release of a
// read's hold) may take: it runs detached from the caller's context so that a caller that gave up does not leave a savepoint open,
// and it is bounded so that a statement that stalls does not hold the transaction (and its connection, and the locks it holds)
// forever. When the grace passes the driver closes the connection, which the pool then discards instead of handing out again, and
// the transaction fails: its work is not kept.
const DetachGrace = 3 * time.Second

// Cleanup is the context of a clean-up that must run when its caller's context has ended (the rollback of a savepoint, the release of
// a read's hold): the caller's values, none of its cancellation, and DetachGrace as its deadline. The caller stops it when the
// clean-up is done. This is the one place the data layer lets a context be detached from its caller; the parts above it call this.
func Cleanup(ctx context.Context) (context.Context, context.CancelFunc) {
	return detached(ctx, DetachGrace)
}

// detached is the context of a clean-up: the caller's values, none of its cancellation, and the grace as its deadline.
func detached(ctx context.Context, grace time.Duration) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(ctx), grace)
}

// lentCall is the savepoint a lent call runs inside.
const lentCall = "lw_lent_call"

// ErrLentClosed means a transaction that was lent for one call was used after the call was over.
const ErrLentClosed lentError = "data: the transaction was lent for one call, and the call is over"

// lentError is the type of ErrLentClosed, a constant so that it is no variable of the package.
type lentError string

func (e lentError) Error() string { return string(e) }

// lent is a transaction lent to a call: it answers until the call returns and refuses after.
type lent struct {
	tx     DBTX
	closed atomic.Bool
}

func (l *lent) Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error) {
	if l.closed.Load() {
		return pgconn.CommandTag{}, ErrLentClosed
	}
	return l.tx.Exec(ctx, sql, args...)
}

func (l *lent) Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error) {
	if l.closed.Load() {
		return nil, ErrLentClosed
	}
	return l.tx.Query(ctx, sql, args...)
}

func (l *lent) QueryRow(ctx context.Context, sql string, args ...any) pgx.Row {
	if l.closed.Load() {
		return closedRow{}
	}
	return l.tx.QueryRow(ctx, sql, args...)
}

// closedRow is the row a closed transaction answers a query of one row with.
type closedRow struct{}

func (closedRow) Scan(...any) error { return ErrLentClosed }

// Lend runs call with the transaction lent to it for that call alone: the handle it is given refuses every statement once call
// returns, so a hook that kept it cannot use it again. The call runs inside a savepoint, each of its statements bounded by timeout
// (the database ends one that runs longer, an error of the call) and the call itself by timeout and a margin (its context). The
// transaction's own statement timeout is put back when the call succeeds. When the call fails the savepoint is rolled back, so the
// transaction is not left aborted by a statement the call ended, and the call's error is returned (joined with any the rollback
// gave): what the call wrote is not kept, and the caller, which fails its own transaction on the error, loses nothing it meant to
// keep. timeout zero is DefaultLendTimeout.
func Lend(ctx context.Context, tx DBTX, timeout time.Duration, call func(context.Context, DBTX) error) error {
	return lend(ctx, tx, timeout, DetachGrace, call)
}

// lend is Lend with the grace of its detached rollback given.
func lend(ctx context.Context, tx DBTX, timeout, grace time.Duration, call func(context.Context, DBTX) error) error {
	if timeout <= 0 {
		timeout = DefaultLendTimeout
	}
	if _, err := tx.Exec(ctx, "SAVEPOINT "+lentCall); err != nil {
		return err
	}
	var before string
	if err := tx.QueryRow(ctx, "SELECT current_setting('statement_timeout')").Scan(&before); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, "SELECT set_config('statement_timeout', $1, true)", strconv.FormatInt(max(1, timeout.Milliseconds()), 10)+"ms"); err != nil {
		return err
	}
	l := &lent{tx: tx}
	cctx, cancel := context.WithTimeout(ctx, timeout+lendGrace)
	err := call(cctx, l)
	cancel()
	l.closed.Store(true)
	if err != nil {
		rctx, stop := detached(ctx, grace)
		defer stop()
		_, rerr := tx.Exec(rctx, "ROLLBACK TO SAVEPOINT "+lentCall)
		return errors.Join(err, rerr)
	}
	if _, err = tx.Exec(ctx, "SELECT set_config('statement_timeout', $1, true)", before); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "RELEASE SAVEPOINT "+lentCall)
	return err
}
