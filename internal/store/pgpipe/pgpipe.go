// Package pgpipe is a PostgreSQL driver for database/sql that sends a transaction's opening with its first statement.
//
// Row-level security reads a setting that is local to a transaction (app.base_id, the Organization). Sent the plain way, one
// scoped read costs four round trips: BEGIN, the setting, the statement, COMMIT. This driver wraps pgx's own and, when the
// context of a call carries a Setup (WithSetup), pipelines them: one network exchange carries BEGIN, the setting and the
// statement (and, for a statement that is a whole transaction by itself, COMMIT).
//
// Two shapes, and nothing else:
//
//   - One statement, one transaction: db.QueryContext or ExecContext with a Setup in the context sends
//     BEGIN; setup; statement; COMMIT as one batch. The rows (if any) are read in full, and the transaction is known to be
//     committed or rolled back before the call returns.
//   - A transaction of several statements: db.BeginTx with a Setup in the context sends nothing yet. The first statement of
//     the transaction goes out as BEGIN; setup; statement, and the rest, and the COMMIT or ROLLBACK, are ordinary exchanges. A
//     transaction that never runs a statement never touches the network.
//
// The setting is whatever the Setup's statement makes it: the caller passes `SELECT set_config('app.base_id', ?, true)` and
// the setting lives and dies with the transaction. This package knows no SQL beyond BEGIN, COMMIT and ROLLBACK, and
// never sets anything for the session. A call without a Setup goes straight to pgx's driver, unchanged.
//
// Failure: an error from the server leaves nothing behind, because a one-statement transaction that failed is rolled back
// before the call returns, and a connection that cannot be rolled back is closed, never returned to the pool in a
// transaction (database/sql's ResetSession refuses a connection that is not idle). A connection lost or a context ended
// after the batch was sent leaves the outcome of the COMMIT unknown, exactly as it is for a COMMIT sent on its own; the
// error is the driver's own, so the caller's classification of it is unchanged.
//
// The conversion of result columns to database/sql values (rowValue) follows pgx's stdlib package (MIT licence,
// Copyright (c) 2013-2021 Jack Christensen) so that a value read here is the value that package would have returned.
package pgpipe

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"errors"
	"fmt"
	"io"
	"net"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/stdlib"
)

// DriverName is the name the driver is registered under.
const DriverName = "pgpipe"

func init() { sql.Register(DriverName, Driver{}) }

// Setup is the statement that opens a transaction's scope (the caller's SQL, with its arguments).
type Setup struct {
	Query string
	Args  []any
}

type setupKey struct{}

// WithSetup says that the transaction a call runs in, or begins, opens with the setup.
func WithSetup(ctx context.Context, s Setup) context.Context {
	return context.WithValue(ctx, setupKey{}, s)
}

func setupFrom(ctx context.Context) (Setup, bool) {
	s, ok := ctx.Value(setupKey{}).(Setup)
	return s, ok
}

// IsPipelined reports whether db was opened with this driver, so that a Setup in a context is honoured. A pool of another
// driver would ignore it and run the statement with no scope: callers that depend on the Setup check this and refuse.
func IsPipelined(db *sql.DB) bool {
	_, ok := db.Driver().(Driver)
	return ok
}

// Open opens a PostgreSQL pool.
func Open(dsn string) (*sql.DB, error) { return sql.Open(DriverName, dsn) }

// OpenWithDial is Open with every network connection passed through wrap (a test counts round trips there).
func OpenWithDial(dsn string, wrap func(net.Conn) net.Conn) (*sql.DB, error) {
	c, err := NewConnector(dsn, wrap)
	if err != nil {
		return nil, err
	}
	return sql.OpenDB(c), nil
}

// NewConnector is the connector of a pool like OpenWithDial's, for a caller that wraps the connections it makes.
func NewConnector(dsn string, wrap func(net.Conn) net.Conn) (driver.Connector, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, err
	}
	d := &net.Dialer{KeepAlive: 5 * time.Minute}
	cfg.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := d.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return wrap(c), nil
	}
	return connector{inner: stdlib.GetConnector(*cfg)}, nil
}

