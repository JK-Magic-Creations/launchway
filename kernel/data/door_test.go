package data_test

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// The function InTx runs gets a handle with three methods: it is not a transaction, and its rows do not give the
// connection away.
func TestTheHandleIsNotAPgxTransactionAndRowsGiveNoConnection(t *testing.T) {
	pool := openPool(t, data.Config{})
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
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

// A connection that carries an Organization binding from outside a transaction is never used: the transaction that
// finds it is refused, the connection is closed, and the next transaction runs on a fresh one.
func TestAStaleBindingIsRefusedAndTheConnectionClosed(t *testing.T) {
	pool := openPool(t, data.Config{MaxConns: 1})
	pid := func() (n int32) {
		err := pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
			return tx.QueryRow(ctx, "SELECT pg_backend_pid()").Scan(&n)
		})
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	first := pid()
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		return fixturedb.New(tx).LeakOrg(ctx, newID(t).String())
	})
	if err != nil {
		t.Fatal(err)
	}
	err = pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(context.Context, data.DBTX) error {
		t.Error("the function ran on a connection that carries a binding")
		return nil
	})
	if !errors.Is(err, data.ErrStaleBinding) {
		t.Fatalf("got %v, want ErrStaleBinding", err)
	}
	if second := pid(); second == first {
		t.Error("the connection with the binding was reused")
	}
}

// A function that changes the binding after the first statement is caught by the check before the commit, and the
// transaction is rolled back.
func TestRebindingInsideATransactionIsRefusedBeforeTheCommit(t *testing.T) {
	pool := openPool(t, data.Config{})
	a, b := newID(t), newID(t)
	check := func(ctx context.Context, tx data.DBTX) error {
		got, err := data.BoundOrganization(ctx, tx)
		if err != nil {
			return err
		}
		if got != a.String() {
			return errors.New("bound to another Organization")
		}
		return nil
	}
	err := pool.InTx(t.Context(), data.TxOptions{Check: check}, func(ctx context.Context, tx data.DBTX) error {
		q := fixturedb.New(tx)
		if e := q.SetOrg(ctx, a.String()); e != nil {
			return e
		}
		if _, e := q.CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: a, ID: newID(t), Name: "x"}); e != nil {
			return e
		}
		return q.SetOrg(ctx, b.String())
	})
	if !errors.Is(err, data.ErrCheckFailed) {
		t.Fatalf("got %v, want ErrCheckFailed", err)
	}
	var n int64
	err = pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
		q := fixturedb.New(tx)
		if e := q.SetOrg(ctx, a.String()); e != nil {
			return e
		}
		n, err = q.CountVisibleWidgets(ctx)
		return err
	})
	if err != nil || n != 0 {
		t.Fatalf("the refused transaction left %d rows (%v)", n, err)
	}
}

// The setting name is one constant, and the wall function of the ledger migration uses exactly it.
func TestTheWallReadsTheOneSettingName(t *testing.T) {
	text, err := fs.ReadFile(data.KernelSource().FS, "migrations/0001_ledger_and_wall.sql")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(text), "''"+data.OrgSetting+"''"); got != 2 {
		t.Errorf("the wall names the setting %d times, want 2 (USING and WITH CHECK)", got)
	}
	if strings.Contains(strings.ReplaceAll(string(text), "''"+data.OrgSetting+"''", ""), "launchway.") {
		t.Error("the migration names another setting of the launchway namespace")
	}
}

// The mark of a unit's writes is one constant: the migration that makes its triggers sets it, the end of a unit reads it, and they
// name no other setting of the namespace beside the binding the wall reads.
func TestTheMarkOfAUnitsWritesIsTheOneSettingName(t *testing.T) {
	text, err := fs.ReadFile(data.KernelSource().FS, "migrations/0022_unit_written.sql")
	if err != nil {
		t.Fatal(err)
	}
	query, err := os.ReadFile(filepath.Join(testlib.Root(t), "kernel", "work", "queries", "work.sql"))
	if err != nil {
		t.Fatal(err)
	}
	mark := "'" + data.UnitWrittenSetting + "'"
	if got := strings.Count(string(text), mark); got != 3 {
		t.Errorf("the trigger names the mark %d times, want 3 (read it, set it first, add to it)", got)
	}
	if got := strings.Count(string(query), mark); got != 1 {
		t.Errorf("the end of a unit names the mark %d times, want 1", got)
	}
	rest := strings.ReplaceAll(strings.ReplaceAll(string(text), mark, ""), "''"+data.OrgSetting+"''", "")
	if strings.Contains(rest, "launchway.") || strings.Contains(strings.ReplaceAll(string(query), mark, ""), "launchway.") {
		t.Error("the migration or the query names another setting of the launchway namespace")
	}
}

