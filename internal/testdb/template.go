package testdb

// Template mode (LAUNCHWAY_TEST_DB=template): every test gets a database of its own, cloned from a template that was
// migrated once by the real migration code, and connects to it as an application role that is not a superuser and does
// not bypass row-level security, the way the product will run (the wall itself is not on in the template yet: see
// wallTablesInTheTemplate in internal/testdb/enginetest). LAUNCHWAY_TEST_POSTGRES names a throwaway server and a
// superuser of it (scripts/ci/test-postgres.sh starts one): that superuser is used only to make the two roles and to
// create and drop databases; no test connects as it.
//
//	lw_owner  owns the template and what the migrations create; runs the migrations. NOSUPERUSER NOBYPASSRLS.
//	lw_app    the application role the tests run as: NOSUPERUSER NOBYPASSRLS NOCREATEROLE NOCREATEDB, and the rights to
//	          read and write the tables (and sequences) lw_owner creates, nothing else.
//
// New returns an address that connects as lw_app to a clone of the template; Empty returns an address that connects as
// lw_owner to a database with nothing in it (the migrations are the test), whose tables lw_app is granted the same way.

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"go/parser"
	"go/token"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jk-magic-creations/launchway/internal/store/pgtest"
)

// ModeVar names the variable that chooses the database of the tests; the only value it knows is "template".
const ModeVar = "LAUNCHWAY_TEST_DB"

// Roles of template mode, the same names the product's own two roles will have.
const (
	OwnerRole = "lw_owner"
	AppRole   = "lw_app"
)

// roleLockClass and roleLockObject are the two integers of the advisory lock that serialises everything that changes the
// server's roles, and the work that makes the template. The class is the test server's, named store.LockClassTestServer in
// internal/store/locks.go: this package may not import internal/store, and internal/archtest checks the two are equal. The
// two-integer form is a key space the server's fixed locks, named in internal/store/locks.go, never meet.
const (
	roleLockClass  = 19543
	roleLockObject = 1
)

// appCreatesInSchema is the one right lw_app has that the product's application role will not: to create objects in the
// schema. The engine still brings the schema up to date when it opens a database, and its first statement is
// CREATE TABLE IF NOT EXISTS meta (internal/engine/schema_repair.go:137), which needs it even when the table is there. Its
// tables stay the owner's: lw_app cannot alter or drop them. But CREATE on the schema would also let lw_app plant overloads
// (a function public.lower(varchar) beats pg_catalog's for a call with a varchar, whatever the search path) and other
// objects that the owner then uses with its own rights. So the test server refuses, with an event trigger in every template
// (guardSQL), any DDL by lw_app but the creation of meta. PRODUCTION HAS NO SUCH GUARD today: the defect is that the product
// needs CREATE at every open; the fix is for a migration to create meta, so that the grant, and this exception, go.
const appCreatesInSchema = true

// blankPrefix starts the name of the template of the databases Empty gives: nothing in it, the default privileges for lw_app set.
const blankPrefix = "lw_blank_"

func blankDB() string { return blankPrefix + grantKey() }

// Template reports whether the tests run in template mode.
func Template() bool { return os.Getenv(ModeVar) == "template" }

// grantSQL are the default privileges every database of template mode gets before anything is migrated in it.
func grantSQL() []string {
	qs := []string{
		// The databases are the superuser's, so that nothing holding the owner's address can re-open a sealed template
		// (ALTER DATABASE ... ALLOW_CONNECTIONS); the owner owns the schema, which is what it migrates.
		`ALTER SCHEMA public OWNER TO ` + OwnerRole,
		`ALTER DEFAULT PRIVILEGES FOR ROLE ` + OwnerRole + ` IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO ` + AppRole,
		`ALTER DEFAULT PRIVILEGES FOR ROLE ` + OwnerRole + ` IN SCHEMA public GRANT USAGE, SELECT, UPDATE ON SEQUENCES TO ` + AppRole,
	}
	if appCreatesInSchema {
		qs = append(qs, `GRANT CREATE ON SCHEMA public TO `+AppRole)
	}
	return append(qs, guardSQL()...)
}

