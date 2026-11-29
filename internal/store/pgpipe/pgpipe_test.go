package pgpipe

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// wire counts the round trips a connection makes: a write that follows a read starts a new exchange. It is the measure of
// what the driver saves, taken from the network and not from the driver's own idea of what it sent.
type wire struct {
	mu     sync.Mutex
	trips  int
	lastRd bool
}

func (w *wire) wrap(c net.Conn) net.Conn { return &wireConn{Conn: c, w: w} }
func (w *wire) reset()                   { w.mu.Lock(); w.trips = 0; w.lastRd = true; w.mu.Unlock() }
func (w *wire) count() int               { w.mu.Lock(); defer w.mu.Unlock(); return w.trips }

type wireConn struct {
	net.Conn
	w *wire
}

func (c *wireConn) Write(b []byte) (int, error) {
	c.w.mu.Lock()
	if c.w.lastRd {
		c.w.trips++
	}
	c.w.lastRd = false
	c.w.mu.Unlock()
	return c.Conn.Write(b)
}
func (c *wireConn) Read(b []byte) (int, error) {
	c.w.mu.Lock()
	c.w.lastRd = true
	c.w.mu.Unlock()
	return c.Conn.Read(b)
}

var setBase = Setup{Query: `SELECT set_config('app.base_id', $1, true)`, Args: []any{"bs_a"}}

func open(t *testing.T) (*sql.DB, *wire) {
	t.Helper()
	if !testdb.Postgres() {
		t.Skip("PostgreSQL only")
	}
	w := &wire{}
	db, err := OpenWithDial(testdb.New(t), w.wrap)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1) // one connection: what one call leaves on it is what the next one meets
	t.Cleanup(func() { db.Close() })
	if _, err := db.Exec(`CREATE TABLE t (id BIGINT PRIMARY KEY, v TEXT)`); err != nil {
		t.Fatal(err)
	}
	return db, w
}

func current(t *testing.T, db *sql.DB) (string, bool) {
	t.Helper()
	var v string
	if err := db.QueryRow(`SELECT coalesce(current_setting('app.base_id', true), '')`).Scan(&v); err != nil {
		t.Fatal(err)
	}
	var inTx bool
	if err := db.QueryRow(`SELECT now() <> statement_timestamp()`).Scan(&inTx); err != nil {
		t.Fatal(err)
	}
	return v, inTx
}

// The wire is counted: a plain read of one statement is one exchange, a transaction the plain way is four, and the one-shot
// read is one.
func TestOneShotReadIsOneRoundTrip(t *testing.T) {
	db, w := open(t)
	ctx := WithSetup(context.Background(), setBase)
	probe := `SELECT current_setting('app.base_id', true), 7::bigint`
	read := func(ctx context.Context) (string, int64) {
		var s string
		var n int64
		if err := db.QueryRowContext(ctx, probe).Scan(&s, &n); err != nil {
			t.Fatal(err)
		}
		return s, n
	}
	read(ctx) // the first use prepares the statements on the connection: one more exchange, once
	w.reset()
	if s, n := read(ctx); s != "bs_a" || n != 7 {
		t.Fatalf("the statement saw %q, %d: the setting must be in force for it", s, n)
	}
	if got := w.count(); got != 1 {
		t.Errorf("a scoped one-statement read costs %d round trips, want 1", got)
	}
	// What the same read costs the plain way, to show the counter counts: BEGIN, the setting, the statement, COMMIT.
	tx, _ := db.Begin()
	_, _ = tx.Exec(`SELECT 1`)
	_ = tx.Commit()
	w.reset()
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`SELECT set_config('app.base_id', $1, true)`, "bs_a"); err != nil {
		t.Fatal(err)
	}
	var s string
	var n int64
	if err := tx.QueryRow(probe).Scan(&s, &n); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	if got := w.count(); got != 4 {
		t.Errorf("the plain way costs %d round trips, want 4 (the counter's check)", got)
	}
	// And it left nothing on the pooled connection.
	if v, _ := current(t, db); v != "" {
		t.Errorf("app.base_id is %q on the connection after the call: the setting leaked past its transaction", v)
	}
}

