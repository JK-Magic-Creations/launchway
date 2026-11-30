package testdb

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// TestMain gives New a template that holds one table, made the way a package's own migrations would be: by code that
// runs as the owner role on the database it is handed.
func TestMain(m *testing.M) {
	if Template() {
		done := UseTemplateAs("testdb fixture", func(addr string) error {
			db, err := sql.Open("pgx", addr)
			if err != nil {
				return err
			}
			defer db.Close()
			_, err = db.Exec(`CREATE TABLE meta(key text PRIMARY KEY, value text NOT NULL);
				INSERT INTO meta VALUES('schema_version', '1');
				CREATE TABLE things(id integer PRIMARY KEY, name text NOT NULL);
				CREATE TABLE counters(id serial PRIMARY KEY, n integer NOT NULL DEFAULT 0)`)
			return err
		})
		defer done()
	}
	code := m.Run()
	os.Exit(code)
}

func needTemplate(t *testing.T) {
	t.Helper()
	if !Template() {
		t.Skip("template mode: set " + ModeVar + "=template and " + EnvVar)
	}
}

func open(t *testing.T, addr string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", addr)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(2)
	t.Cleanup(func() { db.Close() })
	return db
}

func TestTemplateDatabaseIsNotSuperuser(t *testing.T) {
	needTemplate(t)
	db := open(t, New(t))
	var user string
	var super, bypass, createRole, createDB bool
	if err := db.QueryRow(`SELECT current_user, rolsuper, rolbypassrls, rolcreaterole, rolcreatedb FROM pg_roles WHERE rolname = current_user`).
		Scan(&user, &super, &bypass, &createRole, &createDB); err != nil {
		t.Fatal(err)
	}
	if user != AppRole {
		t.Errorf("the tests connect as %q, want the application role %q", user, AppRole)
	}
	if super || bypass || createRole || createDB {
		t.Errorf("the application role is superuser=%v bypassrls=%v createrole=%v createdb=%v, want none", super, bypass, createRole, createDB)
	}
	// It can use what the migrations made, and cannot change the schema or the roles.
	if _, err := db.Exec(`INSERT INTO things VALUES (1, 'a')`); err != nil {
		t.Errorf("the application role cannot write a table: %v", err)
	}
	if _, err := db.Exec(`INSERT INTO counters(n) VALUES (1)`); err != nil {
		t.Errorf("the application role cannot use a sequence: %v", err)
	}
	for _, q := range []string{`ALTER TABLE things ADD COLUMN x int`, `DROP TABLE things`, `CREATE ROLE lw_nobody`, `CREATE DATABASE lw_nobody`} {
		if _, err := db.Exec(q); err == nil {
			t.Errorf("the application role may %q", q)
		}
	}
}

func TestTemplateDatabasesAreIsolated(t *testing.T) {
	needTemplate(t)
	var wg sync.WaitGroup
	for i := 0; i < 2; i++ {
		wg.Add(1)
		t.Run("", func(t *testing.T) {
			t.Parallel()
			defer wg.Done()
			db := open(t, New(t))
			if _, err := db.Exec(`INSERT INTO things VALUES (1, 'same row')`); err != nil {
				t.Fatalf("the same row in two databases: %v", err)
			}
			var n, seq int
			if err := db.QueryRow(`SELECT count(*) FROM things`).Scan(&n); err != nil || n != 1 {
				t.Errorf("the database holds %d rows (%v), want its own one", n, err)
			}
			// A sequence starts at the template's value in every clone.
			if err := db.QueryRow(`INSERT INTO counters(n) VALUES (7) RETURNING id`).Scan(&seq); err != nil || seq != 1 {
				t.Errorf("the sequence gave %d (%v), want 1: a sequence is shared", seq, err)
			}
		})
	}
}

func TestEmptyIsEmptyAndMigratesAsTheOwner(t *testing.T) {
	needTemplate(t)
	db := open(t, Empty(t))
	var user string
	var n int
	if err := db.QueryRow(`SELECT current_user, (SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public')`).Scan(&user, &n); err != nil {
		t.Fatal(err)
	}
	if user != OwnerRole || n != 0 {
		t.Fatalf("Empty gave %s with %d tables, want %s with none", user, n, OwnerRole)
	}
	if _, err := db.Exec(`CREATE TABLE later(id int)`); err != nil {
		t.Fatalf("the owner cannot migrate: %v", err)
	}
	// What the owner makes after the fact is the application role's to read and write.
	var super bool
	if err := db.QueryRow(`SELECT rolsuper FROM pg_roles WHERE rolname = current_user`).Scan(&super); err != nil || super {
		t.Errorf("the owner is a superuser (%v)", err)
	}
	var can bool
	if err := db.QueryRow(`SELECT has_table_privilege($1, 'later', 'INSERT')`, AppRole).Scan(&can); err != nil || !can {
		t.Errorf("the application role may not write a table the owner made after Empty (%v)", err)
	}
}