// guardSQL is the event trigger that makes the right to create in the schema harmless in the test server: any DDL a session of
// lw_app runs is refused, except creating the table meta (the one statement the engine needs at every open; when the table is
// there, CREATE TABLE IF NOT EXISTS is no command at all; its primary key's index is reported as a command of its own). The function and the trigger belong to the superuser, so lw_app
// cannot drop them; they are in every template, so every clone has them. The migrations run as lw_owner and are not touched.
func guardSQL() []string {
	return []string{
		`CREATE FUNCTION public.lw_guard_application_ddl() RETURNS event_trigger LANGUAGE plpgsql AS $guard$
DECLARE r record;
BEGIN
	IF session_user <> '` + AppRole + `' THEN RETURN; END IF;
	FOR r IN SELECT command_tag, object_identity FROM pg_event_trigger_ddl_commands() LOOP
		IF NOT ((r.command_tag = 'CREATE TABLE' AND r.object_identity = 'public.meta') OR (r.command_tag = 'CREATE INDEX' AND r.object_identity = 'public.meta_pkey')) THEN
			RAISE EXCEPTION '` + AppRole + ` may not run % (%): the only DDL it may run is creating the table meta (and its key)', r.command_tag, r.object_identity;
		END IF;
	END LOOP;
END
$guard$`,
		`CREATE EVENT TRIGGER lw_guard_application_ddl ON ddl_command_end EXECUTE FUNCTION public.lw_guard_application_ddl()`,
	}
}

// maintainTables are the tables lw_app may ANALYZE (the MAINTAIN right, PostgreSQL 17), and nothing else of that right: the
// five the product analyses itself after a bulk import (AnalyzeItems in internal/store/work_items.go), and the two the graph's
// performance test analyses to stand in for autovacuum. The product's ANALYZE does nothing for a role that does not own the
// table (the database only warns that it skipped it), so without the right a bulk-loaded table has no statistics and a
// filtered query takes tens of seconds. The default privileges above cannot carry it: they would give it on every table.
// Production's role design must grant it on exactly the tables the product analyses (docs/development/quality-gates.md).
var maintainTables = []string{"work_items", "work_labels", "work_assignees", "work_comments", "work_links", "graph_nodes", "graph_edges"}

func maintainSQL() []string {
	// Only the tables that exist: a template a test builds from its own small migrations has none of them.
	return []string{`DO $maintain$
DECLARE t text;
BEGIN
	FOREACH t IN ARRAY ARRAY['` + strings.Join(maintainTables, `','`) + `'] LOOP
		IF to_regclass('public.' || t) IS NOT NULL THEN
			EXECUTE format('GRANT MAINTAIN ON TABLE public.%I TO ` + AppRole + `', t);
		END IF;
	END LOOP;
END
$maintain$`}
}

// grantKey names the grants (those of grantSQL and the right to analyse), so that a template or blank database made with other grants is never reused.
func grantKey() string {
	sum := sha256.Sum256([]byte(strings.Join(append(grantSQL(), maintainSQL()...), ";")))
	return hex.EncodeToString(sum[:])[:8]
}

type server struct {
	*pgtest.Server
	tmplDB  string // the migrated template, "" until a test of this process asked for one
	tmplErr error

	stampOnce sync.Once
	stamp     int64 // the highest transaction id in a database as cloned from the template
	stampErr  error
}

var (
	serverMu sync.Mutex
	servers  = map[string]*server{}
)

