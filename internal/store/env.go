package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"github.com/jackc/pgx/v5/pgconn"
	"strconv"
	"strings"
	"time"
)

// Row is what a single-row query returns.
type Row interface {
	Scan(dest ...any) error
}

// Querier runs statements written with ? (they are rebound for PostgreSQL by
// the implementation).
type Querier interface {
	Exec(q string, args ...any) (sql.Result, error)
	Query(q string, args ...any) (*sql.Rows, error)
	QueryRow(q string, args ...any) Row
}

// Tx is a transaction.
type Tx interface {
	Querier
	Commit() error
	Rollback() error
}

// Conn is a database connection pool that can begin transactions.
type Conn interface {
	Querier
	Begin() (Tx, error)
}

// Env is what the store needs from its host: the connection, which database
// it is, and (SQLite only) the process-wide write lock.
type Env struct {
	DB Conn
	PG bool
	// WriteLock takes the SQLite write lock and returns its release; nil or a
	// no-op on PostgreSQL.
	WriteLock func() func()
	// WriteLockCtx is WriteLock that gives up when the context ends (SQLite): the wait for the process's one writer
	// honours the bound of a caller that has one. Nil: DoCtx falls back to WriteLock.
	WriteLockCtx func(ctx context.Context) (func(), error)
}

// CtxConn is a Conn that can begin a transaction bound to a context: when the context ends the transaction is rolled
// back, and the statements it runs are cut off with it.
type CtxConn interface {
	BeginCtx(ctx context.Context) (Tx, error)
}

// ErrTimedOut says a call bound by a context did not finish in time and its transaction was rolled back before the commit
// was sent: nothing it changed was kept. When the commit itself was sent and its answer did not come, the outcome is
// ErrOutcomeUnknown instead.
var ErrTimedOut = errors.New("the database did not finish in time; nothing was changed")

// ErrOutcomeUnknown says the commit of a transaction was sent and its answer did not come (the bound ended, or the
// connection was lost): the change may or may not have been kept. A caller that can must look at the state before it tries
// again.
var ErrOutcomeUnknown = errors.New("the database did not answer the commit in time; the change may or may not have been kept")

type outcomeUnknown struct{ err error }

func (o *outcomeUnknown) Error() string        { return ErrOutcomeUnknown.Error() + ": " + o.err.Error() }
func (o *outcomeUnknown) Unwrap() error        { return o.err }
func (o *outcomeUnknown) Is(target error) bool { return target == ErrOutcomeUnknown }

// OutcomeUnknown marks an error from a commit that may have left the change stored (a Conn's Commit says so for a
// failure of that kind), so that DoCtx hands it on as ErrOutcomeUnknown.
func OutcomeUnknown(err error) error { return &outcomeUnknown{err} }

// timeoutCode says whether err is PostgreSQL's statement_timeout (57014) or lock_timeout (55P03).
func timeoutCode(err error) bool {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code == "57014" || pg.Code == "55P03"
	}
	// A driver of another kind: the text is all there is.
	return strings.Contains(err.Error(), "statement timeout") || strings.Contains(err.Error(), "lock timeout")
}

func (e *Env) lock() func() {
	if e.PG || e.WriteLock == nil {
		return func() {}
	}
	return e.WriteLock()
}

// setBaseStatement is the statement and argument that make a PostgreSQL transaction see only one Organization's rows. It is
// not exported: code outside the store gets a binding from NewBinding, never a statement to send.
func setBaseStatement(base string) (string, []any) {
	return `SELECT set_config('app.base_id', ?, true)`, []any{base}
}

// Q is the handle a store method gets inside Do. It is a Querier whose scope
// is fixed; BaseArg is the value every Base statement binds to base_id.
type Q struct {
	Querier
	scope Scope
	pg    bool
}

// Base is the argument for a statement's base_id.
func (q *Q) Base() string { return string(q.scope.id) }