// Driver is the database/sql driver.
type Driver struct{}

func (Driver) Open(name string) (driver.Conn, error) {
	c, err := stdlib.GetDefaultDriver().Open(name)
	if err != nil {
		return nil, err
	}
	return wrapConn(c)
}

func (Driver) OpenConnector(name string) (driver.Connector, error) {
	inner, err := stdlib.GetDefaultDriver().(driver.DriverContext).OpenConnector(name)
	if err != nil {
		return nil, err
	}
	return connector{inner: inner}, nil
}

type connector struct{ inner driver.Connector }

func (c connector) Connect(ctx context.Context) (driver.Conn, error) {
	dc, err := c.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	return wrapConn(dc)
}
func (c connector) Driver() driver.Driver { return Driver{} }

func wrapConn(dc driver.Conn) (driver.Conn, error) {
	sc, ok := dc.(*stdlib.Conn)
	if !ok {
		_ = dc.Close()
		return nil, fmt.Errorf("pgpipe: unexpected connection type %T", dc)
	}
	return &conn{std: sc}, nil
}

// errNoSetupHere says a call that carries a Setup was made where one cannot be honoured (inside a transaction that has its
// own, or a statement prepared on the connection). It is refused rather than run with no scope.
var errNoSetupHere = errors.New("pgpipe: a statement with a Setup cannot run inside a transaction")

type conn struct {
	std *stdlib.Conn
	tx  *lazyTx // the open transaction begun with a Setup, if any
}

func (c *conn) pgx() *pgx.Conn { return c.std.Conn() }

func (c *conn) Prepare(q string) (driver.Stmt, error) {
	return c.PrepareContext(context.Background(), q)
}

func (c *conn) PrepareContext(ctx context.Context, q string) (driver.Stmt, error) {
	if c.tx != nil {
		// A statement prepared on this connection would run outside the batch: the transaction is opened first.
		if err := c.tx.open(ctx); err != nil {
			return nil, err
		}
	}
	return c.std.PrepareContext(ctx, q)
}

func (c *conn) Close() error                                { return c.std.Close() }
func (c *conn) Ping(ctx context.Context) error              { return c.std.Ping(ctx) }
func (c *conn) CheckNamedValue(nv *driver.NamedValue) error { return c.std.CheckNamedValue(nv) }
func (c *conn) ResetSession(ctx context.Context) error {
	if c.tx != nil { // database/sql ends every transaction before it reuses a connection; one left over is not reusable
		c.tx = nil
		return driver.ErrBadConn
	}
	return c.std.ResetSession(ctx)
}

func (c *conn) Begin() (driver.Tx, error) { return c.BeginTx(context.Background(), driver.TxOptions{}) }

func (c *conn) BeginTx(ctx context.Context, opts driver.TxOptions) (driver.Tx, error) {
	s, ok := setupFrom(ctx)
	if !ok {
		return c.std.BeginTx(ctx, opts)
	}
	if opts.Isolation != 0 || opts.ReadOnly {
		return nil, errors.New("pgpipe: a transaction with a Setup takes no isolation level or read-only option")
	}
	if c.pgx().IsClosed() {
		return nil, driver.ErrBadConn
	}
	if c.tx != nil {
		return nil, errors.New("pgpipe: a transaction is already open on this connection")
	}
	c.tx = &lazyTx{c: c, ctx: ctx, setup: s, pending: true}
	return c.tx, nil
}

func (c *conn) ExecContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Result, error) {
	if c.tx != nil {
		if _, has := setupFrom(ctx); has {
			return nil, errNoSetupHere
		}
		if c.tx.pending || c.tx.failed != nil {
			tag, _, err := c.tx.first(ctx, q, args, false)
			if err != nil {
				return nil, err
			}
			return driver.RowsAffected(tag.RowsAffected()), nil
		}
		return c.std.ExecContext(ctx, q, args)
	}
	s, ok := setupFrom(ctx)
	if !ok {
		return c.std.ExecContext(ctx, q, args)
	}
	tag, _, err := c.oneShot(ctx, s, q, args, false)
	if err != nil {
		return nil, err
	}
	return driver.RowsAffected(tag.RowsAffected()), nil
}