// A transaction of several statements: BEGIN and the setting travel with the first; an empty one costs nothing.
func TestBeginTxOpensWithItsFirstStatement(t *testing.T) {
	db, w := open(t)
	ctx := WithSetup(context.Background(), setBase)
	run := func() {
		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			t.Fatal(err)
		}
		defer tx.Rollback()
		var s string
		if err := tx.QueryRow(`SELECT current_setting('app.base_id', true)`).Scan(&s); err != nil || s != "bs_a" {
			t.Fatalf("first statement saw %q, %v", s, err)
		}
		if _, err := tx.Exec(`INSERT INTO t VALUES (1, current_setting('app.base_id', true))`); err != nil {
			t.Fatal(err)
		}
		if err := tx.Commit(); err != nil {
			t.Fatal(err)
		}
		if _, err := db.Exec(`DELETE FROM t`); err != nil {
			t.Fatal(err)
		}
	}
	run()
	w.reset()
	tx, _ := db.BeginTx(ctx, nil)
	_ = tx.QueryRow(`SELECT current_setting('app.base_id', true)`).Scan(new(string))
	_, _ = tx.Exec(`INSERT INTO t VALUES (2, 'x')`)
	_ = tx.Commit()
	if got := w.count(); got != 3 {
		t.Errorf("two statements and a commit cost %d round trips, want 3 (the first carries BEGIN and the setting)", got)
	}
	w.reset()
	tx, _ = db.BeginTx(ctx, nil)
	_ = tx.Commit()
	tx, _ = db.BeginTx(ctx, nil)
	_ = tx.Rollback()
	if got := w.count(); got != 0 {
		t.Errorf("a transaction that ran nothing cost %d round trips, want 0", got)
	}
	if v, _ := current(t, db); v != "" {
		t.Errorf("app.base_id is %q after the transactions ended", v)
	}
}

// The values a one-shot read gives are the values the plain path gives, for every kind of column the schema holds.
func TestOneShotValuesAreThePlainPathsValues(t *testing.T) {
	db, _ := open(t)
	q := `SELECT 'text'::text, 42::bigint, 7::int, 3::smallint, true, false, '\x0102'::bytea, 1.5::float4, 2.25::float8, ` +
		`'{"a":1}'::jsonb, '{"b":2}'::json, '2026-01-02 03:04:05.123456+00'::timestamptz, '2026-01-02 03:04:05.5'::timestamp, '2026-01-02'::date, sum(x)::numeric, NULL::text, NULL::bigint, ` +
		`'a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11'::uuid FROM generate_series(1,3) x`
	scan := func(r *sql.Row) []any {
		out := make([]any, 18)
		ptrs := make([]any, 18)
		for i := range out {
			ptrs[i] = &out[i]
		}
		if err := r.Scan(ptrs...); err != nil {
			t.Fatal(err)
		}
		return out
	}
	plain := scan(db.QueryRow(q))
	shot := scan(db.QueryRowContext(WithSetup(context.Background(), setBase), q))
	for i := range plain {
		if p, s := fmtAny(plain[i]), fmtAny(shot[i]); p != s {
			t.Errorf("column %d: plain %s, one-shot %s", i, p, s)
		}
	}
	// A statement that returns many rows, none, and the number a write changed.
	rows, err := db.QueryContext(WithSetup(context.Background(), setBase), `SELECT x FROM generate_series(1,1000) x`)
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for rows.Next() {
		n++
	}
	rows.Close()
	if n != 1000 {
		t.Errorf("%d rows, want 1000", n)
	}
	res, err := db.ExecContext(WithSetup(context.Background(), setBase), `INSERT INTO t SELECT x, 'v' FROM generate_series(1,5) x`)
	if err != nil {
		t.Fatal(err)
	}
	if c, _ := res.RowsAffected(); c != 5 {
		t.Errorf("rows affected %d, want 5", c)
	}
}

func fmtAny(v any) string {
	switch x := v.(type) {
	case time.Time:
		return "time:" + x.UTC().Format(time.RFC3339Nano)
	case []byte:
		return "bytes:" + string(x)
	}
	return fmt.Sprintf("%T:%v", v, v)
}

