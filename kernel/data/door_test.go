package data_test

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// The function InTx runs gets a handle with three methods: it is not a transaction, and its rows do not give the
// connection away.
func TestTheHandleIsNotAPgxTransactionAndRowsGiveNoConnection(t *testing.T) {
	pool := openPool(t, data.Config{})
	err := pool.InTx(t.Context(), data.TxOptions{ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
		if _, ok := tx.(pgx.Tx); ok {
			t.Error("the handle is a pgx.Tx")
		}
		if _, ok := tx.(interface{ Conn() *pgx.Conn }); ok {
			t.Error("the handle gives the connection")
		}
		if _, ok := tx.(interface {
			CopyFrom(context.Context, pgx.Identifier, []string, pgx.CopyFromSource) (int64, error)
		}); ok {
			t.Error("the handle can copy")
		}
		if _, ok := tx.(interface {
			SendBatch(context.Context, *pgx.Batch) pgx.BatchResults
		}); ok {
			t.Error("the handle can batch")
		}
		rows, qerr := tx.Query(ctx, "SELECT 1")
		if qerr != nil {
			return qerr
		}
		defer rows.Close()
		if rows.Conn() != nil {
			t.Error("the rows give the connection")
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A setting a transaction changed for the session is gone in the next transaction on the same connection, and the
// limits hold in every transaction.
func TestSessionStateDoesNotSurviveATransaction(t *testing.T) {
	pool := openPool(t, data.Config{MaxConns: 1, StatementTimeout: 7_000_000_000})
	show := func(name string) (value string) {
		err := pool.InTx(t.Context(), data.TxOptions{ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
			return tx.QueryRow(ctx, "SELECT current_setting($1)", name).Scan(&value)
		})
		if err != nil {
			t.Fatal(err)
		}
		return value
	}
	before, timeout := show("search_path"), show("statement_timeout")
	err := pool.InTx(t.Context(), data.TxOptions{}, func(ctx context.Context, tx data.DBTX) error {
		for _, stmt := range []string{"SET search_path = pg_catalog", "SET statement_timeout = 0"} {
			if _, e := tx.Exec(ctx, stmt); e != nil {
				return e
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if got := show("search_path"); got != before {
		t.Errorf("search_path leaked into the next transaction: %q, was %q", got, before)
	}
	if got := show("statement_timeout"); got != timeout || got != "7s" {
		t.Errorf("statement_timeout is %q, want 7s (was %q)", got, timeout)
	}
}

// Even when something undid the session's limits, the transaction sets them again at its start.
func TestLimitsAreSetInsideEveryTransaction(t *testing.T) {
	pool := openPool(t, data.Config{StatementTimeout: 3_000_000_000})
	err := pool.InTx(t.Context(), data.TxOptions{}, func(ctx context.Context, tx data.DBTX) error {
		var v string
		if e := tx.QueryRow(ctx, "SELECT current_setting('statement_timeout')").Scan(&v); e != nil {
			return e
		}
		if v != "3s" {
			t.Errorf("statement_timeout in the transaction is %s", v)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// A commit that did not answer is reported as unknown, never as a plain cancellation.
func TestACommitThatDidNotAnswerIsReportedAsUnknown(t *testing.T) {
	pool := openPool(t, data.Config{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := pool.InTx(ctx, data.TxOptions{}, func(context.Context, data.DBTX) error {
		cancel() // the context ends after the work and before the commit
		return nil
	})
	if !errors.Is(err, data.ErrOutcomeUnknown) {
		t.Fatalf("got %v, want ErrOutcomeUnknown", err)
	}
	if errors.Is(err, data.ErrCanceled) {
		t.Fatalf("an unknown outcome was reported as a cancellation: %v", err)
	}
}

// Without the caller's word that the function is safe to run again, a conflict is returned and the function runs once.
func TestNoRerunWithoutTheCallersWord(t *testing.T) {
	pool := openPool(t, data.Config{})
	runs := 0
	err := pool.InTx(t.Context(), data.TxOptions{}, func(context.Context, data.DBTX) error {
		runs++
		return &pgconn.PgError{Code: "40001"}
	})
	if runs != 1 || !errors.Is(err, data.ErrConflict) {
		t.Fatalf("%d runs, %v", runs, err)
	}
}

// One call never carries several statements, whether or not it has arguments, and the options that would switch the
// driver to the simple protocol are refused.
func TestOneCallCarriesOneStatement(t *testing.T) {
	pool := openPool(t, data.Config{})
	run := func(fn func(context.Context, data.DBTX) error) error {
		return pool.InTx(t.Context(), data.TxOptions{}, fn)
	}
	err := run(func(ctx context.Context, tx data.DBTX) error {
		_, e := tx.Exec(ctx, "SELECT 1; COMMIT")
		return e
	})
	if sqlStateOf(err) != "42601" {
		t.Errorf("Exec with two statements and no arguments: %v", err)
	}
	err = run(func(ctx context.Context, tx data.DBTX) error {
		var n int
		return tx.QueryRow(ctx, "SELECT $1::int; SELECT 2", 1).Scan(&n)
	})
	if sqlStateOf(err) != "42601" {
		t.Errorf("QueryRow with two statements: %v", err)
	}
	for name, fn := range map[string]func(context.Context, data.DBTX) error{
		"query mode": func(ctx context.Context, tx data.DBTX) error {
			_, e := tx.Exec(ctx, "SELECT 1", pgx.QueryExecModeSimpleProtocol)
			return e
		},
		"rewriter": func(ctx context.Context, tx data.DBTX) error {
			return tx.QueryRow(ctx, "SELECT 1", pgx.NamedArgs{"a": 1}).Scan()
		},
		"empty": func(ctx context.Context, tx data.DBTX) error { return tx.QueryRow(ctx, "  ").Scan() },
	} {
		if err := run(fn); err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
}

func sqlStateOf(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}
