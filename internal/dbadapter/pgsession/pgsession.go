// Package pgsession is the helper's own connection to the PostgreSQL database
// it is about to change. It does three things before the migration engine is
// started, and holds the third until the helper is done:
//
//   - it refuses a role with more power than a migration needs (a superuser, or
//     a member of one) and a role that has no lock or statement timeout, so that
//     a migration cannot wait for a lock forever;
//   - it reports, as warnings, power the role could do without (CREATEROLE,
//     CREATEDB) and a database that anyone may connect to;
//   - it takes a PostgreSQL advisory lock named after the database, waiting up to
//     a limit, so that two helpers do not migrate the same database together.
//
// The lock belongs to the connection. It is released by Close, and by the
// server when the connection ends for any reason: the helper is killed (the
// operating system closes the socket) or the network is lost (TCP keepalives,
// set on both ends, end the connection within about a minute).
//
// Every error this package returns has been scrubbed of the address, the
// password in each form, the host and the user: the driver's own errors name
// them.
package pgsession

import (
	"context"
	"errors"
	"fmt"
	"math/rand/v2"
	"net"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/jk-magic-creations/launchway/internal/dbadapter"
)

// Defaults.
const (
	DefaultLockWait     = 10 * time.Minute
	DefaultPollInterval = time.Second
	ConnectTimeout      = 30 * time.Second
	queryTimeout        = 30 * time.Second
)

// Options for Open.
type Options struct {
	URL          string        // the database address; a "+driver" scheme is accepted
	LockWait     time.Duration // how long to wait for the lock; DefaultLockWait when zero
	PollInterval time.Duration // between tries for the lock; DefaultPollInterval when zero
	// Secrets lists more text to hide in errors.
	Secrets []string
}

// Error is a refusal or a failure, with the kind the result will carry.
type Error struct {
	Kind    dbadapter.ErrorKind
	Message string
}

func (e *Error) Error() string { return e.Message }

// Session is an open connection that holds the advisory lock.
type Session struct {
	conn     *pgx.Conn
	lockKey  int64
	clean    func(string) string
	warnings []string
}

// Warnings are things the checks found that do not stop the run.
func (s *Session) Warnings() []string { return s.warnings }

