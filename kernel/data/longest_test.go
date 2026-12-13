package data_test

import (
	"context"
	"errors"
	"net/url"
	"strconv"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// The hold of the reads of the trails also bounds each of their statements: whatever the plan, none runs longer than
// HeldStatementTimeout.
func TestTheHoldBoundsEveryStatementThatFollows(t *testing.T) {
	pool := openPool(t, data.Config{})
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
		settled, err := data.HoldToIndexes(ctx, tx)
		if err != nil {
			return err
		}
		var v string
		var now time.Time
		if err = tx.QueryRow(ctx, "SELECT current_setting('statement_timeout'), now()").Scan(&v, &now); err != nil {
			return err
		}
		if want := now.Add(-data.LongestTransaction - data.SettleMargin); !settled.Equal(want) {
			t.Errorf("settled before %v, want %v: the start of the transaction less the longest transaction and the margin", settled, want)
		}
		if want := strconv.FormatInt(data.HeldStatementTimeout.Milliseconds()/1000, 10) + "s"; v != want {
			t.Errorf("after the hold statement_timeout is %s, want %s", v, want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// No transaction of the data layer may be given longer than the longest transaction the logins are set up with: a longer
// MaxDuration is refused before anything runs, the longest itself is taken.
func TestAMaxDurationPastTheLongestTransactionIsRefused(t *testing.T) {
	pool := openPool(t, data.Config{})
	ran := false
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true, MaxDuration: data.LongestTransaction + 1}, func(context.Context, data.DBTX) error {
		ran = true
		return nil
	})
	if !errors.Is(err, data.ErrPastLongestTransaction) || ran {
		t.Fatalf("ran %v: %v", ran, err)
	}
	if err = pool.InTx(t.Context(), data.TxOptions{Unbound: true, MaxDuration: data.LongestTransaction}, func(context.Context, data.DBTX) error { return nil }); err != nil {
		t.Fatal(err)
	}
}

// A login that writes the ledger carries transaction_timeout, stored on the login in the database by the setup's access.sql, of
// at most LongestTransaction: a pool on a login without it, with a longer one, or on an address that overrides it, does not open.
func TestAPoolOpensOnlyOnALoginHeldToTheLongestTransaction(t *testing.T) {
	db := testlib.Database(t, fixture.Source())
	admin := pgPool(t, testlib.NeedPostgres(t))
	probe := testlib.ProbeLogin(t, db, testlib.LoginPlain)
	login, database := probe.Config().ConnConfig.User, probe.Config().ConnConfig.Database
	open := func(address string) error {
		pool, err := data.Open(t.Context(), data.Config{URL: address})
		if err == nil {
			pool.Close()
		}
		return err
	}
	if err := open(probe.Config().ConnString()); !errors.Is(err, data.ErrNoLongestTransaction) {
		t.Errorf("a login with no transaction_timeout: %v", err)
	}
	for value, ok := range map[string]bool{"61s": false, "0": false, "60s": true, "5s": true} {
		if _, err := admin.Exec(t.Context(), "ALTER ROLE "+login+" IN DATABASE "+database+" SET transaction_timeout = '"+value+"'"); err != nil {
			t.Fatal(err)
		}
		if err := open(probe.Config().ConnString()); (err == nil) != ok || (!ok && !errors.Is(err, data.ErrNoLongestTransaction)) {
			t.Errorf("a login with transaction_timeout %s: %v", value, err)
		}
	}
	app, err := url.Parse(testlib.DatabaseURL(t, fixture.Source()))
	if err != nil {
		t.Fatal(err)
	}
	q := app.Query()
	q.Set("transaction_timeout", "0")
	app.RawQuery = q.Encode()
	if err = open(app.String()); !errors.Is(err, data.ErrNoLongestTransaction) {
		t.Errorf("an address that turns transaction_timeout off: %v", err)
	}
}

// The limit stored on the login ends a transaction that holds on past it, though the transaction asked for no MaxDuration: the
// database ends the session, and InTx reports ErrTransactionTimeout at once, never a hang. The login here keeps half a second, so
// the test does not wait the minute of the logins the server connects as.
func TestTheLoginsLimitEndsATransactionThatHoldsOnPastIt(t *testing.T) {
	db := testlib.Database(t, fixture.Source())
	admin := pgPool(t, testlib.NeedPostgres(t))
	probe := testlib.ProbeLogin(t, db, testlib.LoginPlain)
	login, database := probe.Config().ConnConfig.User, probe.Config().ConnConfig.Database
	if _, err := admin.Exec(t.Context(), "ALTER ROLE "+login+" IN DATABASE "+database+" SET transaction_timeout = '500ms'"); err != nil {
		t.Fatal(err)
	}
	pool, err := data.Open(t.Context(), data.Config{URL: probe.Config().ConnString()})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	err = pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		_, e := tx.Exec(ctx, "select pg_sleep(5)")
		return e
	})
	if !errors.Is(err, data.ErrTransactionTimeout) {
		t.Fatalf("a transaction past the login's limit ended with %v, want ErrTransactionTimeout", err)
	}
}

// A transaction is held to the login's limit whatever the session says and whatever longer MaxDuration it asks for: a session
// left with the limit lifted on the pool's one connection does not carry, and a transaction that holds on past the limit is
// ended. The login here keeps half a second, as above.
func TestTheLoginsLimitHoldsAfterASessionLiftedIt(t *testing.T) {
	db := testlib.Database(t, fixture.Source())
	admin := pgPool(t, testlib.NeedPostgres(t))
	probe := testlib.ProbeLogin(t, db, testlib.LoginPlain)
	login, database := probe.Config().ConnConfig.User, probe.Config().ConnConfig.Database
	if _, err := admin.Exec(t.Context(), "ALTER ROLE "+login+" IN DATABASE "+database+" SET transaction_timeout = '500ms'"); err != nil {
		t.Fatal(err)
	}
	pool, err := data.Open(t.Context(), data.Config{URL: probe.Config().ConnString(), MaxConns: 1})
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	var v string
	err = pool.InTx(t.Context(), data.TxOptions{Unbound: true, MaxDuration: 2 * time.Second}, func(ctx context.Context, tx data.DBTX) error {
		return tx.QueryRow(ctx, "SELECT current_setting('transaction_timeout')").Scan(&v)
	})
	if err != nil || v != "500ms" {
		t.Fatalf("a MaxDuration longer than the login's limit: %s, %v", v, err)
	}
	err = pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		return tx.QueryRow(ctx, "SELECT set_config('transaction_timeout', '0', false)").Scan(new(string))
	})
	if err != nil {
		t.Fatal(err)
	}
	err = pool.InTx(t.Context(), data.TxOptions{Unbound: true}, func(ctx context.Context, tx data.DBTX) error {
		_, e := tx.Exec(ctx, "select pg_sleep(5)")
		return e
	})
	if !errors.Is(err, data.ErrTransactionTimeout) {
		t.Fatalf("a transaction past the login's limit, after the session lifted it, ended with %v, want ErrTransactionTimeout", err)
	}
}
