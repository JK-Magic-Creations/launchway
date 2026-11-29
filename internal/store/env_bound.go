package store

import (
	"context"
	"database/sql"
	"errors"
	"strconv"

	"github.com/jk-magic-creations/launchway/internal/store/pgpipe"
)

// ErrNotBound says a PostgreSQL connection cannot carry an Organization to the database with the statement. A call on such a
// connection is refused, never run without its scope: with row-level security on it would see no rows, and with it off, all.
var ErrNotBound = errors.New("this PostgreSQL connection cannot bind a transaction to an Organization (it was not opened with internal/store/pgpipe)")

// Binding is what makes a PostgreSQL transaction act for one Organization: the statement that sets app.base_id for that
// transaction only (and, for a call with a bound, the statement and lock timeouts), and the Organization it is for. It always
// travels WITH the transaction's first statement (internal/store/pgpipe), never as a call of its own and never for the session.
//
// Its fields are unexported on purpose: code outside the store cannot build a Binding that sends a statement of its own. The
// only ways to get one are NewBinding (an Organization and a timeout, and the statement is made here) and the zero value, which
// binds no Organization (every row of a table behind the wall is invisible to it).
type Binding struct {
	scope Scope
	query string // the statement, with ? placeholders
	args  []any
}

// Scope is the Organization the Binding is for.
func (b Binding) Scope() Scope { return b.scope }

// setup is the statement and arguments to send with the transaction's first statement: the zero Binding sends the one that
// binds no Organization.
func (b Binding) setup() (string, []any) {
	if b.query == "" {
		return setBaseStatement("")
	}
	return b.query, b.args
}

// NewBinding is the Binding of an Organization; a timeoutMs above zero also bounds each statement and each wait for a lock.
func NewBinding(sc Scope, timeoutMs int64) Binding {
	if timeoutMs > 0 {
		ms := strconv.FormatInt(timeoutMs, 10)
		return Binding{scope: sc, query: `SELECT set_config('app.base_id', ?, true), set_config('statement_timeout', ?, true), set_config('lock_timeout', ?, true)`,
			args: []any{string(sc.id), ms, ms}}
	}
	q, a := setBaseStatement(string(sc.id))
	return Binding{scope: sc, query: q, args: a}
}

// NewBindingForID is the Binding of the Organization an identifier names, for the jobs that go over every Organization by the
// identifiers the registry lists (the sealing of columns, the rewrapping of keys) and have no Scope to hand. It carries no
// Scope (BoundScope of a transaction begun with it is the zero Scope), and builds the same statement as NewBinding.
func NewBindingForID(id string) Binding {
	q, a := setBaseStatement(id)
	return Binding{query: q, args: a}
}

// BoundTx is a transaction begun already bound to an Organization.
type BoundTx interface {
	Tx
	// BoundScope is the Organization it was begun for.
	BoundScope() Scope
}

// BoundConn is a Conn on PostgreSQL that sends the Binding with the first statement of a transaction: one round trip where
// BEGIN, the setting, the statement and COMMIT were four.
type BoundConn interface {
	// Bound is a Querier whose every statement is one complete transaction, bound by b (BEGIN, the setting, the statement
	// and COMMIT sent as one batch). It is for reads: each statement sees what is committed when it runs, which is all that
	// several statements of a read transaction saw under READ COMMITTED. It refuses Exec.
	Bound(ctx context.Context, b Binding) Querier
	// BeginBound begins a transaction bound by b: BEGIN and the setting are sent with its first statement.
	BeginBound(ctx context.Context, b Binding) (BoundTx, error)
}

// ErrReadWrites says a statement that writes was given to a bound read.
var ErrReadWrites = errors.New("a read-only call tried to write")

// pipeQuerier is the one-statement transactions of a pool opened with internal/store/pgpipe.
type pipeQuerier struct {
	db  *sql.DB
	ctx context.Context
	b   Binding
}

func (p pipeQuerier) with() context.Context                 { return WithBinding(p.ctx, p.b) }
func (pipeQuerier) Exec(string, ...any) (sql.Result, error) { return nil, ErrReadWrites }
func (p pipeQuerier) Query(q string, a ...any) (*sql.Rows, error) {
	return p.db.QueryContext(p.with(), Rebind(true, q), a...)
}
func (p pipeQuerier) QueryRow(q string, a ...any) Row {
	return sqlRow{p.db.QueryRowContext(p.with(), Rebind(true, q), a...)}
}

// Bound and BeginBound make SQLConn on PostgreSQL a BoundConn when its pool is a pgpipe pool.
func (c SQLConn) Bound(ctx context.Context, b Binding) Querier {
	if !c.PG || !pgpipe.IsPipelined(c.DB) {
		return refusing{}
	}
	return pipeQuerier{db: c.DB, ctx: ctx, b: b}
}

func (c SQLConn) BeginBound(ctx context.Context, b Binding) (BoundTx, error) {
	if !c.PG || !pgpipe.IsPipelined(c.DB) {
		return nil, ErrNotBound
	}
	tx, err := c.DB.BeginTx(WithBinding(ctx, b), nil)
	if err != nil {
		return nil, err
	}
	return sqlBoundTx{sqlTx{tx, true}, b.scope}, nil
}

type sqlBoundTx struct {
	sqlTx
	sc Scope
}

func (t sqlBoundTx) BoundScope() Scope { return t.sc }

type refusing struct{}

func (refusing) Exec(string, ...any) (sql.Result, error) { return nil, ErrNotBound }
func (refusing) Query(string, ...any) (*sql.Rows, error) { return nil, ErrNotBound }
func (refusing) QueryRow(string, ...any) Row             { return errRow{ErrNotBound} }

type errRow struct{ err error }

func (r errRow) Scan(...any) error { return r.err }

// The database/sql types a Querier speaks, named here so a caller that implements or wraps one need not import database/sql
// (only the store does, docs/development/the-wall.md).
type (
	SQLRows   = sql.Rows
	SQLRow    = sql.Row
	SQLResult = sql.Result
)

// WithBinding says that the transaction a call on a pool opened with OpenPool runs in, or begins, opens with b: its
// Organization travels with its first statement. It is the one way code outside the store makes a binding travel, so such
// code cannot build any other setting.
func WithBinding(ctx context.Context, b Binding) context.Context {
	q, a := b.setup()
	return pgpipe.WithSetup(ctx, pgpipe.Setup{Query: Rebind(true, q), Args: a})
}

// OpenPool opens a PostgreSQL pool that honours WithBinding.
func OpenPool(dsn string) (*sql.DB, error) { return pgpipe.Open(dsn) }

// IsPipelined reports whether db honours WithBinding. A pool of another driver would ignore the binding and run its
// statements unbound, so a caller that depends on it checks this and refuses.
func IsPipelined(db *sql.DB) bool { return pgpipe.IsPipelined(db) }

// Refusing is a Querier that refuses every statement with ErrNotBound, for a caller that was asked for a bound read on a pool
// that cannot carry the binding.
func Refusing() Querier { return refusing{} }
