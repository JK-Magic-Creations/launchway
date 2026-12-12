package data_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// A function that is given up on while one of its statements is going leaves that statement running on the transaction's
// connection. The transaction must then not be ended on the same connection (the driver does not allow two users of one
// connection, and the race detector says so), later statements are refused, and the connection does not go back to the pool.
func TestAStatementStillGoingWhenTheFunctionIsGivenUpOnIsNotRolledBackOnItsConnection(t *testing.T) {
	pool := openPool(t, data.Config{MaxConns: 1, Name: "abandon"})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	var handle data.DBTX
	var slow *spawn.Task
	err := pool.InTx(ctx, data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		handle = tx
		started := make(chan struct{})
		slow = spawn.Go(ctx, "a statement that outlives its function", func(c context.Context) error {
			close(started)
			_, err := tx.Exec(c, "select pg_sleep(60)")
			return err
		})
		<-started
		if err := wait.For(ctx, "the statement to begin", 100*time.Millisecond); err != nil {
			return err
		}
		cancel() // the caller gives up and goes on without waiting for the statement
		return context.Canceled
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want the cancellation", err)
	}
	if serr := slow.Wait(t.Context()); serr == nil {
		t.Fatal("the statement that was cancelled returned no error")
	}
	if _, err := handle.Exec(t.Context(), "select 1"); !errors.Is(err, pgx.ErrTxClosed) {
		t.Fatalf("a statement after the transaction ended got %v, want the transaction closed", err)
	}
	// The pool has one connection: the next transaction runs only if the abandoned one is no longer counted against it.
	if got := setting(t, pool, "application_name"); got != "abandon" {
		t.Fatalf("the next transaction ran on a connection named %q", got)
	}
}

// A function that returns nil while a statement is still going (rows left open) must not have its transaction committed: the commit
// would be sent on a connection that is in use. The error names the cause, nothing is written, and the connection leaves the pool.
func TestAFunctionThatReturnsWithRowsOpenIsNotCommitted(t *testing.T) {
	w := newWidgets(t, data.Config{MaxConns: 1, AbandonGrace: 50 * time.Millisecond})
	var held pgx.Rows
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		if err := w.rename(ctx, tx, "never"); err != nil {
			return err
		}
		var err error
		held, err = openRows(ctx, tx) // not closed before the function returns
		return err
	})
	defer held.Close() // ends the statement, which closes the abandoned connection
	if !errors.Is(err, data.ErrStatementRunning) {
		t.Fatalf("got %v, want ErrStatementRunning", err)
	}
	// With one connection in the pool this runs only when the abandoned one is no longer counted against it.
	if got := w.name(t); got != "start" {
		t.Fatalf("the rename of a function with rows open was committed: %q", got)
	}
}

// A function that ended every statement before it returned commits as it always did.
func TestAFunctionThatEndedEveryStatementCommits(t *testing.T) {
	w := newWidgets(t, data.Config{MaxConns: 1})
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		if err := w.rename(ctx, tx, "kept"); err != nil {
			return err
		}
		rows, err := tx.Query(ctx, "select 1")
		if err != nil {
			return err
		}
		rows.Close()
		return rows.Err()
	})
	if err != nil || w.name(t) != "kept" {
		t.Fatalf("commit: %v, name %q", err, w.name(t))
	}
}

// A row that is never scanned never ends its statement: the abandoned connection is closed after the grace all the same.
func TestTheConnectionOfARowNeverScannedIsClosedAfterTheGrace(t *testing.T) {
	w := newWidgets(t, data.Config{MaxConns: 2, Name: "never-scanned", AbandonGrace: 50 * time.Millisecond})
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		tx.QueryRow(ctx, "select 1") // never scanned
		return nil
	})
	if !errors.Is(err, data.ErrStatementRunning) {
		t.Fatalf("got %v, want ErrStatementRunning", err)
	}
	for range 400 {
		var open int
		err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
			// the connection that is running this statement is not counted
			return tx.QueryRow(ctx, "select count(*) from pg_stat_activity where application_name = 'never-scanned' and pid <> pg_backend_pid()").Scan(&open)
		})
		if err != nil {
			t.Fatal(err)
		}
		if open == 0 {
			return
		}
		if err := wait.For(t.Context(), "the abandoned connection to be closed", 25*time.Millisecond); err != nil {
			t.Fatal(err)
		}
	}
	t.Fatal("the abandoned connection was still open ten seconds after the grace")
}

// openRows starts a query and hands its rows to the caller, who ends them.
func openRows(ctx context.Context, tx data.DBTX) (pgx.Rows, error) { return tx.Query(ctx, "select 1") }
