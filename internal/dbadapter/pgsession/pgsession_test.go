package pgsession

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/jk-magic-creations/launchway/internal/dbadapter"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

func rnd() string {
	b := make([]byte, 5)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// env is a throwaway database and the means to create roles for it.
type env struct {
	t     *testing.T
	admin *pgx.Conn
	base  *url.URL
	db    string
}

func newEnv(t *testing.T) *env {
	t.Helper()
	if !testdb.Postgres() {
		t.Skip("needs PostgreSQL: set " + testdb.EnvVar)
	}
	base, err := url.Parse(mustEnv(t))
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	admin, err := pgx.Connect(ctx, base.String())
	if err != nil {
		t.Fatal(err)
	}
	e := &env{t: t, admin: admin, base: base, db: "lwdb_" + rnd()}
	e.exec("CREATE DATABASE " + e.db)
	e.exec("REVOKE CONNECT ON DATABASE " + e.db + " FROM PUBLIC")
	t.Cleanup(func() {
		_, _ = admin.Exec(ctx, "DROP DATABASE IF EXISTS "+e.db+" WITH (FORCE)")
		_ = admin.Close(ctx)
	})
	return e
}

func mustEnv(t *testing.T) string {
	t.Helper()
	v := testdbURL()
	if v == "" {
		t.Skip("no PostgreSQL")
	}
	return v
}

func (e *env) exec(sql string) {
	e.t.Helper()
	if _, err := e.admin.Exec(context.Background(), sql); err != nil {
		e.t.Fatalf("%s: %v", sql, err)
	}
}

type role struct{ name, pw string }

// role creates a login role that may connect to the database, with sane timeouts, then applies extra statements (each "ALTER ROLE %s ...").
func (e *env) role(opts string, extra ...string) role {
	e.t.Helper()
	r := role{"lwrole_" + rnd(), "pw-" + rnd() + "-long"}
	e.exec("CREATE ROLE " + r.name + " LOGIN PASSWORD '" + r.pw + "' " + opts)
	e.exec("GRANT CONNECT ON DATABASE " + e.db + " TO " + r.name)
	e.exec("ALTER ROLE " + r.name + " SET lock_timeout = '5s'")
	e.exec("ALTER ROLE " + r.name + " SET statement_timeout = '1min'")
	for _, x := range extra {
		e.exec(strings.ReplaceAll(x, "%s", r.name))
	}
	e.t.Cleanup(func() {
		_, _ = e.admin.Exec(context.Background(), "DROP OWNED BY "+r.name)
		_, _ = e.admin.Exec(context.Background(), "DROP ROLE IF EXISTS "+r.name)
	})
	return r
}

func (e *env) url(r role) string {
	u := *e.base
	u.User = url.UserPassword(r.name, r.pw)
	u.Path = "/" + e.db
	return u.String()
}

func open(t *testing.T, raw string, wait time.Duration) (*Session, error) {
	t.Helper()
	return Open(context.Background(), Options{URL: raw, LockWait: wait, PollInterval: 50 * time.Millisecond})
}

func kindOf(t *testing.T, err error) dbadapter.ErrorKind {
	t.Helper()
	var pe *Error
	if !errors.As(err, &pe) {
		t.Fatalf("not a *pgsession.Error: %v", err)
	}
	return pe.Kind
}

func TestASuperuserSwitchedToAPlainRoleIsRefused(t *testing.T) {
	e := newEnv(t)
	plain := e.role("")
	su := e.role("SUPERUSER", "GRANT "+plain.name+" TO %s")
	// a: the address says "act as the plain role"; options is not allowed in an address at all, so the
	// address is refused before anything connects, and the message says where the timeouts belong.
	u, _ := url.Parse(e.url(su))
	q := u.Query()
	q.Set("options", "--role="+plain.name)
	u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	_, err := open(t, u.String(), time.Second)
	if err == nil || kindOf(t, err) != dbadapter.ErrInvalidInput || !strings.Contains(err.Error(), "ALTER ROLE") {
		t.Fatalf("options form: %v", err)
	}
	// b: the role itself is set to act as the plain role (the guard on session_user and current_user)
	su2 := e.role("SUPERUSER", "GRANT "+plain.name+" TO %s", "ALTER ROLE %s SET role = "+plain.name)
	_, err = open(t, e.url(su2), time.Second)
	if err == nil || kindOf(t, err) != dbadapter.ErrUnsafeRole || !strings.Contains(err.Error(), "different role") {
		t.Fatalf("ALTER ROLE SET role form: %v", err)
	}
	if strings.Contains(err.Error(), su2.name) || strings.Contains(err.Error(), plain.name) {
		t.Errorf("a role name is in the message: %v", err)
	}
}

// The equality guard on its own: a login that is not a superuser, member of nothing unsafe, acting as another
// ordinary role. Nothing else in the checks would refuse it.
func TestARoleThatActsAsAnotherRoleIsRefused(t *testing.T) {
	e := newEnv(t)
	plain := e.role("")
	login := e.role("", "GRANT "+plain.name+" TO %s", "ALTER ROLE %s SET role = "+plain.name)
	_, err := open(t, e.url(login), time.Second)
	if err == nil || kindOf(t, err) != dbadapter.ErrUnsafeRole || !strings.Contains(err.Error(), "different role") {
		t.Fatalf("a role switch in effect was accepted: %v", err)
	}
}

func TestMembersOfTheFileAndProgramRolesAreRefused(t *testing.T) {
	e := newEnv(t)
	for _, pg := range []string{"pg_execute_server_program", "pg_write_server_files", "pg_read_server_files"} {
		r := e.role("", "GRANT "+pg+" TO %s")
		_, err := open(t, e.url(r), time.Second)
		if err == nil || kindOf(t, err) != dbadapter.ErrUnsafeRole || !strings.Contains(err.Error(), "pg_execute_server_program") {
			t.Errorf("%s: %v", pg, err)
		}
	}
	// membership through another role counts
	inner := e.role("", "GRANT pg_write_server_files TO %s")
	outer := e.role("", "GRANT "+inner.name+" TO %s")
	if _, err := open(t, e.url(outer), time.Second); err == nil {
		t.Error("an indirect member was accepted")
	}
}

func TestCreateRoleIsRefusedBeforePostgreSQL16AndAWarningFromThen(t *testing.T) {
	r := roleInfo{createRole: true}
	if refuse, _ := assess(r, 150009); refuse == "" || !strings.Contains(refuse, "CREATEROLE") {
		t.Errorf("version 15: %q", refuse)
	}
	if refuse, warns := assess(r, 160000); refuse != "" || len(warns) != 1 {
		t.Errorf("version 16: %q %v", refuse, warns)
	}
	if refuse, _ := assess(roleInfo{createDB: true}, 140000); refuse != "" {
		t.Errorf("CREATEDB alone must not be refused: %q", refuse)
	}
}

func TestAnOrdinaryRoleOpensWithNoWarningsAndHoldsTheLock(t *testing.T) {
	e := newEnv(t)
	r := e.role("")
	s, err := open(t, e.url(r), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(context.Background())
	if len(s.Warnings()) != 0 {
		t.Errorf("warnings: %v", s.Warnings())
	}
	if err := s.StillHeld(context.Background()); err != nil {
		t.Error(err)
	}
	var n int
	if err := e.admin.QueryRow(context.Background(), `select count(*) from pg_locks l join pg_stat_activity a on a.pid = l.pid where l.locktype='advisory' and a.application_name='launchway-db' and a.datname=$1`, e.db).Scan(&n); err != nil || n != 1 {
		t.Errorf("advisory locks held: %d %v", n, err)
	}
}

func TestASuperuserIsRefused(t *testing.T) {
	e := newEnv(t)
	r := e.role("SUPERUSER")
	_, err := open(t, e.url(r), time.Second)
	if err == nil || kindOf(t, err) != dbadapter.ErrUnsafeRole || !strings.Contains(err.Error(), "is a superuser") {
		t.Fatalf("%v", err)
	}
}

func TestAMemberOfASuperuserIsRefused(t *testing.T) {
	e := newEnv(t)
	su := e.role("SUPERUSER")
	r := e.role("", "GRANT "+su.name+" TO %s")
	_, err := open(t, e.url(r), time.Second)
	if err == nil || kindOf(t, err) != dbadapter.ErrUnsafeRole || !strings.Contains(err.Error(), "member") {
		t.Fatalf("%v", err)
	}
	if strings.Contains(err.Error(), su.name) || strings.Contains(err.Error(), r.name) {
		t.Errorf("a role name is in the message: %v", err)
	}
}

func TestZeroTimeoutsAreRefusedWithTheFix(t *testing.T) {
	e := newEnv(t)
	for _, setting := range []string{"lock_timeout", "statement_timeout"} {
		r := e.role("", "ALTER ROLE %s SET "+setting+" = 0")
		_, err := open(t, e.url(r), time.Second)
		if err == nil || kindOf(t, err) != dbadapter.ErrUnsafeRole {
			t.Fatalf("%s: %v", setting, err)
		}
		if !strings.Contains(err.Error(), "ALTER ROLE") || !strings.Contains(err.Error(), "SET "+setting+" =") {
			t.Errorf("%s: the message gives no fix: %v", setting, err)
		}
	}
	// a role with no setting at all inherits the server's 0
	r := e.role("", "ALTER ROLE %s RESET lock_timeout")
	if _, err := open(t, e.url(r), time.Second); err == nil || kindOf(t, err) != dbadapter.ErrUnsafeRole {
		t.Errorf("an unset lock_timeout was accepted: %v", err)
	}
}

func TestPowerThatIsNotNeededIsAWarning(t *testing.T) {
	e := newEnv(t)
	var version int
	if err := e.admin.QueryRow(context.Background(), "select current_setting('server_version_num')::int").Scan(&version); err != nil {
		t.Fatal(err)
	}
	if version < 160000 {
		t.Skip("CREATEROLE is refused, not warned about, before PostgreSQL 16")
	}
	r := e.role("CREATEROLE CREATEDB", "GRANT CONNECT ON DATABASE "+e.db+" TO PUBLIC")
	s, err := open(t, e.url(r), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(context.Background())
	all := strings.Join(s.Warnings(), "|")
	for _, want := range []string{"CREATEROLE", "CREATEDB", "PUBLIC"} {
		if !strings.Contains(all, want) {
			t.Errorf("no warning about %s: %v", want, s.Warnings())
		}
	}
}

func TestASecondHolderIsBusyAfterTheWaitAndGetsTheLockWhenItIsFree(t *testing.T) {
	e := newEnv(t)
	r := e.role("")
	a, err := open(t, e.url(r), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now()
	_, err = open(t, e.url(r), 700*time.Millisecond)
	if err == nil || kindOf(t, err) != dbadapter.ErrBusy {
		t.Fatalf("%v", err)
	}
	if d := time.Since(start); d < 500*time.Millisecond || d > 5*time.Second {
		t.Errorf("waited %s", d)
	}
	// a waiter gets the lock when the holder lets go
	got := make(chan error, 1)
	go func() {
		s, err := open(t, e.url(r), 10*time.Second)
		if err == nil {
			s.Close(context.Background())
		}
		got <- err
	}()
	time.Sleep(300 * time.Millisecond)
	a.Close(context.Background())
	select {
	case err := <-got:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the waiter never got the lock")
	}
}

func TestADifferentDatabaseHasADifferentLock(t *testing.T) {
	e1, e2 := newEnv(t), newEnv(t)
	a, err := open(t, e1.url(e1.role("")), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close(context.Background())
	b, err := open(t, e2.url(e2.role("")), time.Second)
	if err != nil {
		t.Fatalf("the lock of one database blocked another: %v", err)
	}
	b.Close(context.Background())
}

func TestAKilledSessionFreesTheLock(t *testing.T) {
	e := newEnv(t)
	r := e.role("")
	a, err := open(t, e.url(r), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	// the helper dies: its socket is closed with no unlock
	_ = a.conn.PgConn().Conn().Close()
	b, err := open(t, e.url(r), 10*time.Second)
	if err != nil {
		t.Fatalf("a dead session still holds the lock: %v", err)
	}
	b.Close(context.Background())
	// the server ends the session (an administrator, a failover)
	c, err := open(t, e.url(r), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	e.exec("select pg_terminate_backend(pid) from pg_stat_activity where application_name = 'launchway-db' and datname = '" + e.db + "'")
	d, err := open(t, e.url(r), 10*time.Second)
	if err != nil {
		t.Fatalf("a terminated session still holds the lock: %v", err)
	}
	d.Close(context.Background())
	if err := c.StillHeld(context.Background()); err == nil {
		t.Error("StillHeld did not notice that the session was gone")
	}
}

func TestWaitingStopsWhenTheContextIsCancelled(t *testing.T) {
	e := newEnv(t)
	r := e.role("")
	a, err := open(t, e.url(r), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close(context.Background())
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = Open(ctx, Options{URL: e.url(r), LockWait: time.Minute, PollInterval: 50 * time.Millisecond})
	if err == nil || time.Since(start) > 5*time.Second {
		t.Fatalf("%v after %s", err, time.Since(start))
	}
}

func TestErrorsNeverHoldTheAddressPasswordHostOrUser(t *testing.T) {
	e := newEnv(t)
	r := e.role("")
	good, _ := url.Parse(e.url(r))
	wrongPW := *good
	wrongPW.User = url.UserPassword(r.name, "wrong-password-xyz")
	noServer := *good
	noServer.Host = "127.0.0.1:1"
	noDB := *good
	noDB.Path = "/no_such_db_" + rnd()
	for name, raw := range map[string]string{"wrong password": wrongPW.String(), "no server": noServer.String(), "no database": noDB.String()} {
		_, err := open(t, raw, time.Second)
		if err == nil {
			t.Errorf("%s: opened", name)
			continue
		}
		if k := kindOf(t, err); k != dbadapter.ErrUnavailable {
			t.Errorf("%s: kind %s, want unavailable (nothing was touched)", name, k)
		}
		msg := err.Error()
		u, _ := url.Parse(raw)
		pw, _ := u.User.Password()
		for _, bad := range []string{raw, pw, u.User.Username(), u.Hostname(), u.Host} {
			if bad != "" && strings.Contains(msg, bad) {
				t.Errorf("%s: %q is in the error: %s", name, bad, msg)
			}
		}
	}
}

func TestNormalise(t *testing.T) {
	got, err := Normalise("postgresql+asyncpg://app:pw@db.example:5432/shop?ssl=true&application_name=x%20y")
	if err != nil || got != "postgresql://app:pw@db.example:5432/shop?application_name=x%20y&sslmode=verify-full" {
		t.Errorf("%q %v", got, err)
	}
	for in, want := range map[string]string{
		"postgres://h.example/d?ssl=false":                  "postgres://h.example/d?sslmode=disable",
		"postgres://h.example/d?ssl=1":                      "postgres://h.example/d?sslmode=verify-full",
		"postgres://h.example/d?ssl=on":                     "postgres://h.example/d?sslmode=verify-full",
		"postgresql://h.example/d?ssl=true&sslmode=require": "postgresql://h.example/d?sslmode=require",
		"postgresql://localhost/d":                          "postgresql://localhost/d",
		"postgresql://127.0.0.1:5/d":                        "postgresql://127.0.0.1:5/d",
		"postgresql://[::1]/d":                              "postgresql://[::1]/d",
		"postgresql:///d?host=":                             "",
	} {
		got, err := Normalise(in)
		if want == "" {
			if err == nil {
				t.Errorf("%q: accepted as %q", in, got)
			}
			continue
		}
		if err != nil || got != want {
			t.Errorf("%q: %q %v, want %q", in, got, err, want)
		}
	}
	// refused, with a message that has no address in it and says how to fix it
	for in, fix := range map[string]string{
		"postgresql://app:longsecretpw@db.example/shop":                                                "sslmode=verify-full",
		"postgresql://app:longsecretpw@db.example/shop?lock_timeout=5s":                                "not allowed",
		"postgresql://app:longsecretpw@db.example/shop?sslmode=sometimes":                              "sslmode",
		"postgresql://app:longsecretpw@db.example/shop?role=x&sslmode=disable":                         "not allowed",
		"postgresql://app:longsecretpw@db.example/shop?options=-c%20lock_timeout%3D5s&sslmode=disable": "ALTER ROLE",
		"postgresql://app:longsecretpw@db.example/shop?options=--role%3Dplain&sslmode=disable":         "ALTER ROLE",
	} {
		_, err := Normalise(in)
		if err == nil || !strings.Contains(err.Error(), fix) || strings.Contains(err.Error(), "longsecretpw") || strings.Contains(err.Error(), "db.example") {
			t.Errorf("%q: %v", in, err)
		}
	}
	if _, err := Open(context.Background(), Options{URL: "postgresql://u:longsecretpw@db.example/d?bogus=1"}); err == nil || kindOf(t, err) != dbadapter.ErrInvalidInput {
		t.Errorf("a refused address is invalid_input: %v", err)
	}
	for _, bad := range []string{"mysql://u:longsecretpw@h/d", "sqlite:///x.db", "nonsense", ""} {
		if _, err := Normalise(bad); err == nil || strings.Contains(err.Error(), "longsecretpw") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestStillHeldChecksOurKeyNotAnyLock(t *testing.T) {
	e := newEnv(t)
	r := e.role("")
	s, err := open(t, e.url(r), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(context.Background())
	ctx := context.Background()
	if err := s.StillHeld(ctx); err != nil {
		t.Fatal(err)
	}
	// our lock is let go, another advisory lock is taken on the same connection
	if _, err := s.conn.Exec(ctx, `select pg_advisory_unlock($1::int, $2::int)`, LockClass, s.lockObj); err != nil {
		t.Fatal(err)
	}
	if _, err := s.conn.Exec(ctx, `select pg_advisory_lock(12345)`); err != nil {
		t.Fatal(err)
	}
	if err := s.StillHeld(ctx); err == nil {
		t.Fatal("StillHeld accepted another advisory lock for ours")
	}
}

func TestAnApplicationsOwnBigintLockDoesNotCollide(t *testing.T) {
	e := newEnv(t)
	r := e.role("")
	ctx := context.Background()
	app, err := pgx.Connect(ctx, e.url(r))
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close(ctx)
	// every bigint key an application could pick that the old scheme used
	if _, err := app.Exec(ctx, `select pg_advisory_lock(hashtext('launchway-db:' || current_database())::bigint)`); err != nil {
		t.Fatal(err)
	}
	s, err := open(t, e.url(r), time.Second)
	if err != nil {
		t.Fatalf("an application's bigint lock blocked the helper: %v", err)
	}
	s.Close(ctx)
}

// The driver reads PG* variables of the helper's own environment, and a step can set them. The timeouts the
// check sees must be the role's, so any of them that could change what the check sees is refused, before
// anything connects, and the message names the variable and never its value.
func TestPGVariablesInTheHelpersEnvironmentAreRefused(t *testing.T) {
	e := newEnv(t)
	zero := e.role("", "ALTER ROLE %s SET lock_timeout = 0")
	svc := filepath.Join(t.TempDir(), "svc.conf")
	if err := os.WriteFile(svc, []byte("[x]\nlock_timeout=5s\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, vars := range map[string]map[string]string{
		"PGOPTIONS":     {"PGOPTIONS": "-c lock_timeout=5s-secretvalue"},
		"PGSERVICEFILE": {"PGSERVICEFILE": svc, "PGSERVICE": "x"},
		"PGSERVICE":     {"PGSERVICE": "x"},
		"PGHOST":        {"PGHOST": "other.example"},
		"PGPASSFILE":    {"PGPASSFILE": "/nonexistent"},
		"PGTZ":          {"PGTZ": "UTC"},
	} {
		for k, v := range vars {
			t.Setenv(k, v)
		}
		_, err := open(t, e.url(zero), time.Second)
		if err == nil || kindOf(t, err) != dbadapter.ErrInvalidInput || !strings.Contains(err.Error(), name) {
			t.Errorf("%s: %v", name, err)
		} else if strings.Contains(err.Error(), "secretvalue") || strings.Contains(err.Error(), svc) {
			t.Errorf("%s: a value is in the message: %v", name, err)
		}
		for k := range vars {
			os.Unsetenv(k)
		}
	}
	// what is allowed does not stop a run (the role's own timeouts still apply)
	t.Setenv("PGSSLMODE", "disable")
	t.Setenv("PGAPPNAME", "x")
	ok := e.role("")
	if s, err := open(t, e.url(ok), time.Second); err != nil {
		t.Errorf("an allowed variable stopped the run: %v", err)
	} else {
		s.Close(context.Background())
	}
}

func TestRuntimeParametersFromAnywhereElseAreRefused(t *testing.T) {
	if err := checkRuntimeParams(map[string]string{"application_name": "x"}); err != nil {
		t.Errorf("application_name: %v", err)
	}
	for _, k := range []string{"lock_timeout", "options", "statement_timeout", "role", "search_path"} {
		err := checkRuntimeParams(map[string]string{k: "secretvalue"})
		if err == nil || !strings.Contains(err.Error(), k) || strings.Contains(err.Error(), "secretvalue") {
			t.Errorf("%s: %v", k, err)
		}
	}
}

// pgx must not look in the home directory for a service file or a password file (os.UserHomeDir reads HOME,
// which a step can set, so ~/.pg_service.conf and ~/.pgpass could be a step's own files). The address the
// driver is given names empty files for both, which win over the defaults; an address cannot name either.
func TestTheHomeDirectoryIsNotConsulted(t *testing.T) {
	got := driverAddress("postgresql://u:pw@h.example/d?sslmode=disable")
	for _, want := range []string{"passfile=" + os.DevNull, "servicefile=" + os.DevNull} {
		if !strings.Contains(got, want) {
			t.Errorf("%q is not in %q", want, got)
		}
	}
	if got := driverAddress("postgresql://u:pw@h.example/d"); !strings.Contains(got, "?passfile=") {
		t.Errorf("an address with no query: %q", got)
	}
	for _, k := range []string{"passfile", "servicefile", "service"} {
		if _, err := Normalise("postgresql://u:longsecretpw@h.example/d?sslmode=disable&" + k + "=x"); err == nil {
			t.Errorf("%s in the address was accepted", k)
		}
	}
}

// If a variable got past the first check, the settings the driver took from it are still refused, and a
// service named by the environment is looked for in no file but the empty one.
func TestTheDriversOwnSettingsAreCheckedAfterParsing(t *testing.T) {
	svc := filepath.Join(t.TempDir(), "svc.conf")
	if err := os.WriteFile(svc, []byte("[x]\nlock_timeout=5s\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PGOPTIONS", "-c lock_timeout=5s")
	_, err := driverConfig("postgresql://u:pw@h.example/d?sslmode=disable", nil)
	if err == nil || !strings.Contains(err.Error(), "options") || strings.Contains(err.Error(), "5s") {
		t.Errorf("PGOPTIONS after the first check: %v", err)
	}
	os.Unsetenv("PGOPTIONS")
	t.Setenv("PGSERVICE", "x")
	t.Setenv("PGSERVICEFILE", svc) // the address's servicefile=/dev/null wins over the environment
	_, err = driverConfig("postgresql://u:pw@h.example/d?sslmode=disable", nil)
	if err == nil || strings.Contains(err.Error(), "lock_timeout") {
		t.Errorf("a service file was read: %v", err)
	}
}
