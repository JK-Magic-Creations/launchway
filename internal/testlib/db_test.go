package testlib

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/cleanup"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture"
	"github.com/jk-magic-creations/launchway-kernel/internal/testlib/fixture/fixturedb"
	"github.com/jk-magic-creations/launchway-kernel/kernel/data"
)

//go:embed testdata/app_ddl_*.sql testdata/owner_guard_*.sql testdata/read_write.sql
var scripts embed.FS

// sqlState is the PostgreSQL error code of an error, or "".
func sqlState(err error) string {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code
	}
	return ""
}

// inOrg runs fn in a transaction bound to the Organization, the way the tenancy part will.
func inOrg(t *testing.T, pool *pgxpool.Pool, org uuid.UUID, fn func(q *fixturedb.Queries)) {
	t.Helper()
	tx, err := pool.Begin(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := tx.Rollback(context.Background()); err != nil {
			t.Error(err)
		}
	}()
	q := fixturedb.New(tx)
	if err := q.SetOrg(t.Context(), org.String()); err != nil {
		t.Fatal(err)
	}
	fn(q)
}

func newID(t *testing.T) uuid.UUID {
	t.Helper()
	id, err := uuid.NewV7()
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func TestDatabaseIsMigratedAndRunsAsTheApplicationLogin(t *testing.T) {
	pool := Database(t, fixture.Source())
	if user := pool.Config().ConnConfig.User; user != AppLogin {
		t.Fatalf("connected as %s, want %s", user, AppLogin)
	}
	org, id := newID(t), newID(t)
	inOrg(t, pool, org, func(q *fixturedb.Queries) {
		w, err := q.CreateWidget(t.Context(), fixturedb.CreateWidgetParams{OrgID: org, ID: id, Name: "first"})
		if err != nil || w.State != "new" {
			t.Fatalf("create: %+v, %v", w, err)
		}
	})
}

// Neither the application login nor the erase login runs DDL: the rights are missing and the guard refuses it besides.
func TestApplicationLoginRunsNoDDL(t *testing.T) {
	app := Database(t, fixture.Source())
	files, err := fs.Glob(scripts, "testdata/app_ddl_*.sql")
	if err != nil || len(files) < 5 {
		t.Fatalf("scripts: %v %v", files, err)
	}
	for login, pool := range map[string]*pgxpool.Pool{AppLogin: app, EraseLogin: LoginPool(t, app, EraseLogin)} {
		for _, name := range files {
			body, err := fs.ReadFile(scripts, name)
			if err != nil {
				t.Fatal(err)
			}
			_, err = pool.Exec(t.Context(), string(body), pgx.QueryExecModeSimpleProtocol)
			if sqlState(err) != "42501" {
				t.Errorf("%s: the %s login ran DDL or failed another way: %v", name, login, err)
			}
		}
	}
}

// The guard lives in a schema the administrator owns: the login that migrates cannot drop, disable, replace or take it.
func TestTheOwnerLoginCannotRemoveTheGuard(t *testing.T) {
	owner := LoginPool(t, Database(t, fixture.Source()), OwnerLogin)
	files, err := fs.Glob(scripts, "testdata/owner_guard_*.sql")
	if err != nil || len(files) < 5 {
		t.Fatalf("scripts: %v %v", files, err)
	}
	for _, name := range files {
		body, err := fs.ReadFile(scripts, name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = owner.Exec(t.Context(), string(body), pgx.QueryExecModeSimpleProtocol); sqlState(err) != "42501" {
			t.Errorf("%s: the owner login changed the guard or failed another way: %v", name, err)
		}
	}
}

func TestRowLevelSecurityHidesOtherOrganizationsRows(t *testing.T) {
	pool := Database(t, fixture.Source())
	a, b, id := newID(t), newID(t), newID(t)
	inOrg(t, pool, a, func(q *fixturedb.Queries) {
		if _, err := q.CreateWidget(t.Context(), fixturedb.CreateWidgetParams{OrgID: a, ID: id, Name: "mine"}); err != nil {
			t.Fatal(err)
		}
		if n, err := q.CountVisibleWidgets(t.Context()); err != nil || n != 1 {
			t.Fatalf("own rows: %d, %v", n, err)
		}
	})
	inOrg(t, pool, b, func(q *fixturedb.Queries) {
		if n, err := q.CountVisibleWidgets(t.Context()); err != nil || n != 0 {
			t.Fatalf("another Organization sees %d rows, %v", n, err)
		}
		// A row for a different Organization than the one bound is refused by the policy.
		_, err := q.CreateWidget(t.Context(), fixturedb.CreateWidgetParams{OrgID: a, ID: newID(t), Name: "stolen"})
		if sqlState(err) != "42501" {
			t.Fatalf("writing another Organization's row: %v", err)
		}
	})
	// Not bound at all: nothing is visible.
	if n, err := fixturedb.New(pool).CountVisibleWidgets(t.Context()); err != nil || n != 0 {
		t.Fatalf("an unbound session sees %d rows, %v", n, err)
	}
}

func TestReadLoginReadsAndCannotWrite(t *testing.T) {
	app := Database(t, fixture.Source())
	read := LoginPool(t, app, ReadLogin)
	if _, err := fixturedb.New(read).CountVisibleWidgets(t.Context()); err != nil {
		t.Fatalf("the read login cannot read: %v", err)
	}
	body, err := fs.ReadFile(scripts, "testdata/read_write.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := read.Exec(t.Context(), string(body), pgx.QueryExecModeSimpleProtocol); sqlState(err) == "" {
		t.Fatal("the read login wrote a row")
	}
}

func TestEachTestGetsItsOwnDatabase(t *testing.T) {
	one, two := Database(t, fixture.Source()), Database(t, fixture.Source())
	if one.Config().ConnConfig.Database == two.Config().ConnConfig.Database {
		t.Fatal("two calls shared a database")
	}
	org := newID(t)
	inOrg(t, one, org, func(q *fixturedb.Queries) {
		if _, err := q.CreateWidget(t.Context(), fixturedb.CreateWidgetParams{OrgID: org, ID: newID(t), Name: "only here"}); err != nil {
			t.Fatal(err)
		}
	})
	inOrg(t, two, org, func(q *fixturedb.Queries) {
		if n, err := q.CountVisibleWidgets(t.Context()); err != nil || n != 0 {
			t.Fatalf("the second database holds %d rows, %v", n, err)
		}
	})
}

func TestEmptyDatabaseHasNoMigrationAndIsTheOwner(t *testing.T) {
	pool := EmptyDatabase(t)
	if user := pool.Config().ConnConfig.User; user != OwnerLogin {
		t.Fatalf("connected as %s, want %s", user, OwnerLogin)
	}
	if _, err := fixturedb.New(pool).CountVisibleWidgets(t.Context()); sqlState(err) != "42P01" {
		t.Fatalf("the empty database has the fixture table: %v", err)
	}
}

func TestTemplateIsSharedByTestsWithTheSameMigrations(t *testing.T) {
	admin := NeedPostgres(t)
	first, err := ensureTemplate(t.Context(), admin, []data.Source{fixture.Source()}, false)
	if err != nil {
		t.Fatal(err)
	}
	second, err := ensureTemplate(t.Context(), admin, []data.Source{fixture.Source()}, false)
	if err != nil || first != second {
		t.Fatalf("templates %q and %q, %v", first, second, err)
	}
	none, err := ensureTemplate(t.Context(), admin, nil, false)
	if err != nil || none == first {
		t.Fatalf("a different set of migrations shared a template: %q, %v", none, err)
	}
}

func TestTemplateFailsClearlyOnABrokenMigration(t *testing.T) {
	broken := []data.Source{{Name: "broken", FS: os.DirFS("testdata/brokenfs")}}
	_, err := ensureTemplate(t.Context(), NeedPostgres(t), broken, false)
	if sqlState(err) == "" || !strings.Contains(fmt.Sprint(err), "0001_broken.sql") {
		t.Fatalf("a broken migration must fail with the database's error, naming its file: %v", err)
	}
	// And leaves nothing behind that a later run would take for a finished template.
	if again, err2 := ensureTemplate(t.Context(), NeedPostgres(t), broken, false); err2 == nil {
		t.Fatalf("the broken template was reused: %q", again)
	}
}

func TestAddressHelpersKeepAnUnparsableAddressAsItIs(t *testing.T) {
	const bad = "::not an address"
	if loginURL(bad, "x", "y") != bad || databaseURL(bad, "y") != bad {
		t.Fatal("an unparsable address was changed")
	}
}

func TestReadURLAndEraseURLNameTheirLoginOnTheSameDatabase(t *testing.T) {
	app := DatabaseURL(t, fixture.Source())
	for login, url := range map[string]string{ReadLogin: ReadURL(t, app), EraseLogin: EraseURL(t, app)} {
		pool, err := data.Open(t.Context(), data.Config{URL: url})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(pool.Close)
		var who string
		err = pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) (err error) {
			who, err = fixturedb.New(tx).LoginName(ctx)
			return err
		})
		if err != nil || who != login {
			t.Errorf("connected as %q, %v, want %s", who, err, login)
		}
	}
}

