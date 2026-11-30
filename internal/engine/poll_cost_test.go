package engine

import (
	"context"
	"database/sql"
	"database/sql/driver"
	"fmt"
	"net"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store/pgpipe"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// A counting driver: every statement the engine sends (through database/sql, so every pool and transaction of it), and each
// BEGIN and each COMMIT or ROLLBACK that reaches the database.

type pollCounts struct {
	stmts, begins, ends atomic.Int64
	mu                  sync.Mutex
	seen                []string
	// wire is the number of network round trips (PostgreSQL), counted at the socket: a write that follows a read starts one.
	wire   atomic.Int64
	dials  atomic.Int64 // connections opened since reset: each costs the wire a handshake
	wireRd atomic.Bool
}

// wrapWire counts the exchanges a connection makes with the server.
func (c *pollCounts) wrapWire(nc net.Conn) net.Conn { return &wireConn{Conn: nc, n: c} }

type wireConn struct {
	net.Conn
	n *pollCounts
}

func (w *wireConn) Write(b []byte) (int, error) {
	if w.n.wireRd.Swap(false) {
		w.n.wire.Add(1)
	}
	return w.Conn.Write(b)
}
func (w *wireConn) Read(b []byte) (int, error) { w.n.wireRd.Store(true); return w.Conn.Read(b) }

func (c *pollCounts) note(q string) {
	c.stmts.Add(1)
	c.mu.Lock()
	c.seen = append(c.seen, strings.Join(strings.Fields(q), " "))
	c.mu.Unlock()
}

func (c *pollCounts) reset() {
	c.wire.Store(0)
	c.dials.Store(0)
	c.wireRd.Store(true)
	c.stmts.Store(0)
	c.begins.Store(0)
	c.ends.Store(0)
	c.mu.Lock()
	c.seen = nil
	c.mu.Unlock()
}

// trips is the round trips the database was sent: on PostgreSQL what the socket saw (BEGIN, the setting and the statement
// travel together; a statement the connection has not run before also costs a Parse, so a first call reads high), on SQLite what database/sql handed the driver (statements, begins and ends: there is no network).
func (c *pollCounts) trips(pg bool) int64 {
	if pg {
		return c.wire.Load()
	}
	return c.stmts.Load() + c.begins.Load() + c.ends.Load()
}

type cDriver struct {
	inner driver.Driver
	n     *pollCounts
}

// cConnector counts the connections it makes through the same wrapper.
type cConnector struct {
	inner driver.Connector
	n     *pollCounts
}

func (c cConnector) Connect(ctx context.Context) (driver.Conn, error) {
	cn, err := c.inner.Connect(ctx)
	if err != nil {
		return nil, err
	}
	c.n.dials.Add(1)
	return &cConn{cn, c.n}, nil
}

// Driver is the inner connector's own, not a wrapper: the pool is still the pipelined driver's (store.IsPipelined looks at it), and
// the connections are counted where the connector makes them.
func (c cConnector) Driver() driver.Driver { return c.inner.Driver() }

func (d cDriver) Open(name string) (driver.Conn, error) {
	c, err := d.inner.Open(name)
	if err != nil {
		return nil, err
	}
	return &cConn{c, d.n}, nil
}

type cConn struct {
	driver.Conn
	n *pollCounts
}

func (c *cConn) Prepare(q string) (driver.Stmt, error) {
	s, err := c.Conn.Prepare(q)
	if err != nil {
		return nil, err
	}
	return &cStmt{s, c.n, q}, nil
}
func (c *cConn) Begin() (driver.Tx, error) {
	return c.BeginTx(context.Background(), driver.TxOptions{})
}
func (c *cConn) BeginTx(ctx context.Context, o driver.TxOptions) (driver.Tx, error) {
	c.n.begins.Add(1)
	var tx driver.Tx
	var err error
	if b, ok := c.Conn.(driver.ConnBeginTx); ok {
		tx, err = b.BeginTx(ctx, o)
	} else {
		tx, err = c.Conn.Begin()
	}
	if err != nil {
		return nil, err
	}
	return &cTx{tx, c.n}, nil
}
func (c *cConn) ExecContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Result, error) {
	e, ok := c.Conn.(driver.ExecerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	c.n.note(q)
	return e.ExecContext(ctx, q, a)
}
func (c *cConn) QueryContext(ctx context.Context, q string, a []driver.NamedValue) (driver.Rows, error) {
	e, ok := c.Conn.(driver.QueryerContext)
	if !ok {
		return nil, driver.ErrSkip
	}
	c.n.note(q)
	return e.QueryContext(ctx, q, a)
}
func (c *cConn) Ping(ctx context.Context) error {
	if p, ok := c.Conn.(driver.Pinger); ok {
		return p.Ping(ctx)
	}
	return nil
}

type cStmt struct {
	driver.Stmt
	n *pollCounts
	q string
}

func (s *cStmt) Exec(a []driver.Value) (driver.Result, error) {
	s.n.stmts.Add(1)
	return s.Stmt.Exec(a)
} //nolint:staticcheck
func (s *cStmt) Query(a []driver.Value) (driver.Rows, error) {
	s.n.stmts.Add(1)
	return s.Stmt.Query(a)
} //nolint:staticcheck

type cTx struct {
	driver.Tx
	n *pollCounts
}

func (t *cTx) Commit() error   { t.n.ends.Add(1); return t.Tx.Commit() }
func (t *cTx) Rollback() error { t.n.ends.Add(1); return t.Tx.Rollback() }

var pollDriverSeq atomic.Int64

// countPolls swaps the engine's database handle for one that goes through the counting driver (same database, same driver).
func countPolls(t *testing.T, e *Engine, addr string) *pollCounts {
	t.Helper()
	n := &pollCounts{}
	var db *sql.DB
	var err error
	if e.db.pg {
		var inner driver.Connector
		if inner, err = pgpipe.NewConnector(e.db.dsn, n.wrapWire); err == nil {
			db = sql.OpenDB(cConnector{inner, n})
		}
	} else {
		name := fmt.Sprintf("count-%d", pollDriverSeq.Add(1))
		sql.Register(name, cDriver{e.db.DB.Driver(), n})
		q := url.Values{}
		for _, p := range []string{"busy_timeout(10000)", "journal_mode(WAL)", "foreign_keys(1)", "synchronous(NORMAL)"} {
			q.Add("_pragma", p)
		}
		q.Set("_txlock", "immediate")
		db, err = sql.Open(name, "file:"+addr+"?"+q.Encode())
	}
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(8)
	t.Cleanup(func() { db.Close() })
	e.db.DB = db
	return n
}

// What a poll of each kind costs the database, measured on this database: statements, and round trips (statements + begins
// + ends). Run with -v to read the table.
func TestWhatAPollCostsTheDatabase(t *testing.T) {
	clk := newClock()
	addr := testdb.New(t)
	e, err := Open(Options{Database: addr, LeaseTTL: ttl, Now: clk.Now, RunnerTimeout: 90 * time.Second,
		RunnerPools: []RunnerPool{{Name: "web", Kind: PoolBuild, Projects: []string{"*"}}}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	n := countPolls(t, e, addr)
	ctx := context.Background()
	row := func(what string, f func()) {
		n.reset()
		f()
		t.Logf("%-52s %2d statements %2d round trips  (PostgreSQL=%v; %d if every BEGIN, setting and COMMIT were a call of its own, %d dials included)", what, n.stmts.Load(), n.trips(e.db.pg), e.db.pg,
			n.stmts.Load()+n.begins.Load()+n.ends.Load(), n.dials.Load())
		if n.stmts.Load() <= 6 {
			n.mu.Lock()
			for _, q := range n.seen {
				t.Logf("      %.150s", q)
			}
			n.mu.Unlock()
		}
	}
	shared := RunnerInfo{Scope: testScope, ID: "rnr-shared", Name: "shared", Pool: DefaultPool}
	// A shared-token runner, idle.
	row("idle poll of a shared-token runner, first", func() { _, _ = e.Lease(ctx, shared, 0) })
	clk.Add(time.Second)
	row("idle poll of a shared-token runner, a second later", func() { _, _ = e.Lease(ctx, shared, 0) })
	// An enrolled runner, idle.
	en := enrol(t, e, "web")
	info := en.info(t, e)
	row("idle poll of an enrolled runner, first", func() { _, _ = e.Lease(ctx, info, 0) })
	clk.Add(time.Second)
	row("idle poll of an enrolled runner, a second later", func() { _, _ = e.Lease(ctx, info, 0) })
	// A poll that finds work, and the heartbeat of its step.
	_ = createIn(t, e, "web-app", linear, Trigger{Event: "manual"})
	var j *Job
	row("a poll that leases a step (enrolled runner)", func() { j, _ = e.Lease(ctx, info, 0) })
	if j == nil {
		t.Fatal("no step was leased")
	}
	clk.Add(time.Second)
	row("a heartbeat a second later (within the interval)", func() { _, _ = e.Heartbeat(e.LiveScope(), j.LeaseID) })
	clk.Add(e.rosterInterval() + time.Second)
	row("a heartbeat after the interval", func() { _, _ = e.Heartbeat(e.LiveScope(), j.LeaseID) })
}