// pgServer returns the server LAUNCHWAY_TEST_POSTGRES names, with its roles made.
func pgServer(t testing.TB) *server {
	t.Helper()
	base := os.Getenv(EnvVar)
	if base == "" {
		t.Fatalf("%s=template needs a PostgreSQL server: set %s (scripts/ci/test-postgres.sh up starts one)", ModeVar, EnvVar)
	}
	serverMu.Lock()
	defer serverMu.Unlock()
	if s, ok := servers[base]; ok {
		return s
	}
	ps, err := pgtest.Open(base)
	if err != nil {
		t.Fatalf("the server of %s: %v", EnvVar, err)
	}
	s := &server{Server: ps}
	if err := s.makeRoles(); err != nil {
		t.Fatalf("making the test roles on the server of %s: %v", EnvVar, err)
	}
	servers[base] = s
	return s
}

func (s *server) makeRoles() error {
	return s.WithLock(roleLockClass, roleLockObject, func() error {
		for _, role := range []string{OwnerRole, AppRole} {
			if err := s.MakeRole(role, `LOGIN NOSUPERUSER NOCREATEDB NOCREATEROLE NOREPLICATION NOBYPASSRLS`); err != nil {
				return err
			}
			// The path is the schema alone. It is no protection against an overload planted by lw_app (see appCreatesInSchema;
			// the event trigger of guardSQL is), just the one schema both roles use.
			if err := s.Exec(`ALTER ROLE ` + role + ` SET search_path = public`); err != nil {
				return err
			}
		}
		// The template of the databases with nothing in them (Empty): nothing but the grants to come.
		if ok, err := s.Exists(blankDB()); err != nil || ok {
			if err == nil {
				err = s.Touch(blankDB())
			}
			return err
		}
		building := fmt.Sprintf("lw_building_blank_%d", os.Getpid())
		if err := s.Create(building, "template0", ""); err != nil {
			return err
		}
		if err := s.ExecIn(building, grantSQL()); err != nil {
			return err
		}
		if err := s.Seal(building); err != nil {
			return err
		}
		if err := s.Rename(building, blankDB()); err != nil {
			return err
		}
		return s.Touch(blankDB())
	})
}

// SerialiseRoles makes the test the only one on the server that changes roles (creates, alters or drops one, or changes
// what a role may do cluster-wide) until it ends: other tests that call it wait, in this process and in the other test
// binaries of a shard that share the server. Roles belong to the server, not to a test's database.
func SerialiseRoles(t testing.TB) {
	t.Helper()
	if !Template() {
		return
	}
	unlock, err := pgServer(t).Lock(roleLockClass, roleLockObject)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(unlock)
}

// AsOwner returns addr, an address New gave, rewritten to connect to the same database as the owner role, for the test
// whose subject is work only the migration owner does: changing tables (the wall's rebuild of the keys, which engine.Open
// does when it is opened for several Organizations). It is addr itself when the tests are not in template mode.
func AsOwner(addr string) string {
	if !Template() {
		return addr
	}
	u, err := url.Parse(addr)
	if err != nil {
		return addr
	}
	u.User = url.UserPassword(OwnerRole, OwnerRole)
	return u.String()
}

// Superuser returns a connection pool of the server's bootstrap superuser, for the few tests whose subject is a role or a
// server setting (they take SerialiseRoles as well). Template mode only: the tests that use it say in their own words
// why they need it.
func Superuser(t testing.TB) *pgtest.DB {
	t.Helper()
	if !Template() {
		t.Skip("needs template mode: set " + ModeVar + "=template")
	}
	return pgServer(t).Admin()
}

// digest is the name suffix of the template: the first 12 hex digits of a hash over every source file of every package of this
// module that the engine (which runs the migrations) depends on, so that a change to the schema, wherever it is defined
// (the encryption migration's SQL lives in internal/keyring), makes a new template and a stale one is never cloned. The
// engine has no accessor for its rendered migrations and adding one would be product code, so the hash is of the sources.
func digest() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if ok {
		root := filepath.Join(filepath.Dir(file), "..", "..")
		if dirs, err := schemaSourceDirs(root); err == nil {
			return digestOf(root, dirs)
		}
	}
	// A test binary run where the sources are not: the binary itself says what it migrates.
	exe, err := os.Executable()
	if err != nil {
		return "", err
	}
	b, err := os.ReadFile(exe)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])[:12], nil
}

