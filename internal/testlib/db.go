package testlib

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"sort"
	"strings"
	"sync"
	"testing"
	"text/template"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data/setup"
)

// The three logins of the data layer, as the setup script names them. Their passwords on a throwaway server are
// their names.
const (
	OwnerLogin = "lw_owner"
	AppLogin   = "lw_app"
	ReadLogin  = "lw_read"
)

//go:embed roles.sql
var rolesSQL string

//go:embed ddl/*.sql
var ddlFiles embed.FS

// serverLockKey is the advisory lock that serialises making the shared template across test binaries.
const serverLockKey = 0x6c77_6b65_726e_656c

// Database returns a pool on a fresh, migrated database that only this test uses, connected as the APPLICATION login
// (the one the server runs as: it owns nothing and runs no DDL), so a test runs under the restrictions production does.
// Each source is a file system with a migrations/ directory of plain .sql files, applied in file-name order as the owner
// login. The first call of a test binary builds a template database from the setup script and the migrations (or finds
// the one an earlier binary built: it is named by a hash of everything that went into it); every call then clones the
// template, which takes milliseconds. The clone is dropped when the test ends.
func Database(t testing.TB, migrations ...fs.FS) *pgxpool.Pool {
	t.Helper()
	return clone(t, AppLogin, migrations)
}

// EmptyDatabase returns a pool on a fresh database that has the three logins and the setup script applied and no
// migration, connected as the OWNER login: for the tests of the migration runner itself.
func EmptyDatabase(t testing.TB) *pgxpool.Pool {
	t.Helper()
	return clone(t, OwnerLogin, nil)
}

// LoginPool returns a pool on the database of a pool Database gave, connected as another of the three logins.
func LoginPool(t testing.TB, db *pgxpool.Pool, login string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), loginURL(NeedPostgres(t), login, db.Config().ConnConfig.Database))
	if err != nil {
		t.Fatalf("connect as %s: %v", login, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func clone(t testing.TB, login string, migrations []fs.FS) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), cloneURL(t, login, migrations))
	if err != nil {
		t.Fatalf("connect as %s: %v", login, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// DatabaseURL is like Database but returns the address of the fresh database, with the application login and its
// password, for a test of code that opens its own pool.
func DatabaseURL(t testing.TB, migrations ...fs.FS) string {
	t.Helper()
	return cloneURL(t, AppLogin, migrations)
}

// OwnerURL is the address of the same database as the owner login: for the tests of what only the owner may do.
func OwnerURL(t testing.TB, appURL string) string {
	t.Helper()
	u, err := url.Parse(appURL)
	if err != nil {
		t.Fatalf("address: %v", err)
	}
	return loginURL(appURL, OwnerLogin, strings.TrimPrefix(u.Path, "/"))
}

// cloneURL clones the template for these migrations into a new database that is dropped when the test ends, and
// returns its address for the login.
func cloneURL(t testing.TB, login string, migrations []fs.FS) string {
	t.Helper()
	admin := NeedPostgres(t)
	ctx := t.Context()
	tmpl, err := ensureTemplate(ctx, admin, migrations)
	if err != nil {
		t.Fatalf("template database: %v", err)
	}
	name := "lw_test_" + randomHex(t)
	err = serialised(ctx, admin, func(c *pgx.Conn) error {
		return runDDL(ctx, c, "create_database.sql", map[string]string{"Name": quote(name), "Template": quote(tmpl)})
	})
	if err != nil {
		t.Fatalf("clone the template: %v", err)
	}
	// The context of a test has ended when its cleanups run.
	cleanup := context.WithoutCancel(ctx)
	t.Cleanup(func() {
		if derr := dropDatabase(cleanup, admin, name); derr != nil {
			t.Logf("drop %s: %v", name, derr)
		}
	})
	return loginURL(admin, login, name)
}

func randomHex(t testing.TB) string {
	t.Helper()
	b := make([]byte, 8)
	if _, err := rand.Read(b); err != nil {
		t.Fatalf("random name: %v", err)
	}
	return hex.EncodeToString(b)
}

func quote(name string) string { return pgx.Identifier{name}.Sanitize() }

// loginURL is the server address with another login, and the login's own password, and another database.
func loginURL(admin, login, database string) string {
	u, err := url.Parse(admin)
	if err != nil {
		return admin
	}
	u.User = url.UserPassword(login, login)
	u.Path = "/" + database
	return u.String()
}

// databaseURL is the server address, with the administrator's own login, and another database.
func databaseURL(admin, database string) string {
	u, err := url.Parse(admin)
	if err != nil {
		return admin
	}
	u.Path = "/" + database
	return u.String()
}

// serialised runs fn on an administrator connection to the server's maintenance database while holding the server lock.
func serialised(ctx context.Context, admin string, fn func(*pgx.Conn) error) (err error) {
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		return fmt.Errorf("connect to the server: %w", err)
	}
	defer finish(&err, func() error { return conn.Close(context.WithoutCancel(ctx)) })
	q := fixturedb.New(conn)
	if err = q.LockServer(ctx, serverLockKey); err != nil {
		return err
	}
	defer finish(&err, func() error { return q.UnlockServer(context.WithoutCancel(ctx), serverLockKey) })
	return fn(conn)
}

// finish runs a closing step and keeps its error when the work itself had none.
func finish(err *error, step func() error) {
	if e := step(); e != nil && *err == nil {
		*err = e
	}
}

// runDDL runs one of the statement templates in ddl/ with the (already quoted) names.
func runDDL(ctx context.Context, c *pgx.Conn, file string, names map[string]string) error {
	text, err := fs.ReadFile(ddlFiles, "ddl/"+file)
	if err != nil {
		return err
	}
	tpl, err := template.New(file).Parse(string(text))
	if err != nil {
		return err
	}
	var out bytes.Buffer
	if err = tpl.Execute(&out, names); err != nil {
		return err
	}
	_, err = c.Exec(ctx, out.String(), pgx.QueryExecModeSimpleProtocol)
	return err
}

// dropDatabase removes a test database, after its pools are closed.
func dropDatabase(ctx context.Context, admin, name string) (err error) {
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		return err
	}
	defer finish(&err, func() error { return conn.Close(ctx) })
	return runDDL(ctx, conn, "drop_database.sql", map[string]string{"Name": quote(name)})
}

