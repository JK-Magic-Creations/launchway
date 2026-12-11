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
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data/setup"
)

// The three logins of the data layer, as the setup script names them. Their passwords on a throwaway server are
// their names.
const (
	OwnerLogin = "lw_owner"
	AppLogin   = "lw_app"
	ReadLogin  = "lw_read"
)

// Logins are the names of the three logins the tests run with.
func Logins() setup.Logins { return setup.Logins{Owner: OwnerLogin, App: AppLogin, Read: ReadLogin} }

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
func Database(t testing.TB, sources ...data.Source) *pgxpool.Pool {
	t.Helper()
	return clone(t, AppLogin, sources, false)
}

// DataPool is Database, opened the way the server opens its pool: through data.Open, so the login check and the timeouts
// run, and the handle a test gets from InTx is the one production code gets. Use it for tests of code that takes a
// *data.Pool; Database stays for tests that need the driver's pool itself.
func DataPool(t testing.TB, sources ...data.Source) *data.Pool {
	t.Helper()
	pool, err := data.Open(t.Context(), data.Config{URL: DatabaseURL(t, sources...), Name: "launchway-test"})
	if err != nil {
		t.Fatalf("open the data pool: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// EmptyDatabase returns a pool on a fresh database that has the three logins and the setup script applied and no
// migration, connected as the OWNER login: for the tests of the migration runner itself.
func EmptyDatabase(t testing.TB) *pgxpool.Pool {
	t.Helper()
	return clone(t, OwnerLogin, nil, true)
}

// EmptyDatabaseURL is like EmptyDatabase but returns the address, with the owner login and its password.
func EmptyDatabaseURL(t testing.TB) string {
	t.Helper()
	return cloneURL(t, OwnerLogin, nil, true)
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

// ProbeLogin runs a script as the administrator on the database of a pool Database gave, to set up a login for one test:
// the script is a script with placeholders {{.S}} (a suffix that is unique to the test) and {{.DB}} (the quoted database name),
// and it creates a role named lwt_probe_{{.S}}, whose password is its name. It returns a pool connected as that login.
// Whatever the script made is dropped when the test ends, and so is the role (the other roles the script made, named
// lwt_..._{{.S}}, are dropped with it).
func ProbeLogin(t testing.TB, db *pgxpool.Pool, script string) *pgxpool.Pool {
	t.Helper()
	admin := NeedPostgres(t)
	database := db.Config().ConnConfig.Database
	text, err := os.ReadFile(filepath.Clean(script))
	if err != nil {
		t.Fatal(err)
	}
	suffix := randomHex(t)[:8]
	out, err := fill(script, string(text), map[string]string{"S": suffix, "DB": quote(database)})
	if err != nil {
		t.Fatal(err)
	}
	role := "lwt_probe_" + suffix
	if err = runScript(t.Context(), databaseURL(admin, database), out); err != nil {
		t.Fatalf("probe script %s: %v", script, err)
	}
	t.Cleanup(func() {
		if err := runScript(context.WithoutCancel(t.Context()), databaseURL(admin, database), dropProbes(suffix)); err != nil {
			t.Logf("drop the probe roles: %v", err)
		}
	})
	return LoginPool(t, db, role)
}

// dropProbes renders the script that drops every role a probe script made, by their common suffix.
func dropProbes(suffix string) string {
	text, err := fs.ReadFile(ddlFiles, "ddl/drop_probe.sql")
	if err != nil {
		return ""
	}
	return strings.ReplaceAll(string(text), "SUFFIX", suffix)
}

func clone(t testing.TB, login string, sources []data.Source, empty bool) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), cloneURL(t, login, sources, empty))
	if err != nil {
		t.Fatalf("connect as %s: %v", login, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// DatabaseURL is like Database but returns the address of the fresh database, with the application login and its
// password, for a test of code that opens its own pool.
func DatabaseURL(t testing.TB, sources ...data.Source) string {
	t.Helper()
	return cloneURL(t, AppLogin, sources, false)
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
func cloneURL(t testing.TB, login string, sources []data.Source, empty bool) string {
	t.Helper()
	admin := NeedPostgres(t)
	ctx := t.Context()
	tmpl, err := ensureTemplate(ctx, admin, sources, empty)
	if err != nil {
		t.Fatalf("template database: %v", err)
	}
	var name string
	err = serialised(ctx, admin, func(c *pgx.Conn) error {
		seconds, qerr := fixturedb.New(c).ServerTime(ctx)
		if qerr != nil {
			return qerr
		}
		name = fmt.Sprintf("lw_test_%d_%s", seconds, randomHex(t))
		return runDDL(ctx, c, "create_database.sql", map[string]string{"Name": quote(name), "Template": quote(tmpl)})
	})
	if err != nil {
		t.Fatalf("clone the template: %v", err)
	}
	// The rights of the database itself are not copied from the template.
	if err = runScript(ctx, databaseURL(admin, name), renderSetup(t, setup.Access)); err != nil {
		t.Fatalf("grant access: %v", err)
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
	out, err := fill(file, string(text), names)
	if err != nil {
		return err
	}
	_, err = c.Exec(ctx, out, pgx.QueryExecModeSimpleProtocol)
	return err
}

// fill puts the values into the {{.Name}} placeholders of a script. A placeholder that no value fills is an error, so a
// misspelt name is found when the script runs and not when the server refuses it.
func fill(name, text string, values map[string]string) (string, error) {
	pairs := make([]string, 0, 2*len(values))
	for key, value := range values {
		pairs = append(pairs, "{{."+key+"}}", value)
	}
	out := strings.NewReplacer(pairs...).Replace(text)
	if i := strings.Index(out, "{{"); i >= 0 {
		return "", fmt.Errorf("%s holds a placeholder that nothing fills in: %.20s", name, out[i:])
	}
	return out, nil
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

// builtTemplates remembers which templates this test binary has seen exist, so it asks the server once.
type builtTemplates struct {
	mu   sync.Mutex
	seen map[string]bool
}

// registry is the one set of templates of this test binary.
var registry = sync.OnceValue(func() *builtTemplates { return &builtTemplates{seen: map[string]bool{}} })

// ensureTemplate returns the name of the template database for these migrations, making it when no binary has. An
// empty template has the logins and the setup script and no migration at all, not even the kernel's.
func ensureTemplate(ctx context.Context, admin string, sources []data.Source, empty bool) (string, error) {
	var files []data.Migration
	if !empty {
		var err error
		if files, err = data.Load(append([]data.Source{data.KernelSource()}, sources...)...); err != nil {
			return "", err
		}
	}
	name, err := templateName(files)
	if err != nil {
		return "", err
	}
	reg := registry()
	reg.mu.Lock()
	defer reg.mu.Unlock()
	if reg.seen[admin+name] {
		return name, nil
	}
	err = serialised(ctx, admin, func(c *pgx.Conn) error {
		exists, qerr := fixturedb.New(c).DatabaseExists(ctx, name)
		if qerr != nil || exists {
			return qerr
		}
		if serr := sweep(ctx, c, name); serr != nil {
			return serr
		}
		return buildTemplate(ctx, c, admin, name, sources, empty)
	})
	if err != nil {
		return "", err
	}
	reg.seen[admin+name] = true
	return name, nil
}

// templateName names the template by a hash of everything that goes into it: the logins, the setup script and the
// migrations, so a change to any of them makes a new template and nothing stale is ever reused.
func templateName(files []data.Migration) (string, error) {
	sum := sha256.New()
	for _, part := range [][]byte{[]byte(rolesSQL), renderedOrNil(setup.Database), renderedOrNil(setup.Access), renderedOrNil(setup.Grants), renderedOrNil(setup.Ledger), []byte(data.Fingerprint(files))} {
		if _, err := sum.Write(part); err != nil {
			return "", err
		}
	}
	return "lw_tpl_" + hex.EncodeToString(sum.Sum(nil))[:16], nil
}

// renderedOrNil is a setup script with the test logins filled in, or nothing if it cannot be rendered.
func renderedOrNil(name string) []byte {
	body, err := setup.Render(name, Logins(), setup.Vars{Schema: "x"})
	if err != nil {
		return nil
	}
	return []byte(body)
}

func renderSetup(t testing.TB, name string) string {
	t.Helper()
	body, err := setup.Render(name, Logins(), setup.Vars{})
	if err != nil {
		t.Fatal(err)
	}
	return body
}

func renderBoth() (string, error) {
	var out strings.Builder
	for _, name := range []string{setup.Access, setup.Database} {
		body, err := setup.Render(name, Logins(), setup.Vars{})
		if err != nil {
			return "", err
		}
		out.WriteString(body)
	}
	return out.String(), nil
}

// buildTemplate makes the template under a temporary name, so a binary that dies half way leaves nothing another
// binary mistakes for a finished one, then renames it. The migrations run through the data layer's own runner, as the
// owner login.
func buildTemplate(ctx context.Context, c *pgx.Conn, admin, name string, sources []data.Source, empty bool) error {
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
	if err := stamp(ctx, c, building); err != nil {
		return err
	}
	setupScripts, err := renderBoth()
	if err != nil {
		return err
	}
	if err := runScript(ctx, databaseURL(admin, building), setupScripts); err != nil {
		return fmt.Errorf("setup script: %w", err)
	}
	if !empty {
		if _, err := data.Migrate(ctx, data.MigrateConfig{URL: loginURL(admin, OwnerLogin, building), Logins: Logins(), Clock: clock.NewFake(time.Unix(0, 0))}, sources...); err != nil {
			return err
		}
	}
	if err := runDDL(ctx, c, "rename_database.sql", map[string]string{"Name": quote(building), "To": quote(name)}); err != nil {
		return err
	}
	return stamp(ctx, c, name)
}

// stamp writes the server's time on a template as its comment, so a later run knows how old it is.
func stamp(ctx context.Context, c *pgx.Conn, name string) error {
	seconds, err := fixturedb.New(c).ServerTime(ctx)
	if err != nil {
		return err
	}
	return runDDL(ctx, c, "comment_database.sql", map[string]string{"Name": quote(name), "Note": fmt.Sprint(seconds)})
}

// Ages after which the helper removes what an earlier run left behind: a clone is dropped when its test ends, so one
// that is an hour old belongs to a run that was killed; a template is keyed by the checksum of its migrations, so the
// ones for older migrations are only waiting to be removed.
const (
	staleClone    = 3600
	staleTemplate = 24 * 3600
)

// sweep drops the databases that killed runs left (clones and templates being built older than an hour) and the
// templates nobody has asked for in a day, never the one that is wanted now. It runs when a template is about to be made,
// under the lock that serialises that.
func sweep(ctx context.Context, c *pgx.Conn, keep string) error {
	q := fixturedb.New(c)
	now, err := q.ServerTime(ctx)
	if err != nil {
		return err
	}
	list, err := q.ListTestDatabases(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		if d.Name == keep || !stale(d.Name, d.Note, now) {
			continue
		}
		if err := runDDL(ctx, c, "drop_database.sql", map[string]string{"Name": quote(d.Name)}); err != nil {
			return err
		}
	}
	return nil
}

// stale says whether a database of the helper is old enough to remove. A clone carries its age in its name, a template in
// its note. A template or a building database with no date in its note was never stamped (a run was killed between making
// it and dating it), so it is removed as soon as it is not the one wanted. Any other database is left alone.
func stale(name, note string, now int64) bool {
	switch {
	case strings.HasPrefix(name, "lw_test_"):
		return age(strings.TrimPrefix(name, "lw_test_"), now) > staleClone
	case strings.HasSuffix(name, "_building"):
		return !dated(note) || age(note, now) > staleClone
	case strings.HasPrefix(name, "lw_tpl_"):
		return !dated(note) || age(note, now) > staleTemplate
	}
	return false
}

// dated says whether a note starts with a number of seconds.
func dated(note string) bool {
	digits, _, _ := strings.Cut(note, "_")
	_, err := strconv.ParseInt(digits, 10, 64)
	return err == nil
}

// age is how many seconds before now a leading number of seconds was; text that does not start with one is no age.
func age(text string, now int64) int64 {
	digits, _, _ := strings.Cut(text, "_")
	seconds, err := strconv.ParseInt(digits, 10, 64)
	if err != nil {
		return 0
	}
	return now - seconds
}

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
