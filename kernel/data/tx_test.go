package data_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/spawn"
	"github.com/jk-magic-creations/launchway-kernel/kernel/wait"
)

// openPool opens a Pool on a fresh migrated database, as the application login, with the limits cfg sets.
func openPool(t testing.TB, cfg data.Config) *data.Pool {
	t.Helper()
	if cfg.URL == "" {
		cfg.URL = testlib.DatabaseURL(t, fixture.Source())
	}
	pool, err := data.Open(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func newID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

// widgets is a small world for the transaction tests: one Organization with one widget in it.
type widgets struct {
	pool *data.Pool
	org  uuid.UUID
	id   uuid.UUID
}

func newWidgets(t *testing.T, cfg data.Config) *widgets {
	t.Helper()
	w := &widgets{pool: openPool(t, cfg), org: newID(t), id: newID(t)}
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		q, err := w.bind(ctx, tx)
		if err != nil {
			return err
		}
		_, err = q.CreateWidget(ctx, fixturedb.CreateWidgetParams{OrgID: w.org, ID: w.id, Name: "start"})
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return w
}

// bind returns queries on tx bound to the Organization, as the tenancy part will do for a module.
func (w *widgets) bind(ctx context.Context, tx data.DBTX) (*fixturedb.Queries, error) {
	q := fixturedb.New(tx)
	return q, q.SetOrg(ctx, w.org.String())
}

// name reads the widget's name in a transaction of its own.
func (w *widgets) name(t *testing.T) string {
	t.Helper()
	var name string
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
		q, err := w.bind(ctx, tx)
		if err != nil {
			return err
		}
		got, err := q.GetWidget(ctx, fixturedb.GetWidgetParams{OrgID: w.org, ID: w.id})
		name = got.Name
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func (w *widgets) rename(ctx context.Context, tx data.DBTX, name string) error {
	q, err := w.bind(ctx, tx)
	if err != nil {
		return err
	}
	_, err = q.RenameWidget(ctx, fixturedb.RenameWidgetParams{OrgID: w.org, ID: w.id, Name: name})
	return err
}

func TestInTxCommitsWhenTheFunctionSucceeds(t *testing.T) {
	w := newWidgets(t, data.Config{})
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		return w.rename(ctx, tx, "committed")
	})
	if err != nil || w.name(t) != "committed" {
		t.Fatalf("commit: %v, name %q", err, w.name(t))
	}
}

func TestInTxRollsBackAndReturnsTheFunctionsOwnError(t *testing.T) {
	w := newWidgets(t, data.Config{})
	sentinel := errors.New("the function failed")
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		if err := w.rename(ctx, tx, "never"); err != nil {
			return err
		}
		return sentinel
	})
	if !errors.Is(err, sentinel) {
		t.Fatalf("the function's error was changed: %v", err)
	}
	if got := w.name(t); got != "start" {
		t.Fatalf("the rename survived a failed function: %q", got)
	}
}

func TestInTxRollsBackAndRepanicsWhenTheFunctionPanics(t *testing.T) {
	w := newWidgets(t, data.Config{})
	task := spawn.Go(t.Context(), "a panicking transaction", func(ctx context.Context) error {
		return w.pool.InTx(ctx, data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
			if err := w.rename(ctx, tx, "never"); err != nil {
				return err
			}
			panic("boom")
		})
	})
	var panicked *spawn.PanicError
	if err := task.Wait(t.Context()); !errors.As(err, &panicked) || panicked.Value != "boom" {
		t.Errorf("the panic was lost or changed, or InTx returned instead of panicking: %v", err)
	}
	if got := w.name(t); got != "start" {
		t.Fatalf("the rename survived a panic: %q", got)
	}
}

func TestInTxReadOnlyRefusesWrites(t *testing.T) {
	w := newWidgets(t, data.Config{})
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
		return w.rename(ctx, tx, "never")
	})
	var pgErr *pgconn.PgError
	if !errors.Is(err, data.ErrReadOnly) || !errors.As(err, &pgErr) {
		t.Fatalf("got %v, want ErrReadOnly around the driver's error", err)
	}
}