// A database address that sets a setting of the kernel's namespace is refused.
func TestOpenRefusesAnOrganizationSettingInTheAddress(t *testing.T) {
	base := testlib.DatabaseURL(t, fixture.Source())
	for _, extra := range []string{"launchway.org=" + newID(t).String(), "options=-c%20launchway.org%3D1"} {
		sep := "?"
		if strings.Contains(base, "?") {
			sep = "&"
		}
		if _, err := data.Open(t.Context(), data.Config{URL: base + sep + extra}); err == nil {
			t.Errorf("an address with %q was accepted", extra)
		}
	}
}

// Even when something undid the session's limits, the transaction sets them again at its start.
func TestLimitsAreSetInsideEveryTransaction(t *testing.T) {
	pool := openPool(t, data.Config{StatementTimeout: 3_000_000_000})
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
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
	err := pool.InTx(ctx, data.TxOptions{Unbound: true}, func(context.Context, data.DBTX) error {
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
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(context.Context, data.DBTX) error {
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
		return pool.InTx(t.Context(), data.TxOptions{Unbound: true}, fn)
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

// A transaction with no check before the commit must say so with the Unbound option, and the two never go together.
func TestATransactionNeedsACheckOrTheUnboundOption(t *testing.T) {
	pool := openPool(t, data.Config{})
	noop := func(context.Context, data.DBTX) error { return nil }
	for name, opts := range map[string]data.TxOptions{
		"neither": {},
		"both":    {Unbound: true, Check: func(context.Context, data.DBTX) error { return nil }},
	} {
		if err := pool.InTx(t.Context(), opts, noop); !errors.Is(err, data.ErrNoCheck) {
			t.Errorf("%s: got %v, want ErrNoCheck", name, err)
		}
	}
	if err := pool.InTx(t.Context(), data.TxOptions{Unbound: true}, noop); err != nil {
		t.Errorf("unbound: %v", err)
	}
}

// A transaction opened with a longest duration carries it as transaction_timeout.
func TestMaxDurationIsSetAsTheTransactionTimeout(t *testing.T) {
	pool := openPool(t, data.Config{})
	for _, c := range []struct {
		most time.Duration
		want string
	}{{5 * time.Second, "5s"}, {1500 * time.Millisecond, "1500ms"}} {
		err := pool.InTx(t.Context(), data.TxOptions{Unbound: true, MaxDuration: c.most}, func(ctx context.Context, tx data.DBTX) error {
			var v string
			if e := tx.QueryRow(ctx, "SELECT current_setting('transaction_timeout')").Scan(&v); e != nil {
				return e
			}
			if v != c.want {
				t.Errorf("with MaxDuration %s transaction_timeout is %s, want %s", c.most, v, c.want)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
}

// Every transaction sets its own transaction_timeout: the login's limit, or its MaxDuration when shorter. A session setting left
// on a pooled connection (raw SQL that lifted the limit, say) does not carry into the next transaction.
func TestASessionsLimitLeftOnAPooledConnectionDoesNotCarry(t *testing.T) {
	pool := openPool(t, data.Config{MaxConns: 1})
	read := func(opts data.TxOptions) string {
		var v string
		err := pool.InTx(t.Context(), opts, func(ctx context.Context, tx data.DBTX) error {
			return tx.QueryRow(ctx, "SELECT current_setting('transaction_timeout')").Scan(&v)
		})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	// The pool's one connection is left with the limit lifted for the whole session.
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		return tx.QueryRow(ctx, "SELECT set_config('transaction_timeout', '0', false)").Scan(new(string))
	})
	if err != nil {
		t.Fatal(err)
	}
	if v := read(data.TxOptions{Unbound: true}); v != "1min" {
		t.Errorf("without MaxDuration transaction_timeout is %s, want the login's 1min", v)
	}
	if v := read(data.TxOptions{Unbound: true, MaxDuration: 2 * time.Second}); v != "2s" {
		t.Errorf("with MaxDuration 2s transaction_timeout is %s", v)
	}
}

// A transaction that lasts longer than its MaxDuration is ended by the database and reported as ErrTransactionTimeout, and
// nothing of it is committed.
func TestATransactionLongerThanItsMaxDurationIsEnded(t *testing.T) {
	pool := openPool(t, data.Config{})
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true, MaxDuration: 100 * time.Millisecond}, func(ctx context.Context, tx data.DBTX) error {
		_, e := tx.Exec(ctx, "select pg_sleep(2)")
		return e
	})
	if !errors.Is(err, data.ErrTransactionTimeout) {
		t.Fatalf("a transaction past its longest duration ended with %v, want ErrTransactionTimeout", err)
	}
}
