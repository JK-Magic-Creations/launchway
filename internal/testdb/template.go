package testdb

// Template mode (LAUNCHWAY_TEST_DB=template): every test gets a database of its own, cloned from a template that was
// migrated once by the real migration code, and connects to it as an application role that is not a superuser and does
// not bypass row-level security, the way the product will run. LAUNCHWAY_TEST_POSTGRES names a throwaway server and a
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
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sort"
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
// server's roles, and the work that makes the template. The two-integer form is a key space the product's own
// single-integer advisory locks (7123401 and the next) never meet.
const (
	roleLockClass  = 19543
	roleLockObject = 1
)

// appCreatesInSchema is the one right lw_app has that the product's application role will not: to create objects in the
// schema. The engine still brings the schema up to date when it opens a database, and its first statement is
// CREATE TABLE IF NOT EXISTS meta (internal/engine/schema_repair.go:137), which needs it even when the table is there. Its
// tables stay the owner's: lw_app cannot alter or drop them, and row-level security binds it. Remove it when the engine
// leaves the migrations to the owner.
const appCreatesInSchema = true

// blankPrefix starts the name of the template of the databases Empty gives: nothing in it, the default privileges for lw_app set.
const blankPrefix = "lw_blank_"

func blankDB() string { return blankPrefix + grantKey() }

// Template reports whether the tests run in template mode.
func Template() bool { return os.Getenv(ModeVar) == "template" }

// templateSources are the directories whose non-test Go and SQL files decide what the migrated database looks like (the
// migrations and the code that renders and applies them). A byte of them changed makes a new template.
var templateSources = []string{"internal/engine", "internal/store"}

// grantSQL are the default privileges every database of template mode gets before anything is migrated in it.
func grantSQL() []string {
	qs := []string{
		`ALTER DEFAULT PRIVILEGES FOR ROLE ` + OwnerRole + ` IN SCHEMA public GRANT SELECT, INSERT, UPDATE, DELETE ON TABLES TO ` + AppRole,
		`ALTER DEFAULT PRIVILEGES FOR ROLE ` + OwnerRole + ` IN SCHEMA public GRANT USAGE, SELECT, UPDATE ON SEQUENCES TO ` + AppRole,
	}
	if appCreatesInSchema {
		qs = append(qs, `GRANT CREATE ON SCHEMA public TO `+AppRole)
	}
	return qs
}

// grantKey names the grants, so that a template or blank database made with other grants is never reused.
func grantKey() string {
	sum := sha256.Sum256([]byte(strings.Join(grantSQL(), ";")))
	return hex.EncodeToString(sum[:])[:8]
}

type server struct {
	*pgtest.Server
	tmplDB  string // the migrated template, "" until a test of this process asked for one
	tmplErr error

	stampOnce sync.Once
	stamp     string // the state of a database as cloned from the template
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
		}
		// The template of the databases with nothing in them (Empty): nothing but the grants to come.
		if ok, err := s.Exists(blankDB()); err != nil || ok {
			return err
		}
		building := fmt.Sprintf("lw_building_blank_%d", os.Getpid())
		if err := s.Create(building, "template0", OwnerRole); err != nil {
			return err
		}
		if err := s.ExecIn(building, grantSQL()); err != nil {
			return err
		}
		if err := s.Seal(building); err != nil {
			return err
		}
		return s.Rename(building, blankDB())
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

// digest is the name suffix of the template: the first 12 hex digits of a hash over the sources of the migrations.
func digest() (string, error) {
	_, file, _, ok := runtime.Caller(0)
	if ok {
		if sum, err := digestOf(filepath.Join(filepath.Dir(file), "..", ".."), templateSources); err == nil {
			return sum, nil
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

// digestOf hashes the non-test Go and SQL files under the directories dirs of root, by path and content.
func digestOf(root string, dirs []string) (string, error) {
	h := sha256.New()
	for _, d := range dirs {
		var files []string
		err := filepath.WalkDir(filepath.Join(root, d), func(p string, e fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			n := e.Name()
			if !e.IsDir() && !strings.HasSuffix(n, "_test.go") && (strings.HasSuffix(n, ".go") || strings.HasSuffix(n, ".sql")) {
				files = append(files, p)
			}
			return nil
		})
		if err != nil {
			return "", err
		}
		if len(files) == 0 {
			return "", fmt.Errorf("no source under %s", d)
		}
		sort.Strings(files)
		for _, p := range files {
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
		s.Collect(name, map[string]time.Duration{
			`lw\_t\_%`:        6 * time.Hour,
			`lw\_building\_%`: time.Hour,
			`lw\_template\_%`: 24 * time.Hour,
			`lw\_blank\_%`:    24 * time.Hour,
		})
		if ok, err := s.Exists(name); err != nil || ok {
			return err
		}
		building := fmt.Sprintf("lw_building_%s_%d", sum, os.Getpid())
		if err := s.Create(building, "template0", OwnerRole); err != nil {
			return err
		}
		if err := s.ExecIn(building, grantSQL()); err != nil {
			return err
		}
		if err := build(s.Addr(OwnerRole, building)); err != nil {
			s.Drop(building)
			return fmt.Errorf("migrating the template database: %w", err)
		}
		if err := s.Seal(building); err != nil {
			return err
		}
		return s.Rename(building, name)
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
		s.stampOnce.Do(func() { s.stamp = pgtest.Stamp(addr) })
		pgClones.Store(addr, s.stamp)
	}
	return addr
}

// pgClones are the migrated databases New handed out (address, a stamp of the database as cloned).
var pgClones sync.Map