func TestInTxRunsAgainAfterASerializationFailure(t *testing.T) {
	w := newWidgets(t, data.Config{})
	var barrier sync.WaitGroup
	barrier.Add(2)
	var attempts atomic.Int32
	worker := func(name string) error {
		first := true
		return w.pool.InTx(t.Context(), data.TxOptions{Unbound: true, Isolation: data.Serializable, RerunUpTo: data.DefaultRerun}, func(ctx context.Context, tx data.DBTX) error {
			attempts.Add(1)
			q, err := w.bind(ctx, tx)
			if err != nil {
				return err
			}
			if _, err = q.GetWidget(ctx, fixturedb.GetWidgetParams{OrgID: w.org, ID: w.id}); err != nil {
				return err
			}
			if first { // both read before either writes, so one of them must fail
				first = false
				barrier.Done()
				barrier.Wait()
			}
			_, err = q.RenameWidget(ctx, fixturedb.RenameWidgetParams{OrgID: w.org, ID: w.id, Name: name})
			return err
		})
	}
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i, name := range []string{"one", "two"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = worker(name)
		}()
	}
	wg.Wait()
	if errs[0] != nil || errs[1] != nil {
		t.Fatalf("both should succeed in the end: %v, %v", errs[0], errs[1])
	}
	if attempts.Load() < 3 {
		t.Fatalf("%d runs of the function: one of the two should have been run again", attempts.Load())
	}
}

func TestInTxRetriesAreBounded(t *testing.T) {
	w := newWidgets(t, data.Config{})
	conflict := &pgconn.PgError{Code: "40001"}
	for _, c := range []struct{ retries, runs int }{{0, 1}, {2, 3}, {-1, 1}} {
		runs := 0
		err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true, RerunUpTo: c.retries}, func(context.Context, data.DBTX) error {
			runs++
			return conflict
		})
		if !errors.Is(err, data.ErrConflict) || runs != c.runs {
			t.Errorf("retries %d: %d runs, error %v; want %d runs and ErrConflict", c.retries, runs, err, c.runs)
		}
		var pgErr *pgconn.PgError
		if !errors.As(err, &pgErr) || pgErr.Code != "40001" {
			t.Errorf("retries %d: the driver's error is lost: %v", c.retries, err)
		}
	}
}

func TestInTxRetriesADeadlockToo(t *testing.T) {
	w := newWidgets(t, data.Config{})
	runs := 0
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true, RerunUpTo: 2}, func(context.Context, data.DBTX) error {
		runs++
		if runs == 1 {
			return &pgconn.PgError{Code: "40P01"}
		}
		return nil
	})
	if err != nil || runs != 2 {
		t.Fatalf("%d runs, %v", runs, err)
	}
}

func TestCancellingDuringTheWaitBetweenRetriesStopsAtOnce(t *testing.T) {
	w := newWidgets(t, data.Config{})
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	err := w.pool.InTx(ctx, data.TxOptions{Unbound: true, RerunUpTo: 2}, func(context.Context, data.DBTX) error {
		cancel()
		return &pgconn.PgError{Code: "40001"}
	})
	if !errors.Is(err, data.ErrCanceled) || !errors.Is(err, context.Canceled) {
		t.Fatalf("got %v, want ErrCanceled that still is context.Canceled", err)
	}
}

func TestCancellationAndDeadlineHaveTheirOwnErrors(t *testing.T) {
	w := newWidgets(t, data.Config{})
	sleep := func(ctx context.Context, tx data.DBTX) error { return fixturedb.New(tx).Sleep(ctx, 30) }

	ctx, cancel := context.WithCancel(t.Context())
	canceller := spawn.Go(t.Context(), "cancel the transaction", func(c context.Context) error {
		defer cancel()
		return wait.For(c, "the transaction to be running", 100*time.Millisecond)
	})
	if err := w.pool.InTx(ctx, data.TxOptions{Unbound: true}, sleep); !errors.Is(err, data.ErrCanceled) || !errors.Is(err, context.Canceled) {
		t.Errorf("cancel: got %v", err)
	}
	if err := canceller.Wait(t.Context()); err != nil {
		t.Errorf("the canceller: %v", err)
	}
	short, stop := context.WithTimeout(t.Context(), 100*time.Millisecond)
	defer stop()
	if err := w.pool.InTx(short, data.TxOptions{Unbound: true}, sleep); !errors.Is(err, data.ErrDeadline) || !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("deadline: got %v", err)
	}
	if err := w.pool.InTx(ctx, data.TxOptions{Unbound: true}, sleep); !errors.Is(err, data.ErrCanceled) {
		t.Errorf("a context that has already ended: got %v", err)
	}
}

func TestStatementTimeoutEndsALongStatement(t *testing.T) {
	w := newWidgets(t, data.Config{StatementTimeout: 150 * time.Millisecond})
	start := time.Now()
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		return fixturedb.New(tx).Sleep(ctx, 30)
	})
	if !errors.Is(err, data.ErrStatementTimeout) {
		t.Fatalf("got %v, want ErrStatementTimeout", err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("the 30 s statement ran %s: the timeout did not end it", took)
	}
}

