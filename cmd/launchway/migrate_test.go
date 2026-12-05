package main

import (
	"bytes"
	"context"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/engine"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// recordedMeta reads the minimum schema a database records, through the inspector the doctor uses.
func recordedMeta(t *testing.T, addr, key string) string {
	t.Helper()
	db, err := engine.OpenInspected(addr, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var v string
	if err := db.QueryRow(context.Background(), `SELECT value FROM meta WHERE key = ?`, key).Scan(&v); err != nil {
		t.Fatalf("meta %s: %v", key, err)
	}
	return v
}

// In template mode the owner and the application are different roles: `launchway migrate` with the owner's address migrates an
// empty database, and a server that has only the application's address then opens it and serves, without the right to change
// a table. Where there is one role (SQLite, or a plain PostgreSQL) the same two steps run with one address.
func TestMigrateRunsAsTheOwnerAndTheServerServesAsTheApplicationRole(t *testing.T) {
	owner := testdb.Empty(t)
	app := owner
	if testdb.Template() {
		u, err := url.Parse(owner)
		if err != nil {
			t.Fatal(err)
		}
		u.User = url.UserPassword(testdb.AppRole, testdb.AppRole)
		app = u.String()
	}
	var out bytes.Buffer
	if err := runMigrate(false, owner, 0, &out); err != nil {
		t.Fatalf("migrate: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), "applied a database migration") || !strings.Contains(out.String(), "took=") {
		t.Errorf("the command did not print each migration with its time:\n%s", out.String())
	}
	e, err := engine.Open(engine.Options{Database: app, NoMigrate: true, Logger: quietLog()})
	if err != nil {
		t.Fatalf("the server with only the application credential: %v", err)
	}
	defer e.Close()
	if testdb.Template() {
		db, err := engine.OpenInspected(app, 0)
		if err != nil {
			t.Fatal(err)
		}
		defer db.Close()
		var who string
		if err := db.QueryRow(context.Background(), `SELECT current_user`).Scan(&who); err != nil || who != testdb.AppRole {
			t.Fatalf("the server's role is %q (%v), want %q", who, err, testdb.AppRole)
		}
	}
	// A second run finds nothing to do.
	out.Reset()
	if err := runMigrate(false, owner, 0, &out); err != nil || strings.Contains(out.String(), "applied a database migration") {
		t.Fatalf("a second migrate: %v\n%s", err, out.String())
	}
}

// A migration whose stored checksum differs from this build's text is refused, and the refusal is the command's error, which
// main turns into a non-zero exit status.
func TestMigrateExitsNonZeroOnARewrittenMigration(t *testing.T) {
	addr := testdb.Empty(t)
	if err := runMigrate(false, addr, 0, io.Discard); err != nil {
		t.Fatal(err)
	}
	db, err := engine.OpenInspected(addr, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(context.Background(), `UPDATE schema_migrations SET sql_sha256 = ? WHERE number = 40`, strings.Repeat("ab", 32)); err != nil {
		t.Fatal(err)
	}
	db.Close()
	err = runMigrate(false, addr, 0, io.Discard)
	if err == nil || !strings.Contains(err.Error(), "40") {
		t.Fatalf("a rewritten migration was not refused by name: %v", err)
	}
}

// With multi_base off the command never touches the wall: the minimum schema is what plain migrations leave, and no row-level
// security policy exists. With it on, the wall is built.
func TestMigrateOfASingleOrganizationInstallationChangesNothingOfTheWall(t *testing.T) {
	plain := testdb.Empty(t)
	if err := engine.Migrate(plain, quietLog()); err != nil {
		t.Fatal(err)
	}
	addr := testdb.Empty(t)
	if err := runMigrate(false, addr, 0, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got, want := recordedMeta(t, addr, "schema_min"), recordedMeta(t, plain, "schema_min"); got != want {
		t.Fatalf("schema_min is %s after the command, %s after plain migrations", got, want)
	}
	if testdb.Template() {
		if n := testdb.SuperuserCount(t, addr, `SELECT COUNT(*) FROM pg_policies`); n != 0 {
			t.Fatalf("%d row-level security policies after a single-Organization migrate", n)
		}
	}
	walled := testdb.Empty(t)
	if err := runMigrate(true, walled, 0, io.Discard); err != nil {
		t.Fatal(err)
	}
	if got := recordedMeta(t, walled, "schema_min"); got == recordedMeta(t, plain, "schema_min") {
		t.Fatalf("with multi_base on the wall was not built: schema_min is still %s", got)
	}
}

func writeConfig(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "launchway.yaml")
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// A migration credential that is set but empty (an empty Secret) is refused, and --require-postgres refuses any address that is
// not PostgreSQL: neither migrates the server's own database or a throwaway file and reports success.
func TestMigrateRefusesAMissingOrNonPostgresCredential(t *testing.T) {
	dir := t.TempDir()
	cfg := writeConfig(t, "data: "+dir+"\ndatabase: "+filepath.Join(dir, "app.db")+"\n")
	t.Setenv("LAUNCHWAY_MIGRATION_DATABASE", "")
	if err := cmdMigrate([]string{"--config", cfg}); err == nil || !strings.Contains(err.Error(), "set but empty") {
		t.Fatalf("an empty credential was not refused: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "app.db")); err == nil {
		t.Fatal("the empty credential migrated the server's database")
	}
	t.Setenv("LAUNCHWAY_MIGRATION_DATABASE", filepath.Join(dir, "owner.db"))
	if err := cmdMigrate([]string{"--config", cfg, "--require-postgres"}); err == nil || !strings.Contains(err.Error(), "not a PostgreSQL URL") {
		t.Fatalf("a SQLite address passed --require-postgres: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, "owner.db")); err == nil {
		t.Fatal("the refused command still made the file")
	}
	if err := cmdMigrate([]string{"--config", cfg}); err != nil {
		t.Fatalf("without the flag a file is migrated: %v", err)
	}
}

// With server.migrate: never the console commands refuse a database that is behind instead of migrating it.
func TestConsoleCommandsDoNotMigrateWhenTheServerMustNot(t *testing.T) {
	dir := t.TempDir()
	db := filepath.Join(dir, "launchway.db")
	cfg := writeConfig(t, "data: "+dir+"\ndatabase: "+db+"\nserver:\n  migrate: never\n")
	err := cmdUsers([]string{"list", "--config", cfg})
	if err == nil || !strings.Contains(err.Error(), "launchway migrate") {
		t.Fatalf("users list on an unmigrated database: %v", err)
	}
	if err := runMigrate(false, db, 0, io.Discard); err != nil {
		t.Fatal(err)
	}
	if err := cmdUsers([]string{"list", "--config", cfg}); err != nil {
		t.Fatalf("users list on a migrated database: %v", err)
	}
}

// build-wall connects with the migration address, not the server's.
func TestBuildWallUsesTheMigrationAddress(t *testing.T) {
	dir := t.TempDir()
	app, owner := filepath.Join(dir, "app.db"), filepath.Join(dir, "owner.db")
	cfg := writeConfig(t, "data: "+dir+"\ndatabase: "+app+"\ndatabase_migration_url: "+owner+"\nmulti_base: true\n")
	if err := cmdBases([]string{"build-wall", "--config", cfg}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(owner); err != nil {
		t.Fatalf("build-wall did not use the migration address: %v", err)
	}
	if _, err := os.Stat(app); err == nil {
		t.Fatal("build-wall connected with the server's address")
	}
}
