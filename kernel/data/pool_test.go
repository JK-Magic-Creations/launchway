package data_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

// setting reads a run-time setting of a session of the pool.
func setting(t *testing.T, pool *data.Pool, name string) string {
	t.Helper()
	var value string
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) (err error) {
		value, err = fixturedb.New(tx).Setting(ctx, name)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return value
}

func TestPoolCarriesTheDefaultLimits(t *testing.T) {
	pool := openPool(t, data.Config{})
	for name, want := range map[string]string{
		"statement_timeout":                   "30s",
		"lock_timeout":                        "5s",
		"idle_in_transaction_session_timeout": "30s",
	} {
		if got := setting(t, pool, name); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	if got := pool.IdleInTxTimeout(); got != data.DefaultIdleInTxTimeout {
		t.Errorf("the pool says its idle limit is %s", got)
	}
}

func TestPoolCarriesTheLimitsItWasGiven(t *testing.T) {
	pool := openPool(t, data.Config{StatementTimeout: 2 * time.Second, LockTimeout: 3 * time.Second,
		IdleInTxTimeout: 4 * time.Second, Name: "data-test", MaxConns: 2})
	for name, want := range map[string]string{
		"statement_timeout":                   "2s",
		"lock_timeout":                        "3s",
		"idle_in_transaction_session_timeout": "4s",
		"application_name":                    "data-test",
	} {
		if got := setting(t, pool, name); got != want {
			t.Errorf("%s is %q, want %q", name, got, want)
		}
	}
	if got := pool.IdleInTxTimeout(); got != 4*time.Second {
		t.Errorf("the pool says its idle limit is %s", got)
	}
}

func TestOpenRefusesWhatItCannotUse(t *testing.T) {
	if _, err := data.Open(t.Context(), data.Config{}); !errors.Is(err, data.ErrNoURL) {
		t.Errorf("no address: %v", err)
	}
	if _, err := data.Open(t.Context(), data.Config{URL: "::not an address"}); err == nil {
		t.Error("an address that does not parse was accepted")
	}
	dead := data.Config{URL: "postgres://nobody@127.0.0.1:1/none?sslmode=disable&connect_timeout=1"}
	if _, err := data.Open(t.Context(), dead); err == nil {
		t.Error("a server that is not there was accepted")
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	live := data.Config{URL: testlib.DatabaseURL(t, fixture.Source())}
	if _, err := data.Open(ctx, live); !errors.Is(err, data.ErrCanceled) {
		t.Errorf("a cancelled context: %v", err)
	}
}

func TestPingReportsAClosedPool(t *testing.T) {
	pool, err := data.Open(t.Context(), data.Config{URL: testlib.DatabaseURL(t, fixture.Source())})
	if err != nil {
		t.Fatal(err)
	}
	if err := pool.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	pool.Close()
	if err := pool.Ping(t.Context()); err == nil {
		t.Fatal("a closed pool answered")
	}
}
