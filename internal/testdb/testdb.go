// Package testdb gives each test a database of its own: a new SQLite file,
// or, when LAUNCHWAY_TEST_POSTGRES is set to a PostgreSQL URL, a new schema
// in that database that is dropped when the test ends, or, with LAUNCHWAY_TEST_DB=template as well, a database cloned
// from a template that was migrated once, which the test reaches as an application role that is not a superuser
// (template.go).
package testdb

import (
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"testing"

	_ "github.com/jackc/pgx/v5/stdlib"
)

// EnvVar names the variable holding the PostgreSQL base URL.
const EnvVar = "LAUNCHWAY_TEST_POSTGRES"

// Postgres reports whether tests run against PostgreSQL.
func Postgres() bool { return os.Getenv(EnvVar) != "" }

var (
	templateMu    sync.Mutex
	templateBuild func(path string) error
	templateKind  string
	templateDir   string
	templateFile  string
	templateErr   error
)

// UseTemplate makes New give the tests of this process SQLite databases that are already migrated: build is run once,
// on a new file, and the file it leaves is copied for each test. Migrating a database takes seconds under the race
// detector (SQLite runs as Go code there), and a test binary has hundreds of tests that each need one. Call it from
// TestMain, with the function that migrates a database (the engine's Migrate), and call the function it returns when the
// tests are done. A test that needs an empty database (one that tests the migrations) takes it from Empty. The
// PostgreSQL schemas of New are not affected. In template mode build is run once per server, as the owner role, on the
// template database that New then clones (path is a PostgreSQL address).
func UseTemplate(build func(path string) error) (done func()) { return useTemplate("", build) }

// UseTemplateAs is UseTemplate for a build that is not the engine's migrations: kind names what it makes (a test
// package's own fixture), so that its template database is not the one the engine's tests clone.
func UseTemplateAs(kind string, build func(path string) error) (done func()) {
	// The caller's source is part of what the template holds: a changed fixture is a new template.
	if _, file, _, ok := runtime.Caller(1); ok {
		if b, err := os.ReadFile(file); err == nil {
			sum := sha256.Sum256(b)
			kind += ":" + hex.EncodeToString(sum[:8])
		}
	}
	return useTemplate(kind, build)
}

func useTemplate(kind string, build func(path string) error) (done func()) {
	templateMu.Lock()
	defer templateMu.Unlock()
	templateBuild, templateKind, templateDir, templateFile, templateErr = build, kind, "", "", nil
	return func() {
		templateMu.Lock()
		defer templateMu.Unlock()
		templateBuild = nil
		if templateDir != "" {
			os.RemoveAll(templateDir)
		}
	}
}

// migratedCopy copies the template database to path, making the template first.
func migratedCopy(path string) error {
	templateMu.Lock()
	defer templateMu.Unlock()
	if templateFile == "" && templateErr == nil {
		dir, err := os.MkdirTemp("", "launchway-testdb-")
		if err != nil {
			return err
		}
		templateDir = dir
		file := filepath.Join(dir, "template.db")
		if err := templateBuild(file); err != nil {
			templateErr = err
		} else {
			templateFile = file
		}
	}
	if templateErr != nil {
		return templateErr
	}
	src, err := os.Open(templateFile)
	if err != nil {
		return err
	}
	defer src.Close()
	dst, err := os.Create(path)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		dst.Close()
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	if fi, err := os.Stat(path); err == nil {
		copies.Store(path, fi.ModTime().UnixNano()*1000+fi.Size()%1000)
	}
	return nil
}

// copies are the migrated databases New handed out (path, a stamp of the file as copied).
var copies sync.Map

// Pristine reports whether addr is a migrated copy that nothing has opened since New made it: a test that then opens it
// as an older build would find it at the newest schema, so the upgrade it is written to test would never run. Such a
// test needs Empty. (A database that was opened by the current build first, to be opened by an older one after, is not
// pristine and is a rollback test.)
func Pristine(addr string) bool {
	if v, ok := pgClones.Load(addr); ok {
		return pgPristine(v.(pgClone))
	}
	v, ok := copies.Load(addr)
	if !ok {
		return false
	}
	fi, err := os.Stat(addr)
	if err != nil || fi.ModTime().UnixNano()*1000+fi.Size()%1000 != v.(int64) {
		return false
	}
	if wal, err := os.Stat(addr + "-wal"); err == nil && wal.Size() > 0 {
		return false
	}
	return true
}

// Empty returns the address of a database with nothing in it, for the tests of the migrations themselves; see New.
func Empty(t testing.TB) string {
	t.Helper()
	return newDB(t, false)
}

// New returns the address of a database for one test: an empty one, or, when UseTemplate was called, one that holds
// the schema (on PostgreSQL always an empty schema). Every call
// returns a different database; opening the same address twice shares it.
func New(t testing.TB) string {
	t.Helper()
	return newDB(t, true)
}

func newDB(t testing.TB, migrated bool) string {
	t.Helper()
	if Template() {
		return templateDB(t, migrated)
	}
	base := os.Getenv(EnvVar)
	if base == "" {
		path := filepath.Join(t.TempDir(), "launchway.db")
		templateMu.Lock()
		use := migrated && templateBuild != nil
		templateMu.Unlock()
		if use {
			if err := migratedCopy(path); err != nil {
				t.Fatalf("making a migrated database: %v", err)
			}
		}
		return path
	}
	u, err := url.Parse(base)
	if err != nil {
		t.Fatalf("%s: %v", EnvVar, err)
	}
	// The helper's own connection says what it is, so that it is not taken for a server of an older release.
	named := u.Query()
	if named.Get("application_name") == "" {
		named.Set("application_name", "launchway-test")
	}
	au := *u
	au.RawQuery = named.Encode()
	admin, err := sql.Open("pgx", au.String())
	if err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 6)
	rand.Read(b)
	schema := "test_" + hex.EncodeToString(b)
	if _, err := admin.Exec(`CREATE SCHEMA ` + schema); err != nil {
		admin.Close()
		t.Fatalf("creating a schema for the test: %v", err)
	}
	// Registered first, so it runs after the test's own clean-ups, which
	// close the engines using the schema.
	t.Cleanup(func() {
		if _, err := admin.Exec(`DROP SCHEMA ` + schema + ` CASCADE`); err != nil {
			t.Errorf("dropping the test schema %s: %v", schema, err)
		}
		admin.Close()
	})
	q := u.Query()
	q.Set("search_path", schema)
	u.RawQuery = q.Encode()
	return u.String()
}