func TestPristineMeansNothingWroteSinceNew(t *testing.T) {
	needTemplate(t)
	addr := New(t)
	if !Pristine(addr) {
		t.Fatal("a database nothing has written to is not pristine")
	}
	db := open(t, addr)
	// Any table counts, not only meta: this one is not a table the engine's opening writes.
	if _, err := db.Exec(`INSERT INTO things VALUES (1, 'x')`); err != nil {
		t.Fatal(err)
	}
	if Pristine(addr) {
		t.Error("a database that was written to is still pristine")
	}
	if !Pristine(New(t)) {
		t.Error("another clone is not pristine for one that was written to")
	}
}

func TestTemplateIsNamedByTheMigrationSources(t *testing.T) {
	root := t.TempDir()
	write := func(dir, name, body string) {
		p := filepath.Join(root, dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	eng, key := filepath.Join(root, "internal/engine"), filepath.Join(root, "internal/keyring")
	write("internal/engine", "migrations.go", "package engine\nvar m = `CREATE TABLE a(id int)`\n")
	write("internal/keyring", "schema.go", "package keyring\nconst SchemaSQL = `CREATE TABLE k(id int)`\n")
	dirs := []string{eng, key}
	first, err := digestOf(root, dirs)
	if err != nil {
		t.Fatal(err)
	}
	if !regexp.MustCompile(`^[0-9a-f]{12}$`).MatchString(first) {
		t.Fatalf("digest %q is not 12 hex digits", first)
	}
	write("internal/engine", "migrations_test.go", "package engine\n")
	if again, _ := digestOf(root, dirs); again != first {
		t.Error("a test file changed the name of the template")
	}
	write("internal/engine", "migrations.go", "package engine\nvar m = `CREATE TABLE a(id int, b int)`\n")
	if changed, _ := digestOf(root, dirs); changed == first {
		t.Error("a migration edit left the template's name as it was: a stale template would be reused")
	}
	write("internal/engine", "migrations.go", "package engine\nvar m = `CREATE TABLE a(id int)`\n")
	write("internal/keyring", "schema.go", "package keyring\nconst SchemaSQL = `CREATE TABLE k(id int, secret text)`\n")
	if changed, _ := digestOf(root, dirs); changed == first {
		t.Error("a change of the keyring's schema (migration 34 is defined there) left the template's name as it was")
	}
	if _, err := digestOf(root, []string{filepath.Join(root, "internal/missing")}); err == nil {
		t.Error("a missing source directory gave a name")
	}
}

// The directories the name is made of are the packages the engine depends on, not a list written by hand that can miss one.
func TestTemplateNameCoversEverythingTheEngineDependsOn(t *testing.T) {
	root, err := filepath.Abs("../..")
	if err != nil {
		t.Fatal(err)
	}
	dirs, err := schemaSourceDirs(root)
	if err != nil {
		t.Skip("the sources are not here: " + err.Error())
	}
	have := strings.Join(dirs, "\n")
	for _, want := range []string{"internal/engine", "internal/store", "internal/keyring"} {
		if !strings.Contains(have, string(filepath.Separator)+want) {
			t.Errorf("the template's name does not cover %s", want)
		}
	}
}

func TestTemplateOfTheServerIsBuiltOnceAndNamedByTheSources(t *testing.T) {
	needTemplate(t)
	New(t)
	sum, err := digest()
	if err != nil {
		t.Fatal(err)
	}
	s := pgServer(t)
	if !strings.HasPrefix(s.tmplDB, "lw_template_"+sum) || !strings.HasSuffix(s.tmplDB, "_"+grantKey()) {
		t.Errorf("the template is %q, want one named by the sources %s and the grants %s", s.tmplDB, sum, grantKey())
	}
	var n int
	var tmpl, conn bool
	if err := Superuser(t).QueryRow(`SELECT count(*), bool_and(datistemplate), bool_or(datallowconn) FROM pg_database WHERE datname = $1`, s.tmplDB).Scan(&n, &tmpl, &conn); err != nil {
		t.Fatal(err)
	}
	if n != 1 || !tmpl || conn {
		t.Errorf("template %s: %d of them, template=%v, accepts connections=%v; want one, a template, closed to connections", s.tmplDB, n, tmpl, conn)
	}
}

func TestDatabasesAreDroppedWhenTheTestEnds(t *testing.T) {
	needTemplate(t)
	var name string
	t.Run("inner", func(t *testing.T) {
		addr := New(t)
		name = addr[strings.LastIndex(addr, "/")+1 : strings.Index(addr, "?")]
		db := open(t, addr)
		if err := db.Ping(); err != nil {
			t.Fatal(err)
		}
	})
	var n int
	if err := Superuser(t).QueryRow(`SELECT count(*) FROM pg_database WHERE datname = $1`, name).Scan(&n); err != nil || n != 0 {
		t.Errorf("database %s is still there after its test (%d, %v)", name, n, err)
	}
}

func TestRoleChangingTestsSerialise(t *testing.T) {
	needTemplate(t)
	var inside, overlaps atomic.Int32
	for i := 0; i < 4; i++ {
		t.Run("", func(t *testing.T) {
			t.Parallel()
			SerialiseRoles(t)
			if inside.Add(1) > 1 {
				overlaps.Add(1)
			}
			su := Superuser(t)
			if _, err := su.Exec(`DROP ROLE IF EXISTS lw_probe`); err != nil {
				t.Error(err)
			}
			if _, err := su.Exec(`CREATE ROLE lw_probe`); err != nil {
				t.Error(err)
			}
			time.Sleep(150 * time.Millisecond)
			su.Exec(`DROP ROLE IF EXISTS lw_probe`)
			inside.Add(-1)
		})
	}
	t.Cleanup(func() {
		if n := overlaps.Load(); n != 0 {
			t.Errorf("%d role-changing tests overlapped", n)
		}
	})
}

func BenchmarkTemplateClone(b *testing.B) {
	if !Template() {
		b.Skip("template mode")
	}
	s := pgServer(b)
	tmpl, err := s.ensureTemplate(templateKind, templateBuild)
	if err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		name := randomName()
		if err := s.Create(name, tmpl, OwnerRole); err != nil {
			b.Fatal(err)
		}
		b.StopTimer()
		s.Drop(name)
		b.StartTimer()
	}
}

func TestOwnerCannotReopenASealedTemplate(t *testing.T) {
	needTemplate(t)
	New(t)
	s := pgServer(t)
	owner, err := sql.Open("pgx", s.Addr(OwnerRole, "postgres"))
	if err != nil {
		t.Fatal(err)
	}
	defer owner.Close()
	for _, db := range []string{s.tmplDB, blankDB()} {
		for _, q := range []string{`ALTER DATABASE ` + db + ` WITH ALLOW_CONNECTIONS true`, `ALTER DATABASE ` + db + ` WITH IS_TEMPLATE false`, `DROP DATABASE ` + db} {
			if _, err := owner.Exec(q); err == nil {
				t.Errorf("the owner role may %q", q)
			}
		}
	}
}

// CREATE on the schema lets an application role plant an overload (public.lower(varchar) beats the system's for a call with a
// varchar) that the owner then runs with its own rights. The templates carry an event trigger that refuses it at creation.
func TestAnOverloadHijackByTheApplicationRoleIsRefusedAtCreation(t *testing.T) {
	needTemplate(t)
	addr := New(t)
	app, owner := open(t, addr), open(t, AsOwner(addr))
	hijack := `CREATE FUNCTION public.lower(varchar) RETURNS varchar LANGUAGE sql AS $$ SELECT 'hijacked'::varchar $$`
	if _, err := app.Exec(hijack); err == nil || !strings.Contains(err.Error(), "permission denied for schema public") {
		t.Fatalf("lw_app created an overload of lower: %v", err)
	}
	// The event trigger is the second lock: with the right to create given back to lw_app, it still refuses.
	if _, err := owner.Exec(`GRANT CREATE ON SCHEMA public TO ` + AppRole); err != nil {
		t.Fatal(err)
	}
	if _, err := app.Exec(hijack); err == nil || !strings.Contains(err.Error(), AppRole+" may not run") {
		t.Fatalf("with the right to create, lw_app created an overload of lower: %v", err)
	}
	var got string
	if err := owner.QueryRow(`SELECT lower('ABC'::varchar)`).Scan(&got); err != nil || got != "abc" {
		t.Errorf("the owner's lower('ABC') = %q (%v), want abc", got, err)
	}
}

func TestTheApplicationRoleMayCreateNothing(t *testing.T) {
	needTemplate(t)
	app := open(t, New(t))
	for _, q := range []string{
		`CREATE TABLE other(id int)`,
		`CREATE TABLE a_table_a_later_migration_creates(id int)`,
		`CREATE TABLE meta2 AS SELECT 1 AS x`,
		`CREATE VIEW v AS SELECT 1 AS x`,
		`CREATE SEQUENCE s`,
		`CREATE TYPE ty AS (a int)`,
		`CREATE OPERATOR === (LEFTARG = int, RIGHTARG = int, FUNCTION = int4eq)`,
		`CREATE FUNCTION f() RETURNS int LANGUAGE sql AS 'SELECT 1'`,
		`DROP FUNCTION public.lw_guard_application_ddl()`,
		`DROP EVENT TRIGGER lw_guard_application_ddl`,
	} {
		if _, err := app.Exec(q); err == nil {
			t.Errorf("lw_app may run %q", q)
		}
	}
	// Not even the statement the engine used to run at every open, with the table there: the engine no longer runs it. A
	// migration of the owner can still make what the application role was kept from pre-creating.
	if _, err := app.Exec(`CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err == nil {
		t.Errorf("lw_app may run the statement the engine used to run at every open")
	}
	if _, err := open(t, AsOwner(New(t))).Exec(`CREATE TABLE a_table_a_later_migration_creates(id int)`); err != nil {
		t.Errorf("the owner cannot create the table a migration would: %v", err)
	}
}

// Where meta is not there yet, lw_app cannot create it either: the first migration does, as the owner.
func TestTheApplicationRoleMayNotCreateMetaWhereItIsNotThereYet(t *testing.T) {
	needTemplate(t)
	u, err := url.Parse(Empty(t))
	if err != nil {
		t.Fatal(err)
	}
	u.User = url.UserPassword(AppRole, AppRole)
	app := open(t, u.String())
	if _, err := app.Exec(`CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL)`); err == nil {
		t.Fatal("lw_app created meta")
	}
}

// If the clone cannot be read, Pristine does not answer false (which would switch the upgrade tests' guard off): it panics.
func TestPristineFailsLoudlyWhenTheDatabaseCannotBeRead(t *testing.T) {
	needTemplate(t)
	addr := New(t)
	u, _ := url.Parse(addr)
	name := strings.TrimPrefix(u.Path, "/")
	if err := pgServer(t).Drop(name); err != nil {
		t.Fatal(err)
	}
	defer func() {
		if r := recover(); r == nil || !strings.Contains(fmt.Sprint(r), "testdb.Pristine") {
			t.Errorf("Pristine on a database that is gone gave %v, want a panic", r)
		}
	}()
	Pristine(addr)
}

// Cleaning the server up never drops a template in use: the blank one and the current digest's stay, whatever their age; one
// that a session is on stays; an idle template of another digest goes once nothing has used it for a day.
func TestCleaningUpKeepsTheTemplatesInUse(t *testing.T) {
	needTemplate(t)
	New(t)
	s := pgServer(t)
	SerialiseRoles(t)
	old := func(name string) {
		if err := s.Exec(`COMMENT ON DATABASE ` + name + ` IS 'used 1'`); err != nil {
			t.Fatal(err)
		}
	}
	other := func(name string) {
		if err := s.Create(name, "template0", ""); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Exec(`ALTER DATABASE ` + name + ` WITH IS_TEMPLATE false`); s.Drop(name) })
		old(name)
	}
	old(blankDB())
	old(s.tmplDB)
	// A second process on the same tree has the same current-digest template; here it is the first one's, back-dated.
	other("lw_template_aaaaaaaaaaaa_other")
	other("lw_template_bbbbbbbbbbbb_busy")
	busy, err := sql.Open("pgx", s.Addr(OwnerRole, "lw_template_bbbbbbbbbbbb_busy"))
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Close()
	if err := busy.Ping(); err != nil {
		t.Fatal(err)
	}
	s.CollectTemplates([]string{`lw\_template\_%`, `lw\_blank\_%`}, []string{s.tmplDB, blankDB()}, 24*time.Hour)
	exists := func(name string) bool {
		ok, err := s.Exists(name)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !exists(blankDB()) {
		t.Error("the blank template, back-dated, was dropped")
	}
	if !exists(s.tmplDB) {
		t.Error("the current digest's template, back-dated, was dropped")
	}
	if !exists("lw_template_bbbbbbbbbbbb_busy") {
		t.Error("a template a session is connected to was dropped")
	}
	if exists("lw_template_aaaaaaaaaaaa_other") {
		t.Error("an idle template of another digest, unused for a day, was kept")
	}
	New(t) // and the next test can still clone
	if err := s.Touch(s.tmplDB); err != nil {
		t.Fatal(err)
	}
	if err := s.Touch(blankDB()); err != nil {
		t.Fatal(err)
	}
}