// Normalise returns the address in the form the driver reads: without a
// "+driver" part in the scheme (postgresql+asyncpg:// is postgresql://), and
// with the "ssl" parameter of asyncpg turned into "sslmode". It returns an
// error, which never contains the address, when the address is not a
// PostgreSQL address or cannot be parsed.
func Normalise(raw string) (string, error) {
	if dbadapter.Family(raw) != "postgresql" {
		return "", errors.New("the database address is not a PostgreSQL address")
	}
	i := strings.Index(raw, "://")
	scheme, _, _ := strings.Cut(raw[:i], "+")
	u, err := url.Parse(scheme + raw[i:])
	if err != nil {
		return "", errors.New("the database address cannot be parsed")
	}
	q := u.Query()
	if v, ok := q["ssl"]; ok && len(v) > 0 {
		delete(q, "ssl")
		if q.Get("sslmode") == "" {
			switch strings.ToLower(v[0]) {
			case "true", "1", "require", "on":
				q.Set("sslmode", "require")
			case "false", "0", "disable", "off":
				q.Set("sslmode", "disable")
			default:
				q.Set("sslmode", strings.ToLower(v[0]))
			}
		}
	}
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Open connects, runs the checks and takes the lock. On any error nothing is
// held. The error is an *Error.
func Open(ctx context.Context, opts Options) (*Session, error) {
	secrets := append(dbadapter.URLSecrets(opts.URL), opts.Secrets...)
	host, user := dbadapter.URLIdentity(opts.URL)
	clean := func(s string) string {
		return dbadapter.ScrubIdentity(dbadapter.Scrub(s, secrets...), host, user)
	}
	fail := func(kind dbadapter.ErrorKind, msg string) (*Session, error) {
		return nil, &Error{Kind: kind, Message: clean(msg)}
	}
	norm, err := Normalise(opts.URL)
	if err != nil {
		return fail(dbadapter.ErrFailed, err.Error())
	}
	cfg, err := pgx.ParseConfig(norm)
	if err != nil {
		return fail(dbadapter.ErrFailed, "the database address cannot be parsed")
	}
	cfg.ConnectTimeout = ConnectTimeout
	cfg.DialFunc = (&net.Dialer{Timeout: ConnectTimeout, KeepAlive: 15 * time.Second}).DialContext
	if cfg.RuntimeParams == nil {
		cfg.RuntimeParams = map[string]string{}
	}
	cfg.RuntimeParams["application_name"] = "launchway-db"
	// the server ends a connection whose client has vanished within about a minute, and frees the lock
	cfg.RuntimeParams["tcp_keepalives_idle"] = "20"
	cfg.RuntimeParams["tcp_keepalives_interval"] = "10"
	cfg.RuntimeParams["tcp_keepalives_count"] = "3"

	conn, err := pgx.ConnectConfig(ctx, cfg)
	if err != nil {
		return fail(dbadapter.ErrFailed, "could not connect to the database: "+errText(err))
	}
	s := &Session{conn: conn, clean: clean}
	ok := false
	defer func() {
		if !ok {
			_ = conn.Close(context.WithoutCancel(ctx))
		}
	}()

	if e := s.check(ctx); e != nil {
		return nil, e
	}
	if e := s.lock(ctx, orDur(opts.LockWait, DefaultLockWait), orDur(opts.PollInterval, DefaultPollInterval)); e != nil {
		return nil, e
	}
	ok = true
	return s, nil
}

func orDur(v, d time.Duration) time.Duration {
	if v <= 0 {
		return d
	}
	return v
}

// errText is the driver's message without the parts that name the server.
func errText(err error) string {
	var pe *pgconn.PgError
	if errors.As(err, &pe) {
		return fmt.Sprintf("%s (SQLSTATE %s)", pe.Message, pe.Code)
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "timed out"
	}
	if errors.Is(err, context.Canceled) {
		return "stopped"
	}
	return err.Error()
}

func (s *Session) fail(kind dbadapter.ErrorKind, msg string) *Error {
	return &Error{Kind: kind, Message: s.clean(msg)}
}

func (s *Session) query(ctx context.Context, sql string, args []any, dest ...any) error {
	ctx, cancel := context.WithTimeout(ctx, queryTimeout)
	defer cancel()
	return s.conn.QueryRow(ctx, sql, args...).Scan(dest...)
}

// roleInfo is what the checks need to know about one role.
type roleInfo struct {
	name                string
	super               bool
	memberOfSuper       bool // can SET ROLE to a superuser
	memberOfFileProgram bool // member of pg_execute_server_program, pg_write_server_files or pg_read_server_files
	createRole          bool
	createDB            bool
}

// assess decides what a role may do. It returns the reason to refuse, or the
// warnings. version is server_version_num. The roles named pg_execute_server_program,
// pg_write_server_files and pg_read_server_files are refused because
// PostgreSQL's own documentation says they can be used to gain superuser
// access. Before PostgreSQL 16 a role with CREATEROLE can grant itself any
// role, those included, so there it is refused; from 16 on it is a warning.
func assess(r roleInfo, version int) (refuse string, warnings []string) {
	switch {
	case r.super:
		return "the database role is a superuser; a migration must run as a role that owns its objects and nothing more", nil
	case r.memberOfSuper:
		return "the database role is a member of a superuser role and can SET ROLE to it; remove the membership", nil
	case r.memberOfFileProgram:
		return "the database role is a member of pg_execute_server_program, pg_write_server_files or pg_read_server_files, which can be used to become a superuser; remove the membership", nil
	case r.createRole && version < 160000:
		return "the database role has CREATEROLE, and before PostgreSQL 16 it can grant itself any role, superuser-grade ones included; remove it", nil
	}
	if r.createRole {
		warnings = append(warnings, "the database role can create roles (CREATEROLE)")
	}
	if r.createDB {
		warnings = append(warnings, "the database role can create databases (CREATEDB)")
	}
	return "", warnings
}

// check runs the role and timeout checks. Nothing is changed. Both the role
// the session logged in as (session_user) and the role it acts as
// (current_user) are checked, and they must be the same: a login that was
// switched to a plain role by "options=--role=…" or "ALTER ROLE … SET role"
// can switch back with RESET ROLE.
func (s *Session) check(ctx context.Context) *Error {
	var sessionUser, currentUser string
	var version int
	var publicConnect bool
	if err := s.query(ctx, `select session_user::text, current_user::text, current_setting('server_version_num')::int,
       exists (select 1 from pg_database d, aclexplode(coalesce(d.datacl, acldefault('d', d.datdba))) a
               where d.datname = current_database() and a.grantee = 0 and a.privilege_type = 'CONNECT')`,
		nil, &sessionUser, &currentUser, &version, &publicConnect); err != nil {
		return s.fail(dbadapter.ErrFailed, "could not read the session's role: "+errText(err))
	}
	if sessionUser != currentUser {
		return s.fail(dbadapter.ErrUnsafeRole, "the session acts as a different role than it logged in as (options=--role=…, or ALTER ROLE … SET role); the login role would be checked, not the acting one, and the session can switch back; connect as the migration role itself")
	}
	var createRoleWarn, createDBWarn bool
	for _, name := range []string{currentUser} { // equal to session_user here: the check above refused otherwise
		var r roleInfo
		r.name = name
		err := s.query(ctx, `
select r.rolsuper,
       exists (select 1 from pg_roles s where s.rolsuper and s.oid <> r.oid and pg_has_role(r.oid, s.oid, 'MEMBER')),
       exists (select 1 from pg_roles p where p.rolname in ('pg_execute_server_program', 'pg_write_server_files', 'pg_read_server_files')
               and pg_has_role(r.oid, p.oid, 'MEMBER')),
       r.rolcreaterole, r.rolcreatedb
from pg_roles r where r.rolname = $1`, []any{name}, &r.super, &r.memberOfSuper, &r.memberOfFileProgram, &r.createRole, &r.createDB)
		if err != nil {
			return s.fail(dbadapter.ErrFailed, "could not read the role's privileges: "+errText(err))
		}
		refuse, _ := assess(r, version)
		if refuse != "" {
			return s.fail(dbadapter.ErrUnsafeRole, refuse)
		}
		createRoleWarn = createRoleWarn || r.createRole
		createDBWarn = createDBWarn || r.createDB
	}
	if createRoleWarn {
		s.warnings = append(s.warnings, "the database role can create roles (CREATEROLE)")
	}
	if createDBWarn {
		s.warnings = append(s.warnings, "the database role can create databases (CREATEDB)")
	}
	if publicConnect {
		s.warnings = append(s.warnings, "every role may connect to this database (CONNECT is granted to PUBLIC)")
	}
	var lockTO, stmtTO string
	if err := s.query(ctx, `select current_setting('lock_timeout'), current_setting('statement_timeout')`, nil, &lockTO, &stmtTO); err != nil {
		return s.fail(dbadapter.ErrFailed, "could not read the timeouts: "+errText(err))
	}
	for _, t := range []struct{ name, val string }{{"lock_timeout", lockTO}, {"statement_timeout", stmtTO}} {
		if zero(t.val) {
			return s.fail(dbadapter.ErrUnsafeRole, fmt.Sprintf(
				"%s is 0, so a migration could wait without limit; set it on the role, for example: ALTER ROLE <migration role> SET %s = '%s'",
				t.name, t.name, map[string]string{"lock_timeout": "5s", "statement_timeout": "15min"}[t.name]))
		}
	}
	return nil
}

// zero says whether a PostgreSQL time setting means "no limit".
func zero(v string) bool {
	v = strings.TrimSpace(v)
	if v == "" {
		return false
	}
	for _, r := range v {
		if r != '0' && !(r >= 'a' && r <= 'z') {
			return false
		}
	}
	return strings.HasPrefix(v, "0")
}

// lock takes the advisory lock, trying until wait is over.
func (s *Session) lock(ctx context.Context, wait, poll time.Duration) *Error {
	var key int64
	if err := s.query(ctx, `select hashtext('launchway-db:' || current_database())::bigint`, nil, &key); err != nil {
		return s.fail(dbadapter.ErrFailed, "could not compute the lock key: "+errText(err))
	}
	s.lockKey = key
	deadline := time.Now().Add(wait)
	for {
		var got bool
		if err := s.query(ctx, `select pg_try_advisory_lock($1)`, []any{key}, &got); err != nil {
			return s.fail(dbadapter.ErrFailed, "could not take the lock: "+errText(err))
		}
		if got {
			return nil
		}
		if !time.Now().Add(poll).Before(deadline) {
			return s.fail(dbadapter.ErrBusy, fmt.Sprintf("another database change holds the lock; gave up after %s", wait))
		}
		sleep := poll + time.Duration(rand.Int64N(int64(poll)/2+1))
		select {
		case <-ctx.Done():
			return s.fail(dbadapter.ErrFailed, "stopped while waiting for the lock")
		case <-time.After(sleep):
		}
	}
}

// StillHeld checks that the connection is alive and still holds the lock. Call
// it before a step that must not run without the lock.
func (s *Session) StillHeld(ctx context.Context) error {
	var n int
	if s.conn == nil {
		return &Error{Kind: dbadapter.ErrFailed, Message: "the lock connection is closed"}
	}
	err := s.query(ctx, `select count(*) from pg_locks where locktype = 'advisory' and pid = pg_backend_pid() and granted`, nil, &n)
	if err != nil {
		return &Error{Kind: dbadapter.ErrFailed, Message: s.clean("the lock connection is gone: " + errText(err))}
	}
	if n == 0 {
		return &Error{Kind: dbadapter.ErrFailed, Message: "the database lock is no longer held"}
	}
	return nil
}

// Close releases the lock and closes the connection. It is safe to call twice.
func (s *Session) Close(ctx context.Context) {
	if s == nil || s.conn == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer cancel()
	_, _ = s.conn.Exec(ctx, `select pg_advisory_unlock_all()`)
	_ = s.conn.Close(ctx)
	s.conn = nil
}