// schemaSourceDirs are the directories of the packages of the module that internal/engine imports, directly or not, itself
// included. The imports are read from the source (not by asking the go command, which would make this package one that starts
// programs): a file that a build constraint leaves out of a build is read too, so the set is the largest, never smaller.
func schemaSourceDirs(root string) ([]string, error) {
	mod, err := os.ReadFile(filepath.Join(root, "go.mod"))
	if err != nil {
		return nil, err
	}
	var module string
	for _, line := range strings.Split(string(mod), "\n") {
		if f := strings.Fields(line); len(f) == 2 && f[0] == "module" {
			module = f[1]
			break
		}
	}
	if module == "" {
		return nil, fmt.Errorf("no module line in go.mod")
	}
	seen := map[string]bool{}
	var dirs []string
	var visit func(rel string) error
	visit = func(rel string) error {
		if seen[rel] {
			return nil
		}
		seen[rel] = true
		dir := filepath.Join(root, filepath.FromSlash(rel))
		entries, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		dirs = append(dirs, dir)
		fset := token.NewFileSet()
		for _, e := range entries {
			n := e.Name()
			if e.IsDir() || !strings.HasSuffix(n, ".go") || strings.HasSuffix(n, "_test.go") {
				continue
			}
			f, err := parser.ParseFile(fset, filepath.Join(dir, n), nil, parser.ImportsOnly)
			if err != nil {
				return err
			}
			for _, im := range f.Imports {
				path, _ := strconv.Unquote(im.Path.Value)
				if path == module || strings.HasPrefix(path, module+"/") {
					if err := visit(strings.TrimPrefix(strings.TrimPrefix(path, module), "/")); err != nil {
						return err
					}
				}
			}
		}
		return nil
	}
	if err := visit("internal/engine"); err != nil {
		return nil, err
	}
	return dirs, nil
}

// digestOf hashes the files of the directories dirs (not their subdirectories, which are packages of their own) other than
// test files, by path relative to root and content.
func digestOf(root string, dirs []string) (string, error) {
	h := sha256.New()
	sorted := append([]string(nil), dirs...)
	sort.Strings(sorted)
	for _, d := range sorted {
		entries, err := os.ReadDir(d)
		if err != nil {
			return "", err
		}
		for _, e := range entries {
			n := e.Name()
			if e.IsDir() || strings.HasSuffix(n, "_test.go") {
				continue
			}
			p := filepath.Join(d, n)
			b, err := os.ReadFile(p)
			if err != nil {
				return "", err
			}
			rel, _ := filepath.Rel(root, p)
			fmt.Fprintf(h, "%s %d\n", rel, len(b))
			h.Write(b)
		}
	}
	return hex.EncodeToString(h.Sum(nil))[:12], nil
}

// ensureTemplate makes the migrated template of the server if it is not there: built by build, the real migration code, as
// lw_owner, under the role lock, so that test binaries that start together make it once.
func (s *server) ensureTemplate(kind string, build func(addr string) error) (string, error) {
	serverMu.Lock()
	defer serverMu.Unlock()
	if s.tmplDB != "" || s.tmplErr != nil {
		return s.tmplDB, s.tmplErr
	}
	s.tmplDB, s.tmplErr = s.makeTemplate(kind, build)
	return s.tmplDB, s.tmplErr
}