var (
	templates   = map[string]bool{}
	templatesMu sync.Mutex
)

// ensureTemplate returns the name of the template database for these migrations, making it when no binary has.
func ensureTemplate(ctx context.Context, admin string, migrations []fs.FS) (string, error) {
	files, err := migrationFiles(migrations)
	if err != nil {
		return "", err
	}
	name, err := templateName(files)
	if err != nil {
		return "", err
	}
	templatesMu.Lock()
	defer templatesMu.Unlock()
	if templates[admin+name] {
		return name, nil
	}
	err = serialised(ctx, admin, func(c *pgx.Conn) error {
		exists, qerr := fixturedb.New(c).DatabaseExists(ctx, name)
		if qerr != nil || exists {
			return qerr
		}
		return buildTemplate(ctx, c, admin, name, files)
	})
	if err != nil {
		return "", err
	}
	templates[admin+name] = true
	return name, nil
}

// templateName names the template by a hash of everything that goes into it: the logins, the setup script and the
// migrations, so a change to any of them makes a new template and nothing stale is ever reused.
func templateName(files []migrationFile) (string, error) {
	sum := sha256.New()
	for _, part := range [][]byte{[]byte(rolesSQL), setupSQL()} {
		if _, err := sum.Write(part); err != nil {
			return "", err
		}
	}
	for _, f := range files {
		if _, err := io.WriteString(sum, f.name+"\n"+string(f.body)); err != nil {
			return "", err
		}
	}
	return "lw_tpl_" + hex.EncodeToString(sum.Sum(nil))[:16], nil
}

type migrationFile struct {
	name string
	body []byte
}

// migrationFiles reads every .sql file of the sources, in the order the sources were given and by name within one.
func migrationFiles(sources []fs.FS) ([]migrationFile, error) {
	var out []migrationFile
	for _, src := range sources {
		names, err := fs.Glob(src, "migrations/*.sql")
		if err != nil {
			return nil, err
		}
		sort.Strings(names)
		for _, n := range names {
			body, err := fs.ReadFile(src, n)
			if err != nil {
				return nil, err
			}
			out = append(out, migrationFile{name: n, body: body})
		}
	}
	return out, nil
}

func setupSQL() []byte {
	body, err := fs.ReadFile(setup.Files, setup.Database)
	if err != nil {
		return nil
	}
	return body
}

// buildTemplate makes the template under a temporary name, so a binary that dies half way leaves nothing another
// binary mistakes for a finished one, then renames it.
func buildTemplate(ctx context.Context, c *pgx.Conn, admin, name string, files []migrationFile) error {
	building := name + "_building"
	if _, err := c.Exec(ctx, rolesSQL, pgx.QueryExecModeSimpleProtocol); err != nil {
		return fmt.Errorf("make the logins: %w", err)
	}
	if err := runDDL(ctx, c, "drop_database.sql", map[string]string{"Name": quote(building)}); err != nil {
		return err
	}
	if err := runDDL(ctx, c, "create_database.sql", map[string]string{"Name": quote(building), "Template": quote("template0")}); err != nil {
		return err
	}
	if err := runScript(ctx, databaseURL(admin, building), string(setupSQL())); err != nil {
		return fmt.Errorf("setup script: %w", err)
	}
	for _, f := range files {
		if err := runScript(ctx, loginURL(admin, OwnerLogin, building), string(f.body)); err != nil {
			return &ScriptError{File: f.name, Err: err}
		}
	}
	return runDDL(ctx, c, "rename_database.sql", map[string]string{"Name": quote(building), "To": quote(name)})
}

// ScriptError is a migration file that failed while the template database was being made.
type ScriptError struct {
	File string
	Err  error
}

func (e *ScriptError) Error() string { return "migration " + e.File + ": " + e.Err.Error() }

// Unwrap returns the database's own error.
func (e *ScriptError) Unwrap() error { return e.Err }

// runScript runs a script, in one transaction, on a connection to the address.
func runScript(ctx context.Context, addr, script string) (err error) {
	conn, err := pgx.Connect(ctx, addr)
	if err != nil {
		return err
	}
	defer finish(&err, func() error { return conn.Close(context.WithoutCancel(ctx)) })
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, script, pgx.QueryExecModeSimpleProtocol); err != nil {
		return errors.Join(err, tx.Rollback(context.WithoutCancel(ctx)))
	}
	return tx.Commit(ctx)
}