func TestLockTimeoutEndsAWaitForALock(t *testing.T) {
	w := newWidgets(t, data.Config{LockTimeout: 150 * time.Millisecond})
	held, release := make(chan struct{}), make(chan struct{})
	holder := make(chan error, 1)
	go func() {
		holder <- w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
			if err := w.rename(ctx, tx, "held"); err != nil {
				return err
			}
			close(held)
			<-release
			return nil
		})
	}()
	<-held
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		return w.rename(ctx, tx, "blocked")
	})
	close(release)
	if herr := <-holder; herr != nil {
		t.Fatal(herr)
	}
	if !errors.Is(err, data.ErrLockTimeout) {
		t.Fatalf("got %v, want ErrLockTimeout", err)
	}
}

// The database ends a transaction left idle past the limit, and the caller is told so, whether the connection is over
// TCP or a Unix socket (where the next write fails at once, before the server's reason is read).
func TestIdleInTransactionTimeoutEndsAForgottenTransaction(t *testing.T) {
	base := testlib.DatabaseURL(t, fixture.Source())
	for _, transport := range testlib.Transports() {
		t.Run(string(transport), func(t *testing.T) {
			t.Parallel()
			idleInTransaction(t, testlib.Over(t, base, transport))
		})
	}
}

func idleInTransaction(t *testing.T, url string) {
	w := newWidgets(t, data.Config{URL: url, IdleInTxTimeout: 200 * time.Millisecond})
	err := w.pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		if _, err := w.bind(ctx, tx); err != nil {
			return err
		}
		if err := wait.For(ctx, "the idle limit to end the transaction", 3*time.Second); err != nil {
			return err
		}
		return w.rename(ctx, tx, "too late")
	})
	if !errors.Is(err, data.ErrIdleInTransaction) {
		t.Fatalf("got %v, want ErrIdleInTransaction", err)
	}
	if got := w.name(t); got != "start" {
		t.Fatalf("the late write survived: %q", got)
	}
}

// Callers that hold every connection and wait for another one would wait for ever: the wait ends with a clear error.
func TestACallerWaitingForAConnectionNobodyWillReleaseIsRefusedAfterTheBound(t *testing.T) {
	pool := openPool(t, data.Config{MaxConns: 1, AcquireTimeout: 200 * time.Millisecond})
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, _ data.DBTX) error {
		return pool.InTx(ctx, data.TxOptions{Unbound: true, ReadOnly: true}, func(context.Context, data.DBTX) error {
			t.Error("the inner function ran with no connection free")
			return nil
		})
	})
	if !errors.Is(err, data.ErrPoolExhausted) {
		t.Fatalf("got %v, want ErrPoolExhausted", err)
	}
	if err = pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(context.Context, data.DBTX) error { return nil }); err != nil {
		t.Fatalf("the pool did not recover: %v", err)
	}
}

// A caller whose own context ends while it waits gets its own error, not the pool's.
func TestACancelledWaitForAConnectionIsTheCallersOwnError(t *testing.T) {
	pool := openPool(t, data.Config{MaxConns: 1, AcquireTimeout: 30 * time.Second})
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, _ data.DBTX) error {
		short, cancel := context.WithTimeout(ctx, 100*time.Millisecond)
		defer cancel()
		return pool.InTx(short, data.TxOptions{Unbound: true, ReadOnly: true}, func(context.Context, data.DBTX) error { return nil })
	})
	if !errors.Is(err, data.ErrDeadline) || errors.Is(err, data.ErrPoolExhausted) {
		t.Fatalf("got %v, want ErrDeadline", err)
	}
}

// The checks that run when a pool opens are catalog queries whose time grows with the server's load: they run under their own
// budget, so a short statement timeout configured for the application's statements never refuses a start.
func TestAPoolWithAShortStatementTimeoutStartsAndKeepsTheTimeout(t *testing.T) {
	cfg := data.Config{StatementTimeout: time.Millisecond}
	for range 5 {
		openPool(t, cfg)
	}
	pool := openPool(t, cfg)
	start := time.Now()
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
		return fixturedb.New(tx).Sleep(ctx, 30)
	})
	if !errors.Is(err, data.ErrStatementTimeout) {
		t.Fatalf("got %v, want ErrStatementTimeout", err)
	}
	if took := time.Since(start); took > 10*time.Second {
		t.Fatalf("the statement ran %s: the 1 ms timeout did not end it", took)
	}
}