// Do runs fn in the scope. A write runs in one transaction under the SQLite
// write lock; on PostgreSQL every scoped call, read or write, is one
// transaction that begins by setting app.base_id for that transaction only,
// so a pooled connection carries nothing over. A SQLite read needs no
// transaction (the wall there is the predicate and the architecture test).
func (e *Env) Do(sc Scope, write bool, fn func(q *Q) error) error {
	if !sc.Valid() {
		return ErrNotFound
	}
	if e.PG {
		return e.doBound(context.Background(), sc, write, 0, fn)
	}
	if !write {
		return fn(&Q{Querier: e.DB, scope: sc})
	}
	defer e.lock()()
	tx, err := e.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(&Q{Querier: tx, scope: sc}); err != nil {
		return err
	}
	return tx.Commit()
}

// doBound is Do on PostgreSQL. The Organization is bound by the transaction's own first statement (BoundConn), so a read is
// one round trip and a write saves two. A read is a sequence of statements each in its own bound transaction; a write is one
// transaction bound once, at its start. timeoutMs, when above zero, bounds each statement and each wait for a lock.
func (e *Env) doBound(ctx context.Context, sc Scope, write bool, timeoutMs int64, fn func(q *Q) error) error {
	bc, ok := e.DB.(BoundConn)
	if !ok {
		return ErrNotBound
	}
	b := NewBinding(sc, timeoutMs)
	if !write {
		return fn(&Q{Querier: bc.Bound(ctx, b), scope: sc, pg: true})
	}
	tx, err := bc.BeginBound(ctx, b)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(&Q{Querier: tx, scope: sc, pg: true}); err != nil {
		return err
	}
	return tx.Commit()
}