func TestAnUnreachableServerIsReported(t *testing.T) {
	_, err := ensureTemplate(t.Context(), "postgres://nobody@127.0.0.1:1/postgres?sslmode=disable&connect_timeout=1", nil, true)
	if err == nil {
		t.Fatal("an unreachable server was not reported")
	}
}

func TestASourceThatBreaksTheRulesIsReported(t *testing.T) {
	bad := []data.Source{{Name: "Not Valid", FS: os.DirFS("testdata")}}
	if _, err := ensureTemplate(t.Context(), NeedPostgres(t), bad, false); !errors.Is(err, data.ErrInvalidMigration) {
		t.Fatalf("got %v", err)
	}
}

func TestProbeLoginRunsOnlyTheScriptsOfTheList(t *testing.T) {
	db := Database(t, fixture.Source())
	r := &recorder{TB: t}
	if !catch(func() { ProbeLogin(r, db, Probe("../../../etc/passwd")) }) || r.failed == "" {
		t.Fatal("a name outside the list was accepted")
	}
}

func TestProbeLoginMakesALoginThatIsDroppedAfterwards(t *testing.T) {
	db := Database(t, fixture.Source())
	probe := ProbeLogin(t, db, ProbePlain)
	if err := probe.Ping(t.Context()); err != nil {
		t.Fatal(err)
	}
	if got := probe.Config().ConnConfig.User; !strings.HasPrefix(got, "lwt_probe_") {
		t.Fatalf("the login is %s", got)
	}
}

