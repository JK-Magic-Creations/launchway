package pgsession

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/url"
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
	got, err := Normalise("postgresql+asyncpg://app:pw@db.example:5432/shop?ssl=require&application_name=x")
	if err != nil || !strings.HasPrefix(got, "postgresql://app:pw@db.example:5432/shop?") ||
		!strings.Contains(got, "sslmode=require") || strings.Contains(got, "ssl=") || strings.Contains(got, "asyncpg") {
		t.Errorf("%q %v", got, err)
	}
	got, _ = Normalise("postgres://h/d?ssl=false")
	if !strings.Contains(got, "sslmode=disable") {
		t.Errorf("%q", got)
	}
	got, _ = Normalise("postgresql://h/d?ssl=true&sslmode=verify-full")
	if !strings.Contains(got, "sslmode=verify-full") || strings.Contains(got, "ssl=") {
		t.Errorf("an explicit sslmode must win: %q", got)
	}
	for _, bad := range []string{"mysql://u:longsecretpw@h/d", "sqlite:///x.db", "nonsense", ""} {
		if _, err := Normalise(bad); err == nil || strings.Contains(err.Error(), "longsecretpw") {
			t.Errorf("%q: %v", bad, err)
		}
	}
}

func TestASuperuserSwitchedToAPlainRoleIsRefused(t *testing.T) {
	e := newEnv(t)
	plain := e.role("")
	su := e.role("SUPERUSER", "GRANT "+plain.name+" TO %s")
	// a: the address says "act as the plain role"
	u, _ := url.Parse(e.url(su))
	q := u.Query()
	q.Set("options", "--role="+plain.name)
	u.RawQuery = strings.ReplaceAll(q.Encode(), "+", "%20")
	_, err := open(t, u.String(), time.Second)
	if err == nil || kindOf(t, err) != dbadapter.ErrUnsafeRole || !strings.Contains(err.Error(), "different role") {
		t.Fatalf("options form: %v", err)
	}
	// b: the role itself is set to act as the plain role
	su2 := e.role("SUPERUSER", "GRANT "+plain.name+" TO %s", "ALTER ROLE %s SET role = "+plain.name)
	_, err = open(t, e.url(su2), time.Second)
	if err == nil || kindOf(t, err) != dbadapter.ErrUnsafeRole || !strings.Contains(err.Error(), "different role") {
		t.Fatalf("ALTER ROLE SET role form: %v", err)
	}
	if strings.Contains(err.Error(), su2.name) || strings.Contains(err.Error(), plain.name) {
		t.Errorf("a role name is in the message: %v", err)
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