// doGlobal runs fn on the tables that belong to no Base (the Bases
// themselves, accounts, the setup code).
func (e *Env) doGlobal(write bool, fn func(q Querier) error) error {
	if !write {
		return fn(e.DB)
	}
	defer e.lock()()
	tx, err := e.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

// Rebind turns ? placeholders into $1, $2 ... for PostgreSQL.
func Rebind(pg bool, q string) string {
	if strings.Contains(q, ArrayMarker) { // one JSON array bound as one value: see WhereIn
		if pg {
			q = strings.ReplaceAll(q, ArrayMarker, "(SELECT value FROM json_array_elements_text(?::json))")
		} else {
			q = strings.ReplaceAll(q, ArrayMarker, "(SELECT value FROM json_each(?))")
		}
	}
	if !pg || !strings.Contains(q, "?") {
		return q
	}
	var b strings.Builder
	n := 0
	for _, r := range q {
		if r == '?' {
			n++
			b.WriteString("$" + strconv.Itoa(n))
		} else {
			b.WriteRune(r)
		}
	}
	return b.String()
}

// Render fills in the few types that differ between the two databases.
func Render(pg bool, m string) string {
	if pg {
		return strings.NewReplacer(
			"{{ID}}", "BIGINT GENERATED BY DEFAULT AS IDENTITY PRIMARY KEY",
			"{{BIG}}", "BIGINT",
			"{{BYTES}}", "BYTEA",
			"{{RAND}}", "md5(random()::text || clock_timestamp()::text)",
			"{{INSTR}}", "strpos",
			"{{RLSOFF}}", "SET LOCAL row_security = off",
		).Replace(m)
	}
	return strings.NewReplacer(
		"{{ID}}", "INTEGER PRIMARY KEY AUTOINCREMENT",
		"{{BIG}}", "INTEGER",
		"{{BYTES}}", "BLOB",
		"{{RAND}}", "lower(hex(randomblob(16)))",
		"{{INSTR}}", "instr",
		"{{RLSOFF}}", "SELECT 1",
	).Replace(m)
}

// SQLConn adapts a *sql.DB to Conn, rebinding placeholders. The engine has
// its own adapter (with retry through a database failover); this one is for
// tests, the console commands and a second connection under another role.
type SQLConn struct {
	DB *sql.DB
	PG bool
}

type sqlRow struct{ *sql.Row }

func (c SQLConn) Exec(q string, a ...any) (sql.Result, error) {
	return c.DB.Exec(Rebind(c.PG, q), a...) //nolint:noctx // the store passes no context to statements yet
}
func (c SQLConn) Query(q string, a ...any) (*sql.Rows, error) {
	return c.DB.Query(Rebind(c.PG, q), a...) //nolint:noctx // as above
}
func (c SQLConn) QueryRow(q string, a ...any) Row {
	return sqlRow{c.DB.QueryRow(Rebind(c.PG, q), a...)} //nolint:noctx // as above
}
func (c SQLConn) Begin() (Tx, error) {
	tx, err := c.DB.Begin() //nolint:noctx // as above
	if err != nil {
		return nil, err
	}
	return sqlTx{tx, c.PG}, nil
}

type sqlTx struct {
	*sql.Tx
	pg bool
}

func (t sqlTx) Exec(q string, a ...any) (sql.Result, error) {
	return t.Tx.Exec(Rebind(t.pg, q), a...) //nolint:noctx // as above
}
func (t sqlTx) Query(q string, a ...any) (*sql.Rows, error) {
	return t.Tx.Query(Rebind(t.pg, q), a...) //nolint:noctx // as above
}
func (t sqlTx) QueryRow(q string, a ...any) Row {
	return sqlRow{t.Tx.QueryRow(Rebind(t.pg, q), a...)} //nolint:noctx // as above
}

func isNoRows(err error) bool { return errors.Is(err, sql.ErrNoRows) }

// DoCtx is Do for a call that has a bound (the commit point of a push): the transaction begins with the context, so
// that it is rolled back and its statements cut off when the context ends; on PostgreSQL its first statement also sets
// statement_timeout and lock_timeout to what is left of the context's deadline, because a statement that waits for a
// row lock or on a half-dead connection is not interrupted by the context alone; on SQLite the wait for the process's
// writer honours the context. What the call changed is kept only if the transaction committed before the bound, and an
// expired bound is ErrTimedOut.
func (e *Env) DoCtx(ctx context.Context, sc Scope, write bool, fn func(q *Q) error) error {
	if !sc.Valid() {
		return ErrNotFound
	}
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("%w: %v", ErrTimedOut, err)
	}
	out := func(err error) error {
		if err == nil {
			return nil
		}
		if ctx.Err() != nil || timeoutCode(err) {
			return fmt.Errorf("%w: %v", ErrTimedOut, err)
		}
		return err
	}
	if e.PG {
		return e.doCtxBound(ctx, sc, write, out, fn)
	}
	if write {
		switch {
		case e.WriteLockCtx != nil:
			unlock, err := e.WriteLockCtx(ctx)
			if err != nil {
				return out(err)
			}
			defer unlock()
		default:
			defer e.lock()()
		}
	}
	var tx Tx
	var err error
	if cc, ok := e.DB.(CtxConn); ok {
		tx, err = cc.BeginCtx(ctx)
	} else {
		tx, err = e.DB.Begin()
	}
	if err != nil {
		return out(err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(&Q{Querier: tx, scope: sc}); err != nil {
		return out(err)
	}
	return commitCtx(ctx, tx)
}

// doCtxBound is DoCtx on PostgreSQL: the Organization and the bound's timeouts are set by the transaction's first statement
// (see doBound), and what is left of the context's deadline bounds every statement and every wait for a lock.
func (e *Env) doCtxBound(ctx context.Context, sc Scope, write bool, out func(error) error, fn func(q *Q) error) error {
	bc, ok := e.DB.(BoundConn)
	if !ok {
		return ErrNotBound
	}
	var ms int64
	if dl, ok := ctx.Deadline(); ok {
		ms = max(time.Until(dl).Milliseconds(), 1)
	}
	b := NewBinding(sc, ms)
	if !write {
		return out(fn(&Q{Querier: bc.Bound(ctx, b), scope: sc, pg: true}))
	}
	tx, err := bc.BeginBound(ctx, b)
	if err != nil {
		return out(err)
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(&Q{Querier: tx, scope: sc, pg: true}); err != nil {
		return out(err)
	}
	return commitCtx(ctx, tx)
}

// commitCtx commits a transaction of a call that has a bound.
func commitCtx(ctx context.Context, tx Tx) error {
	// An error from the commit is not a timeout of a call that kept nothing: unless the transaction was already rolled
	// back (the context ended before the commit was sent, database/sql says so with ErrTxDone), the server may have
	// committed.
	if err := tx.Commit(); err != nil {
		switch {
		case errors.Is(err, sql.ErrTxDone):
			return fmt.Errorf("%w: %v", ErrTimedOut, err)
		case errors.Is(err, ErrOutcomeUnknown):
			return err
		case ctx.Err() != nil:
			return &outcomeUnknown{err}
		}
		return err
	}
	return nil
}