func (c *conn) QueryContext(ctx context.Context, q string, args []driver.NamedValue) (driver.Rows, error) {
	if c.tx != nil {
		if _, has := setupFrom(ctx); has {
			return nil, errNoSetupHere
		}
		if c.tx.pending || c.tx.failed != nil {
			_, rows, err := c.tx.first(ctx, q, args, true)
			if err != nil {
				return nil, err
			}
			return rows, nil
		}
		return c.std.QueryContext(ctx, q, args)
	}
	s, ok := setupFrom(ctx)
	if !ok {
		return c.std.QueryContext(ctx, q, args)
	}
	_, rows, err := c.oneShot(ctx, s, q, args, true)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// oneShot runs BEGIN; setup; statement; COMMIT as one batch.
func (c *conn) oneShot(ctx context.Context, s Setup, q string, args []driver.NamedValue, wantRows bool) (pgconn.CommandTag, *bufRows, error) {
	tag, rows, err := c.send(ctx, []step{{"BEGIN", nil}, {s.Query, s.Args}}, q, args, wantRows, []step{{"COMMIT", nil}})
	if err != nil {
		// The statement failed, or the connection did: either the transaction is gone with the connection, or it is aborted and
		// is ended here, so that a connection that goes back to the pool is never in a transaction.
		c.rollbackOrClose(ctx)
		return tag, nil, err
	}
	return tag, rows, nil
}

type step struct {
	q    string
	args []any
}

// send sends pre, the statement and post as one batch and reads every result. It returns the first error; the caller decides
// what to do with a transaction the batch left open.
func (c *conn) send(ctx context.Context, pre []step, q string, args []driver.NamedValue, wantRows bool, post []step) (tag pgconn.CommandTag, rows *bufRows, err error) {
	pc := c.pgx()
	if pc.IsClosed() {
		return tag, nil, driver.ErrBadConn
	}
	b := &pgx.Batch{}
	for _, s := range pre {
		b.Queue(s.q, s.args...)
	}
	vals := make([]any, len(args))
	for i, a := range args {
		if a.Value != nil {
			vals[i] = a.Value
		}
	}
	b.Queue(q, vals...)
	for _, s := range post {
		b.Queue(s.q, s.args...)
	}
	br := pc.SendBatch(ctx, b)
	defer func() {
		if cerr := br.Close(); err == nil && cerr != nil {
			err = cerr
		}
		if err != nil {
			rows = nil
		}
	}()
	for range pre {
		if _, err = br.Exec(); err != nil {
			return tag, nil, err
		}
	}
	if wantRows {
		r, qerr := br.Query()
		if qerr != nil {
			return tag, nil, qerr
		}
		if rows, err = collect(pc.TypeMap(), r, q); err != nil {
			return tag, nil, err
		}
	} else if tag, err = br.Exec(); err != nil {
		return tag, nil, err
	}
	for _, s := range post {
		ct, perr := br.Exec()
		if perr != nil {
			return tag, nil, perr
		}
		if s.q == "COMMIT" && ct.String() == "ROLLBACK" {
			return tag, nil, pgx.ErrTxCommitRollback
		}
	}
	return tag, rows, nil
}

// rollbackOrClose ends a transaction a failed batch left open, or closes the connection when that cannot be done.
func (c *conn) rollbackOrClose(ctx context.Context) {
	pc := c.pgx()
	if pc.IsClosed() || pc.PgConn().TxStatus() == 'I' {
		return
	}
	rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
	defer cancel()
	if _, err := pc.Exec(rctx, "ROLLBACK"); err != nil {
		_ = pc.Close(rctx)
	}
}

// lazyTx is a transaction begun with a Setup: BEGIN and the setup wait for the first statement.
type lazyTx struct {
	c       *conn
	ctx     context.Context
	setup   Setup
	pending bool  // BEGIN and the setup have not been sent
	failed  error // the opening failed so that there is no transaction: nothing may run
	done    bool
}

// first runs the transaction's first statement together with its opening.
func (t *lazyTx) first(ctx context.Context, q string, args []driver.NamedValue, wantRows bool) (pgconn.CommandTag, *bufRows, error) {
	if t.failed != nil {
		return pgconn.CommandTag{}, nil, t.failed
	}
	t.pending = false
	tag, rows, err := t.c.send(ctx, []step{{"BEGIN", nil}, {t.setup.Query, t.setup.Args}}, q, args, wantRows, nil)
	if err != nil {
		// An error of the statement leaves the transaction aborted, as PostgreSQL does, and the caller ends it. When there is
		// no transaction (the connection is gone, or BEGIN did not run) nothing may continue on the bare connection.
		pc := t.c.pgx()
		if pc.IsClosed() || pc.PgConn().TxStatus() == 'I' {
			t.failed = err
		}
		return tag, nil, err
	}
	return tag, rows, nil
}

// open sends BEGIN and the setup alone (for a statement that cannot travel with them).
func (t *lazyTx) open(ctx context.Context) error {
	if !t.pending {
		return t.failed
	}
	t.pending = false
	pc := t.c.pgx()
	b := &pgx.Batch{}
	b.Queue("BEGIN")
	b.Queue(t.setup.Query, t.setup.Args...)
	br := pc.SendBatch(ctx, b)
	err := br.Close()
	if err != nil && (pc.IsClosed() || pc.PgConn().TxStatus() == 'I') {
		t.failed = err
	}
	return err
}

func (t *lazyTx) finish() { t.done = true; t.c.tx = nil }

func (t *lazyTx) Commit() error {
	if t.done {
		return sql.ErrTxDone
	}
	defer t.finish()
	if t.failed != nil {
		return t.failed
	}
	if t.pending {
		return nil // no statement ran: there was no transaction
	}
	pc := t.c.pgx()
	tag, err := pc.Exec(t.ctx, "COMMIT")
	if err != nil {
		if !pc.IsClosed() && pc.PgConn().TxStatus() != 'I' {
			_ = pc.Close(t.ctx)
		}
		return err
	}
	if tag.String() == "ROLLBACK" {
		return pgx.ErrTxCommitRollback
	}
	return nil
}

func (t *lazyTx) Rollback() error {
	if t.done {
		return sql.ErrTxDone
	}
	defer t.finish()
	if t.pending || t.failed != nil {
		return nil
	}
	pc := t.c.pgx()
	if pc.IsClosed() {
		return driver.ErrBadConn
	}
	if _, err := pc.Exec(t.ctx, "ROLLBACK"); err != nil {
		_ = pc.Close(t.ctx)
		return err
	}
	return nil
}

// bufRows is a result read in full.
type bufRows struct {
	cols []string
	rows [][]driver.Value
	at   int
}

func (r *bufRows) Columns() []string { return r.cols }
func (r *bufRows) Close() error      { return nil }
func (r *bufRows) Next(dest []driver.Value) error {
	if r.at >= len(r.rows) {
		return io.EOF
	}
	copy(dest, r.rows[r.at])
	r.rows[r.at] = nil
	r.at++
	return nil
}

// The most a result read in full may hold. A bound read is buffered where a plain one streams, so it is bounded: a statement
// that would return more fails with ErrResultTooLarge instead of filling the server's memory. The bound is per call, and many
// calls run at once, so it is a real limit and not a backstop: a read that comes near it is missing its LIMIT, and the fix is
// the LIMIT (the error names the statement), never a higher ceiling. They are variables so that a test can lower them.
var (
	MaxBufferedRows  = 50_000
	MaxBufferedBytes = 16 << 20
)

// ErrResultTooLarge says a statement returned more rows or bytes than MaxBufferedRows or MaxBufferedBytes allow. Read in
// pages (LIMIT) instead.
var ErrResultTooLarge = errors.New("pgpipe: the result is larger than a bound read may hold; read it in pages")

// tooLarge is ErrResultTooLarge naming the statement (its first 200 characters, on one line), so that the read that lacks a LIMIT
// can be found.
func tooLarge(query string) error {
	q := strings.Join(strings.Fields(query), " ")
	if len(q) > 200 {
		q = q[:200] + "..."
	}
	return fmt.Errorf("%w (more than %d rows or %d bytes in one call; add a LIMIT to: %s)", ErrResultTooLarge, MaxBufferedRows, MaxBufferedBytes, q)
}

func collect(m *pgtype.Map, r pgx.Rows, query string) (*bufRows, error) {
	defer r.Close()
	bytes := 0
	fds := r.FieldDescriptions()
	out := &bufRows{cols: make([]string, len(fds))}
	conv := make([]func([]byte) (driver.Value, error), len(fds))
	for i, fd := range fds {
		out.cols[i] = fd.Name
		conv[i] = rowValue(m, fd)
	}
	for r.Next() {
		raw := r.RawValues()
		if len(out.rows) >= MaxBufferedRows {
			return nil, tooLarge(query)
		}
		for _, v := range raw {
			bytes += len(v)
		}
		if bytes > MaxBufferedBytes {
			return nil, tooLarge(query)
		}
		row := make([]driver.Value, len(raw))
		for i, v := range raw {
			if v == nil {
				continue
			}
			x, err := conv[i](v)
			if err != nil {
				return nil, fmt.Errorf("convert field %d failed: %w", i, err)
			}
			row[i] = x
		}
		out.rows = append(out.rows, row)
	}
	return out, r.Err()
}

// scanTo returns the conversion of a column of oid into a T, and then into a database/sql value.
func scanTo[T any](m *pgtype.Map, fd pgconn.FieldDescription, conv func(T) (driver.Value, error)) func([]byte) (driver.Value, error) {
	var probe T
	plan := m.PlanScan(fd.DataTypeOID, fd.Format, &probe)
	return func(src []byte) (driver.Value, error) {
		if plan == nil {
			return nil, fmt.Errorf("cannot scan %s (OID %d) in format %d", fd.Name, fd.DataTypeOID, fd.Format)
		}
		var d T
		if err := plan.Scan(src, &d); err != nil {
			return nil, err
		}
		return conv(d)
	}
}

func same[T any](d T) (driver.Value, error) { return d, nil }

// rowValue is the database/sql value of a column, as pgx's stdlib package gives it.
func rowValue(m *pgtype.Map, fd pgconn.FieldDescription) func([]byte) (driver.Value, error) {
	switch fd.DataTypeOID {
	case pgtype.BoolOID:
		return scanTo(m, fd, func(d bool) (driver.Value, error) { return d, nil })
	case pgtype.ByteaOID, pgtype.JSONOID, pgtype.JSONBOID, pgtype.XMLOID:
		return scanTo(m, fd, func(d []byte) (driver.Value, error) { return d, nil })
	case pgtype.CIDOID, pgtype.OIDOID, pgtype.XIDOID:
		return scanTo(m, fd, func(d pgtype.Uint32) (driver.Value, error) { return d.Value() })
	case pgtype.DateOID:
		return scanTo(m, fd, func(d pgtype.Date) (driver.Value, error) { return d.Value() })
	case pgtype.Float4OID:
		return scanTo(m, fd, func(d float32) (driver.Value, error) { return float64(d), nil })
	case pgtype.Float8OID:
		return scanTo(m, fd, func(d float64) (driver.Value, error) { return d, nil })
	case pgtype.Int2OID:
		return scanTo(m, fd, func(d int16) (driver.Value, error) { return int64(d), nil })
	case pgtype.Int4OID:
		return scanTo(m, fd, func(d int32) (driver.Value, error) { return int64(d), nil })
	case pgtype.Int8OID:
		return scanTo(m, fd, func(d int64) (driver.Value, error) { return d, nil })
	case pgtype.TimestampOID:
		return scanTo(m, fd, func(d pgtype.Timestamp) (driver.Value, error) { return d.Value() })
	case pgtype.TimestamptzOID:
		return scanTo(m, fd, func(d pgtype.Timestamptz) (driver.Value, error) { return d.Value() })
	}
	return scanTo(m, fd, same[string])
}
