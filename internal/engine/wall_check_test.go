package engine

import (
	"context"
	"database/sql"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/jk-magic-creations/launchway/internal/store"
	"github.com/jk-magic-creations/launchway/internal/testdb"
)

// Opening an engine for several Organizations only checks the wall (the keys of the contracted tables, the row-level security
// of the Scoped ones) and never builds it as a side effect: a whole wall needs no right to change tables, an unfinished one is
// refused with the command that builds it. These tests run as the application role, which owns nothing and may run no DDL.

func needWallTemplate(t *testing.T) {
	t.Helper()
	if !testdb.Template() {
		t.Skip("needs template mode (the application role and the owner): set " + testdb.ModeVar + "=template")
	}
}

func quietLog() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }

func openRaw(t *testing.T, addr string) *sql.DB {
	t.Helper()
	db, err := sql.Open("pgx", addr)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

// catalogFingerprint is a hash of what DDL changes and statistics do not: which tables there are, who owns them, whether
// row-level security is on, the policies, the constraints and the defaults (each by the transaction that wrote it).
func catalogFingerprint(t *testing.T, addr string) string {
	t.Helper()
	var fp string
	err := openRaw(t, addr).QueryRow(`SELECT md5(
		coalesce((SELECT string_agg(oid::text || relname || relowner::text || relrowsecurity::text || relforcerowsecurity::text || coalesce(relacl::text, ''), ',' ORDER BY oid)
			FROM pg_class WHERE relnamespace = 'public'::regnamespace), '') ||
		coalesce((SELECT string_agg(oid::text || xmin::text, ',' ORDER BY oid) FROM pg_policy), '') ||
		coalesce((SELECT string_agg(oid::text || xmin::text, ',' ORDER BY oid) FROM pg_constraint WHERE connamespace = 'public'::regnamespace), '') ||
		coalesce((SELECT string_agg(adrelid::text || adnum::text || xmin::text, ',' ORDER BY adrelid, adnum) FROM pg_attrdef), ''))`).Scan(&fp)
	if err != nil {
		t.Fatal(err)
	}
	return fp
}

func TestAWholeWallOpensAsTheApplicationRole(t *testing.T) {
	needWallTemplate(t)
	addr := testdb.NewWalledFull(t)
	before := catalogFingerprint(t, addr)
	e, err := Open(Options{Database: addr, LeaseTTL: ttl, Logger: quietLog(), MultiBase: true})
	if err != nil {
		t.Fatalf("a whole wall was not opened by the application role: %v", err)
	}
	defer e.Close()
	var who string
	if err := e.db.QueryRow(`SELECT current_user`).Scan(&who); err != nil || who != testdb.AppRole {
		t.Fatalf("the engine is %q (%v), want the application role %q", who, err, testdb.AppRole)
	}
	if after := catalogFingerprint(t, addr); after != before {
		t.Fatal("opening changed a table, a key, a default, a constraint or a policy of a database whose wall is whole")
	}
	st, err := e.StoreEnv().WallState(context.Background())
	if err != nil || !st.Whole(true) {
		t.Fatalf("the wall is not whole after the open: %v %v", st.Missing(true), err)
	}
}

func TestAnUnfinishedWallIsRefusedWithTheCommand(t *testing.T) {
	needWallTemplate(t)
	addr := testdb.New(t) // migrated, as the application role, no wall built
	before := catalogFingerprint(t, addr)
	e, err := Open(Options{Database: addr, LeaseTTL: ttl, Logger: quietLog(), MultiBase: true})
	if err == nil {
		e.Close()
		t.Fatal("the engine opened for several Organizations on a database whose wall is not built")
	}
	if !errors.Is(err, ErrWallNotBuilt) || !strings.Contains(err.Error(), "launchway bases build-wall") {
		t.Fatalf("the refusal does not name the command: %v", err)
	}
	if catalogFingerprint(t, addr) != before {
		t.Fatal("the refused open changed the database")
	}
	// The same database, opened by the owner, is built, and then the application role opens it.
	owner, err := Open(Options{Database: testdb.AsOwner(addr), LeaseTTL: ttl, Logger: quietLog(), MultiBase: true})
	if err != nil {
		t.Fatalf("the owner could not build the wall at open: %v", err)
	}
	owner.Close()
	app, err := Open(Options{Database: addr, LeaseTTL: ttl, Logger: quietLog(), MultiBase: true})
	if err != nil {
		t.Fatalf("the application role was refused after the owner built the wall: %v", err)
	}
	app.Close()
}

func TestWallStateReadsTheCatalogNotTheMarkers(t *testing.T) {
	needWallTemplate(t)
	addr := testdb.New(t)
	raw := openRaw(t, testdb.AsOwner(addr))
	for _, key := range []string{"wall_keys", "wall_keys_s4", "wall_keys_s3", "wall_keys_s3_rules", "wall_keys_s3_pulls", "wall_keys_s3_rest", "wall_keys_s5_runners", "wall_keys_s4_work"} {
		if _, err := raw.Exec(`INSERT INTO meta(key, value) VALUES($1, 'composite') ON CONFLICT(key) DO UPDATE SET value = 'composite'`, key); err != nil {
			t.Fatal(err)
		}
	}
	e, err := Open(Options{Database: addr, LeaseTTL: ttl, Logger: quietLog()})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	st, err := e.StoreEnv().WallState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if want := len(store.ContractedTables()); len(st.Keys) != want {
		t.Fatalf("with every marker saying composite over tables whose keys are not, %d tables are reported, want %d", len(st.Keys), want)
	}
	// And the build does not trust them either: the owner's open makes the keys composite.
	owner, err := Open(Options{Database: testdb.AsOwner(addr), LeaseTTL: ttl, Logger: quietLog(), MultiBase: true, WallWithoutPolicies: true})
	if err != nil {
		t.Fatalf("a marker that lies stopped the build: %v", err)
	}
	defer owner.Close()
	if st, _ := owner.StoreEnv().WallState(context.Background()); len(st.Keys) != 0 {
		t.Fatalf("keys still missing after the build: %v", st.Missing(false))
	}
}

func TestMayBuildIsDecidedByEveryTable(t *testing.T) {
	needWallTemplate(t)
	addr := testdb.New(t)
	e, err := Open(Options{Database: addr, LeaseTTL: ttl, Logger: quietLog()})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	env, ctx := e.StoreEnv(), context.Background()
	tables := []string{"sessions", "users"}
	owner, err := Open(Options{Database: testdb.AsOwner(addr), LeaseTTL: ttl, Logger: quietLog()})
	if err != nil {
		t.Fatal(err)
	}
	if may, _, err := owner.StoreEnv().MayBuildWall(ctx, tables, true); err != nil || !may {
		t.Fatalf("the owner of the tables may not build: %v %v", may, err)
	}
	owner.Close()
	if may, _, err := env.MayBuildWall(ctx, tables, false); err != nil || may {
		t.Fatalf("the application role, which owns nothing, may build: %v %v", may, err)
	}
	// It owns the one table CheckRole looks at, and no other.
	testdb.ExecAsSuperuser(t, addr, `ALTER TABLE sessions OWNER TO `+testdb.AppRole)
	if may, why, err := env.MayBuildWall(ctx, tables, false); err != nil || may {
		t.Fatalf("a role that owns sessions only may build the wall of sessions and users: %v %q %v", may, why, err)
	}
	if may, _, err := env.MayBuildWall(ctx, []string{"sessions"}, false); err != nil || !may {
		t.Fatalf("a role that owns the one table the build changes may not build: %v %v", may, err)
	}
}

func TestEnsureRLSBuildsOnlyWhatIsMissing(t *testing.T) {
	needWallTemplate(t)
	addr := testdb.NewWalledFull(t)
	owner := testdb.AsOwner(addr)
	raw := openRaw(t, owner)
	for _, q := range []string{`DROP POLICY base_wall ON users`, `ALTER TABLE sessions NO FORCE ROW LEVEL SECURITY`} {
		if _, err := raw.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	e, err := Open(Options{Database: owner, LeaseTTL: ttl, Logger: quietLog()})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	real := e.StoreEnv()
	st, err := real.WallState(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(st.Policies) != 2 {
		t.Fatalf("two tables lack the wall, the state lists %v", st.Missing(true))
	}
	rec := &recordingConn{Conn: real.DB}
	if err := (&store.Env{DB: rec, PG: true}).EnsureRLS(context.Background()); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range rec.stmts {
		if !strings.Contains(stmt, " users") && !strings.Contains(stmt, " sessions") {
			t.Errorf("a statement for a table that has the wall: %s", stmt)
		}
	}
	if len(rec.stmts) != 12 {
		t.Errorf("%d statements ran, want the 6 of each of the 2 tables that lack it", len(rec.stmts))
	}
	if st, _ := real.WallState(context.Background()); !st.Whole(true) {
		t.Errorf("still missing: %v", st.Missing(true))
	}
	rec.stmts = nil
	if err := (&store.Env{DB: rec, PG: true}).EnsureRLS(context.Background()); err != nil || len(rec.stmts) != 0 {
		t.Errorf("a whole wall ran %d statements (%v)", len(rec.stmts), err)
	}
}

// recordingConn records the statements run through it, in transactions or not.
type recordingConn struct {
	store.Conn
	stmts []string
}

func (r *recordingConn) Exec(q string, a ...any) (sql.Result, error) {
	r.stmts = append(r.stmts, q)
	return r.Conn.Exec(q, a...)
}

func (r *recordingConn) Begin() (store.Tx, error) {
	tx, err := r.Conn.Begin()
	if err != nil {
		return nil, err
	}
	return &recordingTx{Tx: tx, r: r}, nil
}

type recordingTx struct {
	store.Tx
	r *recordingConn
}

func (x *recordingTx) Exec(q string, a ...any) (sql.Result, error) {
	x.r.stmts = append(x.r.stmts, q)
	return x.Tx.Exec(q, a...)
}

func TestBuildWallIsRepeatable(t *testing.T) {
	needWallTemplate(t)
	addr := testdb.AsOwner(testdb.New(t))
	if err := BuildWall(addr, quietLog()); err != nil {
		t.Fatalf("the first build: %v", err)
	}
	after := catalogFingerprint(t, addr)
	if err := BuildWall(addr, quietLog()); err != nil {
		t.Fatalf("the second build: %v", err)
	}
	if catalogFingerprint(t, addr) != after {
		t.Fatal("building a wall that is whole changed the database (a table was made again, or a policy)")
	}
	e, err := Open(Options{Database: testdb.New(t), LeaseTTL: ttl, Logger: quietLog()})
	if err != nil {
		t.Fatal(err)
	}
	e.Close()
}

// A wall built by an earlier build with the policy text it had then is not whole.
func TestAWallBuiltWithTheOldPolicyTextIsNotWhole(t *testing.T) {
	needWallTemplate(t)
	addr := testdb.NewWalledFull(t)
	raw := openRaw(t, testdb.AsOwner(addr))
	old := `base_id = current_setting('app.base_id', true)`
	if _, err := raw.Exec(`DROP POLICY base_wall ON users; CREATE POLICY base_wall ON users AS RESTRICTIVE FOR ALL USING (` + old + `) WITH CHECK (` + old + `)`); err != nil {
		t.Fatal(err)
	}
	e, err := Open(Options{Database: testdb.AsOwner(addr), LeaseTTL: ttl, Logger: quietLog()})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	st, err := e.StoreEnv().WallState(context.Background())
	if err != nil || len(st.Policies) != 1 || st.Policies[0].Table != "users" {
		t.Fatalf("the old policy text was not seen: %v %v", st.Missing(true), err)
	}
}

// A pooled connection reads the empty string, not NULL, once a transaction that bound an Organization has ended.
func TestThePolicyIsFalseForTheEmptyString(t *testing.T) {
	needWallTemplate(t)
	addr := testdb.NewWalledFull(t)
	// A row whose Organization is the empty string: only a superuser can put it there, and the policy must still not show it.
	testdb.ExecAsSuperuser(t, addr, `INSERT INTO users(base_id, username, group_list, last_login) VALUES('', 'nobody', '[]', 0)`)
	db := openRaw(t, addr) // the application role
	db.SetMaxOpenConns(1)
	var n int
	for _, bound := range []string{"", "bs_other"} {
		if _, err := db.Exec(`SELECT set_config('app.base_id', $1, false)`, bound); err != nil {
			t.Fatal(err)
		}
		if err := db.QueryRow(`SELECT count(*) FROM users`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("with app.base_id = %q the application role sees %d users (%v), want none", bound, n, err)
		}
	}
	if _, err := db.Exec(`RESET app.base_id`); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT count(*) FROM users`).Scan(&n); err != nil || n != 0 {
		t.Fatalf("with nothing bound the application role sees %d users (%v)", n, err)
	}
}

// The wall is exactly its two policies: a third one, which could widen what the restrictive policy allows, makes it not whole.
func TestAStrayPolicyMakesTheWallNotWhole(t *testing.T) {
	needWallTemplate(t)
	addr := testdb.NewWalledFull(t)
	raw := openRaw(t, testdb.AsOwner(addr))
	if _, err := raw.Exec(`CREATE POLICY stray ON users AS PERMISSIVE FOR SELECT USING (true)`); err != nil {
		t.Fatal(err)
	}
	e, err := Open(Options{Database: testdb.AsOwner(addr), LeaseTTL: ttl, Logger: quietLog()})
	if err != nil {
		t.Fatal(err)
	}
	defer e.Close()
	st, err := e.StoreEnv().WallState(context.Background())
	if err != nil || len(st.Policies) != 1 || st.Policies[0].Table != "users" || !strings.Contains(st.Policies[0].Why, "stray") {
		t.Fatalf("a stray policy was not seen: %v %v", st.Missing(true), err)
	}
	// The build drops it by name, and the wall is whole again.
	if err := e.StoreEnv().EnsureRLS(context.Background()); err != nil {
		t.Fatal(err)
	}
	if st, _ := e.StoreEnv().WallState(context.Background()); !st.Whole(true) {
		t.Fatalf("the wall is not whole after the build: %v", st.Missing(true))
	}
}
