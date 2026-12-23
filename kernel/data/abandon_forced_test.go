package data_test

import (
	"context"
	"errors"
	"runtime"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// forcedWorld is a database, the pool under test, a pool that looks at the sessions of the first, and how many goroutines there were before
// the pool under test was opened.
type forcedWorld struct {
	pool, watcher *data.Pool
	goroutines    int
}

const forcedName = "forced"

func newForcedWorld(t *testing.T, grace time.Duration) *forcedWorld {
	t.Helper()
	url := testlib.DatabaseURL(t, fixture.Source())
	w := &forcedWorld{watcher: openPool(t, data.Config{URL: url, Name: "watcher", MaxConns: 1})}
	w.sessions(t) // the watcher's own connection is open before the goroutines are counted
	w.goroutines = runtime.NumGoroutine()
	w.pool = openPool(t, data.Config{URL: url, Name: forcedName, AbandonGrace: grace})
	return w
}

// sessions is how many sessions the pool under test has at the server.
func (w *forcedWorld) sessions(t *testing.T) (open int) {
	t.Helper()
	if err := w.watcher.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
		return tx.QueryRow(ctx, "select count(*) from pg_stat_activity where datname = current_database() and application_name = $1", forcedName).Scan(&open)
	}); err != nil {
		t.Fatal(err)
	}
	return open
}

// leavesNothing closes the pool and waits until neither a session at the server nor a goroutine of it is left. The server ends a
// session in its own time, which on a busy machine is seconds.
func (w *forcedWorld) leavesNothing(t *testing.T) {
	t.Helper()
	w.pool.Close()
	var sessions, goroutines int
	for range 1200 {
		if sessions, goroutines = w.sessions(t), runtime.NumGoroutine(); sessions == 0 && goroutines <= w.goroutines {
			return
		}
		if err := wait.For(t.Context(), "what the pool left to go", 25*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	t.Errorf("half a minute after the pool closed %d sessions are open, and %d goroutines run where %d did", sessions, goroutines, w.goroutines)
}

// lostNone checks, once every session has gone, that the server counts none as lost: each connection was closed with a word to it. One that is
// closed without is counted, and written to the server's log.
func (w *forcedWorld) lostNone(t *testing.T) {
	t.Helper()
	var sessions, lost int
	for range 100 { // the counts are written as a session goes
		if err := w.watcher.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
			return tx.QueryRow(ctx, "select sessions, sessions_abandoned from pg_stat_database where datname = current_database()").Scan(&sessions, &lost)
		}); err != nil {
			t.Fatal(err)
		}
		if lost > 0 {
			break
		}
		if err := wait.For(t.Context(), "the server to count", 5*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	if sessions == 0 || lost != 0 {
		t.Errorf("of %d sessions the server lost %d, want none", sessions, lost)
	}
}

// given runs a function that starts use in a goroutine of its own and returns while it goes, and gives that goroutine. The context of the
// statement does not end: only the pool can end it.
func (w *forcedWorld) given(t *testing.T, use func(ctx context.Context, tx data.DBTX) error) *spawn.Task {
	t.Helper()
	var going *spawn.Task
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		started := make(chan struct{})
		going = spawn.Go(ctx, "a statement that outlives its function", func(c context.Context) error {
			close(started)
			return use(c, tx)
		})
		<-started
		return wait.For(ctx, "the statement to begin", 100*time.Millisecond)
	})
	if !errors.Is(err, data.ErrStatementRunning) {
		t.Fatalf("got %v, want ErrStatementRunning", err)
	}
	return going
}

