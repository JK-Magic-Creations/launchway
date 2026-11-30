// Package testdb gives each test a database of its own: a new SQLite file,
// or, when LAUNCHWAY_TEST_POSTGRES is set to a PostgreSQL URL, a new schema
// in that database that is dropped when the test ends.
package testdb

import (
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"io"
	"net/url"
	"os"
	"path/filepath"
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
	templateDir   string
	templateFile  string
	templateErr   error
)

// UseTemplate makes New give the tests of this process SQLite databases that are already migrated: build is run once,
// on a new file, and the file it leaves is copied for each test. Migrating a database takes seconds under the race
// detector (SQLite runs as Go code there), and a test binary has hundreds of tests that each need one. Call it from
// TestMain, with the function that migrates a database (the engine's Migrate), and call the function it returns when the
// tests are done. A test that needs an empty database (one that tests the migrations) takes it from Empty. The
// PostgreSQL schemas of New are not affected.
func UseTemplate(build func(path string) error) (done func()) {
	templateMu.Lock()
	defer templateMu.Unlock()
	templateBuild, templateDir, templateFile, templateErr = build, "", "", nil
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
	return dst.Close()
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
