// Package pgtest is the SQL that administers a throwaway PostgreSQL server for the tests (internal/testdb, template mode): the
// roles, the template database, the clones, the locks. It is a package of the store because SQL belongs there
// (docs/development/the-wall.md); it holds no query of the product's data and imports nothing of the store.
package pgtest

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"time"

	"github.com/jackc/pgx/v5/pgconn"
	_ "github.com/jackc/pgx/v5/stdlib"
)

// DB is a pool of connections to a server.
type DB = sql.DB

// Server is a throwaway server and a superuser of it, which is used only to make roles and databases.
type Server struct {
	base  *url.URL
	admin *sql.DB // two connections at most
}

// withName gives the helper's own connections a name, so that they are not taken for a server of an older release.
func withName(u *url.URL) *url.URL {
	c := *u
	q := c.Query()
	if q.Get("application_name") == "" {
		q.Set("application_name", "launchway-test")
	}
	c.RawQuery = q.Encode()
	return &c
}

// Open connects to the server at base, which must be a superuser's address.
func Open(base string) (*Server, error) {
	u, err := url.Parse(base)
	if err != nil {
		return nil, err
	}
	admin, err := sql.Open("pgx", withName(u).String())
	if err != nil {
		return nil, err
	}
	admin.SetMaxOpenConns(2)
	admin.SetMaxIdleConns(2)
	var super bool
	if err := admin.QueryRow(`SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&super); err != nil {
		admin.Close()
		return nil, err
	}
	if !super {
		admin.Close()
		return nil, errors.New("the user must be a superuser: it only makes the roles and the databases")
	}
	return &Server{base: u, admin: admin}, nil
}

// Admin is the pool of the superuser, for the few tests whose subject is a role or a server setting.
func (s *Server) Admin() *DB { return s.admin }

// Addr is the address of database db on the server, connecting as role (whose password is its name).
func (s *Server) Addr(role, db string) string {
	c := *s.base
	c.User = url.UserPassword(role, role)
	c.Path = "/" + db
	return withName(&c).String()
}

// Exec runs one statement as the superuser.
func (s *Server) Exec(q string) error {
	_, err := s.admin.Exec(q)
	return err
}

// ExecIn runs statements as the superuser connected to database db.
func (s *Server) ExecIn(db string, qs []string) error {
	su := *s.base
	su.Path = "/" + db
	c, err := sql.Open("pgx", withName(&su).String())
	if err != nil {
		return err
	}
	defer c.Close()
	for _, q := range qs {
		if _, err := c.Exec(q); err != nil {
			return err
		}
	}
	return nil
}

// WithLock runs f holding the advisory lock (class, object) on a connection of its own.
func (s *Server) WithLock(class, object int, f func() error) error {
	ctx := context.Background()
	conn, err := s.admin.Conn(ctx)
	if err != nil {
		return err
	}
	defer conn.Close()
	if _, err := conn.ExecContext(ctx, `SELECT pg_advisory_lock($1, $2)`, class, object); err != nil {
		return err
	}
	defer conn.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1, $2)`, class, object)
	return f()
}

// Lock takes the advisory lock (class, object) until the returned function is called. It uses a connection outside the two of
// the pool: a test that waits for the lock must not hold the connection the test that has it needs.
func (s *Server) Lock(class, object int) (unlock func(), err error) {
	db, err := sql.Open("pgx", withName(s.base).String())
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err := db.ExecContext(context.Background(), `SELECT pg_advisory_lock($1, $2)`, class, object); err != nil {
		db.Close()
		return nil, err
	}
	return func() {
		db.ExecContext(context.Background(), `SELECT pg_advisory_unlock($1, $2)`, class, object)
		db.Close()
	}, nil
}

// MakeRole creates role (or alters it, so that its attributes are what the tests rely on) with the attributes and the
// password equal to its name.
func (s *Server) MakeRole(role, attributes string) error {
	var n int
	if err := s.admin.QueryRow(`SELECT count(*) FROM pg_roles WHERE rolname = $1`, role).Scan(&n); err != nil {
		return err
	}
	verb := "ALTER"
	if n == 0 {
		verb = "CREATE"
	}
	return s.Exec(verb + ` ROLE ` + role + ` ` + attributes + ` PASSWORD '` + role + `'`)
}

// Exists reports whether database name is there.
func (s *Server) Exists(name string) (bool, error) {
	var n int
	err := s.admin.QueryRow(`SELECT count(*) FROM pg_database WHERE datname = $1`, name).Scan(&n)
	return n > 0, err
}

// Create makes database name from template, owned by owner, trying again while another session still holds the template.
func (s *Server) Create(name, template, owner string) error {
	var err error
	for i := 0; i < 50; i++ {
		err = s.Exec(`CREATE DATABASE ` + name + ` TEMPLATE ` + template + ` OWNER ` + owner)
		var pe *pgconn.PgError
		if err == nil || !errors.As(err, &pe) || pe.Code != "55006" {
			return err
		}
		time.Sleep(100 * time.Millisecond)
	}
	return err
}

// Drop removes database name, ending any session still on it.
func (s *Server) Drop(name string) error {
	return s.Exec(`DROP DATABASE IF EXISTS ` + name + ` WITH (FORCE)`)
}

// Seal makes database name a template that nothing may connect to: a connection to a template stops every clone of it.
func (s *Server) Seal(name string) error {
	return s.Exec(`ALTER DATABASE ` + name + ` WITH ALLOW_CONNECTIONS false IS_TEMPLATE true`)
}

// Rename renames a database.
func (s *Server) Rename(from, to string) error {
	return s.Exec(`ALTER DATABASE ` + from + ` RENAME TO ` + to)
}

// Collect drops what an earlier run that was killed left on the server: databases whose name matches one of the patterns
// (a LIKE pattern, with its age) and are older than that age. A template is made an ordinary database first. keep is never
// dropped.
func (s *Server) Collect(keep string, patterns map[string]time.Duration) {
	for pat, age := range patterns {
		rows, err := s.admin.Query(`SELECT datname, datistemplate FROM pg_database WHERE datname LIKE $1 AND datname <> $2
			AND (pg_stat_file('base/' || oid || '/PG_VERSION')).modification < now() - make_interval(secs => $3)`, pat, keep, age.Seconds())
		if err != nil {
			continue
		}
		var names []string
		var tmpl []bool
		for rows.Next() {
			var n string
			var b bool
			if rows.Scan(&n, &b) == nil {
				names, tmpl = append(names, n), append(tmpl, b)
			}
		}
		rows.Close()
		for i, n := range names {
			if tmpl[i] {
				s.Exec(`ALTER DATABASE ` + n + ` WITH IS_TEMPLATE false`)
			}
			s.Drop(n)
		}
	}
}

// Stamp says what state the meta table of the database at addr is in: the transaction ids of its rows change when anything
// writes one of them. "?" when it cannot say.
func Stamp(addr string) string {
	db, err := sql.Open("pgx", addr)
	if err != nil {
		return "?"
	}
	defer db.Close()
	var s sql.NullString
	if err := db.QueryRow(`SELECT string_agg(key || xmin::text, ',' ORDER BY key) FROM meta`).Scan(&s); err != nil {
		return "?"
	}
	return s.String
}

// Describe is a one-line description of the server, for messages.
func (s *Server) Describe() string { return fmt.Sprintf("%s@%s", s.base.User.Username(), s.base.Host) }
