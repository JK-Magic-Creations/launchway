package engine

import (
	"errors"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// A server told not to migrate (Options.NoMigrate) changes nothing: it refuses a database that is behind this build, naming
// the command that migrates, and serves one that is whole.
func TestServerRefusesABehindDatabaseWhenToldNotToMigrate(t *testing.T) {
	known, err := knownSchema()
	if err != nil {
		t.Fatal(err)
	}
	schemaOf := func(addr string) string {
		d, _, err := openDBWith(addr, 0, known, quiet(), false)
		if d != nil {
			d.Close()
		}
		if err == nil {
			return ""
		}
		return err.Error()
	}
	t.Run("an empty database", func(t *testing.T) {
		addr := testdb.Empty(t)
		_, err := Open(Options{Database: addr, NoMigrate: true, Logger: quiet()})
		if err == nil || !strings.Contains(err.Error(), "launchway migrate") || !strings.Contains(err.Error(), "schema 0") {
			t.Fatalf("an empty database was not refused with the command: %v", err)
		}
		// Nothing was made: not even the table that records the version.
		if msg := schemaOf(addr); !strings.Contains(msg, "schema 0") {
			t.Fatalf("the refused open changed the database: %q", msg)
		}
	})
	t.Run("a database one migration behind", func(t *testing.T) {
		addr := testdb.Empty(t)
		d := openFixture(t, addr, known-1)
		d.Close()
		_, err := Open(Options{Database: addr, NoMigrate: true, Logger: quiet()})
		want := "this database is at schema " + itoa(known-1) + " and this build needs " + itoa(known) + "; run `launchway migrate` as the table owner"
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Fatalf("want %q, got %v", want, err)
		}
		var v string
		d2, _, err := openDBWith(addr, 0, known-1, quiet(), false)
		if err != nil {
			t.Fatal(err)
		}
		defer d2.Close()
		if err := d2.QueryRow(`SELECT value FROM meta WHERE key = 'schema_version'`).Scan(&v); err != nil || v != itoa(known-1) {
			t.Fatalf("the refused open changed the schema version: %q %v", v, err)
		}
	})
	t.Run("a database that is whole", func(t *testing.T) {
		addr := testdb.Empty(t)
		if err := Migrate(addr, quiet()); err != nil {
			t.Fatal(err)
		}
		e, err := Open(Options{Database: addr, NoMigrate: true, Logger: quiet()})
		if err != nil {
			t.Fatalf("a whole database was refused: %v", err)
		}
		e.Close()
	})
	t.Run("a database newer than this build is handled as before", func(t *testing.T) {
		addr := testdb.Empty(t)
		if err := Migrate(addr, quiet()); err != nil {
			t.Fatal(err)
		}
		d, _, err := openDBWith(addr, 0, known-1, quiet(), false)
		if err != nil {
			t.Fatalf("a build one schema older refused a database whose migrations since are additive: %v", err)
		}
		d.Close()
	})
}

// A server told not to migrate never builds the wall, even when it connects as the owner of the tables: it refuses a wall that is
// not whole and leaves the database as it found it. The command that builds it still can.
func TestServerThatDoesNotMigrateNeverBuildsTheWall(t *testing.T) {
	addr := testdb.Empty(t)
	if err := Migrate(addr, quiet()); err != nil {
		t.Fatal(err)
	}
	opts := Options{Database: addr, NoMigrate: true, MultiBase: true, Logger: quiet()}
	if _, err := Open(opts); err == nil || !errors.Is(err, ErrWallNotBuilt) {
		t.Fatalf("an unbuilt wall was not refused: %v", err)
	}
	if testdb.Template() {
		if n := testdb.SuperuserCount(t, addr, `SELECT COUNT(*) FROM pg_policies`); n != 0 {
			t.Fatalf("the refused open built %d policies", n)
		}
	}
	if !testdb.Template() {
		return // SQLite cannot show that a wall is whole, so there a server that must not build refuses; PostgreSQL in template mode has the owner to build with
	}
	if err := BuildWall(addr, quiet()); err != nil {
		t.Fatal(err)
	}
	opts.WallWithoutPolicies = !testdb.WallPolicies()
	e, err := Open(opts)
	if err != nil {
		t.Fatalf("a built wall was refused: %v", err)
	}
	e.Close()
}
