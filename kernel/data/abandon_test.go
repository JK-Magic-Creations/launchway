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
