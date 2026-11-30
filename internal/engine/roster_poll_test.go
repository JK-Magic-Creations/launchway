package engine

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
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

// Bound and BeginBound make countConn a store.BoundConn when the connection it wraps is one, and count what it sends: a bound
// read is one statement and one round trip (BEGIN, the setting and COMMIT travel with it); a bound transaction counts its
// statements and its end, its begin travels with its first statement.
func (c countConn) Bound(ctx context.Context, b store.Binding) store.Querier {
	bc, ok := c.Conn.(store.BoundConn)
	if !ok {
		return nil
	}
	return countQ{bc.Bound(ctx, b), c}
}

func (c countConn) BeginBound(ctx context.Context, b store.Binding) (store.BoundTx, error) {
	bc, ok := c.Conn.(store.BoundConn)
	if !ok {
		return nil, store.ErrNotBound
	}
	t, err := bc.BeginBound(ctx, b)
	if err != nil {
		return nil, err
	}
	return countBoundTx{t, countTx{t, c}}, nil
}

type countQ struct {
	store.Querier
	c countConn
}

func (q countQ) Exec(s string, a ...any) (sql.Result, error) {
	q.c.stmts.Add(1)
	return q.Querier.Exec(s, a...)
}
func (q countQ) Query(s string, a ...any) (*sql.Rows, error) {
	q.c.stmts.Add(1)
	return q.Querier.Query(s, a...)
}
func (q countQ) QueryRow(s string, a ...any) store.Row {
	q.c.stmts.Add(1)
	return q.Querier.QueryRow(s, a...)
}

type countBoundTx struct {
	store.BoundTx
	countTx
}

func (t countBoundTx) Exec(q string, a ...any) (sql.Result, error) { return t.countTx.Exec(q, a...) }
func (t countBoundTx) Query(q string, a ...any) (*sql.Rows, error) { return t.countTx.Query(q, a...) }
func (t countBoundTx) QueryRow(q string, a ...any) store.Row       { return t.countTx.QueryRow(q, a...) }
func (t countBoundTx) Commit() error                               { return t.countTx.Commit() }
func (t countBoundTx) Rollback() error                             { return t.countTx.Rollback() }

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
	r := RunnerInfo{Scope: testScope, ID: "rnr-poll", Name: "poller", Pool: DefaultPool}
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

// A Runner that polls at the cadence of the longest long-poll the API allows (50 s, MaxLongPollSeconds) against the default 90 s
// timeout is never taken for gone, with two engines sharing one database (each with its own map), and one that stops is reaped
// on time; the same at the usual 25 s.
func TestARunnerPollingAtTheLongPollCadenceIsNeverReapedAndOneThatStopsIs(t *testing.T) {
	for _, cadence := range []time.Duration{25 * time.Second, MaxLongPollSeconds * time.Second} {
		t.Run(cadence.String(), func(t *testing.T) {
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
			r := RunnerInfo{Scope: testScope, ID: "rnr-live", Name: "live", Pool: DefaultPool}
			stale := func(e *Engine) time.Duration {
				var seen int64
				if err := e.db.QueryRow(`SELECT last_seen FROM runners WHERE id = 'rnr-live'`).Scan(&seen); err != nil {
					t.Fatal(err)
				}
				return time.Duration(clk.Now().UnixMilli()-seen) * time.Millisecond
			}
			for i := 0; i < 40; i++ { // 40 polls, a cadence apart, alternating between the servers
				e := a
				if i%3 == 1 {
					e = b
				}
				if _, err := e.Lease(context.Background(), r, 0); err != nil {
					t.Fatal(err)
				}
				clk.Add(cadence)
				// Judged just before the next poll lands (after a whole cadence, which is what a reader sees at worst).
				if age := stale(a); age >= a.runnerTimeout {
					t.Fatalf("poll %d: the runner is judged gone while it polls every %v (last seen %v ago, timeout %v)", i, cadence, age, a.runnerTimeout)
				}
			}
			// It stops. Its row was written at most one interval before its last poll: reaped between the timeout and the
			// timeout plus one interval after its last contact, on time.
			clk.Add(5 * time.Second)
			if age := stale(a); age >= a.runnerTimeout && cadence <= 25*time.Second {
				t.Errorf("the runner that stopped was reaped %v after its last poll", age)
			}
			clk.Add(a.runnerTimeout + a.rosterInterval())
			if age := stale(a); age < a.runnerTimeout {
				t.Errorf("the runner that stopped is still alive %v after its last write", age)
			}
		})
	}
}

// The gate holds a hash, is bounded, and when it is full refuses a NEW runner (it then writes at every contact) instead of
// emptying the map for everyone.
func TestTheRosterGateIsBoundedAndRefusesNewKeysWhenFull(t *testing.T) {
	var g rosterGate
	const iv = 30 * time.Second
	now := int64(1_000_000)
	for i := 0; i < rosterGateCap; i++ {
		g.record(rosterKey{id: fmt.Sprint("r", i)}, nil, now, iv)
	}
	g.record(rosterKey{id: "newcomer"}, nil, now, iv)
	g.mu.Lock()
	n, has := len(g.m), g.m[rosterKey{id: "newcomer"}]
	_, kept := g.m[rosterKey{id: "r0"}]
	g.mu.Unlock()
	if n != rosterGateCap || has.at != 0 || !kept {
		t.Errorf("a full gate: %d entries (cap %d), newcomer remembered %v, an old entry kept %v", n, rosterGateCap, has.at != 0, kept)
	}
	if !g.due(rosterKey{id: "newcomer"}, nil, now+1, iv) {
		t.Error("a runner the gate does not remember is not written at every contact")
	}
	// Entries older than the interval are swept to make room.
	g.record(rosterKey{id: "later"}, nil, now+iv.Milliseconds()+1, iv)
	g.mu.Lock()
	_, has2 := g.m[rosterKey{id: "later"}]
	g.mu.Unlock()
	if !has2 {
		t.Error("stale entries were not swept to make room")
	}
	a := hashFacts(store.RosterRow{ID: "r", Labels: strings.Repeat("x", 1<<20)}, 3, true)
	if b := hashFacts(store.RosterRow{ID: "r", Labels: strings.Repeat("x", 1<<20) + "y"}, 3, true); a == b {
		t.Error("a change in a large label did not change the hash")
	}
}
