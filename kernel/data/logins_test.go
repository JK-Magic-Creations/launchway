package data_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

func pgPool(t *testing.T, url string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func TestTheApplicationAndReadLoginsPassTheCheck(t *testing.T) {
	app := testlib.Database(t, fixture.Source())
	for name, pool := range map[string]*pgxpool.Pool{"app": app, "read": testlib.LoginPool(t, app, testlib.ReadLogin)} {
		if err := data.CheckApplicationLogin(t.Context(), pool); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTheOwnerAndTheSuperuserFailTheCheck(t *testing.T) {
	appURL := testlib.DatabaseURL(t, fixture.Source())
	owner := pgPool(t, testlib.OwnerURL(t, appURL))
	if err := data.CheckApplicationLogin(t.Context(), owner); !errors.Is(err, data.ErrLoginTooPowerful) {
		t.Errorf("owner of tables: %v", err)
	}
	super := pgPool(t, testlib.NeedPostgres(t))
	if err := data.CheckApplicationLogin(t.Context(), super); !errors.Is(err, data.ErrLoginTooPowerful) {
		t.Errorf("superuser: %v", err)
	}
	empty := pgPool(t, testlib.EmptyDatabaseURL(t))
	if err := data.CheckApplicationLogin(t.Context(), empty); !errors.Is(err, data.ErrLoginTooPowerful) {
		t.Errorf("an owner that can create schemas: %v", err)
	}
}

func TestOpenRefusesToStartUnderTheOwnerLogin(t *testing.T) {
	owner := testlib.OwnerURL(t, testlib.DatabaseURL(t, fixture.Source()))
	if _, err := data.Open(t.Context(), data.Config{URL: owner}); !errors.Is(err, data.ErrLoginTooPowerful) {
		t.Fatalf("got %v", err)
	}
}

func TestCheckReportsADatabaseThatCannotBeAsked(t *testing.T) {
	pool := pgPool(t, testlib.DatabaseURL(t, fixture.Source()))
	pool.Close()
	if err := data.CheckApplicationLogin(t.Context(), pool); err == nil {
		t.Fatal("a closed pool passed the check")
	}
}