func (s *server) makeTemplate(kind string, build func(addr string) error) (string, error) {
	sum, err := digest()
	if err != nil {
		return "", err
	}
	if kind != "" {
		k := sha256.Sum256([]byte(kind))
		sum += hex.EncodeToString(k[:])[:6]
	}
	name := "lw_template_" + sum + "_" + grantKey()
	err = s.WithLock(roleLockClass, roleLockObject, func() error {
		// Under the lock the builders of templates take. Clones and half-made templates of a run that was killed go by age;
		// the templates in use never do: this process's own (name, the blank one) are kept, and so is any a session is on
		// or a process has used within a day (every process records its use of a template when it starts).
		s.CollectClones(map[string]time.Duration{`lw\_t\_%`: 6 * time.Hour, `lw\_building\_%`: time.Hour})
		s.CollectTemplates([]string{`lw\_template\_%`, `lw\_blank\_%`}, []string{name, blankDB()}, 24*time.Hour)
		if ok, err := s.Exists(name); err != nil || ok {
			if err == nil {
				err = s.Touch(name)
			}
			return err
		}
		building := fmt.Sprintf("lw_building_%s_%d", sum, os.Getpid())
		if err := s.Create(building, "template0", ""); err != nil {
			return err
		}
		if err := s.ExecIn(building, grantSQL()); err != nil {
			return err
		}
		if err := build(s.Addr(OwnerRole, building)); err != nil {
			s.Drop(building)
			return fmt.Errorf("migrating the template database: %w", err)
		}
		if err := s.ExecIn(building, maintainSQL()); err != nil {
			s.Drop(building)
			return fmt.Errorf("granting the right to analyse: %w", err)
		}
		if err := s.Seal(building); err != nil {
			return err
		}
		if err := s.Rename(building, name); err != nil {
			return err
		}
		return s.Touch(name)
	})
	return name, err
}

func randomName() string {
	b := make([]byte, 6)
	rand.Read(b)
	return "lw_t_" + hex.EncodeToString(b)
}

// templateDB is what newDB does in template mode: a clone of the migrated template for New (when the process has a
// builder, see UseTemplate), otherwise, and for Empty, a database with nothing in it.
func templateDB(t testing.TB, migrated bool) string {
	t.Helper()
	s := pgServer(t)
	templateMu.Lock()
	build, kind := templateBuild, templateKind
	templateMu.Unlock()
	name, role, from := randomName(), AppRole, ""
	if migrated && build != nil {
		tmpl, err := s.ensureTemplate(kind, build)
		if err != nil {
			t.Fatalf("making the template database: %v", err)
		}
		from = tmpl
	} else {
		// Nothing in it: the test, or the engine it opens, migrates it, and so it connects as the owner.
		role, from = OwnerRole, blankDB()
	}
	if err := s.Create(name, from, OwnerRole); err != nil {
		t.Fatalf("creating a database for the test: %v", err)
	}
	// Registered first, so it runs after the test's own clean-ups, which close what is open on it.
	t.Cleanup(func() {
		if err := s.Drop(name); err != nil {
			t.Errorf("dropping the test database %s: %v", name, err)
		}
	})
	addr := s.Addr(role, name)
	if from != blankDB() {
		// Every clone of a template starts as the template was, so its state is read once, from the first.
		s.stampOnce.Do(func() { s.stamp, s.stampErr = s.MaxXmin(name) })
		pgClones.Store(addr, pgClone{s: s, db: name, xmin: s.stamp, err: s.stampErr})
	}
	return addr
}

// pgClone is a migrated database New handed out and the state it was cloned in.
type pgClone struct {
	s    *server
	db   string
	xmin int64
	err  error
}

// pgClones are the migrated databases New handed out, by address.
var pgClones sync.Map

// pgPristine reports whether no row of the clone at addr was inserted or updated since it was cloned (a deleted row leaves no
// mark, and nor does a change of the schema).
//
// When it cannot say (the database cannot be read) it panics: answering false would switch the guard of the upgrade tests off
// without a word.
func pgPristine(c pgClone) bool {
	if c.err != nil {
		panic(fmt.Sprintf("testdb.Pristine: the state of the clone was not read when it was made: %v", c.err))
	}
	now, err := c.s.MaxXmin(c.db)
	if err != nil {
		panic(fmt.Sprintf("testdb.Pristine: cannot read database %s: %v", c.db, err))
	}
	return now <= c.xmin
}
