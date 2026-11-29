package engine

import (
	"context"
	"database/sql"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// countConn counts what the store sends to the database: statements, and the begin and the end of each transaction (a round
// trip each).
type countConn struct {
	store.Conn
	stmts, begins, ends *atomic.Int64
}

func (c countConn) Exec(q string, a ...any) (sql.Result, error) {
	c.stmts.Add(1)
	return c.Conn.Exec(q, a...)
}
func (c countConn) Query(q string, a ...any) (*sql.Rows, error) {
	c.stmts.Add(1)
	return c.Conn.Query(q, a...)
}
func (c countConn) QueryRow(q string, a ...any) store.Row {
	c.stmts.Add(1)
	return c.Conn.QueryRow(q, a...)
}
func (c countConn) Begin() (store.Tx, error) {
	c.begins.Add(1)
	t, err := c.Conn.Begin()
	if err != nil {
		return nil, err
	}
	return countTx{t, c}, nil
}

type countTx struct {
	store.Tx
	c countConn
}

func (t countTx) Exec(q string, a ...any) (sql.Result, error) {
	t.c.stmts.Add(1)
	return t.Tx.Exec(q, a...)
}
func (t countTx) Query(q string, a ...any) (*sql.Rows, error) {
	t.c.stmts.Add(1)
	return t.Tx.Query(q, a...)
}
func (t countTx) QueryRow(q string, a ...any) store.Row {
	t.c.stmts.Add(1)
	return t.Tx.QueryRow(q, a...)
}
func (t countTx) Commit() error   { t.c.ends.Add(1); return t.Tx.Commit() }
func (t countTx) Rollback() error { return t.Tx.Rollback() } // a rollback after a commit costs no round trip: not counted

// An idle poll (a Runner that polls, finds nothing and polls again) writes the roster once for each interval and when a fact
// changes, never more. The numbers are logged (go test -v): statements, and round trips = statements + begins + ends.
func TestAnIdlePollWritesTheRosterOnlyWhenSomethingChangedAndSaysWhatItCosts(t *testing.T) {
	clk := newClock()
	e, err := Open(Options{Database: testdb.New(t), LeaseTTL: ttl, Now: clk.Now, RunnerTimeout: 90 * time.Second})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { e.Close() })
	var stmts, begins, ends atomic.Int64
	e.wall.env.DB = countConn{e.wall.env.DB, &stmts, &begins, &ends}
	measure := func(what string, f func()) (s, trips int64) {
		stmts.Store(0)
		begins.Store(0)
		ends.Store(0)
		f()
		s, trips = stmts.Load(), stmts.Load()+begins.Load()+ends.Load()
		t.Logf("%s: %d statements, %d round trips to the roster's store (PostgreSQL=%v)", what, s, trips, e.db.pg)
		return s, trips
	}
	r := RunnerInfo{ID: "rnr-poll", Name: "poller", Pool: DefaultPool}
	seen := func() int { return scalar(t, e, `SELECT last_seen FROM runners WHERE id = 'rnr-poll'`) }
	poll := func() { _, _ = e.Lease(context.Background(), r, 0) }

	if s, _ := measure("the first poll", poll); s == 0 {
		t.Error("the first poll wrote nothing")
	}
	first := seen()
	clk.Add(time.Second)
	if s, trips := measure("a second idle poll a second later", poll); s != 0 || trips != 0 || seen() != first {
		t.Errorf("an idle poll within the interval used the roster's store: %d statements, %d round trips", s, trips)
	}
	r.Name = "renamed"
	if s, _ := measure("a poll after a fact changed", poll); s == 0 || seen() == first {
		t.Error("a changed name was not written at once")
	}
	again := seen()
	clk.Add(e.rosterInterval() + time.Second)
	if s, _ := measure("a poll after the interval", poll); s == 0 || seen() == again {
		t.Error("a poll after the interval did not refresh last_seen")
	}
	// A Runner that left and polls again is in the roster once.
	if err := e.RunnerLeft("rnr-poll"); err != nil {
		t.Fatal(err)
	}
	poll()
	if n := scalar(t, e, `SELECT count(*) FROM runners WHERE id = 'rnr-poll'`); n != 1 {
		t.Errorf("a runner that left and polled again is in the roster %d times", n)
	}
}

// A Runner that polls at the long-poll cadence (25 s) against a 90 s timeout is never taken for gone, with two engines
// sharing one database (each with its own map), and one that stops is reaped on time.
func TestARunnerPollingAtTheLongPollCadenceIsNeverReapedAndOneThatStopsIs(t *testing.T) {
	clk := newClock()
	addr := testdb.New(t)
	open := func() *Engine {
		e, err := Open(Options{Database: addr, LeaseTTL: ttl, Now: clk.Now, RunnerTimeout: 90 * time.Second})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { e.Close() })
		return e
	}
	a, b := open(), open()
	r := RunnerInfo{ID: "rnr-live", Name: "live", Pool: DefaultPool}
	alive := func(e *Engine) bool {
		var seen int64
		if err := e.db.QueryRow(`SELECT last_seen FROM runners WHERE id = 'rnr-live'`).Scan(&seen); err != nil {
			t.Fatal(err)
		}
		return seen >= clk.Now().UnixMilli()-e.runnerTimeout.Milliseconds()
	}
	for i := 0; i < 40; i++ { // 40 polls, 25 s apart, alternating between the servers
		e := a
		if i%3 == 1 {
			e = b
		}
		if _, err := e.Lease(context.Background(), r, 0); err != nil {
			t.Fatal(err)
		}
		clk.Add(25 * time.Second)
		if !alive(a) {
			t.Fatalf("poll %d: the runner was taken for gone while it polls every 25 s", i)
		}
	}
	// It stops. Its row was written at most one interval (30 s) before its last poll, so it still counts 30 s after that poll and
	// is gone by the timeout plus one interval (120 s): reaped between 90 s and 120 s after its last contact, on time.
	clk.Add(5 * time.Second) // 30 s after the last poll
	if !alive(a) {
		t.Error("the runner that stopped was reaped 30 s after its last poll")
	}
	clk.Add(95 * time.Second) // 125 s after it
	if alive(a) {
		t.Error("the runner that stopped is still alive after its timeout and one interval")
	}
}
