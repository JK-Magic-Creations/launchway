package testlib

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"embed"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/cleanup"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data/setup"
)

// The four logins of the data layer, as the setup script names them. Their passwords on a throwaway server are
// their names.
const (
	OwnerLogin = "lw_owner"
	AppLogin   = "lw_app"
	ReadLogin  = "lw_read"
	EraseLogin = "lw_erase"
)

// Logins are the names of the four logins the tests run with.
func Logins() setup.Logins {
	return setup.Logins{Owner: OwnerLogin, App: AppLogin, Read: ReadLogin, Erase: EraseLogin}
}

//go:embed roles.sql
var rolesSQL string

//go:embed ddl/*.sql
var ddlFiles embed.FS

//go:embed probe/*.sql
var probeFiles embed.FS

// Probe names one of the fixed scripts ProbeLogin runs. The list is closed: adding a script is adding a constant here.
type Probe string

// The scripts of internal/testlib/probe, each one a login made to hold one more right than the application login should.
const (
	ProbePlain             Probe = "probe_plain"
	LoginPlain             Probe = "plain"
	LoginBypassMember      Probe = "bypass_member"
	LoginProgramMember     Probe = "program_member"
	LoginOwnerSetTrue      Probe = "owner_set_true"
	LoginOwnsType          Probe = "owns_type"
	LoginTruncate          Probe = "truncate"
	LoginExecuteByHand     Probe = "execute_by_hand"
	LoginParameterRight    Probe = "parameter_right"
	LoginDefaultPrivileges Probe = "default_privileges"
	LoginStoredBinding     Probe = "stored_binding"
	LoginStoredSearchPath  Probe = "stored_search_path"

	// Logins for the owner check: each is a plain login except for the one thing its name says.

	OwnerBypassDirect          Probe = "owner_bypass_direct"
	OwnerSuperDirect           Probe = "owner_super_direct"
	OwnerSuperMember           Probe = "owner_super_member"
	OwnerBypassMemberNoInherit Probe = "owner_bypass_member_noinherit"
	OwnerBypassChain           Probe = "owner_bypass_chain"
	OwnerPlainGroupMember      Probe = "owner_plain_group_member"
	OwnerReplicationDirect     Probe = "owner_replication_direct"
	OwnerReplicationMember     Probe = "owner_replication_member"
	OwnerReadFilesMember       Probe = "owner_read_server_files_member"
	OwnerWriteFilesMember      Probe = "owner_write_server_files_member"
	OwnerProgramThroughGroup   Probe = "owner_program_through_group"
	OwnerReadAllDataMember     Probe = "owner_read_all_data_member"
	OwnerWriteAllDataMember    Probe = "owner_write_all_data_member"
	OwnerMaintainMember        Probe = "owner_maintain_member"
)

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

// EmptyDatabase returns a pool on a fresh database that has the four logins and the setup script applied and no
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