func TestTheCloneAndTheProbeRolesAreDroppedWhenTheTestEnds(t *testing.T) {
	admin := NeedPostgres(t)
	var database, role string
	t.Run("inner", func(t *testing.T) {
		db := Database(t, fixture.Source())
		probe := ProbeLogin(t, db, ProbePlain)
		database, role = db.Config().ConnConfig.Database, probe.Config().ConnConfig.User
	})
	if database == "" || role == "" {
		t.Fatal("the inner test did not run")
	}
	ctx := t.Context()
	conn, err := pgx.Connect(ctx, admin)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if cerr := conn.Close(ctx); cerr != nil {
			t.Error(cerr)
		}
	}()
	databases, err := scalar[bool](ctx, conn, "database_exists.sql", database)
	if err != nil {
		t.Fatal(err)
	}
	roles, err := scalar[bool](ctx, conn, "role_exists.sql", role)
	if err != nil {
		t.Fatal(err)
	}
	if databases || roles {
		t.Fatalf("after the test: the database exists %v, the role exists %v", databases, roles)
	}
}

func TestDataPoolRunsWithTheProductionHandleAndLimits(t *testing.T) {
	pool := DataPool(t, fixture.Source())
	err := pool.InTx(t.Context(), data.TxOptions{Unbound: true, ReadOnly: true}, func(ctx context.Context, tx data.DBTX) error {
		name, err := fixturedb.New(tx).Setting(ctx, "statement_timeout")
		if err != nil || name != "30s" {
			t.Errorf("statement_timeout %q, %v", name, err)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestStaleDatabasesAreRecognisedByTheirDate(t *testing.T) {
	const now = 1_000_000_000
	for name, c := range map[string]struct {
		db, note string
		want     bool
	}{
		"old clone":          {"lw_test_999990000_ab", "", true},
		"fresh clone":        {"lw_test_999999000_ab", "", false},
		"old template":       {"lw_tpl_abc", "900000000", true},
		"fresh template":     {"lw_tpl_abc", "999990000", false},
		"template no note":   {"lw_tpl_abc", "", true},
		"building no note":   {"lw_tpl_abc_building", "", true},
		"old building":       {"lw_tpl_abc_building", "999990000", true},
		"fresh building":     {"lw_tpl_abc_building", "999999900", false},
		"someone else's one": {"production", "", false},
		"clone no date":      {"lw_test_nodate", "", false},
	} {
		if got := stale(c.db, c.note, now); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// dropAll removes databases a test made, whichever of them exist.
func dropAll(t *testing.T, admin string, names ...string) {
	t.Helper()
	ctx, cancel := cleanup.Context()
	defer cancel()
	for _, name := range names {
		if name == "" {
			continue
		}
		if err := dropDatabase(ctx, admin, name); err != nil {
			t.Logf("drop %s: %v", name, err)
		}
	}
}

func TestSweepDropsOnlyWhatIsStaleAndNeverTheTemplateWanted(t *testing.T) {
	admin := NeedPostgres(t)
	ctx := t.Context()
	var old, fresh string
	t.Cleanup(func() { dropAll(t, admin, old, fresh) })
	err := serialised(ctx, admin, func(c *pgx.Conn) error {
		q := fixturedb.New(c)
		now, err := q.ServerTime(ctx)
		if err != nil {
			return err
		}
		old, fresh = fmt.Sprintf("lw_test_%d_sweeptest", now-2*staleClone), fmt.Sprintf("lw_test_%d_sweepfresh", now)
		for _, name := range []string{old, fresh} {
			if err = runDDL(ctx, c, "create_database.sql", map[string]string{"Name": quote(name), "Template": quote("template0")}); err != nil {
				return err
			}
		}
		if err = sweep(ctx, c, "none"); err != nil {
			return err
		}
		for name, want := range map[string]bool{old: false, fresh: true} {
			if has, herr := q.DatabaseExists(ctx, name); herr != nil || has != want {
				t.Errorf("%s exists: %v, %v; want %v", name, has, herr, want)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestTheOwnerAndTheApplicationHandlesAreTwoLoginsOnOneDatabase(t *testing.T) {
	url := DatabaseURL(t)
	for name, h := range map[string]data.DBTX{"owner": OwnerHandle(t, url), "application": AppHandle(t, url)} {
		var who string
		if err := h.QueryRow(t.Context(), "SELECT current_user::text").Scan(&who); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		want := map[string]string{"owner": OwnerLogin, "application": AppLogin}[name]
		if who != want {
			t.Errorf("the %s handle is %s, want %s", name, who, want)
		}
	}
}

// The owner's attempts on a walled table: the policy refuses a row, a delete finds none, and nothing is kept.
func TestOwnerAccessAttemptsAreHeldByTheWallAndRolledBack(t *testing.T) {
	appURL := DatabaseURL(t, fixture.Source())
	owner := OwnerAccessTo(t.Context(), t, appURL)
	org := newID(t).String()
	for _, bindTo := range []string{"", org} {
		if err := owner.Write(t.Context(), OwnerInsertRow, bindTo, "fixture", "widgets", newID(t).String()); !RefusedByPolicy(err) {
			t.Errorf("bound to %q, a row of another Organization: %s", bindTo, Describe(err))
		}
	}
	if err := owner.Write(t.Context(), OwnerDeleteAll, "", "fixture", "widgets", ""); err != nil {
		t.Errorf("a delete of no rows: %s", Describe(err))
	}
	if err := owner.Write(t.Context(), "no_such_write", "", "fixture", "widgets", ""); err == nil {
		t.Error("a write that is not one of the scripts ran")
	}
	if err := owner.Try(t.Context(), func(context.Context, data.DBTX) error { return pgx.ErrNoRows }); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("Try lost the error of the function: %v", err)
	}
}

func TestDescribeAndRefusedByPolicyReadTheDatabaseError(t *testing.T) {
	policy := &pgconn.PgError{Code: "42501", Message: "new row violates row-level security policy"}
	if !RefusedByPolicy(fmt.Errorf("wrapped: %w", policy)) || RefusedByPolicy(errors.New("other")) || RefusedByPolicy(nil) {
		t.Error("RefusedByPolicy")
	}
	for err, want := range map[error]string{nil: "succeeded", policy: "42501", errors.New("plain"): "plain"} {
		if got := Describe(err); !strings.Contains(got, want) {
			t.Errorf("Describe(%v) = %q, want %q in it", err, got, want)
		}
	}
}

// The owner's held snapshot is an open transaction of the owner with a snapshot, idle until it is released; releasing it twice
// ends it once.
func TestTheOwnersSnapshotIsHeldUntilItIsReleased(t *testing.T) {
	url := DatabaseURL(t)
	owner := OwnerHandle(t, url)
	held := func() int {
		var n int
		err := owner.QueryRow(t.Context(), `SELECT count(*)::int FROM pg_stat_activity
		    WHERE usename = current_user AND datname = current_database() AND state = 'idle in transaction' AND backend_xmin IS NOT NULL`).Scan(&n)
		if err != nil {
			t.Fatal(err)
		}
		return n
	}
	release := HoldSnapshotAsOwner(t, url)
	if n := held(); n != 1 {
		t.Fatalf("%d snapshots held by the owner, want 1", n)
	}
	release()
	release()
	if n := held(); n != 0 {
		t.Errorf("%d snapshots held after the release", n)
	}
}

// The owner's helpers: a transaction of the owner commits what its function did, and an index dropped by its name is gone.
func TestTheOwnersTransactionAndTheDropOfAnIndex(t *testing.T) {
	url := DatabaseURL(t, fixture.Source())
	index := func() int {
		var n int
		AsOwner(t, url, func(ctx context.Context, tx data.DBTX) error {
			return tx.QueryRow(ctx, `SELECT count(*)::int FROM pg_indexes WHERE schemaname = 'fixture' AND indexname = 'widgets_org_id_name_key'`).Scan(&n)
		})
		return n
	}
	if n := index(); n != 1 {
		t.Fatalf("the fixture's index: %d", n)
	}
	DropIndex(t, url, "fixture.widgets_org_id_name_key")
	if n := index(); n != 0 {
		t.Errorf("the dropped index is still there: %d", n)
	}
	if a, b := PartitionIndexName("events_2026_01", "events_name_idx"), PartitionIndexName("events_2026_02", "events_name_idx"); a == b || a == "" {
		t.Errorf("the names of two partitions' indexes: %q, %q", a, b)
	}
}