// A failed statement leaves the connection idle and the setting gone, whichever way it failed; a failed write kept nothing.
func TestAFailedOneShotLeavesNothingBehind(t *testing.T) {
	db, _ := open(t)
	ctx := WithSetup(context.Background(), setBase)
	if _, err := db.ExecContext(ctx, `INSERT INTO t VALUES (1, 'a'), (1, 'b')`); err == nil {
		t.Fatal("a duplicate key was accepted")
	} else {
		var pg *pgconn.PgError
		if !errors.As(err, &pg) || pg.Code != "23505" {
			t.Fatalf("the error is not the server's: %v", err)
		}
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM t`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the failed write kept %d rows (%v)", n, err)
	}
	if _, err := db.QueryContext(ctx, `SELECT 1/0`); err == nil {
		t.Fatal("division by zero was accepted")
	}
	if v, _ := current(t, db); v != "" {
		t.Errorf("app.base_id is %q on the connection after a failed call", v)
	}
	// An error inside a transaction: it stays aborted, as PostgreSQL has it, until the caller ends it; nothing runs bare.
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`INSERT INTO t VALUES (2, 'a')`); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`SELECT 1/0`); err == nil {
		t.Fatal("division by zero was accepted")
	}
	if _, err := tx.Exec(`INSERT INTO t VALUES (3, 'b')`); err == nil {
		t.Fatal("a statement ran in an aborted transaction")
	}
	_ = tx.Rollback()
	if err := db.QueryRow(`SELECT count(*) FROM t`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the aborted transaction kept %d rows (%v)", n, err)
	}
	// A first statement that fails: the transaction is aborted, and a later statement does not run on the bare connection.
	tx, err = db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(`SELECT 1/0`); err == nil {
		t.Fatal("division by zero was accepted")
	}
	if _, err := tx.Exec(`INSERT INTO t VALUES (4, 'c')`); err == nil {
		t.Fatal("a statement after a failed first statement ran")
	}
	_ = tx.Rollback()
	if err := db.QueryRow(`SELECT count(*) FROM t`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("%d rows kept (%v)", n, err)
	}
}

// A timeout set by the Setup, a context that ends, and a connection that is cut, mid-batch: the error comes back, the
// write is not kept (it never reached COMMIT), and the pool serves the next call on a connection that is idle.
func TestADeadlineMidBatchChangesNothing(t *testing.T) {
	db, _ := open(t)
	slow := `INSERT INTO t SELECT 1, 'x' WHERE (SELECT pg_sleep(3)) IS NOT NULL`
	s := Setup{Query: `SELECT set_config('app.base_id', $1, true), set_config('statement_timeout', $2, true)`, Args: []any{"bs_a", "200"}}
	_, err := db.ExecContext(WithSetup(context.Background(), s), slow)
	var pg *pgconn.PgError
	if !errors.As(err, &pg) || pg.Code != "57014" {
		t.Fatalf("a statement over its timeout: %v, want the server's 57014", err)
	}
	var n int
	if err := db.QueryRow(`SELECT count(*) FROM t`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("the cancelled statement kept %d rows (%v)", n, err)
	}
	// The context ending cuts the exchange; the connection is dropped, the pool opens another.
	ctx, cancel := context.WithTimeout(WithSetup(context.Background(), setBase), 200*time.Millisecond)
	defer cancel()
	if _, err := db.ExecContext(ctx, slow); err == nil {
		t.Fatal("an ended context was not noticed")
	}
	time.Sleep(100 * time.Millisecond)
	if err := db.QueryRow(`SELECT count(*) FROM t`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("after the context ended there are %d rows (%v)", n, err)
	}
	if v, _ := current(t, db); v != "" {
		t.Errorf("app.base_id is %q after the context ended", v)
	}
	// A context already ended sends nothing at all.
	dead, stop := context.WithCancel(WithSetup(context.Background(), setBase))
	stop()
	if _, err := db.ExecContext(dead, `INSERT INTO t VALUES (9, 'z')`); err == nil {
		t.Fatal("a call with an ended context ran")
	}
	if err := db.QueryRow(`SELECT count(*) FROM t`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("a call with an ended context kept %d rows (%v)", n, err)
	}
}

// A pool of the plain driver ignores a Setup, so the callers that depend on one can tell.
func TestIsPipelined(t *testing.T) {
	if !testdb.Postgres() {
		t.Skip("PostgreSQL only")
	}
	db, err := Open(testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if !IsPipelined(db) {
		t.Error("a pool opened here is not pipelined")
	}
	plain, err := sql.Open("pgx", testdb.New(t))
	if err != nil {
		t.Fatal(err)
	}
	defer plain.Close()
	if IsPipelined(plain) {
		t.Error("a pool of pgx's own driver is reported as pipelined")
	}
}

// A statement that carries a Setup of its own inside an open transaction is refused, whether or not the transaction's first
// statement has gone: it would run under the first Setup, not its own.
func TestASetupInsideAnOpenTransactionIsRefused(t *testing.T) {
	db, _ := open(t)
	ctx := WithSetup(context.Background(), setBase)
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	other := WithSetup(context.Background(), Setup{Query: `SELECT set_config('app.base_id', $1, true)`, Args: []any{"bs_b"}})
	// Pending: nothing has run yet.
	if err := tx.QueryRowContext(other, `SELECT 1`).Scan(new(int)); err == nil {
		t.Fatal("a Setup on the first statement of a transaction that has its own ran")
	}
	var s string
	if err := tx.QueryRow(`SELECT current_setting('app.base_id', true)`).Scan(&s); err != nil || s != "bs_a" {
		t.Fatalf("first statement saw %q, %v", s, err)
	}
	// Opened: the first statement has gone.
	if _, err := tx.ExecContext(other, `SELECT 1`); !errors.Is(err, errNoSetupHere) {
		t.Fatalf("a Setup on a later statement: %v", err)
	}
	if err := tx.QueryRowContext(other, `SELECT current_setting('app.base_id', true)`).Scan(&s); err == nil {
		t.Fatalf("a Setup on a later statement ran, seeing %q", s)
	}
}

// A result larger than the ceiling is an error, not an unbounded buffer.
func TestAResultOverTheCeilingIsRefused(t *testing.T) {
	db, _ := open(t)
	rows, was := MaxBufferedRows, MaxBufferedBytes
	defer func() { MaxBufferedRows, MaxBufferedBytes = rows, was }()
	ctx := WithSetup(context.Background(), setBase)
	MaxBufferedRows = 10
	if _, err := db.QueryContext(ctx, `SELECT generate_series(1, 11)`); !errors.Is(err, ErrResultTooLarge) {
		t.Fatalf("eleven rows over a ceiling of ten: %v", err)
	}
	r, err := db.QueryContext(ctx, `SELECT generate_series(1, 10)`)
	if err != nil {
		t.Fatalf("ten rows over a ceiling of ten: %v", err)
	}
	r.Close()
	MaxBufferedRows, MaxBufferedBytes = rows, 100
	if _, err := db.QueryContext(ctx, `SELECT repeat('x', 200)`); !errors.Is(err, ErrResultTooLarge) {
		t.Fatalf("200 bytes over a ceiling of 100: %v", err)
	}
	// The connection is usable afterwards.
	MaxBufferedBytes = was
	var n int
	if err := db.QueryRowContext(ctx, `SELECT 1`).Scan(&n); err != nil || n != 1 {
		t.Fatalf("after a refused result: %v", err)
	}
}

// The ceiling is a real bound, not a backstop: a read of more than this many rows or bytes in one call is a missing LIMIT.
func TestTheCeilingIsARealBound(t *testing.T) {
	if MaxBufferedRows > 50_000 || MaxBufferedBytes > 16<<20 {
		t.Fatalf("a bound read may hold %d rows and %d bytes; that is too generous for one call (50,000 rows, 16 MiB)", MaxBufferedRows, MaxBufferedBytes)
	}
}

// The refusal names the statement, so the read that lacks a LIMIT can be found.
func TestAnOversizeResultNamesTheStatement(t *testing.T) {
	db, _ := open(t)
	rows := MaxBufferedRows
	defer func() { MaxBufferedRows = rows }()
	MaxBufferedRows = 3
	ctx := WithSetup(context.Background(), setBase)
	_, err := db.QueryContext(ctx, "SELECT generate_series(1, 11)\n   AS   n  -- the roster of runners")
	if !errors.Is(err, ErrResultTooLarge) || !strings.Contains(err.Error(), "SELECT generate_series(1, 11) AS n") {
		t.Fatalf("the error does not name the statement: %v", err)
	}
}