// OwnerPool returns a pool on a fresh migrated database, connected as the OWNER login that migrates: for the tests of the
// queries that only the owner may run.
func OwnerPool(t testing.TB, sources ...data.Source) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), OwnerURL(t, DatabaseURL(t, sources...)))
	if err != nil {
		t.Fatalf("connect as the owner: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// LoginPool returns a pool on the database of a pool Database gave, connected as another of the four logins.
func LoginPool(t testing.TB, db *pgxpool.Pool, login string) *pgxpool.Pool {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), loginURL(NeedPostgres(t), login, db.Config().ConnConfig.Database))
	if err != nil {
		t.Fatalf("connect as %s: %v", login, err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// ProbeLogin runs one of the fixed scripts of the Probe list as the administrator on the database of a pool Database gave,
// to set up a login for one test. A script is chosen by name; a test cannot hand over text of its own, so the administrator
// login runs nothing but the scripts of internal/testlib/probe. A script has placeholders {{.S}} (a suffix that is unique
// to the test) and {{.DB}} (the quoted database name), and creates a role named lwt_probe_{{.S}}, whose password is its
// name. It returns a pool connected as that login. The roles are dropped when the test ends (they are named for their
// suffix, so no test meets another's); the database is dropped with its clone.
func ProbeLogin(t testing.TB, db *pgxpool.Pool, probe Probe) *pgxpool.Pool {
	t.Helper()
	admin := NeedPostgres(t)
	database := db.Config().ConnConfig.Database
	script := string(probe)
	text, err := probeFiles.ReadFile("probe/" + script + ".sql")
	if err != nil {
		t.Fatalf("%q is not a probe script of internal/testlib/probe", script)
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
		ctx, cancel := cleanup.Context()
		defer cancel()
		if derr := runScript(ctx, databaseURL(admin, database), dropProbes(suffix)); derr != nil {
			t.Logf("drop the probe roles: %v", derr)
		}
	})
	return LoginPool(t, db, role)
}

// dropProbes renders the script that drops every role a probe script made, by their common suffix.
func dropProbes(suffix string) string {
	return strings.ReplaceAll(ddlText("drop_probe.sql"), "SUFFIX", suffix)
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
	tmpl, err := ensureTemplate(t.Context(), admin, sources, empty)
	if err != nil {
		t.Fatalf("template database: %v", err)
	}
	return cloneTemplate(t, admin, tmpl, login)
}

// DatabaseURLBefore is DatabaseURL for a database in the middle of a rollout: migrated with every migration of the build except
// the removing migration of source numbered version and those that follow it in that source, which the run before the rollout
// holds back (data.MigrateConfig.HoldRemoving) and the run after it applies. It fails the test when that migration is not a
// removing one of this build.
func DatabaseURLBefore(t testing.TB, source string, version int32, sources ...data.Source) string {
	t.Helper()
	files, err := data.Load(append([]data.Source{data.KernelSource()}, sources...)...)
	if err != nil {
		t.Fatalf("load the migrations: %v", err)
	}
	held := false
	files = slices.DeleteFunc(files, func(m data.Migration) bool {
		if m.Source == source && m.Version == version && m.Removing() {
			held = true
		}
		return held && m.Source == source && m.Version >= version
	})
	if !held {
		t.Fatalf("%s/%04d is not a removing migration of this build", source, version)
	}
	admin := NeedPostgres(t)
	tmpl, err := ensureFilesTemplate(t.Context(), admin, files, false)
	if err != nil {
		t.Fatalf("template database: %v", err)
	}
	return cloneTemplate(t, admin, tmpl, AppLogin)
}

// cloneTemplate clones the template into a new database that is dropped when the test ends, and returns its address for the login.
func cloneTemplate(t testing.TB, admin, tmpl, login string) string {
	t.Helper()
	ctx := t.Context()
	var name string
	err := serialised(ctx, admin, func(c *pgx.Conn) error {
		seconds, qerr := serverTime(ctx, c)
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
	// The sweep (see sweep) is the backstop for a run that is killed before its cleanups run.
	t.Cleanup(func() {
		ctx, cancel := cleanup.Context()
		defer cancel()
		if derr := dropDatabase(ctx, admin, name); derr != nil {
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
	defer finish(&err, func() error { return conn.Close(ctx) })
	if _, err = conn.Exec(ctx, ddlText("lock_server.sql"), serverLockKey); err != nil {
		return err
	}
	// Closing the connection, which the deferred step above does, releases the lock.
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
	return ensureFilesTemplate(ctx, admin, files, empty)
}

// ensureFilesTemplate is ensureTemplate for migrations already loaded, which may be a part of a build's (DatabaseURLBefore).
func ensureFilesTemplate(ctx context.Context, admin string, files []data.Migration, empty bool) (string, error) {
	return ensureTemplateMade(ctx, admin, "create_database.sql", files, empty)
}

// ensureTemplateMade is ensureFilesTemplate for a database made by the script named (of internal/testlib/ddl), which says what
// its collation is.
func ensureTemplateMade(ctx context.Context, admin, creation string, files []data.Migration, empty bool) (string, error) {
	name, err := templateName(creation, files)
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
		exists, qerr := scalar[bool](ctx, c, "database_exists.sql", name)
		if qerr != nil || exists {
			return qerr
		}
		if serr := sweep(ctx, c, name); serr != nil {
			return serr
		}
		return buildTemplate(ctx, c, admin, creation, name, files, empty)
	})
	if err != nil {
		return "", err
	}
	reg.seen[admin+name] = true
	return name, nil
}

// templateName names the template by a hash of everything that goes into it: how the database is made, the logins, the setup
// script and the migrations, so a change to any of them makes a new template and nothing stale is ever reused.
func templateName(creation string, files []data.Migration) (string, error) {
	sum := sha256.New()
	for _, part := range [][]byte{[]byte(ddlText(creation)), []byte(rolesSQL), renderedOrNil(setup.Database), renderedOrNil(setup.Access), renderedOrNil(setup.Grants), renderedOrNil(setup.Ledger), []byte(data.Fingerprint(files))} {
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
func buildTemplate(ctx context.Context, c *pgx.Conn, admin, creation, name string, files []data.Migration, empty bool) error {
	building := name + "_building"
	if _, err := c.Exec(ctx, rolesSQL, pgx.QueryExecModeSimpleProtocol); err != nil {
		return fmt.Errorf("make the logins: %w", err)
	}
	if err := runDDL(ctx, c, "drop_database.sql", map[string]string{"Name": quote(building)}); err != nil {
		return err
	}
	if err := runDDL(ctx, c, creation, map[string]string{"Name": quote(building), "Template": quote("template0")}); err != nil {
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
		if _, err := data.ApplyFiles(ctx, data.MigrateConfig{URL: loginURL(admin, OwnerLogin, building), Logins: Logins(), Clock: clock.NewFake(time.Unix(0, 0))}, files); err != nil {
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
	seconds, err := serverTime(ctx, c)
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
	now, err := serverTime(ctx, c)
	if err != nil {
		return err
	}
	rows, err := c.Query(ctx, ddlText("list_test_databases.sql"))
	if err != nil {
		return err
	}
	type listed struct{ name, note string }
	var list []listed
	for rows.Next() {
		var d listed
		if err = rows.Scan(&d.name, &d.note); err != nil {
			rows.Close()
			return err
		}
		list = append(list, d)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for _, d := range list {
		if d.name == keep || !stale(d.name, d.note, now) {
			continue
		}
		if err := runDDL(ctx, c, "drop_database.sql", map[string]string{"Name": quote(d.name)}); err != nil {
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
	defer finish(&err, func() error { return conn.Close(ctx) })
	tx, err := conn.Begin(ctx)
	if err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, script, pgx.QueryExecModeSimpleProtocol); err != nil {
		return errors.Join(err, tx.Rollback(ctx))
	}
	return tx.Commit(ctx)
}

// ddlText is the text of one of the statements in ddl/.
func ddlText(file string) string {
	text, err := fs.ReadFile(ddlFiles, "ddl/"+file)
	if err != nil {
		return ""
	}
	return string(text)
}

// scalar runs a statement of ddl/ that returns one value.
func scalar[T any](ctx context.Context, c *pgx.Conn, file string, args ...any) (T, error) {
	var out T
	err := c.QueryRow(ctx, ddlText(file), args...).Scan(&out)
	return out, err
}

// serverTime is the server's clock in whole seconds, so the helper dates the databases it makes without reading the time
// itself.
func serverTime(ctx context.Context, c *pgx.Conn) (int64, error) {
	return scalar[int64](ctx, c, "server_time.sql")
}

// ReadURL is the address of the same database as the read login: for the tests of the part that sends read-only work there.
func ReadURL(t testing.TB, appURL string) string {
	t.Helper()
	u, err := url.Parse(appURL)
	if err != nil {
		t.Fatalf("address: %v", err)
	}
	return loginURL(appURL, ReadLogin, strings.TrimPrefix(u.Path, "/"))
}

// EraseURL is the address of the same database as the erase login: for the tests of the erasure of a deleted Organization's
// ledger and of what that login may not do.
func EraseURL(t testing.TB, appURL string) string {
	t.Helper()
	u, err := url.Parse(appURL)
	if err != nil {
		t.Fatalf("address: %v", err)
	}
	return loginURL(appURL, EraseLogin, strings.TrimPrefix(u.Path, "/"))
}

// OwnerHandle is a handle on the database of appURL as the owner login, outside the data layer: no binding, no limits, no
// login check. It is for the tests of what the database itself refuses whoever writes, the owner included.
func OwnerHandle(t testing.TB, appURL string) data.DBTX {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), OwnerURL(t, appURL))
	if err != nil {
		t.Fatalf("connect as the owner: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// RunAsOwner runs the statement a test read from a file of its own, as the owner of the database.
func RunAsOwner(t testing.TB, appURL, statement string) {
	t.Helper()
	AsOwner(t, appURL, func(ctx context.Context, tx data.DBTX) error {
		_, err := tx.Exec(ctx, statement)
		return err
	})
}

// AsOwner runs fn in one transaction as the owner login on the database of appURL and commits it when fn returns nil: for the
// tests that must write what the application cannot (rows in a month of their choosing, say). fn binds the transaction to an
// Organization itself when the table is walled.
func AsOwner(t testing.TB, appURL string, fn func(ctx context.Context, tx data.DBTX) error) {
	t.Helper()
	ctx := t.Context()
	pool, err := pgxpool.New(ctx, OwnerURL(t, appURL))
	if err != nil {
		t.Fatalf("connect as the owner: %v", err)
	}
	defer pool.Close()
	err = pgx.BeginFunc(ctx, pool, func(tx pgx.Tx) error { return fn(ctx, tx) })
	if err != nil {
		t.Fatalf("as the owner: %v", err)
	}
}

// HoldSnapshotAsOwner opens a REPEATABLE READ transaction as the owner login on the database of appURL, takes its snapshot and
// holds it until release is called or the test ends: the oldest snapshot a backup, a migration or a replication slot can keep,
// which no limit of the logins the server connects as bounds. It never uses the application login.
func HoldSnapshotAsOwner(t testing.TB, appURL string) (release func()) {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), OwnerURL(t, appURL))
	if err != nil {
		t.Fatalf("connect as the owner: %v", err)
	}
	tx, err := pool.BeginTx(t.Context(), pgx.TxOptions{IsoLevel: pgx.RepeatableRead})
	if err != nil {
		pool.Close()
		t.Fatalf("begin as the owner: %v", err)
	}
	if _, err = tx.Exec(t.Context(), ddlText("server_time.sql")); err != nil { // the snapshot is held from here
		pool.Close()
		t.Fatalf("take the snapshot: %v", err)
	}
	var once sync.Once
	release = func() {
		once.Do(func() {
			ctx, cancel := cleanup.Context()
			defer cancel()
			if rerr := tx.Rollback(ctx); rerr != nil {
				t.Errorf("end the held snapshot: %v", rerr)
			}
			pool.Close()
		})
	}
	t.Cleanup(release)
	return release
}

// OwnerAccess is the owner login on one database, for the tests of what the database refuses the owner. Nothing it does is
// kept: every attempt runs in a transaction that is rolled back.
type OwnerAccess struct {
	pool *pgxpool.Pool
}

// OwnerAccessTo connects as the owner login to the database of appURL.
func OwnerAccessTo(ctx context.Context, t testing.TB, appURL string) *OwnerAccess {
	t.Helper()
	pool, err := pgxpool.New(ctx, OwnerURL(t, appURL))
	if err != nil {
		t.Fatalf("connect as the owner: %v", err)
	}
	t.Cleanup(pool.Close)
	return &OwnerAccess{pool: pool}
}

// Try runs fn in a transaction as the owner, not bound to an Organization unless fn binds it, rolls the transaction back and
// returns fn's error.
func (o *OwnerAccess) Try(ctx context.Context, fn func(ctx context.Context, tx data.DBTX) error) (err error) {
	tx, err := o.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() {
		if rerr := tx.Rollback(ctx); rerr != nil && err == nil {
			err = rerr
		}
	}()
	return fn(ctx, tx)
}

// The writes of OwnerAccess.Write: an insert of one row that has only its Organization column set (the row policy is checked
// before any other column), and a delete of every row. A delete that removes a row fails with an error of its own (P0001).
const (
	OwnerInsertRow = "owner_insert_row"
	OwnerDeleteAll = "owner_delete_all"
	// OwnerUpdateAll sets every visible row's Organization column to itself and fails when it changed a row (P0001).
	OwnerUpdateAll = "owner_update_all"
	// OwnerMoveRow moves every row the transaction can update into the Organization rowOrg (no WHERE: a condition on a column would also need the read policy to allow the new row).
	OwnerMoveRow = "owner_move_row"
	// OwnerTruncate empties the table; OwnerUpdateID sets the id column of every row to itself. Both are for the tables that only grow, where the
	// database must refuse the statement whatever rows there are.
	OwnerTruncate = "owner_truncate"
	OwnerUpdateID = "owner_update_id"
)

// Write runs one of the writes as the owner, in a transaction bound to the Organization bindTo ("" for none), on the table
// schema.name, with rowOrg as the Organization column of an inserted row, rolls it back and returns the database's error
// (nil when it was allowed).
func (o *OwnerAccess) Write(ctx context.Context, write, bindTo, schema, table, rowOrg string) error {
	script := ddlText(write + ".sql")
	if script == "" {
		return fmt.Errorf("%q is not one of the owner's writes", write)
	}
	text, err := fill(write, script, map[string]string{
		"Bind": literal(bindTo), "RowOrg": literal(rowOrg), "Table": quote(schema) + "." + quote(table)})
	if err != nil {
		return err
	}
	return o.Try(ctx, func(ctx context.Context, tx data.DBTX) error {
		_, err := tx.Exec(ctx, text, pgx.QueryExecModeSimpleProtocol)
		return err
	})
}

// literal is s as a quoted SQL text value.
func literal(s string) string { return "'" + strings.ReplaceAll(s, "'", "''") + "'" }

// administratorHandle is a handle on the database of appURL as the test server's superuser, outside the data layer. It is the only
// login that sees what the other sessions are doing (their state and what they wait for), and it sees every row: it is handed to no
// test, only to the Watcher, whose methods say what a test may learn with it.
func administratorHandle(t testing.TB, appURL string) data.DBTX {
	t.Helper()
	app, err := url.Parse(appURL)
	if err != nil {
		t.Fatalf("address: %v", err)
	}
	pool, err := pgxpool.New(t.Context(), databaseURL(NeedPostgres(t), strings.TrimPrefix(app.Path, "/")))
	if err != nil {
		t.Fatalf("connect as the administrator: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// AppHandle is a handle on the database of appURL as the application login, outside the data layer: no transaction, no
// binding, no limits. It is for the tests of what the database refuses the application whatever its code does.
func AppHandle(t testing.TB, appURL string) data.DBTX {
	t.Helper()
	pool, err := pgxpool.New(t.Context(), appURL)
	if err != nil {
		t.Fatalf("connect as the application: %v", err)
	}
	t.Cleanup(pool.Close)
	return pool
}

// RefusedByPolicy says whether the database refused a statement for lack of privilege or by a row policy (SQLSTATE 42501).
func RefusedByPolicy(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "42501"
}

// Describe says how a statement ended, for a message: the database's code and text, or the error's own.
func Describe(err error) string {
	if err == nil {
		return "it succeeded"
	}
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code + " " + pgErr.Message
	}
	return err.Error()
}
