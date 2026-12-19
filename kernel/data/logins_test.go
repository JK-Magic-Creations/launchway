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

func TestTheApplicationReadAndEraseLoginsPassTheCheck(t *testing.T) {
	app := testlib.Database(t, fixture.Source())
	for name, pool := range map[string]*pgxpool.Pool{
		"app": app, "read": testlib.LoginPool(t, app, testlib.ReadLogin), "erase": testlib.LoginPool(t, app, testlib.EraseLogin),
	} {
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

// OpenErase opens a pool on the erase login only, and says so. Every other login is refused: the owner, the application and the
// read login for not being the erase login, and a superuser too.
func TestOpenEraseOpensOnlyTheEraseLogin(t *testing.T) {
	app := testlib.DatabaseURL(t, fixture.Source())
	for name, url := range map[string]string{
		"the owner": testlib.OwnerURL(t, app), "the application": app, "the read login": testlib.ReadURL(t, app),
		"a superuser": testlib.NeedPostgres(t),
	} {
		if _, err := data.OpenErase(t.Context(), data.Config{URL: url}, testlib.EraseLogin); !errors.Is(err, data.ErrNotErase) {
			t.Errorf("%s as the erase login: %v", name, err)
		}
	}
	pool, err := data.OpenErase(t.Context(), data.Config{URL: testlib.EraseURL(t, app)}, testlib.EraseLogin)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if !pool.Erase() {
		t.Error("a pool on the erase login does not say so")
	}
	appPool, err := data.Open(t.Context(), data.Config{URL: app})
	if err != nil {
		t.Fatal(err)
	}
	defer appPool.Close()
	if appPool.Erase() {
		t.Error("a pool on the application login says it is the erase login's")
	}
}

// OpenOwner opens a pool on the owner login only: every other login is refused (the application, read and erase logins, and a
// superuser), and an owner login in a database whose kernel schema it does not own (here, one with no kernel schema yet) too. The
// application's own pool refuses the owner login, so the server can never be started on it.
func TestOpenOwnerOpensOnlyTheLoginThatOwnsTheKernel(t *testing.T) {
	app := testlib.DatabaseURL(t, fixture.Source())
	for name, url := range map[string]string{
		"the application": app, "the read login": testlib.ReadURL(t, app), "the erase login": testlib.EraseURL(t, app),
		"a superuser": testlib.NeedPostgres(t),
	} {
		if _, err := data.OpenOwner(t.Context(), data.Config{URL: url}, testlib.OwnerLogin); !errors.Is(err, data.ErrNotOwner) {
			t.Errorf("%s as the owner login: %v", name, err)
		}
	}
	if _, err := data.OpenOwner(t.Context(), data.Config{URL: testlib.OwnerURL(t, testlib.EmptyDatabaseURL(t))}, testlib.OwnerLogin); !errors.Is(err, data.ErrNotSchemaOwner) {
		t.Errorf("the owner login in a database with no kernel schema: %v", err)
	}
	pool, err := data.OpenOwner(t.Context(), data.Config{URL: testlib.OwnerURL(t, app)}, testlib.OwnerLogin)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if _, err = data.Open(t.Context(), data.Config{URL: testlib.OwnerURL(t, app)}); !errors.Is(err, data.ErrLoginTooPowerful) {
		t.Errorf("the server's pool on the owner login: %v", err)
	}
}

// The erase login named as such but holding more than it may is refused by the application login's check: here, a login that
// may also TRUNCATE a table.
func TestOpenEraseHoldsTheEraseLoginToTheCheck(t *testing.T) {
	db := testlib.Database(t, fixture.Source())
	probe := testlib.ProbeLogin(t, db, testlib.LoginTruncate)
	who := probe.Config().ConnConfig.User
	if _, err := data.OpenErase(t.Context(), data.Config{URL: probe.Config().ConnString()}, who); !errors.Is(err, data.ErrLoginTooPowerful) {
		t.Errorf("an erase login that may truncate: %v", err)
	}
}

func TestCheckReportsADatabaseThatCannotBeAsked(t *testing.T) {
	pool := pgPool(t, testlib.DatabaseURL(t, fixture.Source()))
	pool.Close()
	if err := data.CheckApplicationLogin(t.Context(), pool); err == nil {
		t.Fatal("a closed pool passed the check")
	}
}

// Each way a login can hold more power than rows-only, reproduced: the check must name it.
func TestTheCheckRefusesEveryWayToHoldMorePower(t *testing.T) {
	db := testlib.Database(t, fixture.Source())
	for _, script := range []testlib.Probe{testlib.LoginBypassMember, testlib.LoginProgramMember, testlib.LoginOwnerSetTrue, testlib.LoginOwnsType,
		testlib.LoginTruncate, testlib.LoginExecuteByHand, testlib.LoginParameterRight, testlib.LoginDefaultPrivileges, testlib.LoginStoredBinding,
		testlib.LoginStoredSearchPath} {
		t.Run(string(script), func(t *testing.T) {
			probe := testlib.ProbeLogin(t, db, script)
			if err := data.CheckApplicationLogin(t.Context(), probe); !errors.Is(err, data.ErrLoginTooPowerful) {
				t.Fatalf("the login passed: %v", err)
			}
		})
	}
	t.Run("a plain login still passes", func(t *testing.T) {
		probe := testlib.ProbeLogin(t, db, testlib.LoginPlain)
		if err := data.CheckApplicationLogin(t.Context(), probe); err != nil {
			t.Fatal(err)
		}
	})
}

// The read login sees what the wall lets the application see and nothing more: switching off its read-only default gains
// no right to write, and the large-object functions that would reach around the wall are not callable.
func TestTheReadLoginGainsNothingByTurningOffReadOnly(t *testing.T) {
	app := testlib.Database(t, fixture.Source())
	read := testlib.LoginPool(t, app, testlib.ReadLogin)
	conn, err := read.Acquire(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Release()
	run := func(sql string) string {
		_, e := conn.Exec(t.Context(), sql)
		return sqlStateOf(e)
	}
	if got := run("SET default_transaction_read_only = off"); got != "" {
		t.Fatalf("the read login could not change its own setting: %s", got)
	}
	for _, stmt := range []string{
		"INSERT INTO fixture.widgets (org_id, id, name) VALUES (gen_random_uuid(), gen_random_uuid(), 'x')",
		"DELETE FROM fixture.widgets",
		"SELECT lo_creat(-1)",
		"SELECT lo_import('/etc/hostname')",
		"SELECT lo_from_bytea(0, 'x'::bytea)",
	} {
		if got := run(stmt); got != "42501" {
			t.Errorf("%s: SQLSTATE %q, want 42501 (permission denied)", stmt, got)
		}
	}
	if got := run("SELECT count(*) FROM fixture.widgets"); got != "" {
		t.Errorf("the read login cannot read: %s", got)
	}
}