// A connection is taken from a statement that is still going when the pool closes or the grace is over. The driver's own state belongs to the
// goroutine of the statement, so it is not touched beside it (the race detector says so): the network under it is closed, the statement ends
// with an error, and its end gives the rest back.
func TestAStatementThatIsGoingWhenItsConnectionIsTakenEndsAndLeavesNothing(t *testing.T) {
	uses := map[string]func(ctx context.Context, tx data.DBTX) error{
		"a statement": func(ctx context.Context, tx data.DBTX) error {
			_, err := tx.Exec(ctx, "select pg_sleep(60)")
			return err
		},
		"a query of one row": func(ctx context.Context, tx data.DBTX) error {
			var s string
			return tx.QueryRow(ctx, "select pg_sleep(60)::text").Scan(&s)
		},
		"rows that are read": func(ctx context.Context, tx data.DBTX) error {
			rows, err := tx.Query(ctx, "select repeat('x', 1000) || generate_series(1, 1000000000)")
			if err != nil {
				return err
			}
			defer rows.Close()
			for rows.Next() {
				var s string
				if err = rows.Scan(&s); err != nil {
					return err
				}
			}
			return rows.Err()
		},
	}
	for by, grace := range map[string]time.Duration{"the pool closes": time.Minute, "the grace is over": 50 * time.Millisecond} {
		for name, use := range uses {
			t.Run(by+", "+name, func(t *testing.T) {
				w := newForcedWorld(t, grace)
				going := w.given(t, use)
				if grace == time.Minute {
					w.pool.Close()
				}
				ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
				defer cancel()
				if err := going.Wait(ctx); err == nil || ctx.Err() != nil {
					t.Errorf("the statement ended with %v", err)
				}
				w.leavesNothing(t)
			})
		}
	}
}

// A statement that ends within the grace closes its connection as any other is closed, with a word to the server.
func TestAStatementThatEndsWithinTheGraceSaysGoodbye(t *testing.T) {
	w := newForcedWorld(t, time.Minute)
	going := w.given(t, func(ctx context.Context, tx data.DBTX) error {
		_, err := tx.Exec(ctx, "select pg_sleep(0.5)")
		return err
	})
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	if err := going.Wait(ctx); err != nil {
		t.Fatalf("the statement ended with %v", err)
	}
	w.leavesNothing(t)
	w.lostNone(t)
}

// What nobody ends (a row that is never scanned, rows that are never closed) is ended when its connection is taken, and gives the connection
// back. Whoever comes to it later is told that the transaction is over: never that there was no row, nor that the rows had come to their end.
func TestRowsNobodyEndsDoNotHoldTheirConnection(t *testing.T) {
	for by, grace := range map[string]time.Duration{"the pool closes": time.Minute, "the grace is over": 50 * time.Millisecond} {
		t.Run(by, func(t *testing.T) {
			w := newForcedWorld(t, grace)
			var row pgx.Row
			var readLate func() // reads on in the rows, and only then closes them
			if err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
				row = tx.QueryRow(ctx, "select 1")
				return nil
			}); !errors.Is(err, data.ErrStatementRunning) {
				t.Fatalf("a row that is not scanned: %v", err)
			}
			if err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
				rows, err := tx.Query(ctx, "select generate_series(1, 3)")
				if err != nil {
					return err
				}
				if !rows.Next() {
					t.Error("there is no first row")
				}
				readLate = func() {
					defer rows.Close()
					var n int
					if rows.Next() || !errors.Is(rows.Err(), pgx.ErrTxClosed) || !errors.Is(rows.Scan(&n), pgx.ErrTxClosed) {
						t.Errorf("rows that are read too late: %v", rows.Err())
					}
				}
				return nil
			}); !errors.Is(err, data.ErrStatementRunning) {
				t.Fatalf("rows that are not closed: %v", err)
			}
			if grace != time.Minute {
				for range 400 {
					if w.sessions(t) == 0 {
						break
					}
					if err := wait.For(t.Context(), "the grace to be over", 25*time.Millisecond); err != nil {
						t.Fatal(err)
					}
				}
			}
			w.leavesNothing(t)
			w.lostNone(t)
			var n int
			if err := row.Scan(&n); !errors.Is(err, pgx.ErrTxClosed) {
				t.Errorf("a row that is scanned too late: %d, %v", n, err)
			}
			readLate()
		})
	}
}
